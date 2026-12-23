package cli

import (
	"context"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/contract"
	"github.com/Mefamex/wifisentinel/internal/lockfile"
	"github.com/Mefamex/wifisentinel/internal/probe"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

type checkResult struct {
	status string // ok, warn, fail
	name   string
	detail string
	fix    string
}

func (a *App) cmdDoctor(ctx context.Context, args []string) int {
	cfg, cfgPath, cfgErr := config.Load()
	if cfgErr != nil {
		cfg = config.Default() // the other checks still make sense
	}
	var checks []checkResult
	add := func(status, name, detail, fix string) {
		checks = append(checks, checkResult{status, name, detail, fix})
	}

	adapter := wifi.New()

	checkDoctorConfig(cfgPath, cfgErr, add)
	checkDoctorOS(add)
	checkDoctorNetwork(ctx, adapter, cfg, add)

	if lockfile.IsLocked(lockPath()) {
		add("warn", "another instance", "another wifisentinel is running", "wifisentinel status   (or stop the other instance)")
	} else {
		add("ok", "single instance", "no other instance", "")
	}

	if runtime.GOOS == "windows" {
		add("warn", "elevated actions", "radio cycling / adapter control may need an elevated prompt", "run as administrator only if basic recovery is not enough; other recovery steps work without it")
	}

	fails := a.printDoctorChecks(checks)
	if runtime.GOOS == "darwin" {
		a.printf("[warn] macOS SSID reading needs a signed app bundle + location permission on macOS 14+; reduced mode otherwise")
	}
	if fails > 0 {
		return ExitError
	}
	return ExitOK
}

type doctorAddFunc func(status, name, detail, fix string)

func checkDoctorConfig(cfgPath string, cfgErr error, add doctorAddFunc) {
	if cfgPath == "" {
		if p, err := config.DefaultPath(); err == nil {
			cfgPath = p
		}
	}
	if warn := config.PermissionWarning(cfgPath); warn != "" {
		add("warn", "config permissions", warn, "chmod 600 "+cfgPath)
	} else if _, err := os.Stat(cfgPath); err != nil {
		add("warn", "config file", "no config file; running on safe defaults", "wifisentinel settings init")
	} else {
		add("ok", "config file", cfgPath, "")
	}

	if cfgErr != nil {
		add("fail", "config validity", configProblem(cfgPath, cfgErr), "wifisentinel settings init --force  (recreates a valid template; inspect first)")
	} else {
		add("ok", "config validity", "valid", "")
	}

	if paths, err := contract.Resolve(version()); err == nil {
		if err := paths.EnsureDirs(); err != nil {
			add("fail", "directories", err.Error(), "check permissions on "+paths.StateDir)
		} else if err := probeWritable(paths.LogDir); err != nil {
			add("fail", "log directory writable", err.Error(), "chmod +w "+paths.LogDir)
		} else {
			add("ok", "log directory writable", paths.LogDir, "")
		}
	}
}

func checkDoctorOS(add doctorAddFunc) {
	if runtime.GOOS != "linux" {
		return
	}
	if _, err := exec.LookPath("nmcli"); err != nil {
		add("fail", "nmcli installed", "nmcli not found", "install NetworkManager (nmcli) and make sure it is running")
	} else {
		add("ok", "nmcli installed", "found", "")
	}
	if _, err := exec.LookPath("iw"); err != nil {
		add("warn", "iw installed", "iw not found; signal info may be incomplete", "install iw for accurate RSSI (Linux)")
	} else {
		add("ok", "iw installed", "found", "")
	}
	if _, err := exec.LookPath("rfkill"); err != nil {
		add("warn", "rfkill installed", "rfkill not found", "install rfkill to check radio blocks")
	} else {
		add("ok", "rfkill installed", "found", "")
	}
}

func checkDoctorNetwork(ctx context.Context, adapter wifi.Adapter, cfg config.Config, add doctorAddFunc) {
	device, err := wifi.Device(ctx, adapter, cfg.Device)
	if _, ifErr := net.InterfaceByName(cfg.Device); cfg.Device != "" && ifErr != nil {
		add("fail", "wireless device", cfg.Device+" (from the device setting) does not exist", "wifisentinel settings set device \"\"   (auto-detect)")
	} else if err != nil {
		add("fail", "wireless device", err.Error(), "ensure Wi-Fi hardware is present and enabled")
	} else {
		add("ok", "wireless device", device, "")
	}

	status, err := adapter.Status(ctx, device)
	if err != nil {
		add("fail", "link status", err.Error(), "check Wi-Fi permissions and that system wireless tools are working")
		return
	}
	checkDoctorRadioAndPermissions(status, add)

	if status.SSID != "" {
		add("ok", "associated", "connected to a network", "")
	} else {
		add("warn", "associated", "not associated with a Wi-Fi network", "connect once manually, or let wifisentinel connect a saved network")
	}
	switch {
	case status.IPv4 != "" && status.IPv6 != "":
		add("ok", "IP address", "IPv4 and IPv6 present", "")
	case status.IPv4 != "":
		add("ok", "IP address", "IPv4 present", "")
	case status.IPv6 != "":
		add("ok", "IP address", "IPv6 present (IPv6-only)", "")
	default:
		add("warn", "IP address", "no IPv4 or global IPv6 address yet", "check DHCP/SLAAC; wait a moment; on a portal, finish login")
	}
	if status.Gateway != "" {
		add("ok", "gateway", "present", "")
	} else {
		add("warn", "gateway", "no default gateway", "check router/DHCP or airplane mode")
	}

	if status.Connected && status.HasIP() {
		checkDoctorL7(ctx, adapter, device, cfg, add)
	}
}

func checkDoctorRadioAndPermissions(status wifi.LinkStatus, add doctorAddFunc) {
	if status.RadioOn {
		add("ok", "radio on", "on", "")
	} else if status.RFKillBlocked {
		if runtime.GOOS == "linux" {
			add("fail", "radio/rfkill", "Wi-Fi blocked (rfkill or software off)", "run `rfkill unblock wifi` (may need sudo); check airplane mode")
		} else {
			add("fail", "radio on", "Wi-Fi radio is off", "turn Wi-Fi on in system settings")
		}
	} else {
		add("fail", "radio on", "radio reported off", "enable Wi-Fi; check airplane mode and hardware switch")
	}

	if !status.PermissionDenied {
		add("ok", "wireless details readable", "yes", "")
		return
	}
	switch runtime.GOOS {
	case "windows":
		add("fail", "location permission", "Wi-Fi details hidden; location permission denied", "Settings > Privacy & security > Location > turn on 'Location services' and 'Let desktop apps access your location'")
	case "darwin":
		add("warn", "location permission", "SSID hidden or <redacted>", "on macOS 14+, location permission can only be granted to a signed app bundle; wifisentinel runs in reduced 'L3/L7 only' mode (see README)")
	default:
		add("fail", "wireless details", "cannot read Wi-Fi details; permission denied", "grant permission; check OS privacy settings")
	}
}

func checkDoctorL7(ctx context.Context, adapter wifi.Adapter, device string, cfg config.Config, add doctorAddFunc) {
	pres, _ := probe.Run(ctx, adapter, device, cfg)
	if pres.Layers.L7DNS == "ok" {
		add("ok", "DNS", "resolution works", "")
	} else {
		add("warn", "DNS", "DNS resolution failed", "check DNS server; on a portal, finish login first")
	}
	switch pres.L7.Kind {
	case probe.KindOK:
		add("ok", "internet probe", "reachable", "")
	case probe.KindPortal:
		add("warn", "captive portal", "portal login required", "open the portal page printed by your network; wifisentinel waits before touching anything")
	default:
		add("warn", "internet probe", string(pres.L7.Kind), "check router, DNS, portal login; `wifisentinel probe` shows details")
	}
}

func (a *App) printDoctorChecks(checks []checkResult) int {
	fails := 0
	for _, c := range checks {
		tag := "[ok]"
		switch c.status {
		case "warn":
			tag = "[warn]"
		case "fail":
			tag = "[fail]"
			fails++
		}
		a.printf("%s %s: %s", tag, c.name, c.detail)
		if c.fix != "" && c.status != "ok" {
			a.printf("     fix: %s", c.fix)
		}
	}
	return fails
}

func probeWritable(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".wifisentinel-check-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	tmp.Close()
	os.Remove(name)
	return nil
}

// configProblem renders a config error on one line, without the hint.
func configProblem(path string, err error) string {
	msg, _, _ := strings.Cut(friendlyConfigError(path, err.Error()), "\nhint:")
	return strings.Join(strings.Fields(strings.TrimPrefix(msg, "error: ")), " ")
}

func lockPath() string {
	if p, err := contract.Resolve(version()); err == nil {
		return p.LockFile
	}
	return ""
}
