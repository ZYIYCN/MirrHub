package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mirrhub/mirrhub/internal/adb"
	"github.com/mirrhub/mirrhub/internal/video"
	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs"
	"github.com/pion/webrtc/v4"
)

const audioFrameFlag = uint32(1 << 30)
const audioErrorFlag = uint32(1 << 29)

// captureSource owns the single Android helper for a device. Browser sessions
// keep independent WebRTC peers and tracks, but share this encoded frame source.
type captureSource struct {
	id      string
	serial  string
	display adb.DisplayInfo
	quality DeviceSettings
	ctx     context.Context
	cancel  context.CancelFunc

	mu        sync.RWMutex
	status    string
	message   string
	viewers   map[string]*session
	keyframe  []*rtp.Packet
	started   sync.Once
	close     sync.Once
	restart   atomic.Bool
	processMu sync.Mutex
	process   *os.Process

	controlMu     sync.Mutex
	controlWriter io.WriteCloser
}

func newCaptureSource(id, serial string, display adb.DisplayInfo, quality DeviceSettings) *captureSource {
	ctx, cancel := context.WithCancel(context.Background())
	return &captureSource{
		id:      id,
		serial:  serial,
		display: display,
		quality: quality,
		ctx:     ctx,
		cancel:  cancel,
		status:  "connecting",
		viewers: make(map[string]*session),
	}
}

func (source *captureSource) addViewer(current *session) {
	source.mu.Lock()
	status, message := source.status, source.message
	source.viewers[current.id] = current
	source.mu.Unlock()
	current.mu.Lock()
	current.status = status
	current.message = message
	current.mu.Unlock()
}

func (source *captureSource) removeViewer(current *session) bool {
	source.mu.Lock()
	if source.viewers[current.id] == current {
		delete(source.viewers, current.id)
	}
	empty := len(source.viewers) == 0
	source.mu.Unlock()
	return empty
}

func (source *captureSource) viewersSnapshot() []*session {
	source.mu.RLock()
	viewers := make([]*session, 0, len(source.viewers))
	for _, current := range source.viewers {
		viewers = append(viewers, current)
	}
	source.mu.RUnlock()
	return viewers
}

func (source *captureSource) setStatus(status, message string) {
	source.mu.Lock()
	source.status = status
	source.message = message
	viewers := make([]*session, 0, len(source.viewers))
	for _, current := range source.viewers {
		viewers = append(viewers, current)
	}
	source.mu.Unlock()
	for _, current := range viewers {
		current.mu.Lock()
		current.status = status
		current.message = message
		current.mu.Unlock()
	}
}

func (source *captureSource) statusSnapshot() string {
	source.mu.RLock()
	defer source.mu.RUnlock()
	return source.status
}

func (source *captureSource) displaySnapshot() adb.DisplayInfo {
	source.mu.RLock()
	defer source.mu.RUnlock()
	return source.display
}

func (source *captureSource) setDisplay(display adb.DisplayInfo) {
	source.mu.Lock()
	source.display = display
	source.mu.Unlock()
}

func (source *captureSource) qualitySnapshot() DeviceSettings {
	source.mu.RLock()
	defer source.mu.RUnlock()
	return source.quality
}

func (source *captureSource) restartWith(quality DeviceSettings) {
	source.mu.Lock()
	source.quality = quality
	source.mu.Unlock()
	source.clearKeyframe()
	source.setStatus("reconnecting", "正在重建共享视频采集")
	source.restart.Store(true)
	source.processMu.Lock()
	if source.process != nil {
		_ = source.process.Kill()
	}
	source.processMu.Unlock()
}

func (source *captureSource) start(service *Service) {
	source.started.Do(func() { go service.streamSource(source) })
}

func (source *captureSource) stop() {
	source.close.Do(source.cancel)
}

func (source *captureSource) setControlWriter(writer io.WriteCloser) {
	source.controlMu.Lock()
	source.controlWriter = writer
	source.controlMu.Unlock()
	for _, current := range source.viewersSnapshot() {
		current.sendControlStatus("ready", "")
	}
}

func (source *captureSource) clearControlWriter(writer io.WriteCloser) {
	source.controlMu.Lock()
	if source.controlWriter == writer {
		source.controlWriter = nil
	}
	source.controlMu.Unlock()
}

func (source *captureSource) controlWriterReady() bool {
	source.controlMu.Lock()
	defer source.controlMu.Unlock()
	return source.controlWriter != nil
}

func (source *captureSource) writeControl(data []byte) error {
	source.controlMu.Lock()
	defer source.controlMu.Unlock()
	if source.controlWriter == nil {
		return fmt.Errorf("Android control channel is not ready")
	}
	_, err := source.controlWriter.Write(data)
	return err
}

func (source *captureSource) sendControlResponse(flags uint32, data []byte) {
	for _, current := range source.viewersSnapshot() {
		current.sendControlResponse(flags, data)
	}
}

func (source *captureSource) broadcastAudioMode(enabled bool) {
	mode := "disabled"
	if enabled {
		mode = "enabled"
	}
	for _, current := range source.viewersSnapshot() {
		current.sendControlStatus("audio-mode", mode)
	}
}

func (source *captureSource) broadcastAudioError(message string) {
	for _, current := range source.viewersSnapshot() {
		current.sendControlStatus("audio-error", message)
	}
}

func (source *captureSource) cacheKeyframe(packets []*rtp.Packet) {
	source.mu.Lock()
	source.keyframe = append(source.keyframe[:0], packets...)
	source.mu.Unlock()
}

func (source *captureSource) clearKeyframe() {
	source.mu.Lock()
	source.keyframe = nil
	source.mu.Unlock()
}

func (source *captureSource) primeViewer(current *session) {
	source.mu.RLock()
	keyframe := append([]*rtp.Packet(nil), source.keyframe...)
	source.mu.RUnlock()
	current.enableRTP(keyframe)
}

func (source *captureSource) broadcastRTP(packets []*rtp.Packet) {
	for _, current := range source.viewersSnapshot() {
		if current.ctx.Err() == nil {
			current.writeRTP(packets)
		}
	}
}

func (source *captureSource) broadcastAudio(frame video.EncodedFrame) {
	message := make([]byte, 8+len(frame.Data))
	binary.BigEndian.PutUint64(message[:8], uint64(frame.PTS))
	copy(message[8:], frame.Data)
	for _, current := range source.viewersSnapshot() {
		current.mu.RLock()
		channel := current.audioData
		current.mu.RUnlock()
		if current.ctx.Err() == nil && channel != nil && channel.ReadyState() == webrtc.DataChannelStateOpen && channel.BufferedAmount() < 128*1024 {
			_ = channel.Send(message)
		}
	}
}

func (current *session) enableRTP(keyframe []*rtp.Packet) {
	current.rtpMu.Lock()
	defer current.rtpMu.Unlock()
	if current.rtpReady {
		return
	}
	for _, packet := range keyframe {
		_ = current.track.WriteRTP(packet)
	}
	current.rtpReady = true
}

func (current *session) writeRTP(packets []*rtp.Packet) {
	current.rtpMu.Lock()
	defer current.rtpMu.Unlock()
	if !current.rtpReady {
		return
	}
	for _, packet := range packets {
		_ = current.track.WriteRTP(packet)
	}
}

func (s *Service) streamSource(source *captureSource) {
	packetizer := rtp.NewPacketizer(1200, 0, 0, &codecs.H264Payloader{}, rtp.NewRandomSequencer(), 90000)
	for source.ctx.Err() == nil {
		source.restart.Store(false)
		quality := source.qualitySnapshot()
		if s.cfg.Logger != nil {
			s.cfg.Logger.Printf("capture %s for device %s starting MirrHub Android capture helper (max-size=%d, bitrate=%d, max-fps=%d)", source.id, source.serial, quality.MaxSize, quality.Bitrate, quality.MaxFPS)
		}
		cmd, cleanupCapture, err := s.cfg.ADB.StartCapture(source.ctx, source.serial, source.id, source.displaySnapshot(), quality.MaxSize, quality.Bitrate, quality.MaxFPS, quality.AudioEnabled)
		if err != nil {
			s.failCapture(source, err)
			return
		}
		cleanupDone := false
		cleanup := func() {
			if !cleanupDone {
				cleanupCapture()
				cleanupDone = true
			}
		}
		var captureStderr bytes.Buffer
		cmd.Stderr = &captureStderr
		stdin, err := cmd.StdinPipe()
		if err != nil {
			cleanup()
			s.failCapture(source, fmt.Errorf("could not open Android capture helper control pipe: %w", err))
			return
		}
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			_ = stdin.Close()
			cleanup()
			s.failCapture(source, err)
			return
		}
		source.processMu.Lock()
		err = cmd.Start()
		if err == nil {
			source.process = cmd.Process
			if source.restart.Load() {
				_ = source.process.Kill()
			}
		}
		source.processMu.Unlock()
		if err != nil {
			_ = stdin.Close()
			cleanup()
			s.failCapture(source, fmt.Errorf("could not start Android capture helper: %w", err))
			return
		}
		var orientationRestart atomic.Bool
		firstPacket := true
		source.setControlWriter(stdin)
		source.broadcastAudioMode(quality.AudioEnabled)
		s.attachAISessionToCapture(source)
		var previousPTS int64
		streamErr := video.ReadEncodedFrames(stdout, func(frame video.EncodedFrame) error {
			if source.ctx.Err() != nil {
				return source.ctx.Err()
			}
			if frame.CodecFlags&controlResponseFlag != 0 {
				if frame.CodecFlags&^controlResponseFlag == controlResponseDisplayChanged {
					orientationRestart.Store(true)
					source.clearKeyframe()
					source.setStatus("reconnecting", "检测到手机屏幕方向变化，正在调整实时画面")
					if cmd.Process != nil {
						_ = cmd.Process.Kill()
					}
					return nil
				}
				s.recordAIControlResponse(source.serial, frame.CodecFlags, frame.Data)
				source.sendControlResponse(frame.CodecFlags, frame.Data)
				return nil
			}
			if frame.CodecFlags&audioFrameFlag != 0 {
				source.broadcastAudio(frame)
				return nil
			}
			if frame.CodecFlags&audioErrorFlag != 0 {
				message := strings.TrimSpace(string(frame.Data))
				source.broadcastAudioError(message)
				if s.cfg.Logger != nil {
					s.cfg.Logger.Printf("capture %s for device %s audio unavailable: %s", source.id, source.serial, message)
				}
				return nil
			}
			if !firstPacket {
				deltaUS := int64(0)
				if previousPTS > 0 && frame.PTS > previousPTS {
					deltaUS = frame.PTS - previousPTS
				}
				packetizer.SkipSamples(ptsDeltaTicks(deltaUS, quality.MaxFPS))
			}
			previousPTS = frame.PTS
			packets := packetizer.Packetize(frame.Data, 0)
			if frame.CodecFlags&1 != 0 {
				source.cacheKeyframe(packets)
			}
			source.broadcastRTP(packets)
			firstPacket = false
			if source.statusSnapshot() != "streaming" {
				source.setStatus("streaming", "")
				if s.cfg.Logger != nil {
					s.cfg.Logger.Printf("capture %s for device %s received first video frame", source.id, source.serial)
				}
			}
			return nil
		})
		if streamErr != nil {
			_ = stdin.Close()
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
		}
		waitErr := cmd.Wait()
		source.processMu.Lock()
		if source.process == cmd.Process {
			source.process = nil
		}
		source.processMu.Unlock()
		source.clearControlWriter(stdin)
		_ = stdin.Close()
		cleanup()
		if s.cfg.Logger != nil && captureStderr.Len() > 0 {
			s.cfg.Logger.Printf("capture %s Android capture helper diagnostics:\n%s", source.id, strings.TrimSpace(captureStderr.String()))
		}
		if source.ctx.Err() != nil {
			return
		}
		if orientationRestart.Load() {
			display, displayErr := s.captureDisplay(source.ctx, source.serial, true)
			if displayErr != nil {
				s.failCapture(source, fmt.Errorf("could not refresh Android display configuration after rotation: %w", displayErr))
				return
			}
			source.setDisplay(display)
			firstPacket = true
			previousPTS = 0
			continue
		}
		if source.restart.Swap(false) {
			continue
		}
		if streamErr != nil && !errors.Is(streamErr, context.Canceled) {
			if details := strings.TrimSpace(captureStderr.String()); details != "" {
				streamErr = fmt.Errorf("%w; Android capture helper stderr: %s", streamErr, details)
			}
			s.failCapture(source, fmt.Errorf("could not read Android H.264 stream: %w", streamErr))
			return
		}
		if source.statusSnapshot() != "streaming" {
			if waitErr == nil {
				waitErr = errors.New("Android capture helper exited before producing a video frame")
			} else {
				waitErr = fmt.Errorf("Android capture helper exited before producing a video frame: %w", waitErr)
			}
			if details := strings.TrimSpace(captureStderr.String()); details != "" {
				waitErr = fmt.Errorf("%w; capture helper stderr: %s", waitErr, details)
			}
			s.failCapture(source, fmt.Errorf("Android capture helper failed: %w", waitErr))
			return
		}
		select {
		case <-source.ctx.Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (s *Service) failCapture(source *captureSource, err error) {
	source.setStatus("error", err.Error())
	if s.cfg.Logger != nil {
		s.cfg.Logger.Printf("capture %s for device %s failed: %v", source.id, source.serial, err)
	}
	source.stop()
	s.mu.Lock()
	if s.captures[source.serial] == source {
		delete(s.captures, source.serial)
	}
	s.mu.Unlock()
	for _, current := range source.viewersSnapshot() {
		_ = current.peer.Close()
	}
}
