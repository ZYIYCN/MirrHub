package adb

import (
	"context"
	"io"
)

// DeviceStorage is a file view bound to one authorized ADB serial.
type DeviceStorage interface {
	List(ctx context.Context, path string) ([]FileEntry, error)
	Stat(ctx context.Context, path string) (FileEntry, error)
	Read(ctx context.Context, path string, dst io.Writer) error
	Write(ctx context.Context, path string, src io.Reader) error
	Mkdir(ctx context.Context, path string) error
	Remove(ctx context.Context, path string) error
	Rename(ctx context.Context, oldPath, newPath string) error
}

type deviceStorage struct {
	client *Client
	serial string
}

func (c *Client) Filesystem(serial string) DeviceStorage {
	return &deviceStorage{client: c, serial: serial}
}

func (s *deviceStorage) List(ctx context.Context, path string) ([]FileEntry, error) {
	return s.client.ListFiles(ctx, s.serial, path)
}

func (s *deviceStorage) Stat(ctx context.Context, path string) (FileEntry, error) {
	return s.client.StatFile(ctx, s.serial, path)
}

func (s *deviceStorage) Read(ctx context.Context, path string, dst io.Writer) error {
	return s.client.PullFile(ctx, s.serial, path, dst)
}

func (s *deviceStorage) Write(ctx context.Context, path string, src io.Reader) error {
	return s.client.PushFile(ctx, s.serial, path, src)
}

func (s *deviceStorage) Mkdir(ctx context.Context, path string) error {
	return s.client.MakeDirectory(ctx, s.serial, path)
}

func (s *deviceStorage) Remove(ctx context.Context, path string) error {
	return s.client.RemoveFile(ctx, s.serial, path)
}

func (s *deviceStorage) Rename(ctx context.Context, oldPath, newPath string) error {
	return s.client.RenameFile(ctx, s.serial, oldPath, newPath)
}
