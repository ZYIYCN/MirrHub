package adb

import "testing"

func TestFitSize(t *testing.T) {
	tests := []struct {
		name                  string
		sourceWidth           int
		sourceHeight          int
		maxWidth              int
		maxHeight             int
		wantWidth, wantHeight int
	}{
		{name: "original portrait", sourceWidth: 1116, sourceHeight: 2480, wantWidth: 1116, wantHeight: 2480},
		{name: "portrait long edge 1920", sourceWidth: 1116, sourceHeight: 2480, maxWidth: 1920, maxHeight: 1920, wantWidth: 864, wantHeight: 1920},
		{name: "portrait long edge 720", sourceWidth: 1116, sourceHeight: 2480, maxWidth: 720, maxHeight: 720, wantWidth: 324, wantHeight: 720},
		{name: "landscape long edge 1280", sourceWidth: 2480, sourceHeight: 1116, maxWidth: 1280, maxHeight: 1280, wantWidth: 1280, wantHeight: 576},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			width, height, err := fitSize(test.sourceWidth, test.sourceHeight, test.maxWidth, test.maxHeight)
			if err != nil {
				t.Fatal(err)
			}
			if width != test.wantWidth || height != test.wantHeight {
				t.Fatalf("fitSize() = %dx%d, want %dx%d", width, height, test.wantWidth, test.wantHeight)
			}
		})
	}
}
