package adb

import "testing"

func TestParseDeviceStatus(t *testing.T) {
	got := parseDeviceStatus(`  level: 78
  status: 2
Wi-Fi is enabled
mDataConnectionState=2
mSimState=READY
mCallState=1
MemTotal: 1000 kB
MemAvailable: 250 kB
Total: 12.5%
/dev/block/test 1000 400 600 40% /sdcard
NotificationRecord(0x1) pkg=com.google.android.apps.messaging`)
	if got["batteryPercent"] != 78 || got["charging"] != true || got["wifi"] != "enabled" || got["mobileData"] != "connected" || got["sim"] != "ready" || got["callState"] != "ringing" || got["memoryPercent"] != 75 || got["cpuPercent"] != 13 || got["smsEvent"] != true {
		t.Fatalf("unexpected parsed status: %#v", got)
	}
}
