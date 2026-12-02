package main

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/easyphone/easyphone/internal/adb"
	"github.com/easyphone/easyphone/internal/app"
	webui "github.com/easyphone/easyphone/web"
)

func main() {
	stdioMode := len(os.Args) > 1 && os.Args[1] == "mcp-stdio"
	logOutput := io.Writer(os.Stdout)
	if stdioMode {
		logOutput = os.Stderr
	}
	logger := log.New(logOutput, "easyphone ", log.LstdFlags|log.LUTC)
	adbPath, err := exec.LookPath(env("EASYPHONE_ADB", "adb"))
	if err != nil {
		logger.Printf("adb executable not found: %v", err)
		os.Exit(1)
	}

	devices := adb.New(adbPath, env("EASYPHONE_CAPTURE_HELPER", "/usr/local/share/easyphone/capture.jar"))
	maxSessions := envInt("EASYPHONE_MAX_SESSIONS", 12)
	if maxSessions < 1 {
		maxSessions = 1
	}
	if maxSessions > app.MaxConcurrentSessionsLimit {
		maxSessions = app.MaxConcurrentSessionsLimit
	}
	maxSize := envInt("EASYPHONE_MAX_SIZE", 1920)
	bitrate := envInt("EASYPHONE_BITRATE", 12_000_000)
	maxFPS := envInt("EASYPHONE_MAX_FPS", 30)
	udpMin := envInt("EASYPHONE_WEBRTC_UDP_MIN", 40000)
	udpMax := envInt("EASYPHONE_WEBRTC_UDP_MAX", 40127)
	if udpMin < 1 || udpMax < udpMin || udpMax > 65535 {
		logger.Fatal("invalid WebRTC UDP port range")
	}
	iceHost := strings.TrimSpace(os.Getenv("EASYPHONE_ICE_HOST_CANDIDATE"))
	if iceHost != "" && net.ParseIP(iceHost) == nil {
		logger.Fatal("EASYPHONE_ICE_HOST_CANDIDATE must be an IP address")
	}

	service, err := app.New(app.Config{
		ADB:          devices,
		WebFiles:     webui.Files,
		MaxSessions:  maxSessions,
		MaxSize:      maxSize,
		Bitrate:      bitrate,
		MaxFPS:       maxFPS,
		SettingsPath: env("EASYPHONE_SETTINGS_PATH", "/var/lib/easyphone/settings.json"),
		PairedPath:   env("EASYPHONE_PAIRED_PATH", "/var/lib/easyphone/paired.json"),
		EmailPath:    env("EASYPHONE_EMAIL_PATH", "/var/lib/easyphone/email.json"),
		MCPToken:     os.Getenv("EASYPHONE_MCP_TOKEN"),
		ArtifactPath: env("EASYPHONE_ARTIFACT_PATH", "/var/lib/easyphone/artifacts"),
		UDPMin:       uint16(udpMin),
		UDPMax:       uint16(udpMax),
		ICEHost:      iceHost,
		Password:     os.Getenv("EASYPHONE_PASSWORD"),
		Logger:       logger,
	})
	if err != nil {
		logger.Fatal(err)
	}
	if stdioMode {
		defer service.Close()
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := service.RunMCPStdio(ctx); err != nil && !errors.Is(err, io.EOF) {
			logger.Printf("MCP stdio stopped: %v", err)
		}
		return
	}

	addr := env("EASYPHONE_HTTP_ADDR", "0.0.0.0:8080")
	server := &http.Server{
		Addr:              addr,
		Handler:           service.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
		service.Close()
	}()

	logger.Printf("web UI listening on %s (adb=%s)", addr, adbPath)
	if os.Getenv("EASYPHONE_PASSWORD") == "" {
		logger.Printf("warning: EASYPHONE_PASSWORD is empty; LAN users can view connected phone screens")
	}
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, io.EOF) {
		logger.Fatal(err)
	}
}

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func envInt(key string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}
