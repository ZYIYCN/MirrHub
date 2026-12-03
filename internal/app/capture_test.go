package app

import (
	"context"
	"testing"
	"time"

	"github.com/mirrhub/mirrhub/internal/adb"
)

type captureControlWriter struct {
	writes chan []byte
}

func (writer *captureControlWriter) Write(data []byte) (int, error) {
	copyOfData := append([]byte(nil), data...)
	writer.writes <- copyOfData
	return len(data), nil
}

func (*captureControlWriter) Close() error {
	return nil
}

func TestKeyframeRequestsAreCoalescedWithoutBeingLost(t *testing.T) {
	source := newCaptureSource("0123456789abcdef0123456789abcdef", "device-1", adb.DisplayInfo{}, DeviceSettings{})
	defer source.stop()
	writer := &captureControlWriter{writes: make(chan []byte, 2)}
	source.setControlWriter(writer)

	source.requestKeyframe()
	source.requestKeyframe()
	for index := 0; index < 2; index++ {
		select {
		case command := <-writer.writes:
			if len(command) != 2 || command[0] != controlCommand || command[1] != requestKeyframeCommand {
				t.Fatalf("unexpected keyframe command %v", command)
			}
		case <-time.After(time.Second):
			t.Fatal("coalesced keyframe request was lost")
		}
	}
}

func TestVideoQueueStartsFromKeyframe(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	current := &session{
		ctx:                ctx,
		videoQueue:         make(chan *sharedVideoFrame, 2),
		videoActive:        true,
		videoNeedsKeyframe: true,
	}
	delta := &sharedVideoFrame{data: []byte{1}}
	keyframe := &sharedVideoFrame{data: []byte{2}, keyframe: true}

	if current.enqueueVideo(delta) || len(current.videoQueue) != 0 {
		t.Fatal("delta frame was accepted before the first keyframe")
	}
	if current.enqueueVideo(keyframe) || len(current.videoQueue) != 1 {
		t.Fatal("first keyframe was not queued")
	}
	if current.videoNeedsKeyframe {
		t.Fatal("viewer still requires a keyframe after one was queued")
	}
}

func TestVideoQueueOverflowDropsOnlyPendingGOP(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	current := &session{
		ctx:         ctx,
		videoQueue:  make(chan *sharedVideoFrame, 2),
		videoActive: true,
	}
	keyframe := &sharedVideoFrame{data: []byte{1}, keyframe: true}
	delta := &sharedVideoFrame{data: []byte{2}}

	current.enqueueVideo(keyframe)
	current.enqueueVideo(delta)
	if !current.enqueueVideo(delta) {
		t.Fatal("overflow did not request a fresh keyframe")
	}
	if len(current.videoQueue) != 0 || !current.videoNeedsKeyframe {
		t.Fatal("overflow did not discard the viewer's pending GOP")
	}
	if current.enqueueVideo(delta) || len(current.videoQueue) != 0 {
		t.Fatal("delta frame was accepted while waiting for resynchronization")
	}
	if current.enqueueVideo(keyframe) || len(current.videoQueue) != 1 || current.videoNeedsKeyframe {
		t.Fatal("viewer did not resume from the next keyframe")
	}
}

func TestCaptureSourceSharesStatusAcrossViewers(t *testing.T) {
	source := newCaptureSource("0123456789abcdef0123456789abcdef", "device-1", adb.DisplayInfo{Width: 1080, Height: 2400}, DeviceSettings{})
	first := &session{id: "viewer-1", serial: source.serial}
	second := &session{id: "viewer-2", serial: source.serial}
	source.addViewer(first)
	source.addViewer(second)

	source.setStatus("streaming", "")
	if first.statusSnapshot() != "streaming" || second.statusSnapshot() != "streaming" {
		t.Fatal("capture status was not propagated to every viewer")
	}
	if source.removeViewer(first) {
		t.Fatal("capture reported empty while a viewer remained")
	}
	if !source.removeViewer(second) {
		t.Fatal("capture did not report empty after its final viewer left")
	}
}

func TestRemovingOneViewerKeepsSharedCaptureAlive(t *testing.T) {
	source := newCaptureSource("0123456789abcdef0123456789abcdef", "device-1", adb.DisplayInfo{Width: 1080, Height: 2400}, DeviceSettings{})
	first := &session{id: "viewer-1", serial: source.serial, source: source}
	second := &session{id: "viewer-2", serial: source.serial, source: source}
	source.addViewer(first)
	source.addViewer(second)
	service := &Service{
		sessions:   map[string]*session{first.id: first, second.id: second},
		captures:   map[string]*captureSource{source.serial: source},
		aiSessions: make(map[string]*aiSession),
	}

	service.removeSession(first)
	if service.captures[source.serial] != source {
		t.Fatal("shared capture was removed with one viewer still attached")
	}
	select {
	case <-source.ctx.Done():
		t.Fatal("shared capture was cancelled with one viewer still attached")
	default:
	}

	service.removeSession(second)
	if service.captures[source.serial] != nil {
		t.Fatal("shared capture remained registered after its final viewer left")
	}
	select {
	case <-source.ctx.Done():
	default:
		t.Fatal("shared capture was not cancelled after its final viewer left")
	}
}

func TestPeerCapacityUsesConfiguredUDPRange(t *testing.T) {
	service := &Service{cfg: Config{UDPMin: 40000, UDPMax: 40127}}
	if got := service.maxPeerSessions(); got != 128 {
		t.Fatalf("maxPeerSessions() = %d, want 128", got)
	}
}
