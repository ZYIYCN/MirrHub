package adb

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

type DeviceInfo struct {
	Brand             string
	Model             string
	AndroidVersion    string
	SDK               string
	Width             int
	Height            int
	Rotation          int
	ForegroundPackage string
}

var (
	rotationPattern   = regexp.MustCompile(`(?m)(?:SurfaceOrientation|mCurrentRotation|rotation)=?(\d+)`)
	foregroundPattern = regexp.MustCompile(`(?m)(?:mResumedActivity|topResumedActivity|ACTIVITY)[: ]+[^\n]*? ([A-Za-z0-9_]+(?:\.[A-Za-z0-9_]+)+)/`)
)

func (c *Client) DeviceInfo(ctx context.Context, serial string) (DeviceInfo, error) {
	display, err := c.CaptureDisplay(ctx, serial)
	if err != nil {
		return DeviceInfo{}, err
	}
	readProp := func(name string) (string, error) {
		out, err := c.shell(ctx, serial, "getprop", name)
		return strings.TrimSpace(string(out)), err
	}
	brand, err := readProp("ro.product.brand")
	if err != nil {
		return DeviceInfo{}, err
	}
	model, err := readProp("ro.product.model")
	if err != nil {
		return DeviceInfo{}, err
	}
	version, err := readProp("ro.build.version.release")
	if err != nil {
		return DeviceInfo{}, err
	}
	sdk, err := readProp("ro.build.version.sdk")
	if err != nil {
		return DeviceInfo{}, err
	}
	rotation, _ := c.shell(ctx, serial, "dumpsys", "input")
	rotationValue := 0
	if match := rotationPattern.FindStringSubmatch(string(rotation)); len(match) == 2 {
		rotationValue, _ = strconv.Atoi(match[1])
	}
	foreground, _ := c.ForegroundApp(ctx, serial)
	return DeviceInfo{Brand: brand, Model: model, AndroidVersion: version, SDK: sdk, Width: display.Width, Height: display.Height, Rotation: rotationValue, ForegroundPackage: foreground}, nil
}

func (c *Client) ForegroundApp(ctx context.Context, serial string) (string, error) {
	output, err := c.shell(ctx, serial, "dumpsys", "activity", "activities")
	if err != nil {
		return "", err
	}
	if match := foregroundPattern.FindStringSubmatch(string(output)); len(match) == 2 {
		return match[1], nil
	}
	// Vendor versions format the top activity differently. The fallback still
	// returns only a package-like identifier, never the full dumpsys output.
	for _, line := range strings.Split(string(output), "\n") {
		if !strings.Contains(line, "Resumed") && !strings.Contains(line, "topResumed") {
			continue
		}
		for _, field := range strings.Fields(line) {
			component := strings.Trim(field, "{}[](),")
			if pkg, _, ok := strings.Cut(component, "/"); ok && strings.Contains(pkg, ".") {
				return pkg, nil
			}
		}
	}
	return "", fmt.Errorf("foreground activity unavailable")
}
