package adb

import "testing"

func TestSharedPathIsConfinedToStorageRoot(t *testing.T) {
	for _, input := range []string{"../private", "a/../../private", `a\\..\\private`, "nul\x00name"} {
		if _, err := sharedPath(input); err == nil {
			t.Errorf("sharedPath(%q) accepted an unsafe path", input)
		}
	}
	for input, want := range map[string]string{"": "/sdcard", "/Downloads/EasyPhoneShare": "/sdcard/Downloads/EasyPhoneShare", "DCIM/photo.jpg": "/sdcard/DCIM/photo.jpg"} {
		got, err := sharedPath(input)
		if err != nil || got != want {
			t.Errorf("sharedPath(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
}
