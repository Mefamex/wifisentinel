//go:build linux

package wifi

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type linuxAdapter struct{}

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
	if ip, up, err := InterfaceIPv4(device); err == nil {
		status.IPv4 = ip
		status.InterfaceUp = up
	}
	status.Gateway = defaultGateway()
	status.RFKillBlocked = rfkillBlocked()
	if radio, err := runCmd(ctx, "nmcli", "-t", "radio", "wifi"); err == nil {
		status.RadioOn = strings.TrimSpace(radio) == "enabled"
	} else {
		status.RadioOn = !status.RFKillBlocked
	}

	// Prefer iw for SSID, BSSID and real dBm.
	if out, err := runCmd(ctx, "iw", "dev", device, "link"); err == nil {
		parseIWLink(out, &status)
	}

	// Fall back to nmcli when iw is unavailable or the link is hidden.
	if status.SSID == "" {
		if conn, err := runCmd(ctx, "nmcli", "-t", "-f", "GENERAL.CONNECTION", "device", "show", device); err == nil {
			name := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(conn), "GENERAL.CONNECTION:"))
			if name != "" && name != "--" {
				status.SSID = name
			}
		}
	}
	if status.SSID == "" {
		if out, err := runCmd(ctx, "nmcli", "-t", "-f", "ACTIVE,SSID,SIGNAL", "device", "wifi", "list", "ifname", device); err == nil {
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

	if out, err := runCmd(ctx, "nmcli", "-t", "-f", "GENERAL.METERED", "device", "show", device); err == nil {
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

func parseIWLink(out string, status *LinkStatus) {
	if strings.Contains(strings.ToLower(out), "not connected") {
		return
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "Connected to "):
			status.BSSID = strings.TrimSpace(strings.TrimPrefix(line, "Connected to "))
			status.Connected = true
		case strings.HasPrefix(line, "SSID: "):
			status.SSID = strings.TrimSpace(strings.TrimPrefix(line, "SSID: "))
		case strings.HasPrefix(line, "signal: "):
			value := strings.TrimSuffix(strings.TrimSpace(strings.TrimPrefix(line, "signal: ")), " dBm")
			if dbm, err := strconv.Atoi(value); err == nil {
				status.RSSIDBM = dbm
			}
		}
	}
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
	var ssids []string
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		ssid := strings.TrimSpace(line)
		if ssid == "" || seen[strings.ToLower(ssid)] {
			continue
		}
		seen[strings.ToLower(ssid)] = true
		ssids = append(ssids, ssid)
	}
	return ssids, nil
}

func (a *linuxAdapter) ListSavedProfiles(ctx context.Context) ([]SavedProfile, error) {
	out, err := runCmd(ctx, "nmcli", "-t", "-f", "NAME,TYPE", "connection", "show")
	if err != nil {
		return nil, fmt.Errorf("nmcli connection show: %w", err)
	}
	activeNames := map[string]bool{}
	if active, err := runCmd(ctx, "nmcli", "-t", "-f", "NAME", "connection", "show", "--active"); err == nil {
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
		if typ != "802-11-wireless" && typ != "wifi" {
			continue
		}
		profile := SavedProfile{Name: name, SSID: name, Active: activeNames[name], Autoconnect: true}
		if ssid, err := runCmd(ctx, "nmcli", "-g", "802-11-wireless.ssid", "connection", "show", name); err == nil {
			if v := strings.TrimSpace(ssid); v != "" {
				profile.SSID = v
			}
		}
		if v, err := runCmd(ctx, "nmcli", "-g", "connection.autoconnect-priority", "connection", "show", name); err == nil {
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
				profile.Priority = n
			}
		}
		if v, err := runCmd(ctx, "nmcli", "-g", "connection.autoconnect", "connection", "show", name); err == nil {
			profile.Autoconnect = strings.EqualFold(strings.TrimSpace(v), "yes")
		}
		if v, err := runCmd(ctx, "nmcli", "-g", "connection.metered", "connection", "show", name); err == nil {
			profile.Metered = strings.EqualFold(strings.TrimSpace(v), "yes")
		}
		profiles = append(profiles, profile)
	}
	return profiles, nil
}

func (a *linuxAdapter) SetProfilePriority(ctx context.Context, ssid string, priority int) error {
	name := ssid
	if profiles, err := a.ListSavedProfiles(ctx); err == nil {
		for _, p := range profiles {
			if strings.EqualFold(p.SSID, ssid) {
				name = p.Name
				break
			}
		}
	}
	if _, err := runCmd(ctx, "nmcli", "connection", "modify", name, "connection.autoconnect-priority", strconv.Itoa(priority)); err != nil {
		return fmt.Errorf("set priority for %q: %w", ssid, err)
	}
	return nil
}

func (a *linuxAdapter) Connect(ctx context.Context, device, ssid string, timeout time.Duration) error {
	wait := strconv.Itoa(int(timeout.Seconds()))
	if wait == "0" {
		wait = "45"
	}
	if out, err := runCmdTimeout(ctx, timeout+10*time.Second, "nmcli", "--wait", wait, "device", "wifi", "connect", ssid, "ifname", device); err == nil {
		return nil
	} else {
		// Try an existing saved profile before giving up.
		if _, upErr := runCmdTimeout(ctx, timeout+5*time.Second, "nmcli", "--wait", wait, "connection", "up", "id", ssid); upErr == nil {
			return nil
		}
		return fmt.Errorf("connect to %q: %w: %s", ssid, err, tailLine(out))
	}
}

func (a *linuxAdapter) Disconnect(ctx context.Context, device string) error {
	if _, err := runCmd(ctx, "nmcli", "device", "disconnect", device); err != nil {
		return fmt.Errorf("disconnect %s: %w", device, err)
	}
	return nil
}

func (a *linuxAdapter) ReconnectDevice(ctx context.Context, device string) error {
	if _, err := runCmd(ctx, "nmcli", "device", "connect", device); err != nil {
		return fmt.Errorf("manage device %s: %w", device, err)
	}
	return nil
}

func (a *linuxAdapter) RenewDHCP(ctx context.Context, device string) error {
	if _, err := runCmd(ctx, "nmcli", "device", "reapply", device); err == nil {
		return nil
	}
	conn, err := runCmd(ctx, "nmcli", "-t", "-f", "GENERAL.CONNECTION", "device", "show", device)
	if err != nil {
		return fmt.Errorf("renew DHCP on %s: %w", device, err)
	}
	name := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(conn), "GENERAL.CONNECTION:"))
	if name == "" || name == "--" {
		return fmt.Errorf("renew DHCP on %s: no active connection", device)
	}
	if _, err := runCmd(ctx, "nmcli", "connection", "up", "id", name); err != nil {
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
	_, _ = runCmd(ctx, "nmcli", "device", "connect", device)
	return nil
}

func (a *linuxAdapter) DisablePowerSave(ctx context.Context, device, ssid string) error {
	if _, err := runCmd(ctx, "iw", "dev", device, "set", "power_save", "off"); err == nil {
		return nil
	}
	conn, err := runCmd(ctx, "nmcli", "-t", "-f", "GENERAL.CONNECTION", "device", "show", device)
	if err != nil {
		return fmt.Errorf("disable power save on %s: %w", device, err)
	}
	name := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(conn), "GENERAL.CONNECTION:"))
	if name == "" || name == "--" {
		return fmt.Errorf("disable power save on %s: no active connection", device)
	}
	if _, err := runCmd(ctx, "nmcli", "connection", "modify", name, "802-11-wireless.powersave", "2"); err != nil {
		return fmt.Errorf("disable power save on %s: %w", device, err)
	}
	_, _ = runCmd(ctx, "nmcli", "device", "reapply", device)
	return nil
}
