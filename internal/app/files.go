package app

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const maxPhoneFileTransfer = 2 << 30

func (s *Service) phoneFiles(w http.ResponseWriter, r *http.Request) {
	serial, ok := s.readyDevice(w, r)
	if !ok {
		return
	}
	virtualPath := r.URL.Query().Get("path")
	if !validVirtualPath(virtualPath) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid shared-storage path"})
		return
	}
	virtualPath = cleanVirtualPath(virtualPath)
	entries, err := s.cfg.ADB.Filesystem(serial).List(r.Context(), virtualPath)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": cleanVirtualPath(virtualPath), "entries": entries})
}

func (s *Service) downloadPhoneFile(w http.ResponseWriter, r *http.Request) {
	serial, ok := s.readyDevice(w, r)
	if !ok {
		return
	}
	virtualPath := r.URL.Query().Get("path")
	if !validVirtualPath(virtualPath) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid shared-storage path"})
		return
	}
	virtualPath = cleanVirtualPath(virtualPath)
	if virtualPath == "." || virtualPath == "/" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "a file path is required"})
		return
	}
	storage := s.cfg.ADB.Filesystem(serial)
	entry, err := storage.Stat(r.Context(), virtualPath)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	if entry.IsDir {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "directories cannot be downloaded"})
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": entry.Name}))
	w.Header().Set("Content-Length", fmt.Sprint(entry.Size))
	if err := storage.Read(r.Context(), virtualPath, w); err != nil {
		if s.cfg.Logger != nil {
			s.cfg.Logger.Printf("file download failed for device %s path %q: %v", serial, virtualPath, err)
		}
	}
}

func (s *Service) uploadPhoneFile(w http.ResponseWriter, r *http.Request) {
	serial, ok := s.readyDevice(w, r)
	if !ok {
		return
	}
	virtualDir := r.URL.Query().Get("path")
	if !validVirtualPath(virtualDir) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid destination path"})
		return
	}
	virtualDir = cleanVirtualPath(virtualDir)
	if virtualDir == "." {
		virtualDir = ""
	}
	if !validVirtualPath(virtualDir) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid destination path"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPhoneFileTransfer)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid upload or file exceeds the 2 GiB limit"})
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	files := r.MultipartForm.File["files"]
	if len(files) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "at least one file is required"})
		return
	}
	transferred := make([]string, 0, len(files))
	for _, header := range files {
		name := filepath.Base(header.Filename)
		if name == "." || name == "" || strings.ContainsAny(name, "/\\\x00\r\n") {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid filename"})
			return
		}
		file, err := header.Open()
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "cannot read uploaded file"})
			return
		}
		target := path.Join(virtualDir, name)
		err = s.cfg.ADB.Filesystem(serial).Write(r.Context(), target, file)
		_ = file.Close()
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": fmt.Sprintf("transfer %s failed: %v", name, err)})
			return
		}
		transferred = append(transferred, name)
	}
	writeJSON(w, http.StatusOK, map[string]any{"transferred": transferred})
}

func (s *Service) installAPK(w http.ResponseWriter, r *http.Request) {
	serial, ok := s.readyDevice(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPhoneFileTransfer)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid APK upload or file exceeds the 2 GiB limit"})
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "APK file is required"})
		return
	}
	defer file.Close()
	if !strings.EqualFold(filepath.Ext(header.Filename), ".apk") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "only .apk files can be installed"})
		return
	}
	peek, err := file.Seek(0, io.SeekStart)
	if err != nil || peek != 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "cannot inspect APK file"})
		return
	}
	reader, ok := file.(io.ReaderAt)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "cannot validate APK file"})
		return
	}
	archive, err := zip.NewReader(reader, header.Size)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "file is not a valid APK archive"})
		return
	}
	hasManifest := false
	for _, entry := range archive.File {
		if entry.Name == "AndroidManifest.xml" {
			hasManifest = true
			break
		}
	}
	if !hasManifest {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "APK archive has no AndroidManifest.xml"})
		return
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "cannot read APK file"})
		return
	}
	if err := s.cfg.ADB.InstallAPK(r.Context(), serial, file, header.Filename); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "installed", "filename": filepath.Base(header.Filename), "time": time.Now().UTC().Format(time.RFC3339)})
}

func (s *Service) deviceStatus(w http.ResponseWriter, r *http.Request) {
	serial, ok := s.readyDevice(w, r)
	if !ok {
		return
	}
	status, cached := s.cachedStatus(serial)
	if !cached {
		var err error
		status, err = s.cfg.ADB.DeviceStatus(r.Context(), serial)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		s.cacheStatus(serial, status)
	}
	s.mu.RLock()
	for _, current := range s.sessions {
		if current.serial == serial && current.statusSnapshot() == "streaming" {
			status["streaming"] = true
			break
		}
	}
	s.mu.RUnlock()
	writeJSON(w, http.StatusOK, status)
}

func (s *Service) startSystemIntent(w http.ResponseWriter, r *http.Request) {
	serial, ok := s.readyDevice(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	var request struct {
		Intent string `json:"intent"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid system app request"})
		return
	}
	if err := s.cfg.ADB.StartSystemIntent(r.Context(), serial, request.Intent); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "started"})
}

func (s *Service) readyDevice(w http.ResponseWriter, r *http.Request) (string, bool) {
	serial := r.PathValue("serial")
	devices, err := s.listDevices(r.Context())
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return "", false
	}
	for _, device := range devices {
		if device.Serial == serial && device.State == "device" {
			return serial, true
		}
	}
	writeJSON(w, http.StatusConflict, map[string]string{"error": "phone is not connected and authorized"})
	return "", false
}

func cleanVirtualPath(value string) string {
	return strings.TrimPrefix(path.Clean("/"+value), "/")
}

func validVirtualPath(value string) bool {
	clean := path.Clean("/" + value)
	return !strings.ContainsRune(value, 0) && clean == "/"+strings.TrimPrefix(value, "/") && !strings.Contains(value, "\\")
}
