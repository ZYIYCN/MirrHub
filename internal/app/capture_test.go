package app

import (
	"testing"

	"github.com/mirrhub/mirrhub/internal/adb"
)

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
