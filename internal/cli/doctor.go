package cli

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/contract"
	"github.com/Mefamex/wifisentinel/internal/i18n"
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
	} else {
		a.setLang(cfg.Language)
	}
	cat := a.cat()

	var checks []checkResult
	add := func(status, name, detail, fix string) {
		checks = append(checks, checkResult{status, name, detail, fix})
	}

	adapter := wifi.New()

	checkDoctorConfig(cat, cfgPath, cfgErr, add)
	checkDoctorOS(cat, add)
	checkDoctorNetwork(ctx, cat, adapter, cfg, add)

	if lockfile.IsLocked(lockPath()) {
		add("warn", cat.T("cli.doctor.another_instance"), cat.T("cli.doctor.another_instance_det"), cat.T("cli.doctor.another_instance_fix"))
	} else {
		add("ok", cat.T("cli.doctor.single_instance"), cat.T("cli.doctor.single_instance_det"), "")
	}

	if runtime.GOOS == "windows" {
		add("warn", cat.T("cli.doctor.elevated"), cat.T("cli.doctor.elevated_det"), cat.T("cli.doctor.elevated_fix"))
	}

	fails := a.printDoctorChecks(checks)
	if runtime.GOOS == "darwin" {
		a.printf("%s", cat.T("cli.doctor.darwin_note"))
	}
	if fails > 0 {
		return ExitError
	}
	return ExitOK
}

type doctorAddFunc func(status, name, detail, fix string)

func checkDoctorConfig(cat *i18n.Catalog, cfgPath string, cfgErr error, add doctorAddFunc) {
	if cfgPath == "" {
		if p, err := config.DefaultPath(); err == nil {
			cfgPath = p
		}
	}
	if warn := config.PermissionWarning(cfgPath); warn != "" {
		add("warn", cat.T("cli.doctor.config_perms"), translateConfigErr(cat, warn), "chmod 600 "+cfgPath)
	} else if _, err := os.Stat(cfgPath); err != nil {
		add("warn", cat.T("cli.doctor.config_file"), cat.T("cli.doctor.config_missing"), "wifisentinel settings init")
	} else {
		add("ok", cat.T("cli.doctor.config_file"), cfgPath, "")
	}

	if cfgErr != nil {
		add("fail", cat.T("cli.doctor.config_validity"), configProblemCat(cat, cfgPath, cfgErr), cat.T("cli.doctor.config_validity_fix"))
	} else {
		add("ok", cat.T("cli.doctor.config_validity"), cat.T("cli.doctor.config_valid"), "")
	}

	if paths, err := contract.Resolve(version()); err == nil {
		if err := paths.EnsureDirs(); err != nil {
			add("fail", cat.T("cli.doctor.directories"), err.Error(), cat.T("cli.doctor.directories_fix", paths.StateDir))
		} else if err := probeWritable(paths.LogDir); err != nil {
			add("fail", cat.T("cli.doctor.log_dir_writable"), err.Error(), "chmod +w "+paths.LogDir)
		} else {
			add("ok", cat.T("cli.doctor.log_dir_writable"), paths.LogDir, "")
		}
	}
}

func checkDoctorOS(cat *i18n.Catalog, add doctorAddFunc) {
	if runtime.GOOS != "linux" {
		return
	}
	if _, err := exec.LookPath("nmcli"); err != nil {
		add("fail", cat.T("cli.doctor.nmcli"), cat.T("cli.doctor.nmcli_missing"), cat.T("cli.doctor.nmcli_fix"))
	} else {
		add("ok", cat.T("cli.doctor.nmcli"), cat.T("cli.doctor.found"), "")
	}
	if _, err := exec.LookPath("iw"); err != nil {
		add("warn", cat.T("cli.doctor.iw"), cat.T("cli.doctor.iw_missing"), cat.T("cli.doctor.iw_fix"))
	} else {
		add("ok", cat.T("cli.doctor.iw"), cat.T("cli.doctor.found"), "")
	}
	if _, err := exec.LookPath("rfkill"); err != nil {
		add("warn", cat.T("cli.doctor.rfkill"), cat.T("cli.doctor.rfkill_missing"), cat.T("cli.doctor.rfkill_fix"))
	} else {
		add("ok", cat.T("cli.doctor.rfkill"), cat.T("cli.doctor.found"), "")
	}
}

func checkDoctorNetwork(ctx context.Context, cat *i18n.Catalog, adapter wifi.Adapter, cfg config.Config, add doctorAddFunc) {
	device, err := wifi.Device(ctx, adapter, cfg.Device)
	if _, ifErr := net.InterfaceByName(cfg.Device); cfg.Device != "" && ifErr != nil {
		add("fail", cat.T("cli.doctor.device"), cat.T("cli.doctor.device_missing", cfg.Device), cat.T("cli.doctor.device_missing_fix"))
	} else if errors.Is(err, wifi.ErrNoDevice) {
		// Without an adapter the radio, address and internet checks would
		// report on nothing.
		add("fail", cat.T("cli.doctor.device"), cat.T("cli.doctor.device_none"), cat.T("cli.doctor.device_err_fix"))
		return
	} else if err != nil {
		add("fail", cat.T("cli.doctor.device"), err.Error(), cat.T("cli.doctor.device_err_fix"))
	} else {
		add("ok", cat.T("cli.doctor.device"), device, "")
	}

	status, err := adapter.Status(ctx, device)
	if err != nil {
		add("fail", cat.T("cli.doctor.link_status"), err.Error(), cat.T("cli.doctor.link_status_fix"))
		return
	}
	checkDoctorRadioAndPermissions(cat, status, add)

	if status.SSID != "" {
		add("ok", cat.T("cli.doctor.associated"), cat.T("cli.doctor.associated_ok"), "")
	} else {
		add("warn", cat.T("cli.doctor.associated"), cat.T("cli.doctor.associated_warn"), cat.T("cli.doctor.associated_fix"))
	}
	switch {
	case status.IPv4 != "" && status.IPv6 != "":
		add("ok", cat.T("cli.doctor.ip"), cat.T("cli.doctor.ip_both"), "")
	case status.IPv4 != "":
		add("ok", cat.T("cli.doctor.ip"), cat.T("cli.doctor.ip_v4"), "")
	case status.IPv6 != "":
		add("ok", cat.T("cli.doctor.ip"), cat.T("cli.doctor.ip_v6"), "")
	default:
		add("warn", cat.T("cli.doctor.ip"), cat.T("cli.doctor.ip_none"), cat.T("cli.doctor.ip_fix"))
	}
	if status.Gateway != "" {
		add("ok", cat.T("cli.doctor.gateway"), cat.T("cli.doctor.gateway_ok"), "")
	} else {
		add("warn", cat.T("cli.doctor.gateway"), cat.T("cli.doctor.gateway_warn"), cat.T("cli.doctor.gateway_fix"))
	}

	if status.Connected && status.HasIP() {
		checkDoctorL7(ctx, cat, adapter, device, cfg, add)
	}
}

func checkDoctorRadioAndPermissions(cat *i18n.Catalog, status wifi.LinkStatus, add doctorAddFunc) {
	if status.RadioOn {
		add("ok", cat.T("cli.doctor.radio_on"), cat.T("cli.doctor.radio_on_val"), "")
	} else if status.RFKillBlocked {
		if runtime.GOOS == "linux" {
			add("fail", cat.T("cli.doctor.radio_rfkill"), cat.T("cli.doctor.radio_rfkill_det"), cat.T("cli.doctor.radio_rfkill_fix"))
		} else {
			add("fail", cat.T("cli.doctor.radio_on"), cat.T("cli.doctor.radio_off_det"), cat.T("cli.doctor.radio_off_fix"))
		}
	} else {
		add("fail", cat.T("cli.doctor.radio_on"), cat.T("cli.doctor.radio_reported_off"), cat.T("cli.doctor.radio_reported_off_fix"))
	}

	if !status.PermissionDenied {
		add("ok", cat.T("cli.doctor.details_readable"), cat.T("common.yes"), "")
		return
	}
	switch runtime.GOOS {
	case "windows":
		add("fail", cat.T("cli.doctor.location_perm"), cat.T("cli.doctor.location_win_det"), cat.T("cli.doctor.location_win_fix"))
	case "darwin":
		add("warn", cat.T("cli.doctor.location_perm"), cat.T("cli.doctor.location_darwin_det"), cat.T("cli.doctor.location_darwin_fix"))
	default:
		add("fail", cat.T("cli.doctor.details_perm"), cat.T("cli.doctor.details_perm_det"), cat.T("cli.doctor.details_perm_fix"))
	}
}

func checkDoctorL7(ctx context.Context, cat *i18n.Catalog, adapter wifi.Adapter, device string, cfg config.Config, add doctorAddFunc) {
	pres, _ := probe.Run(ctx, adapter, device, cfg)
	if pres.Layers.L7DNS == "ok" {
		add("ok", cat.T("cli.doctor.dns"), cat.T("cli.doctor.dns_ok"), "")
	} else {
		add("warn", cat.T("cli.doctor.dns"), cat.T("cli.doctor.dns_fail"), cat.T("cli.doctor.dns_fix"))
	}
	switch pres.L7.Kind {
	case probe.KindOK:
		add("ok", cat.T("cli.doctor.internet_probe"), cat.T("cli.doctor.internet_ok"), "")
	case probe.KindPortal:
		add("warn", cat.T("cli.doctor.captive_portal"), cat.T("cli.doctor.captive_portal_det"), cat.T("cli.doctor.captive_portal_fix"))
	default:
		add("warn", cat.T("cli.doctor.internet_probe"), string(pres.L7.Kind), cat.T("cli.doctor.internet_fail_fix"))
	}
}

func (a *App) printDoctorChecks(checks []checkResult) int {
	cat := a.cat()
	fails := 0
	for _, c := range checks {
		tag := cat.T("cli.doctor.tag_ok")
		switch c.status {
		case "warn":
			tag = cat.T("cli.doctor.tag_warn")
		case "fail":
			tag = cat.T("cli.doctor.tag_fail")
			fails++
		}
		a.printf("%s %s: %s", tag, c.name, c.detail)
		if c.fix != "" && c.status != "ok" {
			a.printf("%s", cat.T("cli.doctor.fix_fmt", c.fix))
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
	return configProblemCat(i18n.For(i18n.Resolve("")), path, err)
}

func configProblemCat(cat *i18n.Catalog, path string, err error) string {
	msg, _, _ := strings.Cut(friendlyConfigErrorCat(cat, path, err.Error()), cat.T("cli.cfg.hint_sep"))
	return strings.Join(strings.Fields(strings.TrimPrefix(msg, cat.T("cli.cfg.error_prefix"))), " ")
}

func lockPath() string {
	if p, err := contract.Resolve(version()); err == nil {
		return p.LockFile
	}
	return ""
}
