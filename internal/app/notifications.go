package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/easyphone/easyphone/internal/adb"
)

var beijingTimeZone = time.FixedZone("北京时间", 8*60*60)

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

func (s *Service) getEmailRecipient(w http.ResponseWriter, r *http.Request) {
	serial := r.PathValue("serial")
	if serial == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "device serial is required"})
		return
	}
	writeJSON(w, http.StatusOK, s.settings.DeviceEmailSettings(serial))
}

func (s *Service) putEmailRecipient(w http.ResponseWriter, r *http.Request) {
	serial := r.PathValue("serial")
	if serial == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "device serial is required"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var request DeviceEmailSettings
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid device recipient"})
		return
	}
	if err := s.settings.PutDeviceEmailSettings(serial, request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, s.settings.DeviceEmailSettings(serial))
}

func (s *Service) testEmailRecipient(w http.ResponseWriter, r *http.Request) {
	serial := r.PathValue("serial")
	prefs := s.settings.DeviceEmailSettings(serial)
	if prefs.To == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请先设置当前设备的收件邮箱"})
		return
	}
	settings := s.email.Snapshot()
	settings.To = prefs.To
	if err := sendEmail(settings, "EasyPhone SMTP 测试", "EasyPhone 邮件通知配置测试成功。"); err != nil {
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
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	previous := make(map[string]bool)
	initialized := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		settings := s.email.Snapshot()
		if settings.Host == "" || settings.From == "" {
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
				prefs := s.settings.DeviceEmailSettings(device.Serial)
				if prefs.To == "" {
					continue
				}
				cursor, exists := s.settings.PhoneEventCursor(device.Serial)
				if !exists {
					initial := time.Now().Add(-10 * time.Second).UnixMilli()
					cursor = PhoneEventCursor{CallDate: initial, SMSDate: initial}
					if err := s.settings.PutPhoneEventCursor(device.Serial, cursor); err != nil {
						s.logPhoneEventError(device.Serial, "cursor initialization", err)
						continue
					}
				}
				started := time.Now()
				queryCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
				calls, callErr := s.cfg.ADB.RecentMissedCalls(queryCtx, device.Serial, cursor.CallDate)
				cancel()
				if callErr != nil {
					s.logPhoneEventError(device.Serial, "missed calls", callErr)
				} else if err := s.processPhoneEvents(device, "未接来电", calls, true, prefs.NotifyCall, &cursor); err != nil {
					s.logPhoneEventError(device.Serial, "missed call delivery", err)
				}
				if s.cfg.Logger != nil {
					s.cfg.Logger.Printf("phone event poll device=%s type=missed_calls rows=%d duration=%s enabled=%t", device.Serial, len(calls), time.Since(started).Round(time.Millisecond), prefs.NotifyCall)
				}
				started = time.Now()
				queryCtx, cancel = context.WithTimeout(ctx, 20*time.Second)
				messages, smsErr := s.cfg.ADB.RecentSMS(queryCtx, device.Serial, cursor.SMSDate)
				cancel()
				if smsErr != nil {
					s.logPhoneEventError(device.Serial, "SMS", smsErr)
				} else if err := s.processPhoneEvents(device, "新短信", messages, false, prefs.NotifySMS, &cursor); err != nil {
					s.logPhoneEventError(device.Serial, "SMS delivery", err)
				}
				if s.cfg.Logger != nil {
					s.cfg.Logger.Printf("phone event poll device=%s type=sms rows=%d duration=%s enabled=%t", device.Serial, len(messages), time.Since(started).Round(time.Millisecond), prefs.NotifySMS)
				}
			}
		}
		if initialized {
			for serial := range current {
				if !previous[serial] && s.settings.DeviceEmailSettings(serial).NotifyOnline {
					s.sendNotification("设备上线", adb.Device{Serial: serial}, "设备已连接到 ADB。")
				}
			}
			for serial := range previous {
				if !current[serial] && s.settings.DeviceEmailSettings(serial).NotifyOffline {
					s.sendNotification("设备掉线", adb.Device{Serial: serial}, "设备已从 ADB 连接列表中消失。")
				}
			}
		}
		previous = current
		initialized = true
	}
}

func (s *Service) processPhoneEvents(device adb.Device, subject string, events []adb.PhoneEvent, missedCall, enabled bool, cursor *PhoneEventCursor) error {
	for _, event := range events {
		date, id := cursor.SMSDate, cursor.SMSID
		if missedCall {
			date, id = cursor.CallDate, cursor.CallID
		}
		if event.Date < date || (event.Date == date && event.ID <= id) {
			continue
		}
		detail := fmt.Sprintf("发件人：%s\n时间：%s\n\n短信内容：\n%s", event.Address, formatEmailTime(time.UnixMilli(event.Date)), event.Body)
		if missedCall {
			detail = fmt.Sprintf("来电号码：%s\n时间：%s", event.Address, formatEmailTime(time.UnixMilli(event.Date)))
		}
		if enabled {
			if err := s.sendNotification(subject, device, detail); err != nil {
				return err
			}
		}
		if missedCall {
			cursor.CallDate, cursor.CallID = event.Date, event.ID
		} else {
			cursor.SMSDate, cursor.SMSID = event.Date, event.ID
		}
		if err := s.settings.PutPhoneEventCursor(device.Serial, *cursor); err != nil {
			return fmt.Errorf("persist event cursor: %w", err)
		}
	}
	return nil
}

func (s *Service) logPhoneEventError(serial, kind string, err error) {
	if s.cfg.Logger != nil {
		s.cfg.Logger.Printf("phone event %s failed for device %s: %v", kind, serial, err)
	}
}

func (s *Service) sendNotification(subject string, device adb.Device, detail string) error {
	cfg := s.email.Snapshot()
	cfg.To = s.settings.DeviceEmailSettings(device.Serial).To
	if cfg.Host == "" || cfg.To == "" || cfg.From == "" {
		return fmt.Errorf("SMTP configuration or device recipient is missing")
	}
	name := device.Model
	if name == "" {
		name = device.Serial
	}
	return sendEmail(cfg, "EasyPhone · "+subject+" · "+name, fmt.Sprintf("设备：%s\n型号：%s\n时间：%s\n\n%s", device.Serial, name, formatEmailTime(time.Now()), detail))
}

func formatEmailTime(value time.Time) string {
	return value.In(beijingTimeZone).Format("2006-01-02 15:04:05") + "（北京时间）"
}
