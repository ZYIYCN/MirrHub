package app

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"

	"github.com/pion/webrtc/v4"
)

const (
	controlTouch byte = iota + 1
	controlScroll
	controlKey
	controlText
	controlCommand
	controlSetClipboard
	controlGetClipboard
	controlStartApp
)

const (
	controlResponseFlag           = uint32(1 << 31)
	controlResponseClipboard      = uint32(1)
	controlResponseError          = uint32(2)
	controlResponseDisplayChanged = uint32(3)
	maxControlMessageSize         = 64 << 10
)

var controlCommands = map[string]byte{
	"notifications":   1,
	"quick-settings":  2,
	"collapse-panels": 3,
	"screen-on":       4,
	"screen-off":      5,
	"rotate":          6,
	"hard-keyboard":   7,
}

type controlMessage struct {
	Type      string  `json:"type"`
	Action    int     `json:"action,omitempty"`
	PointerID int64   `json:"pointerId,omitempty"`
	X         float64 `json:"x,omitempty"`
	Y         float64 `json:"y,omitempty"`
	Pressure  float64 `json:"pressure,omitempty"`
	HScroll   float64 `json:"hScroll,omitempty"`
	VScroll   float64 `json:"vScroll,omitempty"`
	Keycode   int     `json:"keycode,omitempty"`
	Repeat    int     `json:"repeat,omitempty"`
	MetaState int     `json:"metaState,omitempty"`
	Text      string  `json:"text,omitempty"`
	Paste     bool    `json:"paste,omitempty"`
	CopyKey   int     `json:"copyKey,omitempty"`
	Command   string  `json:"command,omitempty"`
}

func encodeControlMessage(data []byte) ([]byte, error) {
	if len(data) == 0 || len(data) > maxControlMessageSize {
		return nil, errors.New("invalid control message size")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var message controlMessage
	if err := decoder.Decode(&message); err != nil {
		return nil, errors.New("invalid control message")
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return nil, errors.New("invalid trailing control data")
	}

	var encoded bytes.Buffer
	switch message.Type {
	case "touch":
		if message.Action < 0 || message.Action > 3 || message.PointerID < 0 || message.PointerID > math.MaxInt32 {
			return nil, errors.New("invalid touch event")
		}
		if err := validateUnitPoint(message.X, message.Y); err != nil {
			return nil, err
		}
		if message.Pressure < 0 || message.Pressure > 1 || math.IsNaN(message.Pressure) {
			return nil, errors.New("invalid touch pressure")
		}
		encoded.WriteByte(controlTouch)
		encoded.WriteByte(byte(message.Action))
		_ = binary.Write(&encoded, binary.BigEndian, message.PointerID)
		writeFloat32(&encoded, message.X)
		writeFloat32(&encoded, message.Y)
		writeFloat32(&encoded, message.Pressure)
	case "scroll":
		if err := validateUnitPoint(message.X, message.Y); err != nil {
			return nil, err
		}
		if !finiteRange(message.HScroll, -100, 100) || !finiteRange(message.VScroll, -100, 100) {
			return nil, errors.New("invalid scroll amount")
		}
		encoded.WriteByte(controlScroll)
		writeFloat32(&encoded, message.X)
		writeFloat32(&encoded, message.Y)
		writeFloat32(&encoded, message.HScroll)
		writeFloat32(&encoded, message.VScroll)
	case "key":
		if message.Action < 0 || message.Action > 1 || message.Keycode < 0 || message.Keycode > 1000 || message.Repeat < 0 || message.Repeat > 1000 {
			return nil, errors.New("invalid key event")
		}
		encoded.WriteByte(controlKey)
		encoded.WriteByte(byte(message.Action))
		_ = binary.Write(&encoded, binary.BigEndian, int32(message.Keycode))
		_ = binary.Write(&encoded, binary.BigEndian, int32(message.Repeat))
		_ = binary.Write(&encoded, binary.BigEndian, int32(message.MetaState))
	case "text":
		if err := writeControlText(&encoded, controlText, message.Text, 16<<10); err != nil {
			return nil, err
		}
	case "command":
		command, ok := controlCommands[message.Command]
		if !ok {
			return nil, errors.New("unknown control command")
		}
		encoded.WriteByte(controlCommand)
		encoded.WriteByte(command)
	case "set-clipboard":
		if err := writeControlText(&encoded, controlSetClipboard, message.Text, 32<<10); err != nil {
			return nil, err
		}
		if message.Paste {
			encoded.WriteByte(1)
		} else {
			encoded.WriteByte(0)
		}
	case "get-clipboard":
		if message.CopyKey < 0 || message.CopyKey > 2 {
			return nil, errors.New("invalid clipboard action")
		}
		encoded.WriteByte(controlGetClipboard)
		encoded.WriteByte(byte(message.CopyKey))
	case "start-app":
		if !validPackageName(message.Text) {
			return nil, errors.New("invalid Android package name")
		}
		if err := writeControlText(&encoded, controlStartApp, message.Text, 512); err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("unknown control message type")
	}
	return encoded.Bytes(), nil
}

func validateUnitPoint(x, y float64) error {
	if !finiteRange(x, 0, 1) || !finiteRange(y, 0, 1) {
		return errors.New("invalid control coordinates")
	}
	return nil
}

func finiteRange(value, min, max float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= min && value <= max
}

func writeFloat32(buffer *bytes.Buffer, value float64) {
	_ = binary.Write(buffer, binary.BigEndian, float32(value))
}

func writeControlText(buffer *bytes.Buffer, kind byte, text string, maxBytes int) error {
	data := []byte(text)
	if len(data) > maxBytes {
		return fmt.Errorf("control text exceeds %d bytes", maxBytes)
	}
	buffer.WriteByte(kind)
	_ = binary.Write(buffer, binary.BigEndian, uint32(len(data)))
	buffer.Write(data)
	return nil
}

func validPackageName(value string) bool {
	if len(value) < 3 || len(value) > 255 || !strings.Contains(value, ".") {
		return false
	}
	for _, char := range value {
		if (char < 'a' || char > 'z') && (char < 'A' || char > 'Z') && (char < '0' || char > '9') && char != '.' && char != '_' {
			return false
		}
	}
	return true
}

func (current *session) setControlDataChannel(channel *webrtc.DataChannel) {
	current.controlMu.Lock()
	current.controlData = channel
	ready := current.controlWriter != nil
	current.controlMu.Unlock()
	if ready {
		current.sendControlStatus("ready", "")
	}
}

func (current *session) setControlWriter(writer io.WriteCloser) {
	current.controlMu.Lock()
	current.controlWriter = writer
	ready := current.controlData != nil
	current.controlMu.Unlock()
	if ready {
		current.sendControlStatus("ready", "")
	}
}

func (current *session) clearControlWriter(writer io.WriteCloser) {
	current.controlMu.Lock()
	if current.controlWriter == writer {
		current.controlWriter = nil
	}
	current.controlMu.Unlock()
}

func (current *session) controlWriterReady() bool {
	current.controlMu.Lock()
	defer current.controlMu.Unlock()
	return current.controlWriter != nil
}

func (current *session) writeControl(data []byte) error {
	current.controlMu.Lock()
	defer current.controlMu.Unlock()
	if current.controlWriter == nil {
		return errors.New("Android control channel is not ready")
	}
	_, err := current.controlWriter.Write(data)
	return err
}

func (current *session) sendControlStatus(kind, message string) {
	payload, _ := json.Marshal(map[string]string{"type": kind, "message": message})
	current.controlMu.Lock()
	defer current.controlMu.Unlock()
	if current.controlData != nil {
		_ = current.controlData.SendText(string(payload))
	}
}

func (current *session) sendControlResponse(flags uint32, data []byte) {
	switch flags &^ controlResponseFlag {
	case controlResponseClipboard:
		payload, _ := json.Marshal(map[string]string{"type": "clipboard", "text": string(data)})
		current.controlMu.Lock()
		defer current.controlMu.Unlock()
		if current.controlData != nil {
			_ = current.controlData.SendText(string(payload))
		}
	case controlResponseError:
		current.sendControlStatus("error", string(data))
	}
}
