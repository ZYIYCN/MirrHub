package app

import (
	"context"
	"sync"
	"time"

	"github.com/easyphone/easyphone/internal/adb"
)

type cachedDeviceStatus struct {
	values    map[string]any
	updatedAt time.Time
}

func (s *Service) monitorConnections(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		s.autoConnectPaired(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) monitorDeviceStatus(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		s.refreshDeviceStatus(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) refreshDeviceStatus(ctx context.Context) {
	listCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	devices, err := s.cfg.ADB.List(listCtx)
	cancel()
	if err != nil {
		return
	}
	s.storeDeviceInventory(devices)

	ready := make(map[string]bool, len(devices))
	for _, device := range devices {
		if device.State == "device" {
			ready[device.Serial] = true
		}
	}
	s.deviceMu.Lock()
	for serial := range s.deviceStatuses {
		if !ready[serial] {
			delete(s.deviceStatuses, serial)
		}
	}
	s.deviceMu.Unlock()

	s.mu.RLock()
	activeSessions := make([]*session, 0, len(s.sessions))
	for _, current := range s.sessions {
		activeSessions = append(activeSessions, current)
	}
	s.mu.RUnlock()
	for _, current := range activeSessions {
		if !ready[current.serial] {
			s.closeSession(current)
		}
	}

	var workers sync.WaitGroup
	for _, device := range devices {
		if device.State != "device" {
			continue
		}
		device := device
		workers.Add(1)
		go func() {
			defer workers.Done()
			statusCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			status, statusErr := s.cfg.ADB.DeviceStatus(statusCtx, device.Serial)
			if statusErr != nil {
				return
			}
			s.deviceMu.Lock()
			s.deviceStatuses[device.Serial] = cachedDeviceStatus{values: status, updatedAt: time.Now().UTC()}
			s.deviceMu.Unlock()
		}()
	}
	workers.Wait()
}

func (s *Service) listDevices(ctx context.Context) ([]adb.Device, error) {
	s.deviceMu.RLock()
	if s.inventoryReady {
		devices := append([]adb.Device(nil), s.deviceInventory...)
		s.deviceMu.RUnlock()
		return devices, nil
	}
	s.deviceMu.RUnlock()

	devices, err := s.cfg.ADB.List(ctx)
	if err != nil {
		return nil, err
	}
	s.storeDeviceInventory(devices)
	return devices, nil
}

func (s *Service) storeDeviceInventory(devices []adb.Device) {
	s.deviceMu.Lock()
	s.deviceInventory = append(s.deviceInventory[:0], devices...)
	s.inventoryReady = true
	s.deviceMu.Unlock()
}

func (s *Service) cachedStatus(serial string) (map[string]any, bool) {
	s.deviceMu.RLock()
	snapshot, ok := s.deviceStatuses[serial]
	if ok {
		status := make(map[string]any, len(snapshot.values)+1)
		for key, value := range snapshot.values {
			status[key] = value
		}
		status["updatedAt"] = snapshot.updatedAt.Format(time.RFC3339Nano)
		s.deviceMu.RUnlock()
		return status, true
	}
	s.deviceMu.RUnlock()
	return nil, false
}

func (s *Service) cacheStatus(serial string, status map[string]any) {
	values := make(map[string]any, len(status))
	for key, value := range status {
		values[key] = value
	}
	s.deviceMu.Lock()
	s.deviceStatuses[serial] = cachedDeviceStatus{values: values, updatedAt: time.Now().UTC()}
	s.deviceMu.Unlock()
}
