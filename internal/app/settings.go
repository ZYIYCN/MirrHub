package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

const settingsVersion = 1

const MaxConcurrentSessionsLimit = 64

type DeviceSettings struct {
	MaxSize int `json:"maxSize"`
	Bitrate int `json:"bitrate"`
	MaxFPS  int `json:"maxFps"`
}

type settingsFile struct {
	Version               int                       `json:"version"`
	Devices               map[string]DeviceSettings `json:"devices"`
	MaxConcurrentSessions int                       `json:"maxConcurrentSessions,omitempty"`
}

type SettingsStore struct {
	path                  string
	defaults              DeviceSettings
	mu                    sync.RWMutex
	devices               map[string]DeviceSettings
	maxConcurrentSessions int
}

func NewSettingsStore(path string, defaults DeviceSettings, defaultConcurrency ...int) (*SettingsStore, error) {
	if path == "" {
		return nil, errors.New("settings path is required")
	}
	if err := validateDeviceSettings(defaults); err != nil {
		return nil, fmt.Errorf("invalid default device settings: %w", err)
	}
	concurrency := 12
	if len(defaultConcurrency) > 0 && defaultConcurrency[0] >= 1 && defaultConcurrency[0] <= MaxConcurrentSessionsLimit {
		concurrency = defaultConcurrency[0]
	}
	store := &SettingsStore{
		path:                  path,
		defaults:              defaults,
		devices:               make(map[string]DeviceSettings),
		maxConcurrentSessions: concurrency,
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read device settings: %w", err)
	}
	var saved settingsFile
	if err := json.Unmarshal(data, &saved); err != nil {
		return nil, fmt.Errorf("decode device settings: %w", err)
	}
	if saved.Version != settingsVersion {
		return nil, fmt.Errorf("unsupported device settings version %d", saved.Version)
	}
	for serial, settings := range saved.Devices {
		if serial == "" {
			return nil, errors.New("device settings contain an empty serial")
		}
		if err := validateDeviceSettings(settings); err != nil {
			return nil, fmt.Errorf("invalid settings for device %s: %w", serial, err)
		}
		store.devices[serial] = settings
	}
	if saved.MaxConcurrentSessions != 0 {
		if saved.MaxConcurrentSessions < 1 {
			return nil, errors.New("invalid saved concurrency limit: must be at least 1")
		}
		store.maxConcurrentSessions = min(saved.MaxConcurrentSessions, MaxConcurrentSessionsLimit)
	}
	return store, nil
}

func (s *SettingsStore) MaxConcurrentSessions() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.maxConcurrentSessions
}

func (s *SettingsStore) PutMaxConcurrentSessions(limit int) error {
	if err := validateConcurrentSessions(limit); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	previous := s.maxConcurrentSessions
	s.maxConcurrentSessions = limit
	if err := s.persistLocked(); err != nil {
		s.maxConcurrentSessions = previous
		return err
	}
	return nil
}

func (s *SettingsStore) Get(serial string) DeviceSettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if settings, ok := s.devices[serial]; ok {
		return settings
	}
	return s.defaults
}

func (s *SettingsStore) Put(serial string, settings DeviceSettings) error {
	if serial == "" {
		return errors.New("device serial is required")
	}
	if err := validateDeviceSettings(settings); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	previous, existed := s.devices[serial]
	s.devices[serial] = settings
	if err := s.persistLocked(); err != nil {
		if existed {
			s.devices[serial] = previous
		} else {
			delete(s.devices, serial)
		}
		return err
	}
	return nil
}

func (s *SettingsStore) persistLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("create settings directory: %w", err)
	}
	data, err := json.MarshalIndent(settingsFile{
		Version:               settingsVersion,
		Devices:               s.devices,
		MaxConcurrentSessions: s.maxConcurrentSessions,
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode device settings: %w", err)
	}
	temporary := s.path + ".tmp"
	if err := os.WriteFile(temporary, data, 0o600); err != nil {
		return fmt.Errorf("write device settings: %w", err)
	}
	if err := os.Rename(temporary, s.path); err != nil {
		_ = os.Remove(temporary)
		return fmt.Errorf("commit device settings: %w", err)
	}
	return nil
}

func validateConcurrentSessions(limit int) error {
	if limit < 1 || limit > MaxConcurrentSessionsLimit {
		return fmt.Errorf("maxConcurrentSessions must be between 1 and %d", MaxConcurrentSessionsLimit)
	}
	return nil
}

func validateDeviceSettings(settings DeviceSettings) error {
	if settings.MaxSize != 0 && (settings.MaxSize < 320 || settings.MaxSize > 4096) {
		return errors.New("maxSize must be 0 or between 320 and 4096")
	}
	if settings.Bitrate < 500_000 || settings.Bitrate > 50_000_000 {
		return errors.New("bitrate must be between 500000 and 50000000")
	}
	if settings.MaxFPS != 0 && (settings.MaxFPS < 10 || settings.MaxFPS > 120) {
		return errors.New("maxFps must be 0 or between 10 and 120")
	}
	return nil
}
