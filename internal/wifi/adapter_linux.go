//go:build linux

package wifi

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

type linuxAdapter struct {
	renewals atomic.Uint32
}

func newPlatformAdapter() Adapter { return &linuxAdapter{} }

func (a *linuxAdapter) DetectDevice(ctx context.Context) (string, error) {
	out, err := runCmd(ctx, "nmcli", "-t", "-f", "DEVICE,TYPE,STATE", "device", "status")
	if err == nil {
		fallback := ""
		for _, line := range strings.Split(out, "\n") {
			fields := splitTerse(line)
			if len(fields) < 3 || fields[1] != "wifi" {
				continue
			}
			if fallback == "" {
				fallback = fields[0]
			}
			if strings.HasPrefix(fields[2], "connected") {
				return fields[0], nil
			}
		}
		if fallback != "" {
			return fallback, nil
		}
	}

	entries, readErr := os.ReadDir("/sys/class/net")
	if readErr == nil {
		for _, entry := range entries {
			if _, statErr := os.Stat(filepath.Join("/sys/class/net", entry.Name(), "wireless")); statErr == nil {
				return entry.Name(), nil
			}
		}
	}
	return "", ErrNoDevice
}

func (a *linuxAdapter) Status(ctx context.Context, device string) (LinkStatus, error) {
	if device == "" {
		var err error
		device, err = a.DetectDevice(ctx)
		if err != nil {
			return LinkStatus{}, err
		}
	}

	status := LinkStatus{Device: device, RadioOn: true}
	if ipv4, ipv6, up, err := InterfaceIPs(device); err == nil {
		status.IPv4 = ipv4
		status.IPv6 = ipv6
		status.InterfaceUp = up
	}
	status.Gateway = defaultGateway(device)
	status.RFKillBlocked = rfkillBlocked()
	if radio, err := runCmd(ctx, "nmcli", "-t", "radio", "wifi"); err == nil {
		status.RadioOn = strings.TrimSpace(radio) == "enabled"
	} else {
		status.RadioOn = !status.RFKillBlocked
	}

	// Prefer iw for SSID, BSSID and real dBm.
	if out, err := runCmd(ctx, "iw", "dev", ofDevice("", device), "link"); err == nil {
		parseIWLink(out, &status)
	}

	// Fall back to nmcli when iw is unavailable or the link is hidden. While
	// NetworkManager is still connecting there is no link yet, and the profile
	// name is not always the SSID.
	linked := false
	if status.SSID == "" {
		if nm, err := nmDeviceState(ctx, device); err == nil && nm.code >= nmStateIPConfig {
			linked = true
			if nm.connection != "" {
				if ssid, err := runCmd(ctx, "nmcli", "-g", "802-11-wireless.ssid", "connection", "show", ofProfile("", nm.connection)); err == nil {
					status.SSID = terseValue(ssid)
				}
			}
		}
	}
	if status.SSID == "" && linked {
		if out, err := runCmd(ctx, "nmcli", "-t", "-f", "ACTIVE,SSID,SIGNAL", "device", "wifi", "list", "ifname", ofDevice("", device)); err == nil {
			for _, line := range strings.Split(out, "\n") {
				fields := splitTerse(line)
				if len(fields) < 3 || fields[0] != "yes" {
					continue
				}
				status.SSID = fields[1]
				if status.RSSIDBM == 0 {
					if pct, err := strconv.Atoi(fields[2]); err == nil {
						status.RSSIDBM = ApproxDBMFromPercent(pct)
					}
				}
			}
		}
	}

	if out, err := runCmd(ctx, "nmcli", "-t", "-f", "GENERAL.METERED", "device", "show", ofDevice("", device)); err == nil {
		status.Metered = strings.Contains(strings.ToLower(out), "yes")
	}

	if status.SSID != "" {
		status.Connected = true
	}
	if status.RFKillBlocked {
		status.RadioOn = false
	}
	return status, nil
}

// NetworkManager device states used here. From IP configuration on, the Wi-Fi
// link itself exists.
const (
	nmStatePrepare      = 40
	nmStateIPConfig     = 70
	nmStateActivated    = 100
	nmStateDeactivating = 110 // also failed (120)
)

type nmState struct {
	code       int
	connection string // profile name, "" when none
}

func nmDeviceState(ctx context.Context, device string) (nmState, error) {
	out, err := runCmd(ctx, "nmcli", "-t", "-f", "GENERAL.STATE,GENERAL.CONNECTION", "device", "show", ofDevice("", device))
	if err != nil {
		return nmState{}, err
	}
	return parseNMState(out), nil
}

func parseNMState(out string) nmState {
	var st nmState
	for _, line := range strings.Split(out, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok {
			continue
		}
		value = terseValue(value)
		switch key {
		case "GENERAL.STATE": // "100 (connected)"
			number, _, _ := strings.Cut(value, " ")
			st.code, _ = strconv.Atoi(number)
		case "GENERAL.CONNECTION":
			if value != "--" {
				st.connection = value
			}
		}
	}
	if st.code >= nmStateDeactivating {
		st.code = 0
	}
	return st
}

func parseIWLink(out string, status *LinkStatus) {
	if strings.Contains(strings.ToLower(out), "not connected") {
		return
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "Connected to "):
			status.BSSID, _, _ = strings.Cut(strings.TrimPrefix(line, "Connected to "), " ")
			status.Connected = true
		case strings.HasPrefix(line, "SSID: "):
			status.SSID = unescapeIW(strings.TrimPrefix(line, "SSID: "))
		case strings.HasPrefix(line, "signal: "):
			value := strings.TrimSuffix(strings.TrimSpace(strings.TrimPrefix(line, "signal: ")), " dBm")
			if dbm, err := strconv.Atoi(value); err == nil {
				status.RSSIDBM = dbm
			}
		}
	}
}

// unescapeIW decodes the \xNN escapes iw prints for every byte that is not
// printable ASCII, for a backslash and for a space at either end of the name.
func unescapeIW(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if strings.HasPrefix(s[i:], `\x`) && i+4 <= len(s) {
			if n, err := strconv.ParseUint(s[i+2:i+4], 16, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func rfkillBlocked() bool {
	entries, err := filepath.Glob("/sys/class/rfkill/rfkill*")
	if err != nil {
		return false
	}
	for _, dir := range entries {
		typ, _ := os.ReadFile(filepath.Join(dir, "type"))
		if !strings.Contains(strings.ToLower(string(typ)), "wlan") {
			continue
		}
		soft, _ := os.ReadFile(filepath.Join(dir, "soft"))
		hard, _ := os.ReadFile(filepath.Join(dir, "hard"))
		if strings.TrimSpace(string(soft)) == "1" || strings.TrimSpace(string(hard)) == "1" {
			return true
		}
	}
	return false
}

func (a *linuxAdapter) VisibleSSIDs(ctx context.Context, device string) ([]string, error) {
	out, err := runCmd(ctx, "nmcli", "-t", "-f", "SSID", "device", "wifi", "list")
	if err != nil {
		return nil, err
	}
	ssids := []string{} // not nil: an empty scan is a known result
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		ssid := terseValue(line)
		if ssid == "" || seen[strings.ToLower(ssid)] {
			continue
		}
		seen[strings.ToLower(ssid)] = true
		ssids = append(ssids, ssid)
	}
	return ssids, nil
}

func (a *linuxAdapter) VisibleNetworks(ctx context.Context, device string) ([]VisibleNetwork, error) {
	out, err := runCmd(ctx, "nmcli", "-t", "-f", "SSID,SIGNAL", "device", "wifi", "list")
	if err != nil {
		return nil, err
	}
	return parseNMCLIVisibleNetworks(out), nil
}

func (a *linuxAdapter) ListSavedProfiles(ctx context.Context) ([]SavedProfile, error) {
	out, err := runCmd(ctx, "nmcli", "-t", "-f", "NAME,TYPE,UUID", "connection", "show")
	if err != nil {
		return nil, fmt.Errorf("nmcli connection show: %w", err)
	}
	activeNames := map[string]bool{}
	if active, err := runCmd(ctx, "nmcli", "-t", "-f", "UUID", "connection", "show", "--active"); err == nil {
		for _, line := range strings.Split(active, "\n") {
			fields := splitTerse(line)
			if len(fields) > 0 && fields[0] != "" {
				activeNames[fields[0]] = true
			}
		}
	}

	var profiles []SavedProfile
	for _, line := range strings.Split(out, "\n") {
		fields := splitTerse(line)
		if len(fields) < 2 {
			continue
		}
		name, typ := fields[0], fields[1]
		// Names repeat, UUIDs do not; nmcli accepts either here.
		id := name
		if len(fields) > 2 && fields[2] != "" {
			id = fields[2]
		}
		if typ != "802-11-wireless" && typ != "wifi" {
			continue
		}
		profile := SavedProfile{Name: name, SSID: name, Active: activeNames[id], Autoconnect: true}
		if ssid, err := runCmd(ctx, "nmcli", "-g", "802-11-wireless.ssid", "connection", "show", ofProfile("", id)); err == nil {
			if v := terseValue(ssid); v != "" {
				profile.SSID = v
			}
		}
		if v, err := runCmd(ctx, "nmcli", "-g", "connection.autoconnect-priority", "connection", "show", ofProfile("", id)); err == nil {
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
				profile.Priority = n
			}
		}
		if v, err := runCmd(ctx, "nmcli", "-g", "connection.autoconnect", "connection", "show", ofProfile("", id)); err == nil {
			profile.Autoconnect = strings.EqualFold(strings.TrimSpace(v), "yes")
		}
		if v, err := runCmd(ctx, "nmcli", "-g", "connection.metered", "connection", "show", ofProfile("", id)); err == nil {
			profile.Metered = strings.EqualFold(strings.TrimSpace(v), "yes")
		}
		profiles = append(profiles, profile)
	}
	return profiles, nil
}

// profileUUIDs returns every saved Wi-Fi profile of the network. Profiles are
// addressed by UUID: names repeat, also between wired and Wi-Fi connections.
// Everything is read first, so that a read failure changes nothing.
func (a *linuxAdapter) profileUUIDs(ctx context.Context, ssid string) ([]string, error) {
	out, err := runCmd(ctx, "nmcli", "-t", "-f", "UUID,TYPE", "connection", "show")
	if err != nil {
		return nil, fmt.Errorf("nmcli connection show: %w", err)
	}
	var matches []string
	for _, line := range strings.Split(out, "\n") {
		fields := splitTerse(line)
		if len(fields) < 2 || (fields[1] != "802-11-wireless" && fields[1] != "wifi") {
			continue
		}
		name, err := runCmd(ctx, "nmcli", "-g", "802-11-wireless.ssid", "connection", "show", "uuid", ofProfile("", fields[0]))
		if err != nil {
			return nil, fmt.Errorf("read saved profile: %w", err)
		}
		// Exact: case and spaces at either end are part of an SSID.
		if strings.Join(splitTerse(strings.TrimRight(name, "\r\n")), ":") == ssid {
			matches = append(matches, fields[0])
		}
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("%w: %q", ErrProfileNotFound, ssid)
	}
	return matches, nil
}

// SetProfilePriority changes every saved profile of the network.
func (a *linuxAdapter) SetProfilePriority(ctx context.Context, ssid string, priority int) error {
	matches, err := a.profileUUIDs(ctx, ssid)
	if err != nil {
		return err
	}
	for done, uuid := range matches {
		if out, err := runCmd(ctx, "nmcli", "connection", "modify", "uuid", ofProfile("", uuid), "connection.autoconnect-priority", strconv.Itoa(priority)); err != nil {
			return fmt.Errorf("set priority for %q (%d of %d saved profiles changed): %w: %s", ssid, done, len(matches), err, tailLine(out))
		}
	}
	return nil
}

// SetProfileAutoconnect changes every saved profile of the network, since one
// left on would still join it.
func (a *linuxAdapter) SetProfileAutoconnect(ctx context.Context, ssid string, on bool) error {
	matches, err := a.profileUUIDs(ctx, ssid)
	if err != nil {
		return err
	}
	for done, uuid := range matches {
		args := []any{"connection", "modify", "uuid", ofProfile("", uuid), "connection.autoconnect"}
		if on {
			args = append(args, "yes")
		} else {
			args = append(args, "no")
		}
		if out, err := runCmd(ctx, "nmcli", args...); err != nil {
			return fmt.Errorf("set auto-connect for %q (%d of %d saved profiles changed): %w: %s", ssid, done, len(matches), err, tailLine(out))
		}
	}
	return nil
}

func (a *linuxAdapter) Connect(ctx context.Context, device, ssid string, timeout time.Duration) error {
	wait := strconv.Itoa(int(timeout.Seconds()))
	if wait == "0" {
		wait = "45"
	}
	if out, err := runCmdTimeout(ctx, timeout+10*time.Second, "nmcli", "--wait", wait, "device", "wifi", "connect", ofSSID("", ssid), "ifname", ofDevice("", device)); err == nil {
		return nil
	} else {
		// Try an existing saved profile before giving up.
		if _, upErr := runCmdTimeout(ctx, timeout+5*time.Second, "nmcli", "--wait", wait, "connection", "up", "id", ofSSID("", ssid)); upErr == nil {
			return nil
		}
		return fmt.Errorf("connect to %q: %w: %s", ssid, err, tailLine(out))
	}
}

func (a *linuxAdapter) Disconnect(ctx context.Context, device string) error {
	if _, err := runCmd(ctx, "nmcli", "device", "disconnect", ofDevice("", device)); err != nil {
		return fmt.Errorf("disconnect %s: %w", device, err)
	}
	return nil
}

func (a *linuxAdapter) ReconnectDevice(ctx context.Context, device string) error {
	if _, err := runCmd(ctx, "nmcli", "device", "connect", ofDevice("", device)); err != nil {
		return fmt.Errorf("manage device %s: %w", device, err)
	}
	return nil
}

// RenewDHCP asks for a new lease without dropping the link. A plain "device
// reapply" changes nothing and sends no DHCP request; changing the runtime
// DHCP timeout makes NetworkManager restart DHCP. The saved profile is not
// touched.
func (a *linuxAdapter) RenewDHCP(ctx context.Context, device string) error {
	nm, err := nmDeviceState(ctx, device)
	if err != nil {
		return fmt.Errorf("renew DHCP on %s: %w", device, err)
	}
	if nm.code >= nmStatePrepare && nm.code < nmStateActivated {
		return nil // NetworkManager is already asking; restarting would only delay it
	}
	if nm.connection == "" {
		return fmt.Errorf("renew DHCP on %s: no active connection", device)
	}
	// The value must differ from the last one, also after a program restart.
	a.renewals.CompareAndSwap(0, uint32(time.Now().Unix()%10)+1)
	timeout := 45 + a.renewals.Add(1)%10
	if _, err := runCmd(ctx, "nmcli", "device", "modify", ofDevice("", device), "ipv4.dhcp-timeout", strconv.Itoa(int(timeout))); err == nil {
		return nil
	}
	if _, err := runCmd(ctx, "nmcli", "connection", "up", "id", ofProfile("", nm.connection)); err != nil {
		return fmt.Errorf("renew DHCP on %s: %w", device, err)
	}
	return nil
}

func (a *linuxAdapter) EnsureRadioOn(ctx context.Context) error {
	if _, err := runCmd(ctx, "nmcli", "radio", "wifi", "on"); err != nil {
		return fmt.Errorf("enable radio: %w", err)
	}
	return nil
}

func (a *linuxAdapter) CycleRadio(ctx context.Context, device string) error {
	if _, err := runCmd(ctx, "nmcli", "radio", "wifi", "off"); err != nil {
		return fmt.Errorf("disable radio: %w", err)
	}
	if err := sleepCtx(ctx, 2*time.Second); err != nil {
		return err
	}
	if _, err := runCmd(ctx, "nmcli", "radio", "wifi", "on"); err != nil {
		return fmt.Errorf("enable radio: %w", err)
	}
	if err := sleepCtx(ctx, 2*time.Second); err != nil {
		return err
	}
	_, _ = runCmd(ctx, "nmcli", "device", "connect", ofDevice("", device))
	return nil
}

func (a *linuxAdapter) DisablePowerSave(ctx context.Context, device, ssid string) error {
	if _, err := runCmd(ctx, "iw", "dev", ofDevice("", device), "set", "power_save", "off"); err == nil {
		return nil
	}
	nm, err := nmDeviceState(ctx, device)
	if err != nil {
		return fmt.Errorf("disable power save on %s: %w", device, err)
	}
	name := nm.connection
	if name == "" {
		return fmt.Errorf("disable power save on %s: no active connection", device)
	}
	// Do not write the saved profile again on every start. NetworkManager
	// cannot reapply this value to an active link: it takes effect on the next
	// connection.
	if out, err := runCmd(ctx, "nmcli", "-g", "802-11-wireless.powersave", "connection", "show", ofProfile("", name)); err == nil && powerSaveOff(out) {
		return nil
	}
	if _, err := runCmd(ctx, "nmcli", "connection", "modify", ofProfile("", name), "802-11-wireless.powersave", "2"); err != nil {
		return fmt.Errorf("disable power save on %s: %w", device, err)
	}
	return nil
}

// powerSaveOff reads the profile value: nmcli prints "disable" or "2".
func powerSaveOff(out string) bool {
	v, _, _ := strings.Cut(strings.TrimSpace(out), " ")
	return v == "disable" || v == "2"
}
