package app

import (
	"path/filepath"
	"testing"
)

func TestEmailStoreHidesAndRetainsPassword(t *testing.T) {
	store, err := NewEmailStore(filepath.Join(t.TempDir(), "email.json"))
	if err != nil {
		t.Fatal(err)
	}
	settings := EmailSettings{Host: "smtp.example.test", Port: 587, TLSMode: "starttls", Username: "user", Password: "secret", From: "easyphone@example.test", To: "owner@example.test", NotifyOffline: true}
	if err := store.Put(settings); err != nil {
		t.Fatal(err)
	}
	public := store.Public()
	if public.Password != "" || !public.PasswordSet {
		t.Fatalf("public settings leaked password state: %#v", public)
	}
	settings.Password = ""
	settings.NotifyCall = true
	if err := store.Put(settings); err != nil {
		t.Fatal(err)
	}
	if got := store.Snapshot().Password; got != "secret" {
		t.Fatalf("blank update cleared saved password: %q", got)
	}
}

func TestEmailSettingsRequireTLSForAuthentication(t *testing.T) {
	err := validateEmailSettings(EmailSettings{Host: "smtp.example.test", Port: 25, TLSMode: "none", Username: "user", Password: "secret", From: "easyphone@example.test", To: "owner@example.test"})
	if err == nil {
		t.Fatal("accepted SMTP authentication without TLS")
	}
}

func TestValidVirtualPathRejectsTraversal(t *testing.T) {
	for _, value := range []string{"../secret", "a/../../secret", `a\\b`, "nul\x00path"} {
		if validVirtualPath(value) {
			t.Errorf("validVirtualPath(%q) accepted an unsafe path", value)
		}
	}
	for _, value := range []string{"", "Downloads/EasyPhoneShare", "/DCIM/photo.jpg"} {
		if !validVirtualPath(value) {
			t.Errorf("validVirtualPath(%q) rejected a normal path", value)
		}
	}
}
