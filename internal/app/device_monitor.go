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

func (s *Service) monitorADBDevices(ctx context.Context) {
	s.cfg.ADB.TrackDevices(ctx, s.updateDeviceInventory)
}

func (s *Service) monitorDeviceStatus(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	s.refreshDeviceStatus(ctx, true)
	cycle := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cycle++
			s.refreshDeviceStatus(ctx, cycle%4 == 0)
		}
	}
}

func (s *Service) refreshDeviceStatus(ctx context.Context, includeExtended bool) {
	devices, err := s.listDevices(ctx)
	if err != nil {
		return
	}

	var workers sync.WaitGroup
	limit := make(chan struct{}, 8)
	for _, device := range devices {
		if device.State != "device" {
			continue
		}
		device := device
		limit <- struct{}{}
		workers.Add(1)
		go func() {
			defer workers.Done()
			defer func() { <-limit }()
			statusCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			status, statusErr := s.cfg.ADB.DeviceStatusCore(statusCtx, device.Serial)
			if statusErr != nil {
				return
			}
			s.cacheStatus(device.Serial, status)
			if includeExtended {
				extendedCtx, extendedCancel := context.WithTimeout(ctx, 8*time.Second)
				defer extendedCancel()
				extended, extendedErr := s.cfg.ADB.DeviceStatusExtended(extendedCtx, device.Serial)
				if extendedErr == nil {
					s.cacheStatus(device.Serial, extended)
				}
			}
		}()
	}
	workers.Wait()
}

func (s *Service) updateDeviceInventory(devices []adb.Device) {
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
	s.deviceMu.Lock()
	if previous, ok := s.deviceStatuses[serial]; ok {
		for key, value := range previous.values {
			values[key] = value
		}
	}
	for key, value := range status {
		if value == nil || value == "unknown" {
			continue
		}
		values[key] = value
	}
	s.deviceStatuses[serial] = cachedDeviceStatus{values: values, updatedAt: time.Now().UTC()}
	s.deviceMu.Unlock()
}
