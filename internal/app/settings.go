package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const settingsVersion = 1

const MaxConcurrentSessionsLimit = 64

type DeviceSettings struct {
	MaxSize int `json:"maxSize"`
	Bitrate int `json:"bitrate"`
	MaxFPS  int `json:"maxFps"`
}

type DeviceEmailSettings struct {
	To            string `json:"to"`
	NotifyCall    bool   `json:"notifyCall"`
	NotifySMS     bool   `json:"notifySMS"`
	NotifyOffline bool   `json:"notifyOffline"`
	NotifyOnline  bool   `json:"notifyOnline"`
}

type PhoneEventCursor struct {
	CallDate int64 `json:"callDate"`
	CallID   int64 `json:"callId"`
	SMSDate  int64 `json:"smsDate"`
	SMSID    int64 `json:"smsId"`
}

type settingsFile struct {
	Version               int                            `json:"version"`
	Devices               map[string]DeviceSettings      `json:"devices"`
	EmailRecipients       map[string]string              `json:"emailRecipients,omitempty"`
	EmailSettings         map[string]DeviceEmailSettings `json:"emailSettings,omitempty"`
	PhoneEventCursors     map[string]PhoneEventCursor    `json:"phoneEventCursors,omitempty"`
	MaxConcurrentSessions int                            `json:"maxConcurrentSessions,omitempty"`
	Language              string                         `json:"language,omitempty"`
}

type SettingsStore struct {
	path                  string
	defaults              DeviceSettings
	mu                    sync.RWMutex
	devices               map[string]DeviceSettings
	emailSettings         map[string]DeviceEmailSettings
	phoneEventCursors     map[string]PhoneEventCursor
	maxConcurrentSessions int
	language              string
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
		emailSettings:         make(map[string]DeviceEmailSettings),
		phoneEventCursors:     make(map[string]PhoneEventCursor),
		maxConcurrentSessions: concurrency,
		language:              "zh-CN",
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
	for serial, recipient := range saved.EmailRecipients {
		if serial == "" {
			return nil, errors.New("email recipients contain an empty device serial")
		}
		if err := validateEmailRecipients(recipient); err != nil {
			return nil, fmt.Errorf("invalid email recipient for device %s: %w", serial, err)
		}
		store.emailSettings[serial] = defaultDeviceEmailSettings()
		prefs := store.emailSettings[serial]
		prefs.To = strings.TrimSpace(recipient)
		store.emailSettings[serial] = prefs
	}
	for serial, prefs := range saved.EmailSettings {
		if serial == "" {
			return nil, errors.New("email settings contain an empty device serial")
		}
		if err := validateEmailRecipients(prefs.To); err != nil {
			return nil, fmt.Errorf("invalid email recipient for device %s: %w", serial, err)
		}
		store.emailSettings[serial] = prefs
	}
	for serial, cursor := range saved.PhoneEventCursors {
		if serial == "" {
			return nil, errors.New("phone event cursors contain an empty device serial")
		}
		store.phoneEventCursors[serial] = cursor
	}
	if saved.MaxConcurrentSessions != 0 {
		if saved.MaxConcurrentSessions < 1 {
			return nil, errors.New("invalid saved concurrency limit: must be at least 1")
		}
		store.maxConcurrentSessions = min(saved.MaxConcurrentSessions, MaxConcurrentSessionsLimit)
	}
	if saved.Language == "en" {
		store.language = "en"
	}
	return store, nil
}

func (s *SettingsStore) Language() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.language
}

func (s *SettingsStore) PutLanguage(language string) error {
	if language != "zh-CN" && language != "en" {
		return errors.New("language must be zh-CN or en")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	previous := s.language
	s.language = language
	if err := s.persistLocked(); err != nil {
		s.language = previous
		return err
	}
	return nil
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

func (s *SettingsStore) DeleteDevice(serial string) error {
	return s.DeleteDevices(serial)
}

func (s *SettingsStore) DeleteDevices(serials ...string) error {
	for _, serial := range serials {
		if serial == "" || strings.ContainsAny(serial, "\x00\r\n") {
			return errors.New("a valid device serial is required")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	previousDevices := make(map[string]DeviceSettings)
	previousEmail := make(map[string]DeviceEmailSettings)
	previousCursors := make(map[string]PhoneEventCursor)
	for _, serial := range serials {
		if value, ok := s.devices[serial]; ok {
			previousDevices[serial] = value
		}
		if value, ok := s.emailSettings[serial]; ok {
			previousEmail[serial] = value
		}
		if value, ok := s.phoneEventCursors[serial]; ok {
			previousCursors[serial] = value
		}
		delete(s.devices, serial)
		delete(s.emailSettings, serial)
		delete(s.phoneEventCursors, serial)
	}
	if err := s.persistLocked(); err != nil {
		for serial, value := range previousDevices {
			s.devices[serial] = value
		}
		for serial, value := range previousEmail {
			s.emailSettings[serial] = value
		}
		for serial, value := range previousCursors {
			s.phoneEventCursors[serial] = value
		}
		return err
	}
	return nil
}

func (s *SettingsStore) EmailRecipient(serial string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.emailSettings[serial].To
}

func (s *SettingsStore) PutEmailRecipient(serial, recipient string) error {
	prefs := s.DeviceEmailSettings(serial)
	prefs.To = recipient
	return s.PutDeviceEmailSettings(serial, prefs)
}

func defaultDeviceEmailSettings() DeviceEmailSettings {
	return DeviceEmailSettings{NotifyCall: true, NotifySMS: true, NotifyOffline: true, NotifyOnline: true}
}

func (s *SettingsStore) DeviceEmailSettings(serial string) DeviceEmailSettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if prefs, ok := s.emailSettings[serial]; ok {
		return prefs
	}
	return defaultDeviceEmailSettings()
}

func (s *SettingsStore) PutDeviceEmailSettings(serial string, prefs DeviceEmailSettings) error {
	if serial == "" || strings.ContainsAny(serial, "\x00\r\n") {
		return errors.New("a valid device serial is required")
	}
	prefs.To = strings.TrimSpace(prefs.To)
	if err := validateEmailRecipients(prefs.To); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	previous, existed := s.emailSettings[serial]
	s.emailSettings[serial] = prefs
	if err := s.persistLocked(); err != nil {
		if existed {
			s.emailSettings[serial] = previous
		} else {
			delete(s.emailSettings, serial)
		}
		return err
	}
	return nil
}

func (s *SettingsStore) PhoneEventCursor(serial string) (PhoneEventCursor, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cursor, ok := s.phoneEventCursors[serial]
	return cursor, ok
}

func (s *SettingsStore) PutPhoneEventCursor(serial string, cursor PhoneEventCursor) error {
	if serial == "" || strings.ContainsAny(serial, "\x00\r\n") {
		return errors.New("a valid device serial is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	previous, existed := s.phoneEventCursors[serial]
	s.phoneEventCursors[serial] = cursor
	if err := s.persistLocked(); err != nil {
		if existed {
			s.phoneEventCursors[serial] = previous
		} else {
			delete(s.phoneEventCursors, serial)
		}
		return err
	}
	return nil
}

func validateEmailRecipients(value string) error {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	for _, recipient := range strings.Split(value, ",") {
		if _, err := mail.ParseAddress(strings.TrimSpace(recipient)); err != nil {
			return errors.New("invalid recipient email address")
		}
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
		EmailSettings:         s.emailSettings,
		PhoneEventCursors:     s.phoneEventCursors,
		MaxConcurrentSessions: s.maxConcurrentSessions,
		Language:              s.language,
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
