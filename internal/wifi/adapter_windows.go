//go:build windows

package wifi

import (
	"context"
	"fmt"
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
	out, err := runCmd(ctx, "netsh", "wlan", "show", "interfaces")
	if err != nil {
		return LinkStatus{}, fmt.Errorf("netsh wlan show interfaces: %w", err)
	}
	status := parseNetshInterfaceStatus(out, device, windowsBuild(ctx))
	if ipv4, ipv6, up, err := InterfaceIPs(status.Device); err == nil {
		status.IPv4 = ipv4
		status.IPv6 = ipv6
		status.InterfaceUp = up
	}
	status.Gateway = defaultGateway(ctx)
	return status, nil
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
		if strings.EqualFold(p.SSID, ssid) {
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

func (a *windowsAdapter) VisibleSSIDs(ctx context.Context, device string) ([]string, error) {
	out, err := runCmd(ctx, "netsh", "wlan", "show", "networks")
	if err != nil {
		return nil, err
	}
	return parseNetshVisibleSSIDs(out), nil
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
	// Without the export (not permitted, older netsh) auto-connect reads as on.
	exported, _ := exportNetshProfiles(ctx, runNetsh, "")
	applyNetshSettings(profiles, exported)
	for i := range profiles {
		profiles[i].Active = strings.EqualFold(profiles[i].SSID, current)
	}
	return profiles, nil
}

// SetProfilePriority moves the network in Windows' profile order: the value is
// the place, 1 = first, unlike Linux where a higher value is preferred.
func (a *windowsAdapter) SetProfilePriority(ctx context.Context, ssid string, position int) error {
	iface, err := a.DetectDevice(ctx)
	if err != nil {
		return err
	}
	return setNetshOrder(ctx, runNetsh, ssid, iface, position)
}

func runNetsh(ctx context.Context, args ...any) (string, error) {
	return runCmd(ctx, "netsh", args...)
}

func (a *windowsAdapter) SetProfileAutoconnect(ctx context.Context, ssid string, on bool) error {
	return setNetshAutoconnect(ctx, runNetsh, ssid, on)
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
	iface := "Wi-Fi"
	if detected, err := a.DetectDevice(ctx); err == nil && detected != "" {
		iface = detected
	}
	// netsh requires the interface name here.
	_, _ = runCmd(ctx, "netsh", "wlan", "set", "autoconfig", "enabled=yes", ofDevice("interface=", iface))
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
