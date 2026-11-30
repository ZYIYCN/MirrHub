package app

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestEncodeTouchControlMessage(t *testing.T) {
	got, err := encodeControlMessage([]byte(`{"type":"touch","action":2,"pointerId":42,"x":0.25,"y":0.75,"pressure":0.5}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 22 || got[0] != controlTouch || got[1] != 2 {
		t.Fatalf("encoded touch header = %v", got)
	}
	if pointer := int64(binary.BigEndian.Uint64(got[2:10])); pointer != 42 {
		t.Fatalf("pointer id = %d", pointer)
	}
	if x := math.Float32frombits(binary.BigEndian.Uint32(got[10:14])); x != 0.25 {
		t.Fatalf("x = %f", x)
	}
}

func TestEncodeControlMessageRejectsUnsafeValues(t *testing.T) {
	cases := []string{
		`{"type":"touch","action":0,"pointerId":1,"x":-1,"y":0,"pressure":1}`,
		`{"type":"key","action":0,"keycode":5000}`,
		`{"type":"command","command":"format-phone"}`,
		`{"type":"start-app","text":"com.example;rm"}`,
		`{"type":"touch","action":0,"pointerId":1,"x":0,"y":0,"pressure":1,"extra":true}`,
	}
	for _, input := range cases {
		if _, err := encodeControlMessage([]byte(input)); err == nil {
			t.Errorf("encodeControlMessage(%s) unexpectedly succeeded", input)
		}
	}
}

func TestEncodeClipboardAndStartApp(t *testing.T) {
	clipboard, err := encodeControlMessage([]byte(`{"type":"set-clipboard","text":"hello","paste":true}`))
	if err != nil {
		t.Fatal(err)
	}
	if clipboard[0] != controlSetClipboard || clipboard[len(clipboard)-1] != 1 {
		t.Fatalf("clipboard encoding = %v", clipboard)
	}

	app, err := encodeControlMessage([]byte(`{"type":"start-app","text":"com.android.settings"}`))
	if err != nil {
		t.Fatal(err)
	}
	if app[0] != controlStartApp {
		t.Fatalf("start app encoding = %v", app)
	}
}
