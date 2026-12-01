package app

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/easyphone/easyphone/internal/adb"
)

type deviceCard struct {
	Serial   string `json:"serial,omitempty"`
	State    string `json:"state"`
	Model    string `json:"model,omitempty"`
	Product  string `json:"product,omitempty"`
	Endpoint string `json:"endpoint,omitempty"`
	Pairing  string `json:"pairingEndpoint,omitempty"`
	Paired   bool   `json:"paired"`
	Name     string `json:"name,omitempty"`
}

func (s *Service) scanDevices(w http.ResponseWriter, r *http.Request) {
	services, err := s.cfg.ADB.Discover(r.Context())
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	devices, err := s.cfg.ADB.List(r.Context())
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": s.deviceCards(devices, services)})
}

func (s *Service) pairDevice(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var request struct {
		Endpoint string `json:"endpoint"`
		Code     string `json:"code"`
	}
	if err := decoder.Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请输入配对端点和手机显示的配对码"})
		return
	}
	if err := s.cfg.ADB.Pair(r.Context(), request.Endpoint, request.Code); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	var connectedEndpoint string
	var services []adb.MDNSService
	for attempt := 0; attempt < 5; attempt++ {
		services, _ = s.cfg.ADB.Discover(r.Context())
		for _, service := range services {
			if service.Kind == "connect" && endpointHost(service.Endpoint) == endpointHost(request.Endpoint) {
				connectedEndpoint = service.Endpoint
				break
			}
		}
		if connectedEndpoint != "" {
			break
		}
		select {
		case <-r.Context().Done():
			writeJSON(w, http.StatusGatewayTimeout, map[string]string{"error": "配对已成功，请保持手机无线调试页面开启后重试扫描"})
			return
		case <-time.After(700 * time.Millisecond):
		}
	}
	if connectedEndpoint == "" {
		writeJSON(w, http.StatusGatewayTimeout, map[string]string{"error": "配对已成功，但暂未发现连接服务；请保持手机无线调试页面开启并再次扫描"})
		return
	}
	if err := s.cfg.ADB.Connect(r.Context(), connectedEndpoint); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "配对成功但连接失败：" + err.Error()})
		return
	}
	devices, err := s.cfg.ADB.List(r.Context())
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	var serial, name string
	for _, device := range devices {
		if device.Serial == connectedEndpoint && device.State == "device" {
			serial, name = device.Serial, device.Model
			break
		}
	}
	if err := s.paired.Put(PairedDevice{Endpoint: connectedEndpoint, Address: endpointHost(connectedEndpoint), Name: name, Serial: serial, PairedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"paired": true, "endpoint": connectedEndpoint, "devices": s.deviceCards(devices, services)})
}

func (s *Service) deviceCards(connected []adb.Device, discovered []adb.MDNSService) []deviceCard {
	byAddress := make(map[string]*deviceCard)
	for _, service := range discovered {
		address := endpointHost(service.Endpoint)
		card := byAddress[address]
		if card == nil {
			card = &deviceCard{State: "discovered", Name: address}
			byAddress[address] = card
		}
		if service.Kind == "pairing" {
			card.Pairing = service.Endpoint
		} else {
			card.Endpoint = service.Endpoint
		}
	}
	for _, saved := range s.paired.List() {
		card := byAddress[saved.Address]
		if card == nil {
			card = &deviceCard{State: "paired", Name: saved.Name}
			byAddress[saved.Address] = card
		}
		card.Paired = true
		card.Endpoint = saved.Endpoint
		card.Serial = saved.Serial
		if saved.Name != "" {
			card.Name = saved.Name
		}
	}
	for _, device := range connected {
		address := endpointHost(device.Serial)
		card := byAddress[address]
		if card == nil {
			card = &deviceCard{State: device.State, Name: device.Model, Paired: true}
			byAddress[address] = card
		}
		card.Serial, card.State = device.Serial, device.State
		card.Model, card.Product = device.Model, device.Product
		card.Paired = true
		if card.Name == "" {
			card.Name = device.Model
		}
	}
	for _, card := range byAddress {
		if card.Paired && card.State == "discovered" {
			card.State = "paired"
		}
	}
	result := make([]deviceCard, 0, len(byAddress))
	for _, card := range byAddress {
		result = append(result, *card)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Paired != result[j].Paired {
			return result[i].Paired
		}
		return result[i].Name < result[j].Name
	})
	return result
}

func (s *Service) autoConnectPaired(ctx context.Context) {
	s.connectMu.Lock()
	if time.Since(s.lastConnectCheck) < 20*time.Second {
		s.connectMu.Unlock()
		return
	}
	s.lastConnectCheck = time.Now()
	s.connectMu.Unlock()
	services, _ := s.cfg.ADB.Discover(ctx)
	devices, _ := s.cfg.ADB.List(ctx)
	connected := make(map[string]bool, len(devices))
	for _, device := range devices {
		if device.State == "device" {
			connected[device.Serial] = true
		}
	}
	for _, saved := range s.paired.List() {
		endpoint := saved.Endpoint
		for _, service := range services {
			if service.Kind == "connect" && endpointHost(service.Endpoint) == saved.Address {
				endpoint = service.Endpoint
				break
			}
		}
		if !connected[endpoint] {
			if s.cfg.ADB.Connect(ctx, endpoint) == nil && endpoint != saved.Endpoint {
				saved.Endpoint = endpoint
				_ = s.paired.Put(saved)
			}
		}
	}
}

func endpointHost(endpoint string) string {
	host, _, err := net.SplitHostPort(endpoint)
	if err != nil {
		return endpoint
	}
	return strings.Trim(host, "[]")
}
