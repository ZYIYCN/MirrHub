package app

import (
	"errors"
	"testing"
	"time"
)

func TestPhonePollCoordinatorSchedulesSMSAndCallsIndependently(t *testing.T) {
	coordinator := newPhonePollCoordinator()
	prefs := DeviceEmailSettings{NotifySMS: true, NotifyCall: true}
	now := time.Now()

	doSMS, doCall := coordinator.tryBegin("phone-a", prefs, now)
	if !doSMS || !doCall {
		t.Fatalf("initial schedule = sms:%t call:%t, want both", doSMS, doCall)
	}
	if nextSMS, nextCall := coordinator.tryBegin("phone-a", prefs, now.Add(time.Second)); nextSMS || nextCall {
		t.Fatal("an active device was scheduled twice")
	}
	coordinator.finish("phone-a", true, nil, true, nil)

	doSMS, doCall = coordinator.tryBegin("phone-a", prefs, now.Add(smsPollInterval))
	if !doSMS || doCall {
		t.Fatalf("five-second schedule = sms:%t call:%t, want SMS only", doSMS, doCall)
	}
}

func TestPhonePollBackoffIsBounded(t *testing.T) {
	want := []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second, 40 * time.Second, 60 * time.Second, 60 * time.Second}
	for index, expected := range want {
		if got := phonePollBackoff(smsPollInterval, index+1); got != expected {
			t.Fatalf("failure %d backoff = %s, want %s", index+1, got, expected)
		}
	}
}

func TestPhonePollFailureKeepsOtherEventScheduleIndependent(t *testing.T) {
	coordinator := newPhonePollCoordinator()
	prefs := DeviceEmailSettings{NotifySMS: true, NotifyCall: true}
	now := time.Now()
	doSMS, doCall := coordinator.tryBegin("phone-a", prefs, now)
	coordinator.finish("phone-a", doSMS, errors.New("SMS timeout"), doCall, nil)

	coordinator.mu.Lock()
	state := *coordinator.states["phone-a"]
	coordinator.mu.Unlock()
	if state.smsFailures != 1 || state.callFailures != 0 {
		t.Fatalf("failure counters = sms:%d call:%d", state.smsFailures, state.callFailures)
	}
	if state.active {
		t.Fatal("device remained active after poll completion")
	}
}
