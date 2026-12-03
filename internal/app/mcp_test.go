package app

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

type trackingWriteCloser struct {
	mu     sync.Mutex
	buffer bytes.Buffer
	closed bool
}

func (w *trackingWriteCloser) Write(data []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0, io.ErrClosedPipe
	}
	return w.buffer.Write(data)
}

func (w *trackingWriteCloser) Close() error {
	w.mu.Lock()
	w.closed = true
	w.mu.Unlock()
	return nil
}

func (w *trackingWriteCloser) snapshot() ([]byte, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]byte(nil), w.buffer.Bytes()...), w.closed
}

func TestRegisterMCPRoutesDoesNotConflictWithIndex(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(http.ResponseWriter, *http.Request) {})
	registerMCPRoutes(mux, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete, http.MethodOptions} {
		request := httptest.NewRequest(method, "/mcp", nil)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		if response.Code != http.StatusNoContent {
			t.Errorf("%s /mcp status = %d, want %d", method, response.Code, http.StatusNoContent)
		}
	}
}

func TestParseUIHierarchy(t *testing.T) {
	data := []byte(`<hierarchy><node text="Continue" content-desc="Continue" resource-id="com.example:id/continue" class="android.widget.Button" clickable="true" enabled="true" bounds="[12,34][212,94]"/><node text="" content-desc="" resource-id="" class="android.view.View" clickable="false" focusable="false" bounds="[0,0][100,100]"/></hierarchy>`)
	elements, err := parseUIHierarchy(data)
	if err != nil {
		t.Fatalf("parseUIHierarchy() error = %v", err)
	}
	if len(elements) != 1 {
		t.Fatalf("got %d elements, want 1", len(elements))
	}
	e := elements[0]
	if e.ID != "e-001" || e.Text != "Continue" || e.ResourceID != "com.example:id/continue" || !e.Clickable || !e.Enabled {
		t.Fatalf("unexpected element: %+v", e)
	}
	if e.Bounds != (bounds{Left: 12, Top: 34, Right: 212, Bottom: 94}) {
		t.Fatalf("unexpected bounds: %+v", e.Bounds)
	}
}

func TestParseUIHierarchyRejectsMalformedXML(t *testing.T) {
	if _, err := parseUIHierarchy([]byte(`<hierarchy><node`)); err == nil {
		t.Fatal("expected malformed XML error")
	}
}

func TestTruncateUTF8(t *testing.T) {
	got := truncateUTF8("手机屏幕", 2)
	if got != "手机" || !utf8.ValidString(got) {
		t.Fatalf("got %q, want valid UTF-8 prefix", got)
	}
}

func TestAIControlUsesSharedCaptureWriter(t *testing.T) {
	writer := &trackingWriteCloser{}
	source := &captureSource{serial: "device-1", controlWriter: writer}
	ai := &aiSession{id: "ai-1", serial: "device-1", source: source}
	service := &Service{aiSessions: map[string]*aiSession{"device-1": ai}}
	want := []byte{1, 2, 3, 4}
	if err := service.writeAI("device-1", want); err != nil {
		t.Fatal(err)
	}
	got, closed := writer.snapshot()
	if !bytes.Equal(got, want) {
		t.Fatalf("capture writer got %v, want %v", got, want)
	}
	if closed {
		t.Fatal("browser writer was closed")
	}
}

func TestStoppingAISessionKeepsCaptureWriterOpen(t *testing.T) {
	writer := &trackingWriteCloser{}
	source := &captureSource{serial: "device-1", controlWriter: writer}
	ctx, cancel := context.WithCancel(context.Background())
	ai := &aiSession{id: "ai-1", serial: "device-1", cancel: cancel, source: source, closed: make(chan struct{})}
	service := &Service{aiSessions: map[string]*aiSession{"device-1": ai}}
	go service.runAISessionLease(ctx, ai)
	if err := service.stopAISession("device-1", "ai-1"); err != nil {
		t.Fatal(err)
	}
	_, closed := writer.snapshot()
	if closed {
		t.Fatal("stopping AI session closed the browser control writer")
	}
	if service.aiSessions["device-1"] != nil {
		t.Fatal("AI session was not removed")
	}
}

func TestAttachAISessionToCaptureReplacesStandaloneWriter(t *testing.T) {
	standalone := &trackingWriteCloser{}
	captureWriter := &trackingWriteCloser{}
	helperCancelled := make(chan struct{})
	source := &captureSource{id: "capture-1", serial: "device-1", controlWriter: captureWriter}
	ai := &aiSession{id: "ai-1", serial: "device-1", writer: standalone, helperCancel: func() { close(helperCancelled) }, ready: make(chan struct{})}
	service := &Service{aiSessions: map[string]*aiSession{"device-1": ai}}
	service.attachAISessionToCapture(source)
	select {
	case <-helperCancelled:
	case <-time.After(time.Second):
		t.Fatal("standalone helper was not cancelled")
	}
	select {
	case <-ai.ready:
	case <-time.After(time.Second):
		t.Fatal("AI session was not marked ready")
	}
	_, oldClosed := standalone.snapshot()
	_, captureClosed := captureWriter.snapshot()
	if !oldClosed {
		t.Fatal("standalone writer was not closed")
	}
	if captureClosed {
		t.Fatal("capture writer was closed")
	}
	if ai.source != source {
		t.Fatal("AI session did not attach to capture")
	}
}
