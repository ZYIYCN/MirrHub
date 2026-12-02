package app

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mirrhub/mirrhub/internal/adb"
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
	for _, saved := range s.paired.List() {
		for _, service := range services {
			if service.Kind == "pairing" && endpointHost(service.Endpoint) == saved.Address && saved.PairingEndpoint != service.Endpoint {
				saved.PairingEndpoint = service.Endpoint
				if persistErr := s.paired.Put(saved); persistErr != nil && s.cfg.Logger != nil {
					s.cfg.Logger.Printf("save discovered pairing endpoint for %s failed: %v", saved.Address, persistErr)
				}
				break
			}
		}
	}
	devices, err := s.cfg.ADB.List(r.Context())
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	s.storeDeviceInventory(devices)
	pairingCount := 0
	for _, service := range services {
		if service.Kind == "pairing" {
			pairingCount++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"devices":         s.deviceCards(devices, services),
		"services":        len(services),
		"pairingServices": pairingCount,
	})
}

func (s *Service) pairDevice(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var request struct {
		Endpoint        string `json:"endpoint"`
		ConnectEndpoint string `json:"connectEndpoint"`
		Address         string `json:"address"`
		Code            string `json:"code"`
	}
	if err := decoder.Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请输入配对端点和手机显示的配对码"})
		return
	}
	if request.Endpoint == "" && request.Address != "" {
		services, _ := s.cfg.ADB.Discover(r.Context())
		for _, service := range services {
			if service.Kind == "pairing" && endpointHost(service.Endpoint) == request.Address {
				request.Endpoint = service.Endpoint
				break
			}
		}
	}
	if request.Endpoint == "" {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "未发现该设备的配对端口。请在手机无线调试页面打开“使用配对码配对设备”，保持配对码弹窗开启后重试"})
		return
	}
	if request.ConnectEndpoint != "" {
		pairHost, _, pairErr := validateManualADBEndpoint(request.Endpoint)
		connectHost, _, connectErr := validateManualADBEndpoint(request.ConnectEndpoint)
		if pairErr != nil || connectErr != nil || !pairHost.Equal(connectHost) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "设备 IP 或端口无效，请检查后重试"})
			return
		}
	}
	if err := s.cfg.ADB.Pair(r.Context(), request.Endpoint, request.Code); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "配对失败，请检查后重试：" + err.Error()})
		return
	}
	connectedEndpoint := request.ConnectEndpoint
	var services []adb.MDNSService
	if connectedEndpoint != "" {
		address := endpointHost(connectedEndpoint)
		record := PairedDevice{Endpoint: connectedEndpoint, PairingEndpoint: request.Endpoint, Address: address, Name: address, PairedAt: time.Now().UTC().Format(time.RFC3339)}
		if saved, ok := s.paired.Find(address); ok {
			record.Name = saved.Name
			record.Serial = saved.Serial
			record.PairedAt = saved.PairedAt
		}
		if err := s.paired.Put(record); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "配对已成功，但保存设备失败：" + err.Error()})
			return
		}
	}
	if connectedEndpoint == "" {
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
	}
	if connectedEndpoint == "" {
		writeJSON(w, http.StatusGatewayTimeout, map[string]string{"error": "配对已成功，但暂未发现连接服务；请保持手机无线调试页面开启并再次扫描"})
		return
	}
	if err := s.cfg.ADB.Connect(r.Context(), connectedEndpoint); err != nil {
		message := "配对成功但连接失败，设备已保存；请检查连接端口后重试：" + err.Error()
		if request.ConnectEndpoint == "" {
			message = "配对成功但连接失败：" + err.Error()
		}
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": message})
		return
	}
	devices, err := s.cfg.ADB.List(r.Context())
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	s.storeDeviceInventory(devices)
	var serial, name string
	for _, device := range devices {
		if device.Serial == connectedEndpoint && device.State == "device" {
			serial, name = device.Serial, device.Model
			break
		}
	}
	if err := s.paired.Put(PairedDevice{Endpoint: connectedEndpoint, PairingEndpoint: request.Endpoint, Address: endpointHost(connectedEndpoint), Name: nameOrAddress(name, endpointHost(connectedEndpoint)), Serial: serial, PairedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"paired": true, "endpoint": connectedEndpoint, "devices": s.deviceCards(devices, services)})
}

func (s *Service) connectPairedDevice(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var request struct {
		Endpoint string `json:"endpoint"`
		Address  string `json:"address"`
	}
	if err := decoder.Decode(&request); err != nil || request.Endpoint == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请输入已配对设备的连接端点"})
		return
	}
	endpointIP, _, endpointErr := validateManualADBEndpoint(request.Endpoint)
	if endpointErr != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "设备 IP 或连接端口无效"})
		return
	}
	address := endpointHost(request.Endpoint)
	if request.Address != "" {
		requestIP := net.ParseIP(strings.Trim(request.Address, "[]"))
		if requestIP == nil || !requestIP.Equal(endpointIP) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "设备 IP 与连接端点不匹配"})
			return
		}
	}

	var saved *PairedDevice
	for _, device := range s.paired.List() {
		if (request.Endpoint != "" && device.Endpoint == request.Endpoint) || (request.Address != "" && device.Address == request.Address) {
			copy := device
			saved = &copy
			break
		}
	}
	if saved == nil {
		saved = &PairedDevice{Endpoint: request.Endpoint, Address: address, Name: address, PairedAt: time.Now().UTC().Format(time.RFC3339)}
	}
	if _, _, err := validateManualADBEndpoint(saved.Endpoint); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "已保存的连接端点无效，请重新添加设备"})
		return
	}

	services, _ := s.cfg.ADB.Discover(r.Context())
	for _, service := range services {
		if service.Kind == "connect" && endpointHost(service.Endpoint) == saved.Address {
			saved.Endpoint = service.Endpoint
			break
		}
	}
	if err := s.cfg.ADB.Connect(r.Context(), saved.Endpoint); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "连接设备失败，请检查手机无线调试状态和连接端口后重试：" + err.Error()})
		return
	}

	devices, err := s.cfg.ADB.List(r.Context())
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	s.storeDeviceInventory(devices)
	connected := false
	for _, device := range devices {
		if device.Serial == saved.Endpoint && device.State == "device" {
			saved.Serial = device.Serial
			saved.Name = nameOrAddress(device.Model, saved.Address)
			connected = true
			break
		}
	}
	if !connected {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "ADB 已尝试连接，但设备尚未授权或未上线；请检查手机上的调试授权提示"})
		return
	}
	if err := s.paired.Put(*saved); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "设备已连接，但更新已配对记录失败：" + err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"connected": true, "endpoint": saved.Endpoint, "devices": s.deviceCards(devices, services)})
}

func validateManualADBEndpoint(endpoint string) (net.IP, int, error) {
	host, portText, err := net.SplitHostPort(endpoint)
	if err != nil {
		return nil, 0, err
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return nil, 0, net.InvalidAddrError("ADB endpoint host must be an IP address")
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return nil, 0, net.InvalidAddrError("ADB endpoint port must be between 1 and 65535")
	}
	return ip, port, nil
}

func nameOrAddress(name, address string) string {
	if name != "" {
		return name
	}
	return address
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
		if saved.PairingEndpoint != "" {
			card.Pairing = saved.PairingEndpoint
		}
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
	if time.Since(s.lastConnectCheck) < 10*time.Second {
		s.connectMu.Unlock()
		return
	}
	s.lastConnectCheck = time.Now()
	s.connectMu.Unlock()
	devices, err := s.cfg.ADB.List(ctx)
	if err != nil {
		if s.cfg.Logger != nil {
			s.cfg.Logger.Printf("background ADB device check failed: %v", err)
		}
		return
	}
	s.updateDeviceInventory(devices)
	connected := make(map[string]adb.Device, len(devices))
	connectedAddresses := make(map[string]bool, len(devices))
	for _, device := range devices {
		if device.State == "device" {
			connected[device.Serial] = device
			connectedAddresses[endpointHost(device.Serial)] = true
		}
	}
	savedDevices := s.paired.List()
	needsDiscovery := false
	for index, saved := range savedDevices {
		var current adb.Device
		for _, device := range connected {
			if endpointHost(device.Serial) == saved.Address {
				current = device
				break
			}
		}
		if current.Serial != "" {
			if migrateErr := s.settings.MigrateDeviceAddress(saved.Address, current.Serial); migrateErr != nil && s.cfg.Logger != nil {
				s.cfg.Logger.Printf("could not migrate device settings for %s to %s: %v", saved.Address, current.Serial, migrateErr)
			}
			if saved.Endpoint != current.Serial || saved.Serial != current.Serial {
				previousSerial := saved.Serial
				if previousSerial == "" {
					previousSerial = saved.Endpoint
				}
				if migrateErr := s.settings.MigrateDevice(previousSerial, current.Serial); migrateErr != nil {
					if s.cfg.Logger != nil {
						s.cfg.Logger.Printf("could not migrate device settings from %s to %s: %v", previousSerial, current.Serial, migrateErr)
					}
				} else {
					saved.Endpoint = current.Serial
					saved.Serial = current.Serial
					_ = s.paired.Put(saved)
				}
			}
			savedDevices[index] = saved
			continue
		}
		needsDiscovery = true
	}
	if !needsDiscovery {
		return
	}
	services, discoverErr := s.cfg.ADB.Discover(ctx)
	if discoverErr != nil && s.cfg.Logger != nil {
		s.cfg.Logger.Printf("background ADB discovery failed; retrying saved endpoints: %v", discoverErr)
	}
	for _, saved := range savedDevices {
		if connectedAddresses[saved.Address] {
			continue
		}
		endpoint := saved.Endpoint
		for _, service := range services {
			if service.Kind == "connect" && endpointHost(service.Endpoint) == saved.Address {
				endpoint = service.Endpoint
				break
			}
		}
		if _, ok := connected[endpoint]; !ok {
			if connectErr := s.cfg.ADB.Connect(ctx, endpoint); connectErr != nil {
				if s.cfg.Logger != nil {
					s.cfg.Logger.Printf("background reconnect for %s failed: %v", saved.Address, connectErr)
				}
				continue
			}
			if endpoint != saved.Endpoint {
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
