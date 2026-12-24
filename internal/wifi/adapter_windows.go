//go:build windows

package wifi

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	windowsBuildOnce   sync.Once
	windowsBuildCached int
)

type windowsAdapter struct{}

func newPlatformAdapter() Adapter { return &windowsAdapter{} }

func (a *windowsAdapter) DetectDevice(ctx context.Context) (string, error) {
	out, err := runCmd(ctx, "netsh", "wlan", "show", "interfaces")
	if err != nil {
		return "", fmt.Errorf("netsh wlan show interfaces: %w", err)
	}
	blocks := parseNetshInterfaces(out)
	for _, block := range blocks {
		if name := block["name"]; name != "" {
			return name, nil
		}
	}
	return "", ErrNoDevice
}

func (a *windowsAdapter) Status(ctx context.Context, device string) (LinkStatus, error) {
	device = strings.TrimSpace(device)
	out, err := runCmd(ctx, "netsh", "wlan", "show", "interfaces")
	if err != nil {
		return LinkStatus{}, fmt.Errorf("netsh wlan show interfaces: %w", err)
	}
	block := selectInterfaceBlock(out, device)
	status := LinkStatus{Device: device, RadioOn: true}
	if status.Device == "" {
		status.Device = block["name"]
	}
	status.SSID = block["ssid"]
	status.BSSID = block["bssid"]
	status.Connected = isConnectedState(block["state"]) && status.SSID != ""
	if dbm, ok := parseRSSI(block["rssi"]); ok {
		status.RSSIDBM = dbm
	} else if pct := parsePercent(block["signal"]); pct >= 0 {
		status.RSSIDBM = ApproxDBMFromPercent(pct)
	}
	status.RadioOn, status.RFKillBlocked = parseRadioStatus(block["radio"])

	if ipv4, ipv6, up, err := InterfaceIPs(status.Device); err == nil {
		status.IPv4 = ipv4
		status.IPv6 = ipv6
		status.InterfaceUp = up
	}
	status.Gateway = defaultGateway(ctx)

	// Windows 11 24H2+ hides SSID/BSSID when location permission is denied.
	// Only flag PermissionDenied when netsh reports the interface is connected
	// yet omits the SSID; a normal disconnected interface has an empty SSID.
	if isLocationPermissionMissing(block["state"], status.SSID, windowsBuild(ctx)) {
		status.PermissionDenied = true
	}
	return status, nil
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

// isConnectedState reports whether a netsh "State"/"Durum" value means connected.
// "disconnected" must not match.
func isConnectedState(state string) bool {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "connected", "bağlı", "bağlandı":
		return true
	}
	return false
}

// parseNetshInterfaces parses localized `netsh wlan show interfaces` output.
// Keys are normalized to English; unknown labels are ignored.
// Multi-line values such as "Radio status" ("Hardware On" / "Software Off")
// are joined with a space.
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

func normalizeNetshKey(key string) string {
	switch {
	case key == "name" || key == "ad":
		return "name"
	case key == "state" || key == "durum":
		return "state"
	case key == "ssid":
		return "ssid"
	case key == "bssid" || key == "ap bssid":
		// Recent Windows builds label the field "AP BSSID".
		return "bssid"
	case key == "rssi":
		return "rssi"
	case key == "signal" || key == "sinyal":
		return "signal"
	case key == "radio status" || key == "radyo durumu":
		return "radio"
	case key == "profile" || key == "profil":
		return "profile"
	default:
		return ""
	}
}

func parsePercent(s string) int {
	s = strings.TrimSpace(strings.TrimSuffix(s, "%"))
	n, err := strconv.Atoi(s)
	if err != nil {
		return -1
	}
	return n
}

func windowsBuild(ctx context.Context) int {
	windowsBuildOnce.Do(func() {
		out, err := runCmd(context.WithoutCancel(ctx), "cmd", "/c", "ver")
		if err == nil {
			windowsBuildCached = parseWindowsBuild(out)
		}
	})
	return windowsBuildCached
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

// parseRadioStatus interprets the localized netsh "Radio status"/"Radyo durumu"
// field. Newer Windows 11 builds (24H2+) omit this field altogether; an empty
// value defaults to radio on and not hardware-blocked.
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

func (a *windowsAdapter) resolveProfileForSSID(ctx context.Context, ssid string) string {
	profiles, err := a.ListSavedProfiles(ctx)
	if err != nil {
		return ssid
	}
	for _, p := range profiles {
		if strings.EqualFold(p.Name, ssid) {
			return p.Name
		}
	}
	for _, p := range profiles {
		out, err := runCmd(ctx, "netsh", "wlan", "show", "profile", ofProfile("name=", p.Name))
		if err != nil {
			continue
		}
		if strings.EqualFold(parseProfileSSID(out), ssid) {
			return p.Name
		}
	}
	return ssid
}

// parseRSSI parses the "Rssi" field (dBm) that newer netsh versions print.
func parseRSSI(s string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n >= 0 || n < -120 {
		return 0, false
	}
	return n, true
}

func (a *windowsAdapter) VisibleSSIDs(ctx context.Context, device string) ([]string, error) {
	out, err := runCmd(ctx, "netsh", "wlan", "show", "networks")
	if err != nil {
		return nil, err
	}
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
	return ssids, nil
}

func (a *windowsAdapter) VisibleNetworks(ctx context.Context, device string) ([]VisibleNetwork, error) {
	out, err := runCmd(ctx, "netsh", "wlan", "show", "networks", "mode=bssid")
	if err != nil {
		return nil, err
	}
	return parseNetshVisibleNetworks(out), nil
}

func (a *windowsAdapter) ListSavedProfiles(ctx context.Context) ([]SavedProfile, error) {
	out, err := runCmd(ctx, "netsh", "wlan", "show", "profiles")
	if err != nil {
		return nil, fmt.Errorf("netsh wlan show profiles: %w", err)
	}
	current := ""
	if status, err := a.Status(ctx, ""); err == nil {
		current = status.SSID
	}
	names := parseNetshProfiles(out)
	profiles := make([]SavedProfile, 0, len(names))
	for _, name := range names {
		profiles = append(profiles, SavedProfile{
			Name:        name,
			SSID:        name,
			Active:      strings.EqualFold(name, current),
			Autoconnect: true,
		})
	}
	return profiles, nil
}

// parseNetshProfiles extracts profile names from localized `netsh wlan show profiles` output.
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

func (a *windowsAdapter) SetProfilePriority(ctx context.Context, ssid string, priority int) error {
	return fmt.Errorf("%w: profile priority is not exposed by netsh", ErrNotSupported)
}

func (a *windowsAdapter) Connect(ctx context.Context, device, ssid string, timeout time.Duration) error {
	iface := device
	if iface == "" {
		if detected, err := a.DetectDevice(ctx); err == nil {
			iface = detected
		}
	}
	profileName := a.resolveProfileForSSID(ctx, ssid)
	args := []any{"wlan", "connect", ofProfile("name=", profileName), ofSSID("ssid=", ssid)}
	if iface != "" {
		args = append(args, ofDevice("interface=", iface))
	}
	if out, err := runCmd(ctx, "netsh", args...); err != nil {
		return fmt.Errorf("connect to %q: %w: %s", ssid, err, tailLine(out))
	}
	// netsh returns before association completes; poll the link.
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if status, err := a.Status(ctx, iface); err == nil && strings.EqualFold(status.SSID, ssid) {
			return nil
		}
		if err := sleepCtx(ctx, time.Second); err != nil {
			return err
		}
	}
	return fmt.Errorf("connect to %q: timed out after %s", ssid, timeout)
}

func (a *windowsAdapter) Disconnect(ctx context.Context, device string) error {
	if _, err := runCmd(ctx, "netsh", "wlan", "disconnect", ofDevice("interface=", device)); err != nil {
		return fmt.Errorf("disconnect %s: %w", device, err)
	}
	return nil
}

func (a *windowsAdapter) ReconnectDevice(ctx context.Context, device string) error {
	if _, err := runCmd(ctx, "netsh", "interface", "set", "interface", ofDevice("name=", device), "admin=enable"); err == nil {
		return nil
	}
	script := fmt.Sprintf("Enable-NetAdapter -Name %s -Confirm:$false", psQuote(device))
	if _, err := runCmdTimeout(ctx, 30*time.Second, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", ofScript("<Enable-NetAdapter>", script, device)); err != nil {
		return fmt.Errorf("enable adapter %s: %w", device, err)
	}
	return nil
}

func (a *windowsAdapter) RenewDHCP(ctx context.Context, device string) error {
	device = strings.TrimSpace(device)
	args := []any{"/renew"}
	if device != "" {
		args = append(args, ofDevice("", device))
	}
	if out, err := runCmdTimeout(ctx, 60*time.Second, "ipconfig", args...); err != nil {
		if device == "" {
			return fmt.Errorf("renew DHCP: %w: %s", err, tailLine(out))
		}
		return fmt.Errorf("renew DHCP on %s: %w: %s", device, err, tailLine(out))
	}
	return nil
}

func (a *windowsAdapter) EnsureRadioOn(ctx context.Context) error {
	_, _ = runCmd(ctx, "netsh", "wlan", "set", "autoconfig", "enabled=yes")
	iface := "Wi-Fi"
	if detected, err := a.DetectDevice(ctx); err == nil && detected != "" {
		iface = detected
	}
	if _, err := runCmd(ctx, "netsh", "interface", "set", "interface", ofDevice("name=", iface), "admin=enable"); err != nil {
		// The friendly name may differ or require elevation; non-fatal here.
		return nil
	}
	return nil
}

func (a *windowsAdapter) CycleRadio(ctx context.Context, device string) error {
	_, _ = runCmd(ctx, "netsh", "interface", "set", "interface", ofDevice("name=", device), "admin=disable")
	if err := sleepCtx(ctx, 2*time.Second); err != nil {
		return err
	}
	if _, err := runCmd(ctx, "netsh", "interface", "set", "interface", ofDevice("name=", device), "admin=enable"); err != nil {
		return fmt.Errorf("enable adapter %s: %w", device, err)
	}
	return sleepCtx(ctx, 2*time.Second)
}

func (a *windowsAdapter) DisablePowerSave(ctx context.Context, device, ssid string) error {
	script := fmt.Sprintf(
		"$props = Get-NetAdapterAdvancedProperty -Name %s -ErrorAction Stop | Where-Object { $_.RegistryKeyword -in @('*PowerSavingMode','PowerSavingMode','MIMOPowerSaveMode','*MIMOPowerSaveMode') }; "+
			"if (-not $props) { Write-Output 'WIFISENTINEL_NO_PROP'; exit 0 }; "+
			"foreach ($p in $props) { Set-NetAdapterAdvancedProperty -Name %s -RegistryKeyword $p.RegistryKeyword -RegistryValue 0 -NoRestart -ErrorAction Stop }",
		psQuote(device), psQuote(device),
	)
	out, err := runCmdTimeout(ctx, 30*time.Second, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", ofScript("<turn off power saving>", script, device))
	if err != nil {
		return fmt.Errorf("disable power save on %s: %w", device, err)
	}
	if strings.Contains(out, "WIFISENTINEL_NO_PROP") {
		return fmt.Errorf("%w: no power-saving RegistryKeyword on %s", ErrNotSupported, device)
	}
	return nil
}

func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}
