package app

import (
	"path/filepath"
	"testing"
)

func TestSettingsStorePersistsPerDevice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	defaults := DeviceSettings{MaxSize: 0, Bitrate: 8_000_000, MaxFPS: 0}
	store, err := NewSettingsStore(path, defaults)
	if err != nil {
		t.Fatal(err)
	}
	if got := store.Get("phone-a"); got != defaults {
		t.Fatalf("default settings = %#v, want %#v", got, defaults)
	}

	want := DeviceSettings{MaxSize: 1920, Bitrate: 12_000_000, MaxFPS: 60}
	if err := store.Put("phone-a", want); err != nil {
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
}

func TestValidateDeviceSettings(t *testing.T) {
	valid := []DeviceSettings{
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
