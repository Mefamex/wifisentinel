package wifi

import (
	"context"
	"strconv"
	"strings"
)

// VisibleNetwork is a Wi-Fi network observed in a scan, with its strongest
// known signal strength in dBm (0 when unknown).
type VisibleNetwork struct {
	SSID    string `json:"ssid"`
	RSSIDBM int    `json:"rssi_dbm"`
}

// VisibleSignalScanner is implemented by adapters that can report signal
// strength alongside visible SSIDs. Empty slice = none in range, nil = unknown.
type VisibleSignalScanner interface {
	VisibleNetworks(ctx context.Context, device string) ([]VisibleNetwork, error)
}

// strongerRSSI reports whether candidate is a stronger known RSSI than current.
// Known values are negative dBm; 0 (or positive) means unknown.
func strongerRSSI(candidate, current int) bool {
	if candidate >= 0 {
		return false
	}
	if current >= 0 {
		return true
	}
	return candidate > current
}

// parseSignalPercent parses a 0..100 percentage string such as "87", "87%", or "%87".
// Returns -1 when the value is missing or out of range.
func parseSignalPercent(s string) int {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "%")
	s = strings.TrimSuffix(s, "%")
	s = strings.TrimSpace(s)
	if s == "" {
		return -1
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || n > 100 {
		return -1
	}
	return n
}

// parseNMCLIVisibleNetworks parses `nmcli -t -f SSID,SIGNAL device wifi list`.
// Escaped colons (`\:`) inside SSIDs are decoded, 0..100 percentages are
// converted via ApproxDBMFromPercent, and duplicate SSIDs are merged
// case-insensitively keeping the strongest known RSSI.
func parseNMCLIVisibleNetworks(out string) []VisibleNetwork {
	nets := []VisibleNetwork{} // non-nil: an empty scan is a known result
	index := map[string]int{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := splitTerse(line)
		if len(fields) < 2 {
			continue
		}
		ssid := strings.TrimSpace(strings.Join(fields[:len(fields)-1], ":"))
		if ssid == "" {
			continue
		}
		rssi := 0
		if pct := parseSignalPercent(fields[len(fields)-1]); pct >= 0 {
			rssi = ApproxDBMFromPercent(pct)
		}
		key := strings.ToLower(ssid)
		if idx, exists := index[key]; exists {
			if strongerRSSI(rssi, nets[idx].RSSIDBM) {
				nets[idx].RSSIDBM = rssi
			}
			continue
		}
		index[key] = len(nets)
		nets = append(nets, VisibleNetwork{SSID: ssid, RSSIDBM: rssi})
	}
	return nets
}

// parseNetshVisibleNetworks parses `netsh wlan show networks mode=bssid`.
// Supports verified English ("Signal: 87%") and Turkish ("Sinyal: %87") output
// via normalizeNetshKey, keeping the strongest known RSSI per SSID
// (case-insensitive) and 0 when unknown.
func parseNetshVisibleNetworks(out string) []VisibleNetwork {
	nets := []VisibleNetwork{} // non-nil: an empty scan is a known result
	index := map[string]int{}
	currentKey := ""
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || !strings.Contains(line, ":") {
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		key := strings.ToLower(strings.TrimSpace(parts[0]))
		val := strings.TrimSpace(parts[1])
		switch {
		case strings.HasPrefix(key, "ssid"):
			if val == "" {
				currentKey = ""
				continue
			}
			currentKey = strings.ToLower(val)
			if _, exists := index[currentKey]; !exists {
				index[currentKey] = len(nets)
				nets = append(nets, VisibleNetwork{SSID: val})
			}
		case normalizeNetshKey(key) == "signal":
			if currentKey == "" {
				continue
			}
			if pct := parseSignalPercent(val); pct >= 0 {
				rssi := ApproxDBMFromPercent(pct)
				idx := index[currentKey]
				if strongerRSSI(rssi, nets[idx].RSSIDBM) {
					nets[idx].RSSIDBM = rssi
				}
			}
		}
	}
	return nets
}
