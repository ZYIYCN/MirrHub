package app

import (
	"path/filepath"
	"testing"
)

func TestPairedStorePersistsAndReloadsDevices(t *testing.T) {
	path := filepath.Join(t.TempDir(), "paired.json")
	store, err := NewPairedStore(path)
	if err != nil {
		t.Fatal(err)
	}
	want := PairedDevice{Endpoint: "192.168.1.20:39845", Address: "192.168.1.20", Name: "Pixel", Serial: "192.168.1.20:39845", PairedAt: "2026-12-01T00:00:00Z"}
	if err := store.Put(want); err != nil {
		t.Fatal(err)
	}
	reloaded, err := NewPairedStore(path)
	if err != nil {
		t.Fatal(err)
	}
	got := reloaded.List()
	if len(got) != 1 || got[0] != want {
		t.Fatalf("reloaded = %#v, want %#v", got, want)
	}
}

func TestPairedStoreUpdatesDeviceWhenWirelessPortChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "paired.json")
	store, err := NewPairedStore(path)
	if err != nil {
		t.Fatal(err)
	}
	first := PairedDevice{Endpoint: "192.168.1.20:39845", Address: "192.168.1.20", Name: "Pixel", Serial: "192.168.1.20:39845"}
	updated := PairedDevice{Endpoint: "192.168.1.20:41234", Address: "192.168.1.20", Name: "Pixel", Serial: "192.168.1.20:41234"}
	if err := store.Put(first); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(updated); err != nil {
		t.Fatal(err)
	}

	reloaded, err := NewPairedStore(path)
	if err != nil {
		t.Fatal(err)
	}
	got := reloaded.List()
	if len(got) != 1 || got[0] != updated {
		t.Fatalf("reloaded = %#v, want only %#v", got, updated)
	}
}
