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
	MaxSize      int  `json:"maxSize"`
	Bitrate      int  `json:"bitrate"`
	MaxFPS       int  `json:"maxFps"`
	AudioEnabled bool `json:"audioEnabled"`
}

// DeviceDisplaySettings stores the Android capture source geometry separately
// from user-selectable video quality. The values always use width x height.
type DeviceDisplaySettings struct {
	Width      int `json:"width"`
	Height     int `json:"height"`
	LayerStack int `json:"layerStack"`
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
	Version               int                              `json:"version"`
	Devices               map[string]DeviceSettings        `json:"devices"`
	Displays              map[string]DeviceDisplaySettings `json:"displays,omitempty"`
	EmailRecipients       map[string]string                `json:"emailRecipients,omitempty"`
	EmailSettings         map[string]DeviceEmailSettings   `json:"emailSettings,omitempty"`
	PhoneEventCursors     map[string]PhoneEventCursor      `json:"phoneEventCursors,omitempty"`
	MaxConcurrentSessions int                              `json:"maxConcurrentSessions,omitempty"`
	Language              string                           `json:"language,omitempty"`
}

type SettingsStore struct {
	path                  string
	defaults              DeviceSettings
	mu                    sync.RWMutex
	devices               map[string]DeviceSettings
	displays              map[string]DeviceDisplaySettings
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
		displays:              make(map[string]DeviceDisplaySettings),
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
	for serial, display := range saved.Displays {
		if serial == "" {
			return nil, errors.New("device display settings contain an empty serial")
		}
		if err := validateDeviceDisplaySettings(display); err != nil {
			return nil, fmt.Errorf("invalid display settings for device %s: %w", serial, err)
		}
		store.displays[serial] = display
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

func (s *SettingsStore) DeviceDisplay(serial string) (DeviceDisplaySettings, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	display, ok := s.displays[serial]
	return display, ok
}

func (s *SettingsStore) PutDeviceDisplay(serial string, display DeviceDisplaySettings) error {
	if serial == "" || strings.ContainsAny(serial, "\x00\r\n") {
		return errors.New("a valid device serial is required")
	}
	if err := validateDeviceDisplaySettings(display); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	previous, existed := s.displays[serial]
	s.displays[serial] = display
	if err := s.persistLocked(); err != nil {
		if existed {
			s.displays[serial] = previous
		} else {
			delete(s.displays, serial)
		}
		return err
	}
	return nil
}

func (s *SettingsStore) DeleteDevice(serial string) error {
	return s.DeleteDevices(serial)
}

func (s *SettingsStore) MigrateDevice(from, to string) error {
	if from == "" || to == "" || from == to || strings.ContainsAny(from+to, "\x00\r\n") {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	previousDevices := cloneMap(s.devices)
	previousDisplays := cloneMap(s.displays)
	previousEmail := cloneMap(s.emailSettings)
	previousCursors := cloneMap(s.phoneEventCursors)
	migrateMapKey(s.devices, from, to)
	migrateMapKey(s.displays, from, to)
	migrateMapKey(s.emailSettings, from, to)
	migrateMapKey(s.phoneEventCursors, from, to)
	if err := s.persistLocked(); err != nil {
		s.devices = previousDevices
		s.displays = previousDisplays
		s.emailSettings = previousEmail
		s.phoneEventCursors = previousCursors
		return err
	}
	return nil
}

func (s *SettingsStore) MigrateDeviceAddress(address, to string) error {
	if address == "" || to == "" || strings.ContainsAny(address+to, "\x00\r\n") {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	previousDevices := cloneMap(s.devices)
	previousDisplays := cloneMap(s.displays)
	previousEmail := cloneMap(s.emailSettings)
	previousCursors := cloneMap(s.phoneEventCursors)
	changed := migrateAddressKeys(s.devices, address, to)
	changed = migrateAddressKeys(s.displays, address, to) || changed
	changed = migrateAddressKeys(s.emailSettings, address, to) || changed
	changed = migrateAddressKeys(s.phoneEventCursors, address, to) || changed
	if !changed {
		return nil
	}
	if err := s.persistLocked(); err != nil {
		s.devices = previousDevices
		s.displays = previousDisplays
		s.emailSettings = previousEmail
		s.phoneEventCursors = previousCursors
		return err
	}
	return nil
}

func migrateAddressKeys[T any](values map[string]T, address, to string) bool {
	changed := false
	for key, value := range values {
		if key == to || endpointHost(key) != address {
			continue
		}
		if _, destinationExists := values[to]; !destinationExists {
			values[to] = value
		}
		delete(values, key)
		changed = true
	}
	return changed
}

func migrateMapKey[T any](values map[string]T, from, to string) {
	value, exists := values[from]
	if !exists {
		return
	}
	if _, destinationExists := values[to]; !destinationExists {
		values[to] = value
	}
	delete(values, from)
}

func cloneMap[T any](source map[string]T) map[string]T {
	cloned := make(map[string]T, len(source))
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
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
	previousDisplays := make(map[string]DeviceDisplaySettings)
	previousEmail := make(map[string]DeviceEmailSettings)
	previousCursors := make(map[string]PhoneEventCursor)
	for _, serial := range serials {
		if value, ok := s.devices[serial]; ok {
			previousDevices[serial] = value
		}
		if value, ok := s.displays[serial]; ok {
			previousDisplays[serial] = value
		}
		if value, ok := s.emailSettings[serial]; ok {
			previousEmail[serial] = value
		}
		if value, ok := s.phoneEventCursors[serial]; ok {
			previousCursors[serial] = value
		}
		delete(s.devices, serial)
		delete(s.displays, serial)
		delete(s.emailSettings, serial)
		delete(s.phoneEventCursors, serial)
	}
	if err := s.persistLocked(); err != nil {
		for serial, value := range previousDevices {
			s.devices[serial] = value
		}
		for serial, value := range previousDisplays {
			s.displays[serial] = value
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
		Displays:              s.displays,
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

func validateDeviceDisplaySettings(display DeviceDisplaySettings) error {
	if display.Width < 2 || display.Width > 16384 || display.Height < 2 || display.Height > 16384 {
		return errors.New("display width and height must be between 2 and 16384")
	}
	if display.LayerStack < 0 {
		return errors.New("display layerStack must not be negative")
	}
	return nil
}
