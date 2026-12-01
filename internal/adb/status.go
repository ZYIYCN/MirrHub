package adb

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	batteryLevelPattern = regexp.MustCompile(`(?m)^\s*level:\s*(\d+)`)
	cpuTotalPattern     = regexp.MustCompile(`(?im)^\s*total:\s*([0-9.]+)%`)
	cpuTotalLinePattern = regexp.MustCompile(`(?im)^\s*([0-9.]+)%\s+TOTAL:`)
	memoryTotalPattern  = regexp.MustCompile(`(?m)^MemTotal:\s*(\d+) kB`)
	memoryAvailPattern  = regexp.MustCompile(`(?m)^MemAvailable:\s*(\d+) kB`)
	dataStatePattern    = regexp.MustCompile(`(?m)mDataConnectionState=(-?\d+)`)
	dataEnabledPattern  = regexp.MustCompile(`(?m)mUserMobileDataState=\s*(true|false)`)
	simStatePattern     = regexp.MustCompile(`(?m)mSimState=([A-Z_]+)`)
	simPropertyPattern  = regexp.MustCompile(`(?m)^SIM:\s*(.*)$`)
	callStatePattern    = regexp.MustCompile(`(?m)mCallState=(\d+)`)
	diskSpacePattern    = regexp.MustCompile(`(?m)\s(\d+)\s+(\d+)\s+(\d+)\s+(\d+)%\s+/sdcard\s*$`)

	smsNotificationPattern = regexp.MustCompile(`(?im)^.*NotificationRecord.*pkg=(com\.google\.android\.apps\.messaging|com\.android\.mms|com\.samsung\.android\.messaging)`)
)

func parseDeviceStatus(output string) map[string]any {
	status := map[string]any{
		"batteryPercent": nil,
		"charging":       nil,
		"wifi":           "unknown",
		"mobileData":     "unknown",
		"sim":            "unknown",
		"cpuPercent":     nil,
		"memoryPercent":  nil,
		"storageTotal":   nil,
		"storageFree":    nil,
		"callState":      "unknown",
		"smsEvent":       false,
	}
	if v := matchInt(batteryLevelPattern, output); v >= 0 {
		status["batteryPercent"] = v
	}
	if strings.Contains(output, "status: 2") || strings.Contains(output, "status: 5") {
		status["charging"] = true
	} else if strings.Contains(output, "status: 3") || strings.Contains(output, "status: 4") {
		status["charging"] = false
	}
	if strings.Contains(output, "Wi-Fi is enabled") || strings.Contains(output, "mWifiEnabled=true") {
		status["wifi"] = "enabled"
	} else if strings.Contains(output, "Wi-Fi is disabled") || strings.Contains(output, "mWifiEnabled=false") {
		status["wifi"] = "disabled"
	}
	dataState := matchInt(dataStatePattern, output)
	if match := dataEnabledPattern.FindStringSubmatch(output); len(match) == 2 {
		if strings.EqualFold(match[1], "false") {
			status["mobileData"] = "disabled"
		} else if dataState == 2 {
			status["mobileData"] = "connected"
		} else {
			status["mobileData"] = "enabled_not_connected"
		}
	} else if dataState >= 0 {
		if dataState == 2 {
			status["mobileData"] = "connected"
		} else {
			status["mobileData"] = "disconnected"
		}
	}
	if match := simPropertyPattern.FindStringSubmatch(output); len(match) == 2 && strings.TrimSpace(match[1]) != "" {
		states := strings.Split(strings.TrimSpace(match[1]), ",")
		for i, state := range states {
			states[i] = strings.ToLower(strings.TrimSpace(state))
		}
		status["sim"] = strings.Join(states, ", ")
	} else if match := simStatePattern.FindStringSubmatch(output); len(match) == 2 {
		status["sim"] = strings.ToLower(strings.ReplaceAll(match[1], "_", " "))
	}
	if state := matchInt(callStatePattern, output); state >= 0 {
		callState := "idle"
		if state == 1 {
			callState = "ringing"
		} else if state == 2 {
			callState = "offhook"
		}
		status["callState"] = callState
	}
	if total, available := matchInt(memoryTotalPattern, output), matchInt(memoryAvailPattern, output); total > 0 && available >= 0 {
		status["memoryPercent"] = 100 - (available * 100 / total)
	}
	cpuMatch := cpuTotalPattern.FindStringSubmatch(output)
	if len(cpuMatch) != 2 {
		cpuMatch = cpuTotalLinePattern.FindStringSubmatch(output)
	}
	if len(cpuMatch) == 2 {
		if value, err := strconv.ParseFloat(cpuMatch[1], 64); err == nil {
			status["cpuPercent"] = int(value + 0.5)
		}
	}
	if match := diskSpacePattern.FindStringSubmatch(output); len(match) == 5 {
		total, _ := strconv.ParseInt(match[1], 10, 64)
		available, _ := strconv.ParseInt(match[3], 10, 64)
		status["storageTotal"] = total * 1024
		status["storageFree"] = available * 1024
	}
	if smsNotificationPattern.MatchString(output) {
		status["smsEvent"] = true
	}
	return status
}

func matchInt(pattern *regexp.Regexp, value string) int {
	match := pattern.FindStringSubmatch(value)
	if len(match) != 2 {
		return -1
	}
	parsed, err := strconv.Atoi(match[1])
	if err != nil {
		return -1
	}
	return parsed
}
