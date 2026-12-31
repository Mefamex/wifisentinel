package wifi

import (
	"strconv"
	"strings"
)

// parseDarwinHardwarePorts extracts the Wi-Fi/AirPort device name (e.g. "en0")
// from `networksetup -listallhardwareports`.
func parseDarwinHardwarePorts(out string) string {
	lines := strings.Split(out, "\n")
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "Hardware Port:") {
			continue
		}
		port := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(line, "Hardware Port:")))
		if !strings.Contains(port, "wi-fi") && !strings.Contains(port, "airport") {
			continue
		}
		for j := i + 1; j < len(lines) && j <= i+3; j++ {
			next := strings.TrimSpace(lines[j])
			if strings.HasPrefix(next, "Device:") {
				return strings.TrimSpace(strings.TrimPrefix(next, "Device:"))
			}
		}
	}
	return ""
}

// parseDarwinAirportPower reports whether `networksetup -getairportpower`
// shows the Wi-Fi radio as powered on.
func parseDarwinAirportPower(out string) bool {
	if _, val, ok := strings.Cut(out, ":"); ok {
		return strings.ToLower(strings.TrimSpace(val)) != "off"
	}
	return !strings.Contains(strings.ToLower(out), "off")
}

// parseDarwinAirportNetwork parses `networksetup -getairportnetwork` into
// status.Connected, status.SSID and status.PermissionDenied.
func parseDarwinAirportNetwork(out string, status *LinkStatus) {
	line := strings.TrimSpace(out)
	if strings.Contains(strings.ToLower(line), "not associated") {
		status.Connected = false
		return
	}
	// Only the answer line: warnings and errors contain colons too.
	for _, l := range strings.Split(line, "\n") {
		l = strings.TrimSpace(l)
		if !strings.HasPrefix(l, "Current ") {
			continue
		}
		_, after, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		ssid := strings.TrimSpace(after)
		if strings.Contains(strings.ToLower(ssid), "<redacted>") {
			status.PermissionDenied = true
		} else if ssid != "" {
			status.SSID = ssid
			status.Connected = true
		}
	}
}

// parseDarwinAirport reads BSSID and RSSI for the current network from
// `system_profiler SPAirPortDataType`. Parsing stops at "Other Local Wi-Fi
// Networks:" so neighbouring APs never overwrite the current connection.
func parseDarwinAirport(out string, status *LinkStatus) {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Other Local Wi-Fi Networks:") {
			break
		}
		switch {
		case strings.HasPrefix(line, "BSSID:"):
			bssid := strings.TrimSpace(strings.TrimPrefix(line, "BSSID:"))
			if bssid != "" && !strings.EqualFold(bssid, "<redacted>") {
				status.BSSID = bssid
			}
		case strings.HasPrefix(line, "Signal / Noise:"):
			value := strings.TrimSpace(strings.TrimPrefix(line, "Signal / Noise:"))
			parts := strings.SplitN(value, "dBm", 2)
			if len(parts) > 0 {
				if dbm, err := strconv.Atoi(strings.TrimSpace(parts[0])); err == nil {
					status.RSSIDBM = dbm
				}
			}
		}
	}
}

// parseDarwinPreferredNetworks parses `networksetup -listpreferredwirelessnetworks`.
func parseDarwinPreferredNetworks(out string) []string {
	var names []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "Preferred networks") {
			continue
		}
		names = append(names, line)
	}
	return names
}

// parseDarwinSummary completes a "not associated" answer of networksetup with
// `ipconfig getsummary`. From macOS 14.4 and 15 on, networksetup can say so
// while Wi-Fi is connected; acting on it would tear down a working link. An
// active Wi-Fi link is connected, and PermissionDenied when macOS hides the
// name.
func parseDarwinSummary(out string, status *LinkStatus) {
	values := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if key, val, ok := strings.Cut(strings.TrimSpace(line), " : "); ok {
			values[key] = strings.TrimSpace(val)
		}
	}
	ssid, named := values["SSID"]
	if !strings.EqualFold(values["LinkStatusActive"], "TRUE") || (!named && !strings.EqualFold(values["InterfaceType"], "WiFi")) {
		return
	}
	if ssid == "" || strings.Contains(strings.ToLower(ssid), "<redacted>") {
		status.PermissionDenied = true
		return
	}
	status.SSID = ssid
	status.Connected = true
}
