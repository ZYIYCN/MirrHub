package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSettingsStorePersistsPerDevice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	defaults := DeviceSettings{MaxSize: 1920, Bitrate: 12_000_000, MaxFPS: 30}
	store, err := NewSettingsStore(path, defaults)
	if err != nil {
		t.Fatal(err)
	}
	if got := store.Get("phone-a"); got != defaults {
		t.Fatalf("default settings = %#v, want %#v", got, defaults)
	}

	want := DeviceSettings{MaxSize: 1920, Bitrate: 12_000_000, MaxFPS: 60, AudioEnabled: true}
	if err := store.Put("phone-a", want); err != nil {
		t.Fatal(err)
	}
	wantDisplay := DeviceDisplaySettings{Width: 1080, Height: 2400, LayerStack: 0}
	if err := store.PutDeviceDisplay("phone-a", wantDisplay); err != nil {
		t.Fatal(err)
	}
	reloaded, err := NewSettingsStore(path, defaults)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Get("phone-a"); got != want {
		t.Fatalf("reloaded settings = %#v, want %#v", got, want)
	}
	if got := reloaded.Get("phone-b"); got != defaults {
		t.Fatalf("other device settings = %#v, want %#v", got, defaults)
	}
	if got, ok := reloaded.DeviceDisplay("phone-a"); !ok || got != wantDisplay {
		t.Fatalf("reloaded display settings = %#v, %t, want %#v", got, ok, wantDisplay)
	}
	if _, ok := reloaded.DeviceDisplay("phone-b"); ok {
		t.Fatal("unexpected display settings for another device")
	}
}

func TestSettingsStoreMigratesChangingWirelessEndpoint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	defaults := DeviceSettings{MaxSize: 1920, Bitrate: 12_000_000, MaxFPS: 30}
	store, err := NewSettingsStore(path, defaults)
	if err != nil {
		t.Fatal(err)
	}
	oldSerial := "10.0.0.113:37415"
	newSerial := "10.0.0.113:41207"
	quality := DeviceSettings{MaxSize: 1280, Bitrate: 6_000_000, MaxFPS: 24}
	display := DeviceDisplaySettings{Width: 1080, Height: 2400, LayerStack: 0}
	email := DeviceEmailSettings{To: "owner@example.test", NotifySMS: true}
	cursor := PhoneEventCursor{SMSDate: 1234, SMSID: 56}
	if err := store.Put(oldSerial, quality); err != nil {
		t.Fatal(err)
	}
	if err := store.PutDeviceDisplay(oldSerial, display); err != nil {
		t.Fatal(err)
	}
	if err := store.PutDeviceEmailSettings(oldSerial, email); err != nil {
		t.Fatal(err)
	}
	if err := store.PutPhoneEventCursor(oldSerial, cursor); err != nil {
		t.Fatal(err)
	}
	if err := store.MigrateDeviceAddress("10.0.0.113", newSerial); err != nil {
		t.Fatal(err)
	}
	if got := store.Get(newSerial); got != quality {
		t.Fatalf("migrated quality = %#v, want %#v", got, quality)
	}
	if got, ok := store.DeviceDisplay(newSerial); !ok || got != display {
		t.Fatalf("migrated display = %#v, %t, want %#v", got, ok, display)
	}
	if got := store.DeviceEmailSettings(newSerial); got != email {
		t.Fatalf("migrated email = %#v, want %#v", got, email)
	}
	if got, ok := store.PhoneEventCursor(newSerial); !ok || got != cursor {
		t.Fatalf("migrated cursor = %#v, %t, want %#v", got, ok, cursor)
	}
	if got := store.DeviceEmailSettings(oldSerial); got.To != "" {
		t.Fatalf("old endpoint still has recipient %q", got.To)
	}
}

func TestDeleteDeviceRemovesDisplaySettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	store, err := NewSettingsStore(path, DeviceSettings{MaxSize: 1920, Bitrate: 12_000_000, MaxFPS: 30})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.PutDeviceDisplay("phone-a", DeviceDisplaySettings{Width: 1080, Height: 2400}); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteDevice("phone-a"); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.DeviceDisplay("phone-a"); ok {
		t.Fatal("display settings survived device deletion")
	}
}

func TestValidateDeviceSettings(t *testing.T) {
	valid := []DeviceSettings{
		{MaxSize: 1920, Bitrate: 12_000_000, MaxFPS: 30},
		{MaxSize: 0, Bitrate: 8_000_000, MaxFPS: 0},
		{MaxSize: 720, Bitrate: 500_000, MaxFPS: 10},
		{MaxSize: 4096, Bitrate: 50_000_000, MaxFPS: 120},
	}
	for _, settings := range valid {
		if err := validateDeviceSettings(settings); err != nil {
			t.Errorf("validateDeviceSettings(%#v): %v", settings, err)
		}
	}
	invalid := []DeviceSettings{
		{MaxSize: 319, Bitrate: 8_000_000},
		{Bitrate: 499_999},
		{Bitrate: 50_000_001},
		{Bitrate: 8_000_000, MaxFPS: 9},
		{Bitrate: 8_000_000, MaxFPS: 121},
	}
	for _, settings := range invalid {
		if err := validateDeviceSettings(settings); err == nil {
			t.Errorf("validateDeviceSettings(%#v) unexpectedly succeeded", settings)
		}
	}
}

func TestConcurrentSessionLimit(t *testing.T) {
	if err := validateConcurrentSessions(MaxConcurrentSessionsLimit); err != nil {
		t.Fatalf("maximum concurrency was rejected: %v", err)
	}
	if err := validateConcurrentSessions(MaxConcurrentSessionsLimit + 1); err == nil {
		t.Fatal("concurrency above the maximum unexpectedly succeeded")
	}
}

func TestSettingsStoreClampsLegacyConcurrency(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	data := []byte(`{"version":1,"devices":{},"maxConcurrentSessions":300}`)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := NewSettingsStore(path, DeviceSettings{Bitrate: 8_000_000})
	if err != nil {
		t.Fatal(err)
	}
	if got := store.MaxConcurrentSessions(); got != MaxConcurrentSessionsLimit {
		t.Fatalf("legacy concurrency = %d, want %d", got, MaxConcurrentSessionsLimit)
	}
}

func TestFallbackFrameTicks(t *testing.T) {
	tests := []struct {
		fps  int
		want uint32
	}{
		{fps: 0, want: 1500},
		{fps: 60, want: 1500},
		{fps: 30, want: 3000},
		{fps: 24, want: 3750},
	}
	for _, test := range tests {
		if got := fallbackFrameTicks(test.fps); got != test.want {
			t.Errorf("fallbackFrameTicks(%d) = %d, want %d", test.fps, got, test.want)
		}
	}
}

func TestPTSDeltaTicksPreservesVariableFrameTiming(t *testing.T) {
	tests := []struct {
		deltaUS int64
		maxFPS  int
		want    uint32
	}{
		{deltaUS: 100_000, maxFPS: 30, want: 9000},
		{deltaUS: 4_000_000, maxFPS: 30, want: 360000},
		{deltaUS: 33_333, maxFPS: 60, want: 3000},
		{deltaUS: 0, maxFPS: 30, want: 3000},
		{deltaUS: -1, maxFPS: 60, want: 1500},
	}
	for _, test := range tests {
		if got := ptsDeltaTicks(test.deltaUS, test.maxFPS); got != test.want {
			t.Errorf("ptsDeltaTicks(%d, %d) = %d, want %d", test.deltaUS, test.maxFPS, got, test.want)
		}
	}
}
