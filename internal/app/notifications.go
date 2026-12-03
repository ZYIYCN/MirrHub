package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/mirrhub/mirrhub/internal/adb"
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
	if err := sendEmail(settings, "MirrHub SMTP 测试", "MirrHub 邮件通知配置测试成功。"); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "sent"})
}

func (s *Service) startMonitoring() {
	ctx, cancel := context.WithCancel(context.Background())
	s.monitorCancel = cancel
	go s.monitorConnections(ctx)
	go s.monitorADBDevices(ctx)
	go s.monitorDeviceStatus(ctx)
	go s.monitorDevices(ctx)
	go s.monitorPhoneEvents(ctx)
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
		devices, err := s.listDevices(ctx)
		if err != nil {
			continue
		}
		current := make(map[string]bool)
		for _, device := range devices {
			if device.State == "device" {
				current[device.Serial] = true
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

const (
	smsPollInterval        = 5 * time.Second
	missedCallPollInterval = 15 * time.Second
	smsQueryTimeout        = 8 * time.Second
	callQueryTimeout       = 4 * time.Second
	phoneQueryConcurrency  = 8
	phoneEmailConcurrency  = 4
	phonePollMaxBackoff    = 60 * time.Second
)

type phonePollState struct {
	active       bool
	nextSMS      time.Time
	nextCall     time.Time
	smsFailures  int
	callFailures int
}

type phonePollCoordinator struct {
	mu     sync.Mutex
	states map[string]*phonePollState
	slots  chan struct{}
	email  chan struct{}
}

func newPhonePollCoordinator() *phonePollCoordinator {
	return &phonePollCoordinator{
		states: make(map[string]*phonePollState),
		slots:  make(chan struct{}, phoneQueryConcurrency),
		email:  make(chan struct{}, phoneEmailConcurrency),
	}
}

func (p *phonePollCoordinator) tryBegin(serial string, prefs DeviceEmailSettings, now time.Time) (bool, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	state := p.states[serial]
	if state == nil {
		state = &phonePollState{}
		p.states[serial] = state
	}
	if state.active {
		return false, false
	}
	doSMS := prefs.NotifySMS && !now.Before(state.nextSMS)
	doCall := prefs.NotifyCall && !now.Before(state.nextCall)
	if !doSMS && !doCall {
		return false, false
	}
	state.active = true
	if doSMS {
		state.nextSMS = now.Add(smsPollInterval)
	}
	if doCall {
		state.nextCall = now.Add(missedCallPollInterval)
	}
	return doSMS, doCall
}

func (p *phonePollCoordinator) finish(serial string, didSMS bool, smsErr error, didCall bool, callErr error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	state := p.states[serial]
	if state == nil {
		return
	}
	now := time.Now()
	if didSMS {
		if smsErr == nil {
			state.smsFailures = 0
		} else {
			state.smsFailures++
			state.nextSMS = now.Add(phonePollBackoff(smsPollInterval, state.smsFailures))
		}
	}
	if didCall {
		if callErr == nil {
			state.callFailures = 0
		} else {
			state.callFailures++
			state.nextCall = now.Add(phonePollBackoff(missedCallPollInterval, state.callFailures))
		}
	}
	state.active = false
}

func phonePollBackoff(base time.Duration, failures int) time.Duration {
	if failures < 1 {
		return base
	}
	delay := base
	for i := 1; i < failures && delay < phonePollMaxBackoff; i++ {
		delay *= 2
	}
	if delay > phonePollMaxBackoff {
		return phonePollMaxBackoff
	}
	return delay
}

func (s *Service) monitorPhoneEvents(ctx context.Context) {
	ticker := time.NewTicker(smsPollInterval)
	defer ticker.Stop()
	coordinator := newPhonePollCoordinator()
	for {
		s.schedulePhoneEventPolls(ctx, coordinator)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) schedulePhoneEventPolls(ctx context.Context, coordinator *phonePollCoordinator) {
	settings := s.email.Snapshot()
	if settings.Host == "" || settings.From == "" {
		return
	}
	devices, err := s.listDevices(ctx)
	if err != nil {
		return
	}
	now := time.Now()
	for _, device := range devices {
		if device.State != "device" {
			continue
		}
		prefs := s.settings.DeviceEmailSettings(device.Serial)
		if prefs.To == "" || (!prefs.NotifySMS && !prefs.NotifyCall) {
			continue
		}
		doSMS, doCall := coordinator.tryBegin(device.Serial, prefs, now)
		if !doSMS && !doCall {
			continue
		}
		device := device
		go s.pollPhoneEvents(ctx, coordinator, device, doSMS, doCall)
	}
}

func (s *Service) pollPhoneEvents(ctx context.Context, coordinator *phonePollCoordinator, device adb.Device, doSMS, doCall bool) {
	var smsErr, callErr error
	defer func() { coordinator.finish(device.Serial, doSMS, smsErr, doCall, callErr) }()

	cursor, exists := s.settings.PhoneEventCursor(device.Serial)
	if !exists {
		initial := time.Now().Add(-10 * time.Second).UnixMilli()
		cursor = PhoneEventCursor{CallDate: initial, SMSDate: initial}
		if err := s.settings.PutPhoneEventCursor(device.Serial, cursor); err != nil {
			smsErr, callErr = err, err
			s.logPhoneEventError(device.Serial, "cursor initialization", err)
			return
		}
	}

	var messages, notificationMessages, calls []adb.PhoneEvent
	var providerMessageCount, notificationMessageCount int
	if doSMS {
		if !acquirePhoneSlot(ctx, coordinator.slots) {
			smsErr, callErr = ctx.Err(), ctx.Err()
			return
		}
		started := time.Now()
		queryCtx, cancel := context.WithTimeout(ctx, smsQueryTimeout)
		messages, smsErr = s.cfg.ADB.RecentSMSAfter(queryCtx, device.Serial, cursor.SMSDate, cursor.SMSID)
		cancel()
		providerErr := smsErr
		providerMessageCount = len(messages)
		<-coordinator.slots
		if providerErr != nil || len(messages) == 0 {
			if !acquirePhoneSlot(ctx, coordinator.slots) {
				smsErr = ctx.Err()
				return
			}
			queryCtx, cancel = context.WithTimeout(ctx, smsQueryTimeout)
			notificationMessages, smsErr = s.cfg.ADB.RecentSMSNotificationsAfter(queryCtx, device.Serial, cursor.SMSDate, cursor.SMSID)
			cancel()
			<-coordinator.slots
			notificationMessageCount = len(notificationMessages)
			messages = append(messages, notificationMessages...)
			if smsErr != nil && providerErr != nil {
				smsErr = fmt.Errorf("SMS provider query failed: %v; notification fallback failed: %w", providerErr, smsErr)
			}
		}
		if s.cfg.Logger != nil {
			s.cfg.Logger.Printf("phone event poll device=%s type=sms rows=%d providerRows=%d notificationRows=%d duration=%s", device.Serial, len(messages), providerMessageCount, notificationMessageCount, time.Since(started).Round(time.Millisecond))
		}
	}
	if doCall {
		if !acquirePhoneSlot(ctx, coordinator.slots) {
			callErr = ctx.Err()
			return
		}
		started := time.Now()
		queryCtx, cancel := context.WithTimeout(ctx, callQueryTimeout)
		calls, callErr = s.cfg.ADB.RecentMissedCallsAfter(queryCtx, device.Serial, cursor.CallDate, cursor.CallID)
		cancel()
		<-coordinator.slots
		if s.cfg.Logger != nil {
			s.cfg.Logger.Printf("phone event poll device=%s type=missed_calls rows=%d duration=%s", device.Serial, len(calls), time.Since(started).Round(time.Millisecond))
		}
	}

	if doSMS {
		if smsErr != nil {
			s.logPhoneEventError(device.Serial, "SMS", smsErr)
		} else if len(messages) > 0 {
			if !acquirePhoneSlot(ctx, coordinator.email) {
				smsErr = ctx.Err()
				return
			}
			err := s.processPhoneEvents(device, "新短信", messages, false, true, &cursor)
			<-coordinator.email
			if err != nil {
				smsErr = err
				s.logPhoneEventError(device.Serial, "SMS delivery", err)
			}
		}
	}
	if doCall {
		if callErr != nil {
			s.logPhoneEventError(device.Serial, "missed calls", callErr)
		} else if len(calls) > 0 {
			if !acquirePhoneSlot(ctx, coordinator.email) {
				callErr = ctx.Err()
				return
			}
			err := s.processPhoneEvents(device, "未接来电", calls, true, true, &cursor)
			<-coordinator.email
			if err != nil {
				callErr = err
				s.logPhoneEventError(device.Serial, "missed call delivery", err)
			}
		}
	}
}

func acquirePhoneSlot(ctx context.Context, slots chan struct{}) bool {
	select {
	case slots <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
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
	return sendEmail(cfg, "MirrHub · "+subject+" · "+name, fmt.Sprintf("设备：%s\n型号：%s\n时间：%s\n\n%s", device.Serial, name, formatEmailTime(time.Now()), detail))
}

func formatEmailTime(value time.Time) string {
	return value.In(beijingTimeZone).Format("2006-01-02 15:04:05") + "（北京时间）"
}
