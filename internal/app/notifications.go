package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/easyphone/easyphone/internal/adb"
)

func (s *Service) getEmailSettings(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.email.Public())
}

func (s *Service) putEmailSettings(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var settings EmailSettings
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&settings); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid SMTP settings"})
		return
	}
	if err := s.email.Put(settings); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, s.email.Public())
}

func (s *Service) testEmailSettings(w http.ResponseWriter, _ *http.Request) {
	if err := sendEmail(s.email.Snapshot(), "EasyPhone SMTP 测试", "EasyPhone 邮件通知配置测试成功。"); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "sent"})
}

func (s *Service) startMonitoring() {
	ctx, cancel := context.WithCancel(context.Background())
	s.monitorCancel = cancel
	go s.monitorConnections(ctx)
	go s.monitorDeviceStatus(ctx)
	go s.monitorDevices(ctx)
}

func (s *Service) monitorDevices(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	previous := make(map[string]bool)
	callState := make(map[string]string)
	smsActive := make(map[string]bool)
	initialized := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		settings := s.email.Snapshot()
		if settings.Host == "" || settings.To == "" || settings.From == "" {
			initialized = false
			previous = make(map[string]bool)
			continue
		}
		devices, err := s.cfg.ADB.List(ctx)
		if err != nil {
			continue
		}
		current := make(map[string]bool)
		for _, device := range devices {
			if device.State == "device" {
				current[device.Serial] = true
				statusCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
				status, statusErr := s.cfg.ADB.EventSignals(statusCtx, device.Serial)
				cancel()
				if statusErr != nil {
					continue
				}
				if initialized && settings.NotifyCall {
					next := fmt.Sprint(status["callState"])
					if next == "ringing" && callState[device.Serial] != "ringing" {
						s.sendNotification("来电提醒", device, "检测到设备可能正在响铃。")
					}
					callState[device.Serial] = next
				}
				if settings.NotifySMS {
					next := status["smsEvent"] == true
					if initialized && next && !smsActive[device.Serial] {
						s.sendNotification("短信提醒", device, "检测到短信应用通知；免安装模式下无法保证事件完整。")
					}
					smsActive[device.Serial] = next
				}
			}
		}
		if initialized {
			for serial := range previous {
				if !current[serial] && s.email.Snapshot().NotifyOffline {
					s.sendNotification("设备掉线", adb.Device{Serial: serial}, "设备已从 ADB 连接列表中消失。")
				}
			}
		}
		previous = current
		initialized = true
	}
}

func (s *Service) sendNotification(subject string, device adb.Device, detail string) {
	cfg := s.email.Snapshot()
	if cfg.Host == "" || cfg.To == "" || cfg.From == "" {
		return
	}
	name := device.Model
	if name == "" {
		name = device.Serial
	}
	if err := sendEmail(cfg, "EasyPhone · "+subject+" · "+name, fmt.Sprintf("设备：%s\n型号：%s\n时间：%s\n\n%s", device.Serial, name, time.Now().Format(time.RFC3339), detail)); err != nil && s.cfg.Logger != nil {
		s.cfg.Logger.Printf("email notification failed for device %s: %v", device.Serial, err)
	}
}
