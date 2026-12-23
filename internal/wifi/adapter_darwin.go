//go:build darwin

package wifi

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

type darwinAdapter struct{}

func newPlatformAdapter() Adapter { return &darwinAdapter{} }

func (a *darwinAdapter) DetectDevice(ctx context.Context) (string, error) {
	out, err := runCmd(ctx, "networksetup", "-listallhardwareports")
	if err == nil {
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
					return strings.TrimSpace(strings.TrimPrefix(next, "Device:")), nil
				}
			}
		}
	}
	if iface, err := net.InterfaceByName("en0"); err == nil {
		return iface.Name, nil
	}
	return "", ErrNoDevice
}

func (a *darwinAdapter) Status(ctx context.Context, device string) (LinkStatus, error) {
	if device == "" {
		var err error
		device, err = a.DetectDevice(ctx)
		if err != nil {
			return LinkStatus{}, err
		}
	}
	status := LinkStatus{Device: device, RadioOn: true}

	if out, err := runCmd(ctx, "networksetup", "-getairportpower", ofDevice("", device)); err == nil {
		lower := strings.ToLower(out)
		status.RadioOn = !strings.Contains(lower, "off")
	}

	if out, err := runCmd(ctx, "networksetup", "-getairportnetwork", ofDevice("", device)); err == nil {
		line := strings.TrimSpace(out)
		if strings.Contains(strings.ToLower(line), "not associated") {
			status.Connected = false
		} else if idx := strings.Index(line, ":"); idx >= 0 {
			ssid := strings.TrimSpace(line[idx+1:])
			if strings.Contains(strings.ToLower(ssid), "<redacted>") {
				status.PermissionDenied = true
			} else if ssid != "" {
				status.SSID = ssid
				status.Connected = true
			}
		}
	}

	if status.SSID != "" {
		if out, err := runCmdTimeout(ctx, 8*time.Second, "system_profiler", "SPAirPortDataType"); err == nil {
			parseDarwinAirport(out, &status)
		}
	}

	if ipv4, ipv6, up, err := InterfaceIPs(device); err == nil {
		status.IPv4 = ipv4
		status.IPv6 = ipv6
		status.InterfaceUp = up
	}
	status.Gateway = defaultGateway(ctx)
	return status, nil
}

func parseDarwinAirport(out string, status *LinkStatus) {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "BSSID:"):
			status.BSSID = strings.TrimSpace(strings.TrimPrefix(line, "BSSID:"))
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

func (a *darwinAdapter) VisibleSSIDs(ctx context.Context, device string) ([]string, error) {
	return nil, ErrNotSupported
}

func (a *darwinAdapter) ListSavedProfiles(ctx context.Context) ([]SavedProfile, error) {
	device, err := a.DetectDevice(ctx)
	if err != nil {
		return nil, err
	}
	out, err := runCmd(ctx, "networksetup", "-listpreferredwirelessnetworks", ofDevice("", device))
	if err != nil {
		return nil, fmt.Errorf("list preferred networks: %w", err)
	}
	current := ""
	if status, err := a.Status(ctx, device); err == nil {
		current = status.SSID
	}
	var names []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "Preferred networks") {
			continue
		}
		names = append(names, line)
	}
	profiles := make([]SavedProfile, 0, len(names))
	for i, name := range names {
		profiles = append(profiles, SavedProfile{
			Name:        name,
			SSID:        name,
			Priority:    len(names) - i,
			Active:      strings.EqualFold(name, current),
			Autoconnect: true,
		})
	}
	return profiles, nil
}

func (a *darwinAdapter) SetProfilePriority(ctx context.Context, ssid string, priority int) error {
	device, err := a.DetectDevice(ctx)
	if err != nil {
		return err
	}
	index := priority - 1
	if index < 0 {
		index = 0
	}
	if _, err := runCmd(ctx, "networksetup", "-removepreferredwirelessnetwork", ofDevice("", device), ofSSID("", ssid)); err != nil {
		return fmt.Errorf("remove preferred network %q: %w", ssid, err)
	}
	if _, err := runCmd(ctx, "networksetup", "-addpreferredwirelessnetworkatindex", ofDevice("", device), ofSSID("", ssid), strconv.Itoa(index)); err != nil {
		return fmt.Errorf("add preferred network %q at %d: %w", ssid, index, err)
	}
	return nil
}

func (a *darwinAdapter) Connect(ctx context.Context, device, ssid string, timeout time.Duration) error {
	if _, err := runCmdTimeout(ctx, timeout+5*time.Second, "networksetup", "-setairportnetwork", ofDevice("", device), ofSSID("", ssid)); err != nil {
		return fmt.Errorf("connect to %q: %w", ssid, err)
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if status, err := a.Status(ctx, device); err == nil && strings.EqualFold(status.SSID, ssid) {
			return nil
		}
		if err := sleepCtx(ctx, time.Second); err != nil {
			return err
		}
	}
	return fmt.Errorf("connect to %q: timed out after %s", ssid, timeout)
}

func (a *darwinAdapter) Disconnect(ctx context.Context, device string) error {
	// macOS exposes no non-root way to disassociate without toggling power.
	if _, err := runCmd(ctx, "networksetup", "-setairportpower", ofDevice("", device), "off"); err != nil {
		return fmt.Errorf("disconnect %s: %w", device, err)
	}
	return nil
}

func (a *darwinAdapter) ReconnectDevice(ctx context.Context, device string) error {
	if _, err := runCmd(ctx, "networksetup", "-setairportpower", ofDevice("", device), "on"); err != nil {
		return fmt.Errorf("enable radio %s: %w", device, err)
	}
	return nil
}

func (a *darwinAdapter) RenewDHCP(ctx context.Context, device string) error {
	if out, err := runCmdTimeout(ctx, 30*time.Second, "ipconfig", "set", ofDevice("", device), "DHCP"); err != nil {
		return fmt.Errorf("renew DHCP on %s: %w: %s", device, err, tailLine(out))
	}
	return nil
}

func (a *darwinAdapter) EnsureRadioOn(ctx context.Context) error {
	device, err := a.DetectDevice(ctx)
	if err != nil {
		return err
	}
	if _, err := runCmd(ctx, "networksetup", "-setairportpower", ofDevice("", device), "on"); err != nil {
		return fmt.Errorf("enable radio: %w", err)
	}
	return nil
}

func (a *darwinAdapter) CycleRadio(ctx context.Context, device string) error {
	if device == "" {
		var err error
		device, err = a.DetectDevice(ctx)
		if err != nil {
			return err
		}
	}
	if _, err := runCmd(ctx, "networksetup", "-setairportpower", ofDevice("", device), "off"); err != nil {
		return fmt.Errorf("disable radio: %w", err)
	}
	if err := sleepCtx(ctx, 2*time.Second); err != nil {
		return err
	}
	if _, err := runCmd(ctx, "networksetup", "-setairportpower", ofDevice("", device), "on"); err != nil {
		return fmt.Errorf("enable radio: %w", err)
	}
	return sleepCtx(ctx, 2*time.Second)
}

func (a *darwinAdapter) DisablePowerSave(ctx context.Context, device, ssid string) error {
	return fmt.Errorf("%w: macOS does not expose Wi-Fi power save through a public CLI", ErrNotSupported)
}
