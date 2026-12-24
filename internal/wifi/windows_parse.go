package wifi

import (
	"strconv"
	"strings"
)

// netshConnState is the three-way classification of a netsh interface state.
type netshConnState int

const (
	connStateUnknown netshConnState = iota
	connStateConnected
	connStateDisconnected
)

// classifyNetshState classifies a netsh "State"/"Durum" value into connected,
// disconnected, or unknown (for unrecognized locales or omitted state).
// Only verified English and Turkish values are matched (exact match only).
func classifyNetshState(state string) netshConnState {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "connected", "bağlı", "bağlandı":
		return connStateConnected
	case "disconnected", "disconnecting", "associating", "authenticating",
		"bağlantı kesildi", "bağlı değil", "bağlantı kesiliyor",
		"ilişkilendiriliyor", "kimlik doğrulanıyor":
		return connStateDisconnected
	default:
		return connStateUnknown
	}
}

// isConnectedState reports whether a verified netsh "State"/"Durum" value
// means connected (English and Turkish, verified on Windows 11).
// Exact-match only so "disconnected" or "bağlı değil" never match.
func isConnectedState(state string) bool {
	return classifyNetshState(state) == connStateConnected
}

// parseNetshInterfaceStatus parses `netsh wlan show interfaces` output into a
// LinkStatus (excluding OS IP/gateway lookups).
//
// Fail-safe on unknown locales:
//   - Known connected -> Connected = SSID != ""
//   - Known disconnected -> Connected = false
//   - Unknown state with non-empty SSID -> Connected = true (fail-safe)
//   - Unknown state with empty SSID on non-empty key/value output ->
//     Connected = false and L2Link = L2LinkUnknownLocale so state/flow skips
//     recovery instead of tearing down an unreadable interface.
func parseNetshInterfaceStatus(out, device string, build int) LinkStatus {
	device = strings.TrimSpace(device)
	block := selectInterfaceBlock(out, device)
	status := LinkStatus{Device: device, RadioOn: true}
	if status.Device == "" {
		status.Device = block["name"]
	}
	status.SSID = block["ssid"]
	status.BSSID = block["bssid"]

	switch classifyNetshState(block["state"]) {
	case connStateConnected:
		status.Connected = status.SSID != ""
	case connStateDisconnected:
		status.Connected = false
	case connStateUnknown:
		if status.SSID != "" {
			status.Connected = true
		} else if isUnknownLocaleOutput(out, block) {
			status.Connected = false
			status.L2Link = L2LinkUnknownLocale
		}
	}

	if dbm, ok := parseRSSI(block["rssi"]); ok {
		status.RSSIDBM = dbm
	} else if pct := parsePercent(block["signal"]); pct >= 0 {
		status.RSSIDBM = ApproxDBMFromPercent(pct)
	}
	status.RadioOn, status.RFKillBlocked = parseRadioStatus(block["radio"])

	// Windows 11 24H2+ hides SSID/BSSID when location permission is denied.
	// Only flag PermissionDenied when netsh reports the interface is connected
	// yet omits the SSID; a normal disconnected interface has an empty SSID.
	if isLocationPermissionMissing(block["state"], status.SSID, build) {
		status.PermissionDenied = true
	}
	return status
}

func isUnknownLocaleOutput(out string, block map[string]string) bool {
	if strings.TrimSpace(block["state"]) != "" {
		return true
	}
	for _, b := range parseNetshInterfaces(out) {
		if classifyNetshState(b["state"]) != connStateUnknown {
			return false
		}
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if strings.TrimSpace(key) != "" && strings.TrimSpace(val) != "" {
			return true
		}
	}
	return false
}

func selectInterfaceBlock(out, device string) map[string]string {
	device = strings.TrimSpace(device)
	if device == "" {
		return firstInterfaceBlock(out)
	}
	for _, block := range parseNetshInterfaces(out) {
		if strings.EqualFold(block["name"], device) {
			return block
		}
	}
	return map[string]string{}
}

func firstInterfaceBlock(out string) map[string]string {
	blocks := parseNetshInterfaces(out)
	if len(blocks) == 0 {
		return map[string]string{}
	}
	for _, block := range blocks {
		if block["ssid"] != "" || isConnectedState(block["state"]) {
			return block
		}
	}
	return blocks[0]
}

// parseNetshInterfaces parses localized `netsh wlan show interfaces` output
// (verified English and Turkish keys; universal SSID/BSSID/RSSI keys also work
// on other locales). Keys are normalized to English; unknown labels are
// ignored. Multi-line values such as "Radio status" ("Hardware On" /
// "Software Off") are joined with a space.
func parseNetshInterfaces(out string) []map[string]string {
	var blocks []map[string]string
	current := map[string]string{}
	lastKey := ""
	flush := func() {
		if len(current) > 0 {
			blocks = append(blocks, current)
			current = map[string]string{}
		}
		lastKey = ""
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			lastKey = ""
			continue
		}
		if !strings.Contains(line, ":") {
			if lastKey == "radio" {
				current["radio"] = strings.TrimSpace(current["radio"] + " " + line)
			}
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		key := strings.ToLower(strings.TrimSpace(parts[0]))
		value := strings.TrimSpace(parts[1])
		normalized := normalizeNetshKey(key)
		if normalized == "" {
			lastKey = ""
			continue
		}
		if normalized == "name" && current["name"] != "" {
			flush()
		}
		current[normalized] = value
		lastKey = normalized
	}
	flush()
	return blocks
}

// normalizeNetshKey maps verified English and Turkish netsh wlan field labels
// to canonical English keys. Unknown labels return "".
func normalizeNetshKey(key string) string {
	switch key {
	case "name", "ad":
		return "name"
	case "state", "durum":
		return "state"
	case "ssid":
		return "ssid"
	case "bssid", "ap bssid":
		// Recent Windows builds label the field "AP BSSID".
		return "bssid"
	case "rssi":
		return "rssi"
	case "signal", "sinyal":
		return "signal"
	case "radio status", "radyo durumu":
		return "radio"
	case "profile", "profil":
		return "profile"
	default:
		return ""
	}
}

func parsePercent(s string) int {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "%")
	s = strings.TrimSuffix(s, "%")
	n, err := strconv.Atoi(s)
	if err != nil {
		return -1
	}
	return n
}

func isLocationPermissionMissing(state, ssid string, build int) bool {
	return isConnectedState(state) && strings.TrimSpace(ssid) == "" && build >= 26100
}

// parseWindowsBuild extracts the build number (third component) from `ver`
// output such as "Microsoft Windows [Version 10.0.26100.1742]" -> 26100.
// The last component is the revision (UBR), not the build.
func parseWindowsBuild(out string) int {
	open := strings.LastIndex(out, "[")
	if open < 0 {
		return 0
	}
	rest := out[open+1:]
	if end := strings.Index(rest, "]"); end >= 0 {
		rest = rest[:end]
	}
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return 0
	}
	parts := strings.Split(fields[len(fields)-1], ".")
	if len(parts) < 3 {
		return 0
	}
	n, err := strconv.Atoi(parts[2])
	if err != nil {
		return 0
	}
	return n
}

// parseRadioStatus interprets the verified English/Turkish netsh "Radio status"/
// "Radyo durumu" field. Newer Windows 11 builds (24H2+) omit this field
// altogether, and unknown-locale values are unrecognized; both default
// fail-safe to radio on and not hardware-blocked.
func parseRadioStatus(radio string) (radioOn, rfkillBlocked bool) {
	r := strings.ToLower(strings.TrimSpace(radio))
	if r == "" {
		return true, false
	}
	hwOff := strings.Contains(r, "hardware off") || strings.Contains(r, "donanım kapalı")
	swOff := strings.Contains(r, "software off") || strings.Contains(r, "yazılım kapalı")
	if hwOff {
		return false, true
	}
	if swOff {
		return false, false
	}
	return true, false
}

// parseProfileSSID extracts the SSID from `netsh wlan show profile name=...`
// output (English "SSID name" or Turkish "SSID adı").
func parseProfileSSID(out string) string {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if !strings.Contains(line, ":") {
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		key := strings.ToLower(strings.TrimSpace(parts[0]))
		if key != "ssid name" && key != "ssid adı" {
			continue
		}
		val := strings.TrimSpace(parts[1])
		val = strings.Trim(val, "\"")
		if val != "" {
			return val
		}
	}
	return ""
}

// parseRSSI parses the "Rssi" field (dBm) that newer netsh versions print.
func parseRSSI(s string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n >= 0 || n < -120 {
		return 0, false
	}
	return n, true
}

// parseNetshVisibleSSIDs extracts unique non-empty SSIDs from
// `netsh wlan show networks` output.
func parseNetshVisibleSSIDs(out string) []string {
	ssids := []string{} // not nil: an empty scan is a known result
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(strings.ToLower(line), "ssid") {
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		name := strings.TrimSpace(parts[1])
		if name == "" || seen[strings.ToLower(name)] {
			continue
		}
		seen[strings.ToLower(name)] = true
		ssids = append(ssids, name)
	}
	return ssids
}

// parseNetshProfiles extracts profile names from localized
// `netsh wlan show profiles` output (English and Turkish).
func parseNetshProfiles(out string) []string {
	seen := map[string]bool{}
	var names []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if !strings.Contains(line, ":") {
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		key := strings.ToLower(strings.TrimSpace(parts[0]))
		if !isNetshProfileKey(key) {
			continue
		}
		name := strings.TrimSpace(parts[1])
		if name == "" || isEmptyNetshValue(name) {
			continue
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	return names
}

func isNetshProfileKey(key string) bool {
	if strings.HasPrefix(key, "profiles on ") || strings.Contains(key, "arabirimindeki profiller") {
		return false
	}
	return strings.Contains(key, "profile") || strings.Contains(key, "profil")
}

func isEmptyNetshValue(val string) bool {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "<none>", "none", "<yok>", "yok":
		return true
	}
	return false
}
