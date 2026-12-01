package adb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"time"
)

// FileEntry is metadata for an entry in the phone's shared storage.
type FileEntry struct {
	Name    string    `json:"name"`
	IsDir   bool      `json:"isDir"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
}

const sharedStorageRoot = "/sdcard"

// ListFiles lists one directory beneath the phone's shared storage root.
func (c *Client) ListFiles(ctx context.Context, serial, virtualPath string) ([]FileEntry, error) {
	remote, err := sharedPath(virtualPath)
	if err != nil {
		return nil, err
	}
	if err := c.ensureNoSymlink(ctx, serial, remote, false); err != nil {
		return nil, err
	}
	output, err := c.shell(ctx, serial, "ls", "-1A", remote)
	if err != nil {
		return nil, err
	}
	entries := make([]FileEntry, 0)
	for _, name := range strings.Split(strings.TrimSuffix(string(output), "\n"), "\n") {
		if name == "" || name == "." || name == ".." {
			continue
		}
		child := path.Join(remote, name)
		if link, linkErr := c.shell(ctx, serial, "readlink", child); linkErr == nil && strings.TrimSpace(string(link)) != "" {
			continue
		}
		metadata, statErr := c.shell(ctx, serial, "stat", "-c", "%F|%s|%Y", child)
		if statErr != nil {
			continue
		}
		fields := strings.Split(strings.TrimSpace(string(metadata)), "|")
		if len(fields) != 3 {
			continue
		}
		size, _ := strconv.ParseInt(fields[1], 10, 64)
		seconds, _ := strconv.ParseInt(fields[2], 10, 64)
		entries = append(entries, FileEntry{Name: name, IsDir: fields[0] == "directory", Size: size, ModTime: time.Unix(seconds, 0).UTC()})
	}
	return entries, nil
}

func (c *Client) StatFile(ctx context.Context, serial, virtualPath string) (FileEntry, error) {
	remote, err := sharedPath(virtualPath)
	if err != nil {
		return FileEntry{}, err
	}
	if err := c.ensureNoSymlink(ctx, serial, remote, false); err != nil {
		return FileEntry{}, err
	}
	output, err := c.shell(ctx, serial, "stat", "-c", "%F|%s|%Y", remote)
	if err != nil {
		return FileEntry{}, err
	}
	fields := strings.Split(strings.TrimSpace(string(output)), "|")
	if len(fields) != 3 {
		return FileEntry{}, fmt.Errorf("unexpected stat output")
	}
	size, _ := strconv.ParseInt(fields[1], 10, 64)
	seconds, _ := strconv.ParseInt(fields[2], 10, 64)
	return FileEntry{Name: path.Base(remote), IsDir: fields[0] == "directory", Size: size, ModTime: time.Unix(seconds, 0).UTC()}, nil
}

func (c *Client) PullFile(ctx context.Context, serial, virtualPath string, dst io.Writer) error {
	remote, err := sharedPath(virtualPath)
	if err != nil {
		return err
	}
	if err := c.ensureNoSymlink(ctx, serial, remote, false); err != nil {
		return err
	}
	local, err := os.CreateTemp("", "easyphone-download-*")
	if err != nil {
		return fmt.Errorf("create download staging file: %w", err)
	}
	localPath := local.Name()
	_ = local.Close()
	defer os.Remove(localPath)
	if output, err := exec.CommandContext(ctx, c.path, "-s", serial, "pull", remote, localPath).CombinedOutput(); err != nil {
		return fmt.Errorf("ADB pull failed: %w: %s", err, strings.TrimSpace(string(output)))
	}
	file, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = io.Copy(dst, file)
	return err
}

func (c *Client) PushFile(ctx context.Context, serial, virtualPath string, src io.Reader) error {
	remote, err := sharedPath(virtualPath)
	if err != nil {
		return err
	}
	if remote == sharedStorageRoot {
		return fmt.Errorf("cannot write the shared-storage root")
	}
	if err := c.ensureNoSymlink(ctx, serial, remote, true); err != nil {
		return err
	}
	local, err := os.CreateTemp("", "easyphone-upload-*")
	if err != nil {
		return fmt.Errorf("create upload staging file: %w", err)
	}
	localPath := local.Name()
	defer os.Remove(localPath)
	if _, err := io.Copy(local, src); err != nil {
		_ = local.Close()
		return err
	}
	if err := local.Close(); err != nil {
		return err
	}
	temporary := remote + ".easyphone-upload"
	if _, err := c.shell(ctx, serial, "mkdir", "-p", path.Dir(remote)); err != nil {
		return err
	}
	var token [8]byte
	if _, err := rand.Read(token[:]); err != nil {
		return err
	}
	temporary += "-" + hex.EncodeToString(token[:])
	if output, err := exec.CommandContext(ctx, c.path, "-s", serial, "push", localPath, temporary).CombinedOutput(); err != nil {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = c.removeRemote(cleanupCtx, serial, temporary)
		return fmt.Errorf("ADB push failed: %w: %s", err, strings.TrimSpace(string(output)))
	}
	if _, err := c.shell(ctx, serial, "mv", "-f", temporary, remote); err != nil {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = c.removeRemote(cleanupCtx, serial, temporary)
		return err
	}
	return nil
}

func (c *Client) MakeDirectory(ctx context.Context, serial, virtualPath string) error {
	remote, err := sharedPath(virtualPath)
	if err != nil {
		return err
	}
	if err := c.ensureNoSymlink(ctx, serial, remote, true); err != nil {
		return err
	}
	_, err = c.shell(ctx, serial, "mkdir", "-p", remote)
	return err
}

func (c *Client) RemoveFile(ctx context.Context, serial, virtualPath string) error {
	remote, err := sharedPath(virtualPath)
	if err != nil {
		return err
	}
	if remote == sharedStorageRoot {
		return fmt.Errorf("cannot remove the shared-storage root")
	}
	if err := c.ensureNoSymlink(ctx, serial, remote, false); err != nil {
		return err
	}
	_, err = c.shell(ctx, serial, "rm", "-r", "-f", remote)
	return err
}

func (c *Client) RenameFile(ctx context.Context, serial, oldPath, newPath string) error {
	oldRemote, err := sharedPath(oldPath)
	if err != nil {
		return err
	}
	newRemote, err := sharedPath(newPath)
	if err != nil {
		return err
	}
	if oldRemote == sharedStorageRoot || newRemote == sharedStorageRoot {
		return fmt.Errorf("cannot rename the shared-storage root")
	}
	if err := c.ensureNoSymlink(ctx, serial, oldRemote, false); err != nil {
		return err
	}
	if err := c.ensureNoSymlink(ctx, serial, newRemote, true); err != nil {
		return err
	}
	_, err = c.shell(ctx, serial, "mv", oldRemote, newRemote)
	return err
}

func (c *Client) DeviceStatus(ctx context.Context, serial string) (map[string]any, error) {
	output, err := c.shell(ctx, serial, "sh", "-c", "echo BATTERY; dumpsys battery; echo WIFI; dumpsys wifi; echo CONNECTIVITY; dumpsys connectivity; echo MEMORY; cat /proc/meminfo; echo CPU; dumpsys cpuinfo; echo SPACE; df -k /sdcard")
	if err != nil {
		return nil, err
	}
	return parseDeviceStatus(string(output)), nil
}

func (c *Client) EventSignals(ctx context.Context, serial string) (map[string]any, error) {
	output, err := c.shell(ctx, serial, "sh", "-c", "dumpsys telephony.registry; dumpsys notification --noredact")
	if err != nil {
		return nil, err
	}
	return parseDeviceStatus(string(output)), nil
}

func (c *Client) InstallAPK(ctx context.Context, serial string, src io.Reader, filename string) error {
	local, err := os.CreateTemp("", "easyphone-install-*.apk")
	if err != nil {
		return err
	}
	name := local.Name()
	defer os.Remove(name)
	if _, err := io.Copy(local, src); err != nil {
		_ = local.Close()
		return err
	}
	if err := local.Close(); err != nil {
		return err
	}
	output, err := exec.CommandContext(ctx, c.path, "-s", serial, "install", "-r", name).CombinedOutput()
	if err != nil {
		return fmt.Errorf("APK 安装失败: %s", strings.TrimSpace(string(output)))
	}
	return nil
}

func (c *Client) StartSystemIntent(ctx context.Context, serial, intent string) error {
	var args []string
	switch intent {
	case "call":
		args = []string{"am", "start", "-a", "android.intent.action.DIAL"}
	case "sms":
		args = []string{"am", "start", "-a", "android.intent.action.SENDTO", "-d", "smsto:"}
	case "settings":
		args = []string{"am", "start", "-a", "android.settings.SETTINGS"}
	default:
		return fmt.Errorf("unknown system app")
	}
	_, err := c.shell(ctx, serial, args...)
	return err
}

func (c *Client) shell(ctx context.Context, serial string, args ...string) ([]byte, error) {
	if serial == "" || strings.ContainsAny(serial, "\x00\r\n") {
		return nil, fmt.Errorf("invalid ADB serial")
	}
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = shellQuote(arg)
	}
	command := exec.CommandContext(ctx, c.path, "-s", serial, "shell", strings.Join(quoted, " "))
	output, err := command.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("ADB shell failed: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return output, nil
}

func (c *Client) removeRemote(ctx context.Context, serial, remote string) error {
	_, err := c.shell(ctx, serial, "rm", "-f", remote)
	return err
}

func (c *Client) ensureNoSymlink(ctx context.Context, serial, remote string, allowMissingLeaf bool) error {
	relative := strings.TrimPrefix(remote, sharedStorageRoot)
	parts := strings.Split(strings.Trim(relative, "/"), "/")
	if len(parts) == 1 && parts[0] == "" {
		return nil
	}
	current := sharedStorageRoot
	for index, part := range parts {
		if part == "" {
			continue
		}
		current = path.Join(current, part)
		output, err := c.shell(ctx, serial, "readlink", current)
		if err == nil && strings.TrimSpace(string(output)) != "" {
			return fmt.Errorf("symbolic links are not accessible through EasyPhone storage")
		}
		if allowMissingLeaf && index == len(parts)-1 {
			continue
		}
	}
	return nil
}

func sharedPath(value string) (string, error) {
	if strings.ContainsRune(value, 0) || strings.Contains(value, "\\") {
		return "", fmt.Errorf("invalid shared-storage path")
	}
	for _, part := range strings.Split(value, "/") {
		if part == ".." {
			return "", fmt.Errorf("path escapes shared storage")
		}
	}
	clean := path.Clean("/" + value)
	if clean == "/" {
		return sharedStorageRoot, nil
	}
	return path.Join(sharedStorageRoot, strings.TrimPrefix(clean, "/")), nil
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}
