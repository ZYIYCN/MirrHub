package video

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

const maxEncodedFrameSize = 8 << 20

// EncodedFrame is one MediaCodec output buffer and its device presentation time.
type EncodedFrame struct {
	Data       []byte
	PTS        int64
	CodecFlags uint32
}

// ReadEncodedFrames reads EasyPhone's length-prefixed Android encoder records.
func ReadEncodedFrames(r io.Reader, emit func(EncodedFrame) error) error {
	var header [16]byte
	for {
		n, err := io.ReadFull(r, header[:])
		if errors.Is(err, io.EOF) && n == 0 {
			return nil
		}
		if err != nil {
			return err
		}
		size := binary.BigEndian.Uint32(header[0:4])
		if size == 0 || size > maxEncodedFrameSize {
			return fmt.Errorf("invalid Android encoded frame size %d", size)
		}
		frame := EncodedFrame{
			Data:       make([]byte, int(size)),
			PTS:        int64(binary.BigEndian.Uint64(header[4:12])),
			CodecFlags: binary.BigEndian.Uint32(header[12:16]),
		}
		if _, err := io.ReadFull(r, frame.Data); err != nil {
			return err
		}
		if err := emit(frame); err != nil {
			return err
		}
	}
}
