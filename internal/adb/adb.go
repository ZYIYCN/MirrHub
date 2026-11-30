package adb

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

type Device struct {
	Serial  string `json:"serial"`
	State   string `json:"state"`
	Model   string `json:"model,omitempty"`
	Product string `json:"product,omitempty"`
}

type Client struct {
	path      string
	helperJar string
}

func New(path, helperJar string) *Client { return &Client{path: path, helperJar: helperJar} }

func (c *Client) List(ctx context.Context) ([]Device, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, c.path, "devices", "-l").CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("adb devices failed: %w: %s", err, strings.TrimSpace(string(output)))
	}
	lines := strings.Split(string(output), "\n")
	devices := make([]Device, 0, len(lines))
	for _, line := range lines {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 || fields[0] == "List" || strings.HasPrefix(fields[0], "*") {
			continue
		}
		device := Device{Serial: fields[0], State: fields[1]}
		for _, field := range fields[2:] {
			key, value, ok := strings.Cut(field, ":")
			if !ok {
				continue
			}
			switch key {
			case "model":
				device.Model = strings.ReplaceAll(value, "_", " ")
			case "product":
				device.Product = value
			}
		}
		devices = append(devices, device)
	}
	return devices, nil
}

func (c *Client) StartCapture(ctx context.Context, serial, sessionID string, maxSize, bitrate, maxFPS int) (*exec.Cmd, func(), error) {
	if serial == "" || strings.ContainsAny(serial, "\x00\r\n") {
		return nil, nil, fmt.Errorf("invalid ADB serial")
	}
	if !isSessionID(sessionID) {
		return nil, nil, fmt.Errorf("invalid capture session ID")
	}
	if c.helperJar == "" {
		return nil, nil, fmt.Errorf("Android capture helper JAR path is not configured")
	}
	if info, err := os.Stat(c.helperJar); err != nil {
		return nil, nil, fmt.Errorf("Android capture helper JAR is unavailable at %s: %w", c.helperJar, err)
	} else if info.IsDir() {
		return nil, nil, fmt.Errorf("Android capture helper JAR path is a directory: %s", c.helperJar)
	}

	display, err := c.displayInfo(ctx, serial)
	if err != nil {
		return nil, nil, err
	}
	outputWidth, outputHeight, err := fitSize(display.Width, display.Height, maxSize, maxSize)
	if err != nil {
		return nil, nil, err
	}
	remotePath := "/data/local/tmp/easyphone-capture-" + sessionID + ".jar"
	pushOutput, err := exec.CommandContext(ctx, c.path, "-s", serial, "push", c.helperJar, remotePath).CombinedOutput()
	if err != nil {
		return nil, nil, fmt.Errorf("push Android capture helper: %w: %s", err, strings.TrimSpace(string(pushOutput)))
	}
	cleanup := func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		output, cleanupErr := exec.CommandContext(cleanupCtx, c.path, "-s", serial, "shell", "rm", "-f", remotePath).CombinedOutput()
		if cleanupErr != nil {
			fmt.Printf("easyphone: could not remove capture helper from device %s: %v: %s\n", serial, cleanupErr, strings.TrimSpace(string(output)))
		}
	}

	args := []string{
		"-s", serial, "shell", "CLASSPATH=" + remotePath,
		"app_process", "/", "com.easyphone.capture.Main",
		fmt.Sprint(display.Width), fmt.Sprint(display.Height), fmt.Sprint(display.LayerStack),
		fmt.Sprint(outputWidth), fmt.Sprint(outputHeight), fmt.Sprint(bitrate), fmt.Sprint(maxFPS),
	}
	cmd := exec.CommandContext(ctx, c.path, args...)
	return cmd, cleanup, nil
}

func isSessionID(value string) bool {
	if len(value) != 32 {
		return false
	}
	for _, char := range value {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			return false
		}
	}
	return true
}
