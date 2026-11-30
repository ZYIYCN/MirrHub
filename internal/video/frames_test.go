package video

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
)

func TestReadEncodedFramesPreservesMediaCodecBuffers(t *testing.T) {
	stream := appendFrame(nil, []byte{0, 0, 0, 1, 0x67, 0x42}, 123456, 3)
	stream = appendFrame(stream, []byte{0, 0, 0, 1, 0x41, 0xaa, 0xbb}, 140123, 0)

	// Limit each read so the parser must handle headers and payloads split across reads.
	reader := &limitedReader{r: bytes.NewReader(stream), max: 3}
	var got []EncodedFrame
	err := ReadEncodedFrames(reader, func(frame EncodedFrame) error {
		got = append(got, frame)
		return nil
	})
	if err != nil {
		t.Fatalf("ReadEncodedFrames() error = %v", err)
	}
	want := []EncodedFrame{
		{Data: []byte{0, 0, 0, 1, 0x67, 0x42}, PTS: 123456, CodecFlags: 3},
		{Data: []byte{0, 0, 0, 1, 0x41, 0xaa, 0xbb}, PTS: 140123, CodecFlags: 0},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("frames = %#v, want %#v", got, want)
	}
}

func TestReadEncodedFramesRejectsInvalidSize(t *testing.T) {
	var header [16]byte
	binary.BigEndian.PutUint32(header[0:4], maxEncodedFrameSize+1)

	err := ReadEncodedFrames(bytes.NewReader(header[:]), func(EncodedFrame) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "invalid Android encoded frame size") {
		t.Fatalf("error = %v, want invalid size error", err)
	}
}

func TestReadEncodedFramesRejectsTruncatedPayload(t *testing.T) {
	stream := appendFrame(nil, []byte{1, 2, 3, 4}, 1, 0)
	err := ReadEncodedFrames(bytes.NewReader(stream[:len(stream)-1]), func(EncodedFrame) error { return nil })
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("error = %v, want %v", err, io.ErrUnexpectedEOF)
	}
}

func appendFrame(dst, data []byte, pts int64, flags uint32) []byte {
	var header [16]byte
	binary.BigEndian.PutUint32(header[0:4], uint32(len(data)))
	binary.BigEndian.PutUint64(header[4:12], uint64(pts))
	binary.BigEndian.PutUint32(header[12:16], flags)
	dst = append(dst, header[:]...)
	return append(dst, data...)
}

type limitedReader struct {
	r   io.Reader
	max int
}

func (r *limitedReader) Read(p []byte) (int, error) {
	if len(p) > r.max {
		p = p[:r.max]
	}
	return r.r.Read(p)
}
