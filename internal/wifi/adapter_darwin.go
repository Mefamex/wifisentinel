//go:build darwin

package wifi

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"time"
)

type darwinAdapter struct {
	// radioOff is set while the radio is off because Disconnect turned it off.
	// A radio that the user turned off stays off.
	radioOff atomic.Bool
}

func newPlatformAdapter() Adapter { return &darwinAdapter{} }

func (a *darwinAdapter) DetectDevice(ctx context.Context) (string, error) {
	if out, err := runCmd(ctx, "networksetup", "-listallhardwareports"); err == nil {
		if dev := parseDarwinHardwarePorts(out); dev != "" {
			return dev, nil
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
		status.RadioOn = parseDarwinAirportPower(out)
	}

	if out, err := runCmd(ctx, "networksetup", "-getairportnetwork", ofDevice("", device)); err == nil {
		parseDarwinAirportNetwork(out, &status)
	}

	if !status.Connected && !status.PermissionDenied && status.RadioOn {
		if out, err := runCmd(ctx, "ipconfig", "getsummary", ofDevice("", device)); err == nil {
			parseDarwinSummary(out, &status)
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
	names := parseDarwinPreferredNetworks(out)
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

// SetProfilePriority is not offered: networksetup can only move a network by
// removing and adding it again, which needs its security type. Guessing it
// would lose the saved network.
func (a *darwinAdapter) SetProfilePriority(ctx context.Context, ssid string, priority int) error {
	return fmt.Errorf("%w: macOS cannot reorder a saved network without removing it", ErrNotSupported)
}

// SetProfileAutoconnect is not offered: networksetup has no such setting.
func (a *darwinAdapter) SetProfileAutoconnect(context.Context, string, bool) error {
	return fmt.Errorf("%w: auto-connect is changed on Linux and Windows only", ErrNotSupported)
}

func (a *darwinAdapter) Connect(ctx context.Context, device, ssid string, timeout time.Duration) error {
	if a.radioOff.Load() {
		if err := a.ReconnectDevice(ctx, device); err != nil {
			return err
		}
		if err := sleepCtx(ctx, 2*time.Second); err != nil { // the first scan
			return err
		}
	}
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
	a.radioOff.Store(true)
	return nil
}

func (a *darwinAdapter) ReconnectDevice(ctx context.Context, device string) error {
	if _, err := runCmd(ctx, "networksetup", "-setairportpower", ofDevice("", device), "on"); err != nil {
		return fmt.Errorf("enable radio %s: %w", device, err)
	}
	a.radioOff.Store(false)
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
