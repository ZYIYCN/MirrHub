package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

type PairedDevice struct {
	Endpoint        string `json:"endpoint"`
	PairingEndpoint string `json:"pairingEndpoint,omitempty"`
	Address         string `json:"address"`
	Name            string `json:"name"`
	Serial          string `json:"serial,omitempty"`
	PairedAt        string `json:"pairedAt"`
}

type pairedFile struct {
	Version int            `json:"version"`
	Devices []PairedDevice `json:"devices"`
}

type PairedStore struct {
	path    string
	mu      sync.RWMutex
	devices map[string]PairedDevice
}

func NewPairedStore(path string) (*PairedStore, error) {
	if path == "" {
		return nil, errors.New("paired-device path is required")
	}
	store := &PairedStore{path: path, devices: make(map[string]PairedDevice)}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read paired devices: %w", err)
	}
	var saved pairedFile
	if err := json.Unmarshal(data, &saved); err != nil {
		return nil, fmt.Errorf("decode paired devices: %w", err)
	}
	if saved.Version != 1 {
		return nil, fmt.Errorf("unsupported paired-device version %d", saved.Version)
	}
	for _, device := range saved.Devices {
		if err := validateEndpoint(device.Endpoint); err != nil {
			return nil, err
		}
		if device.Address == "" {
			device.Address = endpointHost(device.Endpoint)
		}
		store.devices[device.Address] = device
	}
	return store, nil
}

func (s *PairedStore) List() []PairedDevice {
	s.mu.RLock()
	defer s.mu.RUnlock()
	devices := make([]PairedDevice, 0, len(s.devices))
	for _, device := range s.devices {
		devices = append(devices, device)
	}
	sort.Slice(devices, func(i, j int) bool { return devices[i].Endpoint < devices[j].Endpoint })
	return devices
}

func (s *PairedStore) Find(selector string) (PairedDevice, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for address, device := range s.devices {
		if selector == device.Serial || selector == device.Endpoint || selector == device.PairingEndpoint || selector == address || selector == device.Address {
			return device, true
		}
	}
	return PairedDevice{}, false
}

func (s *PairedStore) Put(device PairedDevice) error {
	if err := validateEndpoint(device.Endpoint); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if device.Address == "" {
		device.Address = endpointHost(device.Endpoint)
	}
	previous, existed := s.devices[device.Address]
	s.devices[device.Address] = device
	data, err := json.MarshalIndent(pairedFile{Version: 1, Devices: s.listLocked()}, "", "  ")
	if err == nil {
		err = os.MkdirAll(filepath.Dir(s.path), 0o700)
	}
	if err == nil {
		err = os.WriteFile(s.path+".tmp", data, 0o600)
	}
	if err == nil {
		err = os.Rename(s.path+".tmp", s.path)
	}
	if err != nil {
		if existed {
			s.devices[device.Address] = previous
		} else {
			delete(s.devices, device.Address)
		}
		_ = os.Remove(s.path + ".tmp")
		return fmt.Errorf("persist paired devices: %w", err)
	}
	return nil
}

func (s *PairedStore) Delete(serial string) (bool, error) {
	if strings.TrimSpace(serial) == "" {
		return false, errors.New("device serial is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var key string
	var previous PairedDevice
	for address, device := range s.devices {
		if device.Serial == serial || device.Endpoint == serial || device.PairingEndpoint == serial || address == serial || device.Address == serial || address == endpointHost(serial) {
			key, previous = address, device
			break
		}
	}
	if key == "" {
		return false, nil
	}
	delete(s.devices, key)
	data, err := json.MarshalIndent(pairedFile{Version: 1, Devices: s.listLocked()}, "", "  ")
	if err == nil {
		err = os.MkdirAll(filepath.Dir(s.path), 0o700)
	}
	if err == nil {
		err = os.WriteFile(s.path+".tmp", data, 0o600)
	}
	if err == nil {
		err = os.Rename(s.path+".tmp", s.path)
	}
	if err != nil {
		s.devices[key] = previous
		_ = os.Remove(s.path + ".tmp")
		return false, fmt.Errorf("persist paired devices: %w", err)
	}
	return true, nil
}

func (s *PairedStore) listLocked() []PairedDevice {
	devices := make([]PairedDevice, 0, len(s.devices))
	for _, device := range s.devices {
		devices = append(devices, device)
	}
	sort.Slice(devices, func(i, j int) bool { return devices[i].Endpoint < devices[j].Endpoint })
	return devices
}

func validateEndpoint(endpoint string) error {
	if _, _, err := net.SplitHostPort(endpoint); err != nil {
		return errors.New("invalid saved ADB endpoint")
	}
	return nil
}
