package app

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type EmailSettings struct {
	Host          string `json:"host"`
	Port          int    `json:"port"`
	TLSMode       string `json:"tlsMode"`
	Username      string `json:"username"`
	Password      string `json:"password,omitempty"`
	PasswordSet   bool   `json:"passwordSet"`
	From          string `json:"from"`
	To            string `json:"to"`
	NotifyCall    bool   `json:"notifyCall"`
	NotifySMS     bool   `json:"notifySMS"`
	NotifyOffline bool   `json:"notifyOffline"`
}

type emailDisk struct {
	Version int           `json:"version"`
	Config  EmailSettings `json:"config"`
}

type EmailStore struct {
	path string
	mu   sync.RWMutex
	cfg  EmailSettings
}

func NewEmailStore(file string) (*EmailStore, error) {
	if file == "" {
		return nil, errors.New("email settings path is required")
	}
	store := &EmailStore{path: file, cfg: EmailSettings{Port: 587, TLSMode: "starttls", NotifyCall: true, NotifySMS: true, NotifyOffline: true}}
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read email settings: %w", err)
	}
	var saved emailDisk
	if err := json.Unmarshal(data, &saved); err != nil {
		return nil, fmt.Errorf("decode email settings: %w", err)
	}
	if saved.Version != 1 {
		return nil, fmt.Errorf("unsupported email settings version %d", saved.Version)
	}
	store.cfg = saved.Config
	return store, nil
}

func (s *EmailStore) Public() EmailSettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cfg := s.cfg
	cfg.PasswordSet = cfg.Password != ""
	cfg.Password = ""
	return cfg
}

func (s *EmailStore) Snapshot() EmailSettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

func (s *EmailStore) Put(next EmailSettings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if next.Password == "" {
		next.Password = s.cfg.Password
	}
	next.Host = strings.TrimSpace(next.Host)
	next.Username = strings.TrimSpace(next.Username)
	next.From = strings.TrimSpace(next.From)
	next.To = strings.TrimSpace(next.To)
	if err := validateEmailSettings(next); err != nil {
		return err
	}
	previous := s.cfg
	s.cfg = next
	if err := s.persistLocked(); err != nil {
		s.cfg = previous
		return err
	}
	return nil
}

func (s *EmailStore) persistLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(emailDisk{Version: 1, Config: s.cfg}, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func validateEmailSettings(cfg EmailSettings) error {
	if cfg.Host == "" && cfg.To == "" && cfg.From == "" {
		return nil
	}
	if cfg.Host == "" || cfg.Port < 1 || cfg.Port > 65535 {
		return errors.New("SMTP host and a valid port are required")
	}
	if cfg.TLSMode != "starttls" && cfg.TLSMode != "tls" && cfg.TLSMode != "none" {
		return errors.New("TLS mode must be starttls, tls, or none")
	}
	if cfg.TLSMode == "none" && cfg.Username != "" {
		return errors.New("SMTP authentication requires TLS")
	}
	if _, err := mail.ParseAddress(cfg.From); err != nil {
		return errors.New("invalid sender email address")
	}
	for _, recipient := range strings.Split(cfg.To, ",") {
		if _, err := mail.ParseAddress(strings.TrimSpace(recipient)); err != nil {
			return errors.New("invalid recipient email address")
		}
	}
	if cfg.Username != "" && cfg.Password == "" {
		return errors.New("SMTP password is required when username is set")
	}
	return nil
}

func sendEmail(cfg EmailSettings, subject, body string) error {
	if err := validateEmailSettings(cfg); err != nil {
		return err
	}
	if cfg.Host == "" || cfg.To == "" || cfg.From == "" {
		return errors.New("SMTP settings are incomplete")
	}
	addresses := strings.Split(cfg.To, ",")
	for i := range addresses {
		addresses[i] = strings.TrimSpace(addresses[i])
	}
	headerRecipients := make([]string, 0, len(addresses))
	for _, address := range addresses {
		parsed, _ := mail.ParseAddress(address)
		headerRecipients = append(headerRecipients, parsed.Address)
	}
	from, _ := mail.ParseAddress(cfg.From)
	message := "From: " + from.Address + "\r\nTo: " + strings.Join(headerRecipients, ", ") + "\r\nSubject: " + mime.QEncoding.Encode("UTF-8", strings.ReplaceAll(strings.ReplaceAll(subject, "\r", " "), "\n", " ")) + "\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n" + body
	address := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	dialer := net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.Dial("tcp", address)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	if cfg.TLSMode == "tls" {
		conn = tls.Client(conn, &tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12})
	}
	client, err := smtp.NewClient(conn, cfg.Host)
	if err != nil {
		return err
	}
	defer client.Close()
	if cfg.TLSMode == "starttls" {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return errors.New("SMTP server does not offer STARTTLS")
		}
		if err := client.StartTLS(&tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12}); err != nil {
			return err
		}
	}
	if cfg.Username != "" {
		if err := client.Auth(smtp.PlainAuth("", cfg.Username, cfg.Password, cfg.Host)); err != nil {
			return err
		}
	}
	if err := client.Mail(cfg.From); err != nil {
		return err
	}
	for _, recipient := range addresses {
		parsed, _ := mail.ParseAddress(recipient)
		if err := client.Rcpt(parsed.Address); err != nil {
			return err
		}
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := io.WriteString(w, message); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return client.Quit()
}
