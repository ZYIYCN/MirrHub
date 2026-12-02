package adb

import (
	"context"
	"fmt"
	"math"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type DisplayInfo struct {
	Width      int
	Height     int
	LayerStack int
}

var (
	logicalFramePattern = regexp.MustCompile(`(?s)mViewports=\[DisplayViewport\{[^}]*displayId=0[^}]*logicalFrame=Rect\(0,\s*0\s*-\s*(\d+),\s*(\d+)\)`)
	layerStackPattern   = regexp.MustCompile(`mCurrentLayerStack=(\d+)`)
	wmSizePattern       = regexp.MustCompile(`(?m)^(?:Override|Physical) size:\s*(\d+)x(\d+)\s*$`)
)

func (c *Client) CaptureDisplay(ctx context.Context, serial string) (DisplayInfo, error) {
	queryCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	output, err := exec.CommandContext(queryCtx, c.path, "-s", serial, "shell", "dumpsys", "display").CombinedOutput()
	if err != nil {
		return DisplayInfo{}, fmt.Errorf("read Android display information: %w: %s", err, strings.TrimSpace(string(output)))
	}

	text := string(output)
	display := DisplayInfo{LayerStack: 0}
	if match := logicalFramePattern.FindStringSubmatch(text); len(match) == 3 {
		display.Width, _ = strconv.Atoi(match[1])
		display.Height, _ = strconv.Atoi(match[2])
	}
	if display.Width <= 0 || display.Height <= 0 {
		// Some vendor dumps omit mViewports; `wm size` reports the active override
		// when present, otherwise the physical display dimensions.
		wmOutput, wmErr := exec.CommandContext(queryCtx, c.path, "-s", serial, "shell", "wm", "size").CombinedOutput()
		if wmErr != nil {
			return DisplayInfo{}, fmt.Errorf("could not determine Android display size: %w: %s", wmErr, strings.TrimSpace(string(wmOutput)))
		}
		matches := wmSizePattern.FindAllStringSubmatch(string(wmOutput), -1)
		if len(matches) > 0 {
			last := matches[len(matches)-1]
			display.Width, _ = strconv.Atoi(last[1])
			display.Height, _ = strconv.Atoi(last[2])
		}
	}
	if display.Width <= 0 || display.Height <= 0 {
		return DisplayInfo{}, fmt.Errorf("could not parse Android display dimensions")
	}

	if sectionStart := strings.Index(text, "Display Devices:"); sectionStart >= 0 {
		if match := layerStackPattern.FindStringSubmatch(text[sectionStart:]); len(match) == 2 {
			display.LayerStack, _ = strconv.Atoi(match[1])
		}
	}
	return display, nil
}

// DisplaySize returns the current logical dimensions of Android's default display.
// The dimensions change when the device rotates between portrait and landscape.
func (c *Client) DisplaySize(ctx context.Context, serial string) (int, int, error) {
	display, err := c.CaptureDisplay(ctx, serial)
	if err != nil {
		return 0, 0, err
	}
	return display.Width, display.Height, nil
}

func fitSize(sourceWidth, sourceHeight, maxWidth, maxHeight int) (int, int, error) {
	if sourceWidth <= 0 || sourceHeight <= 0 {
		return 0, 0, fmt.Errorf("invalid Android display size %dx%d", sourceWidth, sourceHeight)
	}
	if maxWidth <= 0 {
		maxWidth = sourceWidth
	}
	if maxHeight <= 0 {
		maxHeight = sourceHeight
	}
	scale := math.Min(1, math.Min(float64(maxWidth)/float64(sourceWidth), float64(maxHeight)/float64(sourceHeight)))
	width := int(math.Floor(float64(sourceWidth)*scale)) &^ 1
	height := int(math.Floor(float64(sourceHeight)*scale)) &^ 1
	if width < 2 || height < 2 {
		return 0, 0, fmt.Errorf("configured output bounds %dx%d are too small for Android display %dx%d", maxWidth, maxHeight, sourceWidth, sourceHeight)
	}
	return width, height, nil
}
