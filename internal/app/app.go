package app

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mirrhub/mirrhub/internal/adb"
	"github.com/pion/ice/v4"
	"github.com/pion/webrtc/v4"
)

type Config struct {
	ADB          *adb.Client
	WebFiles     embed.FS
	MaxSessions  int
	MaxSize      int
	Bitrate      int
	MaxFPS       int
	SettingsPath string
	PairedPath   string
	EmailPath    string
	MCPToken     string
	ArtifactPath string
	UDPMin       uint16
	UDPMax       uint16
	ICEHost      string
	Username     string
	Password     string
	Logger       *log.Logger
}

type Service struct {
	cfg              Config
	api              *webrtc.API
	settings         *SettingsStore
	paired           *PairedStore
	email            *EmailStore
	mu               sync.RWMutex
	deviceMu         sync.RWMutex
	connectMu        sync.Mutex
	lastConnectCheck time.Time
	deviceInventory  []adb.Device
	inventoryReady   bool
	deviceStatuses   map[string]cachedDeviceStatus
	sessions         map[string]*session
	captures         map[string]*captureSource
	aiSessions       map[string]*aiSession
	screens          map[string]screenSnapshot
	artifacts        map[string]artifact
	approvals        map[string]pendingApproval
	closed           bool
	monitorCancel    context.CancelFunc
}

type session struct {
	id        string
	serial    string
	track     *webrtc.TrackLocalStaticRTP
	rtpSender *webrtc.RTPSender
	peer      *webrtc.PeerConnection
	source    *captureSource
	ctx       context.Context
	cancel    context.CancelFunc
	mu        sync.RWMutex
	status    string
	message   string
	close     sync.Once

	videoQueueMu       sync.Mutex
	videoQueue         chan *sharedVideoFrame
	videoActive        bool
	videoNeedsKeyframe bool
	videoWriterOnce    sync.Once
	audioQueue         chan []byte
	audioWriterOnce    sync.Once

	controlMu   sync.Mutex
	controlData *webrtc.DataChannel
	audioData   *webrtc.DataChannel
}

type sessionRequest struct {
	Serial string `json:"serial"`
	Offer  string `json:"offer"`
}

type sessionResponse struct {
	ID     string `json:"id"`
	Answer string `json:"answer"`
}

func New(cfg Config) (*Service, error) {
	if cfg.ADB == nil {
		return nil, errors.New("ADB client is required")
	}
	webrtcSettings := webrtc.SettingEngine{}
	if err := webrtcSettings.SetEphemeralUDPPortRange(cfg.UDPMin, cfg.UDPMax); err != nil {
		return nil, fmt.Errorf("configure WebRTC UDP range: %w", err)
	}
	if cfg.ICEHost != "" {
		webrtcSettings.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)
		webrtcSettings.SetIncludeLoopbackCandidate(true)
		webrtcSettings.SetNAT1To1IPs([]string{cfg.ICEHost}, webrtc.ICECandidateTypeHost)
	}
	settingsStore, err := NewSettingsStore(cfg.SettingsPath, DeviceSettings{
		MaxSize: cfg.MaxSize,
		Bitrate: cfg.Bitrate,
		MaxFPS:  cfg.MaxFPS,
	}, cfg.MaxSessions)
	if err != nil {
		return nil, err
	}
	pairedStore, err := NewPairedStore(cfg.PairedPath)
	if err != nil {
		return nil, err
	}
	emailStore, err := NewEmailStore(cfg.EmailPath)
	if err != nil {
		return nil, err
	}
	service := &Service{
		cfg:            cfg,
		api:            webrtc.NewAPI(webrtc.WithSettingEngine(webrtcSettings)),
		settings:       settingsStore,
		paired:         pairedStore,
		email:          emailStore,
		sessions:       make(map[string]*session),
		captures:       make(map[string]*captureSource),
		deviceStatuses: make(map[string]cachedDeviceStatus),
		aiSessions:     make(map[string]*aiSession),
		screens:        make(map[string]screenSnapshot),
		artifacts:      make(map[string]artifact),
		approvals:      make(map[string]pendingApproval),
	}
	service.startMonitoring()
	return service, nil
}

func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", s.index)
	mux.HandleFunc("GET /assets/{name}", s.asset)
	mux.HandleFunc("GET /assets/icons/{name}", s.iconAsset)
	mux.HandleFunc("GET /api/devices", s.devices)
	mux.HandleFunc("POST /api/scan", s.scanDevices)
	mux.HandleFunc("POST /api/pair", s.pairDevice)
	mux.HandleFunc("POST /api/connect", s.connectPairedDevice)
	mux.HandleFunc("GET /api/devices/{serial}/settings", s.getDeviceSettings)
	mux.HandleFunc("PUT /api/devices/{serial}/settings", s.putDeviceSettings)
	mux.HandleFunc("POST /api/devices/{serial}/stream/restart", s.restartDeviceStream)
	mux.HandleFunc("DELETE /api/devices/{serial}", s.deleteDevice)
	mux.HandleFunc("GET /api/settings/concurrency", s.getConcurrencySettings)
	mux.HandleFunc("PUT /api/settings/concurrency", s.putConcurrencySettings)
	mux.HandleFunc("GET /api/settings/language", s.getLanguageSettings)
	mux.HandleFunc("PUT /api/settings/language", s.putLanguageSettings)
	mux.HandleFunc("GET /api/devices/{serial}/status", s.deviceStatus)
	mux.HandleFunc("GET /api/devices/{serial}/files", s.phoneFiles)
	mux.HandleFunc("GET /api/devices/{serial}/files/download", s.downloadPhoneFile)
	mux.HandleFunc("POST /api/devices/{serial}/files/upload", s.uploadPhoneFile)
	mux.HandleFunc("POST /api/devices/{serial}/install", s.installAPK)
	mux.HandleFunc("POST /api/devices/{serial}/intent", s.startSystemIntent)
	mux.HandleFunc("GET /approvals", s.approvalPage)
	mux.HandleFunc("GET /api/mcp/approvals", s.listPendingApprovals)
	mux.HandleFunc("POST /api/mcp/approvals/{id}", s.approvePendingApproval)
	mux.HandleFunc("GET /api/notifications/email", s.getEmailSettings)
	mux.HandleFunc("PUT /api/notifications/email", s.putEmailSettings)
	mux.HandleFunc("GET /api/devices/{serial}/email-recipient", s.getEmailRecipient)
	mux.HandleFunc("PUT /api/devices/{serial}/email-recipient", s.putEmailRecipient)
	mux.HandleFunc("POST /api/devices/{serial}/email-recipient/test", s.testEmailRecipient)
	mux.HandleFunc("POST /api/sessions", s.createSession)
	mux.HandleFunc("GET /api/sessions/{id}", s.getSession)
	mux.HandleFunc("DELETE /api/sessions/{id}", s.deleteSession)
	mux.HandleFunc("POST /api/sessions/{id}/close", s.closeSessionBeacon)
	if s.cfg.MCPToken != "" {
		registerMCPRoutes(mux, s.authenticateMCP(s.cors(s.mcpHandler())))
	}
	return s.authenticate(s.cors(mux))
}

func registerMCPRoutes(mux *http.ServeMux, handler http.Handler) {
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete, http.MethodOptions} {
		mux.Handle(method+" /mcp", handler)
	}
}

func (s *Service) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	if s.monitorCancel != nil {
		s.monitorCancel()
	}
	sessions := make([]*session, 0, len(s.sessions))
	for _, current := range s.sessions {
		sessions = append(sessions, current)
	}
	aiSessions := make([]*aiSession, 0, len(s.aiSessions))
	for _, current := range s.aiSessions {
		aiSessions = append(aiSessions, current)
	}
	artifacts := make([]string, 0, len(s.artifacts))
	for _, current := range s.artifacts {
		artifacts = append(artifacts, current.path)
	}
	s.mu.Unlock()
	for _, current := range sessions {
		s.closeSession(current)
	}
	for _, current := range aiSessions {
		current.cancel()
	}
	for _, path := range artifacts {
		_ = os.Remove(path)
	}
}

func (s *Service) index(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	data, err := s.cfg.WebFiles.ReadFile("index.html")
	if err != nil {
		http.Error(w, "web UI is unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}

func (s *Service) asset(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name != "app.js" && name != "i18n.js" && name != "style.css" && name != "mirrhub_logo.png" && name != "github_logo.png" && name != "three.module.js" && name != "three.core.js" && name != "CSS3DRenderer.js" && name != "liquidGL.js" {
		http.NotFound(w, r)
		return
	}
	file := name
	if name == "three.module.js" || name == "three.core.js" || name == "CSS3DRenderer.js" || name == "liquidGL.js" {
		file = "vendor/" + name
	}
	data, err := s.cfg.WebFiles.ReadFile(file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if strings.HasSuffix(name, ".js") {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	} else if strings.HasSuffix(name, ".png") {
		w.Header().Set("Content-Type", "image/png")
	} else {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	}
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}

func (s *Service) iconAsset(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !strings.HasSuffix(name, ".svg") || strings.ContainsAny(name, `/\\`) {
		http.NotFound(w, r)
		return
	}
	data, err := s.cfg.WebFiles.ReadFile("icons/" + name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}

func (s *Service) devices(w http.ResponseWriter, r *http.Request) {
	devices, err := s.listDevices(r.Context())
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": err.Error(), "devices": []adb.Device{}})
		return
	}
	s.mu.RLock()
	activeBySerial := make(map[string]bool, len(s.captures))
	activeSessions := make([]*session, 0, len(s.sessions))
	for serial, source := range s.captures {
		activeBySerial[serial] = source.statusSnapshot() != "error"
	}
	for _, current := range s.sessions {
		activeSessions = append(activeSessions, current)
	}
	s.mu.RUnlock()
	ready := make(map[string]bool, len(devices))
	for index := range devices {
		ready[devices[index].Serial] = devices[index].State == "device"
		if activeBySerial[devices[index].Serial] {
			if devices[index].State == "device" {
				devices[index].State = "streaming"
			}
		}
	}
	for _, current := range activeSessions {
		if !ready[current.serial] {
			s.closeSession(current)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": s.deviceCards(devices, nil)})
}

func (s *Service) getDeviceSettings(w http.ResponseWriter, r *http.Request) {
	serial := r.PathValue("serial")
	known, err := s.knownDevice(r.Context(), serial)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	if !known {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "device is not connected"})
		return
	}
	writeJSON(w, http.StatusOK, s.settings.Get(serial))
}

func (s *Service) putDeviceSettings(w http.ResponseWriter, r *http.Request) {
	serial := r.PathValue("serial")
	known, err := s.knownDevice(r.Context(), serial)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	if !known {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "device is not connected"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var settings DeviceSettings
	if err := decoder.Decode(&settings); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid device settings"})
		return
	}
	if err := s.settings.Put(serial, settings); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	saved := s.settings.Get(serial)
	s.mu.RLock()
	source := s.captures[serial]
	s.mu.RUnlock()
	if source != nil {
		source.restartWith(saved)
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Service) restartDeviceStream(w http.ResponseWriter, r *http.Request) {
	serial, ok := s.readyDevice(w, r)
	if !ok {
		return
	}
	s.mu.RLock()
	source := s.captures[serial]
	s.mu.RUnlock()
	if source == nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "device does not have an active stream"})
		return
	}
	source.restartWith(s.settings.Get(serial))
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "restarting"})
}

func (s *Service) deleteDevice(w http.ResponseWriter, r *http.Request) {
	selector := r.PathValue("serial")
	if selector == "" || strings.ContainsAny(selector, "\x00\r\n/") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "device serial is required"})
		return
	}
	saved, paired := s.paired.Find(selector)
	serials := []string{selector}
	if paired {
		for _, value := range []string{saved.Serial, saved.Endpoint, saved.Address} {
			if value != "" && !slices.Contains(serials, value) {
				serials = append(serials, value)
			}
		}
	}
	s.mu.RLock()
	active := make([]*session, 0)
	for _, current := range s.sessions {
		if slices.Contains(serials, current.serial) {
			active = append(active, current)
		}
	}
	s.mu.RUnlock()
	for _, current := range active {
		s.closeSession(current)
	}
	if err := s.settings.DeleteDevices(serials...); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "删除设备配置失败：" + err.Error()})
		return
	}
	if _, err := s.paired.Delete(selector); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "删除已配对设备失败：" + err.Error()})
		return
	}
	for _, serial := range serials {
		if strings.Contains(serial, ":") {
			if err := s.cfg.ADB.Disconnect(r.Context(), serial); err != nil && s.cfg.Logger != nil {
				s.cfg.Logger.Printf("disconnect deleted device %s failed: %v", serial, err)
			}
		}
	}
	s.deviceMu.Lock()
	filtered := s.deviceInventory[:0]
	for _, device := range s.deviceInventory {
		if !slices.Contains(serials, device.Serial) {
			filtered = append(filtered, device)
		}
	}
	s.deviceInventory = filtered
	for _, serial := range serials {
		delete(s.deviceStatuses, serial)
	}
	s.deviceMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "device": selector})
}

func (s *Service) getConcurrencySettings(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]int{"maxConcurrentSessions": s.settings.MaxConcurrentSessions()})
}

func (s *Service) putConcurrencySettings(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var request struct {
		MaxConcurrentSessions int `json:"maxConcurrentSessions"`
	}
	if err := decoder.Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid concurrency limit"})
		return
	}
	if err := s.settings.PutMaxConcurrentSessions(request.MaxConcurrentSessions); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"maxConcurrentSessions": request.MaxConcurrentSessions})
}

func (s *Service) getLanguageSettings(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"language": s.settings.Language()})
}

func (s *Service) putLanguageSettings(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var request struct {
		Language string `json:"language"`
	}
	if err := decoder.Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid language setting"})
		return
	}
	if err := s.settings.PutLanguage(request.Language); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"language": s.settings.Language()})
}

func (s *Service) knownDevice(ctx context.Context, serial string) (bool, error) {
	if serial == "" {
		return false, nil
	}
	devices, err := s.listDevices(ctx)
	if err != nil {
		return false, err
	}
	for _, device := range devices {
		if device.Serial == serial {
			return true, nil
		}
	}
	return false, nil
}

func (s *Service) createSession(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var request sessionRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Serial == "" || request.Offer == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "serial and SDP offer are required"})
		return
	}
	devices, err := s.cfg.ADB.List(r.Context())
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	ready := false
	for _, device := range devices {
		if device.Serial == request.Serial && device.State == "device" {
			ready = true
			break
		}
	}
	if !ready {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "phone is not authorized and ready in ADB"})
		return
	}
	quality := s.settings.Get(request.Serial)
	display, err := s.captureDisplay(r.Context(), request.Serial, false)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "service is shutting down"})
		return
	}
	if len(s.sessions) >= s.maxPeerSessions() {
		s.mu.Unlock()
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "maximum number of WebRTC viewers reached"})
		return
	}
	if s.captures[request.Serial] == nil && len(s.captures) >= s.settings.MaxConcurrentSessions() {
		s.mu.Unlock()
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "maximum number of active streams reached"})
		return
	}
	s.mu.Unlock()

	var offer webrtc.SessionDescription
	if err := json.Unmarshal([]byte(request.Offer), &offer); err != nil || offer.Type != webrtc.SDPTypeOffer {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid WebRTC offer"})
		return
	}
	track, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{
		MimeType:    webrtc.MimeTypeH264,
		ClockRate:   90000,
		SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42001f",
	}, "phone-video", "mirrhub")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not initialize video track"})
		return
	}
	peer, err := s.api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not initialize WebRTC"})
		return
	}
	rtpSender, err := peer.AddTrack(track)
	if err != nil {
		_ = peer.Close()
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not add video track"})
		return
	}
	maxAudioPacketLifetime := uint16(120)
	orderedAudio := false
	audioData, err := peer.CreateDataChannel("audio", &webrtc.DataChannelInit{
		Ordered:           &orderedAudio,
		MaxPacketLifeTime: &maxAudioPacketLifetime,
	})
	if err != nil {
		_ = peer.Close()
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not initialize audio channel"})
		return
	}
	var current *session
	audioData.OnOpen(func() {
		if current != nil {
			current.mu.Lock()
			current.audioData = audioData
			current.mu.Unlock()
		}
	})
	audioData.OnClose(func() {
		if current != nil {
			current.mu.Lock()
			if current.audioData == audioData {
				current.audioData = nil
			}
			current.mu.Unlock()
		}
	})
	peer.OnDataChannel(func(channel *webrtc.DataChannel) {
		if channel.Label() != "control" {
			_ = channel.Close()
			return
		}
		channel.OnOpen(func() {
			if current != nil {
				current.setControlDataChannel(channel)
			}
		})
		channel.OnMessage(func(message webrtc.DataChannelMessage) {
			if current == nil || !message.IsString {
				return
			}
			encoded, encodeErr := encodeControlMessage(message.Data)
			if encodeErr != nil {
				current.sendControlStatus("error", encodeErr.Error())
				return
			}
			if writeErr := current.writeControl(encoded); writeErr != nil {
				current.sendControlStatus("error", writeErr.Error())
			}
		})
	})
	if err = peer.SetRemoteDescription(offer); err != nil {
		_ = peer.Close()
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "could not accept browser offer"})
		return
	}
	answer, err := peer.CreateAnswer(nil)
	if err != nil {
		_ = peer.Close()
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not create WebRTC answer"})
		return
	}
	gatheringComplete := webrtc.GatheringCompletePromise(peer)
	if err = peer.SetLocalDescription(answer); err != nil {
		_ = peer.Close()
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not set WebRTC answer"})
		return
	}
	select {
	case <-gatheringComplete:
	case <-r.Context().Done():
		_ = peer.Close()
		return
	case <-time.After(8 * time.Second):
		_ = peer.Close()
		writeJSON(w, http.StatusGatewayTimeout, map[string]string{"error": "WebRTC ICE gathering timed out"})
		return
	}

	id, err := newID()
	if err != nil {
		_ = peer.Close()
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not allocate session"})
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	current = &session{
		id: id, serial: request.Serial, track: track, rtpSender: rtpSender,
		peer: peer, ctx: ctx, cancel: cancel, status: "connecting",
		videoQueue: make(chan *sharedVideoFrame, videoQueueCapacity),
		audioQueue: make(chan []byte, audioQueueCapacity),
	}
	var source *captureSource
	s.mu.Lock()
	if s.closed || len(s.sessions) >= s.maxPeerSessions() {
		s.mu.Unlock()
		cancel()
		_ = peer.Close()
		writeJSON(w, http.StatusConflict, map[string]string{"error": "WebRTC viewer capacity changed; retry"})
		return
	}
	source = s.captures[request.Serial]
	if source == nil {
		if len(s.captures) >= s.settings.MaxConcurrentSessions() {
			s.mu.Unlock()
			cancel()
			_ = peer.Close()
			writeJSON(w, http.StatusConflict, map[string]string{"error": "stream capacity changed; retry"})
			return
		}
		source = newCaptureSource(id, request.Serial, display, quality)
		s.captures[request.Serial] = source
	}
	current.source = source
	source.addViewer(current)
	s.sessions[id] = current
	s.mu.Unlock()
	s.attachAISessionToCapture(source)
	current.startAudioWriter()
	go current.readRTCP()

	peer.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		if s.cfg.Logger != nil {
			s.cfg.Logger.Printf("session %s for device %s peer connection: %s", current.id, current.serial, state)
		}
		switch state {
		case webrtc.PeerConnectionStateConnected:
			current.activateVideoWriter(s)
			current.source.start(s)
			current.source.requestKeyframe()
		case webrtc.PeerConnectionStateFailed, webrtc.PeerConnectionStateClosed:
			if current.statusSnapshot() != "error" {
				s.endSession(current)
			}
		}
	})
	peer.OnICEConnectionStateChange(func(state webrtc.ICEConnectionState) {
		if s.cfg.Logger != nil {
			s.cfg.Logger.Printf("session %s for device %s ICE connection: %s", current.id, current.serial, state)
		}
	})
	local := peer.LocalDescription()
	if local == nil {
		s.closeSession(current)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "WebRTC answer was not available"})
		return
	}
	encoded, _ := json.Marshal(local)
	writeJSON(w, http.StatusCreated, sessionResponse{ID: id, Answer: string(encoded)})
}

func (s *Service) maxPeerSessions() int {
	if s.cfg.UDPMin != 0 && s.cfg.UDPMax >= s.cfg.UDPMin {
		if ports := int(s.cfg.UDPMax-s.cfg.UDPMin) + 1; ports > 0 {
			return ports
		}
	}
	return s.settings.MaxConcurrentSessions()
}

func (s *Service) getSession(w http.ResponseWriter, r *http.Request) {
	current := s.findSession(r.PathValue("id"))
	if current == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "session not found"})
		return
	}
	current.mu.RLock()
	defer current.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]string{
		"id":        current.id,
		"status":    current.status,
		"message":   current.message,
		"peerState": current.peer.ConnectionState().String(),
		"iceState":  current.peer.ICEConnectionState().String(),
	})
}

func (s *Service) deleteSession(w http.ResponseWriter, r *http.Request) {
	current := s.findSession(r.PathValue("id"))
	if current != nil {
		s.closeSession(current)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) closeSessionBeacon(w http.ResponseWriter, r *http.Request) {
	if current := s.findSession(r.PathValue("id")); current != nil {
		s.closeSession(current)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) captureDisplay(ctx context.Context, serial string, refresh bool) (adb.DisplayInfo, error) {
	if !refresh {
		if saved, ok := s.settings.DeviceDisplay(serial); ok {
			return adb.DisplayInfo{Width: saved.Width, Height: saved.Height, LayerStack: saved.LayerStack}, nil
		}
	}
	display, err := s.cfg.ADB.CaptureDisplay(ctx, serial)
	if err != nil {
		return adb.DisplayInfo{}, fmt.Errorf("determine Android display configuration before capture: %w", err)
	}
	saved := DeviceDisplaySettings{Width: display.Width, Height: display.Height, LayerStack: display.LayerStack}
	if err := s.settings.PutDeviceDisplay(serial, saved); err != nil {
		return adb.DisplayInfo{}, fmt.Errorf("persist Android display configuration before capture: %w", err)
	}
	if s.cfg.Logger != nil {
		s.cfg.Logger.Printf("device %s display configuration saved as %dx%d (layer stack %d)", serial, display.Width, display.Height, display.LayerStack)
	}
	return display, nil
}

func fallbackFrameTicks(maxFPS int) uint32 {
	if maxFPS <= 0 {
		maxFPS = 60
	}
	return uint32((90000 + maxFPS/2) / maxFPS)
}

func ptsDeltaTicks(deltaUS int64, maxFPS int) uint32 {
	if deltaUS < 1000 {
		return fallbackFrameTicks(maxFPS)
	}
	ticks := (uint64(deltaUS)*90000 + 500000) / 1000000
	if ticks == 0 || ticks > uint64(^uint32(0)) {
		return fallbackFrameTicks(maxFPS)
	}
	return uint32(ticks)
}

func (current *session) statusSnapshot() string {
	current.mu.RLock()
	defer current.mu.RUnlock()
	return current.status
}

func (s *Service) closeSession(current *session) {
	current.close.Do(func() {
		current.cancel()
		_ = current.peer.Close()
		s.removeSession(current)
	})
}

func (s *Service) endSession(current *session) {
	current.cancel()
	s.removeSession(current)
}

func (s *Service) removeSession(current *session) {
	source := current.source
	s.mu.Lock()
	if s.sessions[current.id] == current {
		delete(s.sessions, current.id)
	}
	lastViewer := source != nil && source.removeViewer(current)
	if lastViewer && s.captures[current.serial] == source {
		delete(s.captures, current.serial)
	}
	ai := s.aiSessions[current.serial]
	s.mu.Unlock()
	if lastViewer {
		source.stop()
		if ai != nil {
			ai.mu.Lock()
			attached := ai.source == source
			ai.mu.Unlock()
			if attached {
				ai.cancel()
			}
		}
	}
}

func (s *Service) findSession(id string) *session {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.sessions[id]
}

func (s *Service) authenticate(next http.Handler) http.Handler {
	if s.cfg.Password == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mcp" {
			next.ServeHTTP(w, r)
			return
		}
		user, password, ok := r.BasicAuth()
		if !ok || user != s.webUsername() || password != s.cfg.Password {
			w.Header().Set("WWW-Authenticate", `Basic realm="MirrHub", charset="UTF-8"`)
			http.Error(w, "authentication required", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Service) webUsername() string {
	if username := strings.TrimSpace(s.cfg.Username); username != "" {
		return username
	}
	return "mirrhub"
}

func (s *Service) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+r.Host && r.Header.Get("Origin") != "https://"+r.Host {
			http.Error(w, "origin not allowed", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func newID() (string, error) {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes[:]), nil
}
