package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/contract"
	"github.com/Mefamex/wifisentinel/internal/flow"
	"github.com/Mefamex/wifisentinel/internal/lockfile"
	"github.com/Mefamex/wifisentinel/internal/logx"
	"github.com/Mefamex/wifisentinel/internal/open"
	"github.com/Mefamex/wifisentinel/internal/probe"
	"github.com/Mefamex/wifisentinel/internal/update"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

func (a *App) cmdRun(ctx context.Context, args []string, once bool) int {
	cfg, _, ok := a.loadConfigOrExit()
	if !ok {
		return ExitUsage
	}
	if warn := configFilePermissionWarning(); warn != "" {
		a.printf("warning: %s", warn)
	}

	paths, err := contract.Resolve(version())
	if err != nil {
		return a.failf(ExitError, "resolve paths: %v", err)
	}
	if err := paths.EnsureDirs(); err != nil {
		return a.failf(ExitError, "create directories: %v", err)
	}

	adapter := wifi.New()

	device, _ := wifi.Device(ctx, adapter, cfg.Device)

	// First run: no config file yet; run on safe defaults + tell the user.
	if !configFileExists() {
		a.printf("Using defaults; run 'wifisentinel settings init' to customize.")
	}

	// First-run / no-connection checks.
	status, _ := adapter.Status(ctx, device)
	if !status.Connected && !status.PermissionDenied && cfg.SSID == "" {
		if once {
			return a.failf(ExitNoConnection, "Not connected to any Wi-Fi network and no ssid configured. Connect once, or run: wifisentinel settings set ssid \"<network>\"")
		}
		a.printf("warning: not connected to any Wi-Fi network yet; will retry.")
	}

	// Logging.
	logPath := cfg.LogFilePath(paths.LogDir)
	logger, closer, err := logx.New(logx.Options{
		LogPath:       logPath,
		Limits:        logx.Limits{FileBytes: cfg.LogMaxBytes, TotalBytes: cfg.LogMaxTotalBytes, Files: cfg.LogMaxFiles},
		Level:         cfg.LogLevel,
		JSON:          cfg.LogJSON,
		Version:       version(),
		OS:            runtimeOS(),
		Arch:          runtimeArch(),
		Console:       true,
		ConsoleWriter: a.ErrOut,
		SingleCheck:   once,
	})
	if err != nil {
		return a.failf(ExitError, "init logger: %v", err)
	}
	defer closer.Close()

	// Cancellation.
	signals := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) { // closing the terminal, unless started with nohup
		signals = append(signals, syscall.SIGHUP)
	}
	runCtx, stop := signal.NotifyContext(ctx, signals...)
	defer stop()

	replace := false
	if !once {
		replace = hasFlag(args, "--replace")
	}
	err = flow.RunDaemon(runCtx, flow.Options{
		Cfg:     cfg,
		Paths:   paths,
		Adapter: adapter,
		Logger:  logger,
		Device:  device,
		Once:    once,
		Replace: replace,
		UpdateCheck: func(c context.Context) update.Result {
			return update.Check(c, version(), paths.StateDir, false, version())
		},
	})

	if err == flow.ErrAlreadyRunning {
		return a.failf(ExitAlreadyRunning, "another wifisentinel is already running; stop it first, run 'wifisentinel run --replace', or run 'wifisentinel status'")
	}
	if errors.Is(err, lockfile.ErrUnverifiedInstance) {
		return a.failf(ExitAlreadyRunning, "another wifisentinel is running but cannot be replaced automatically (v0.1.2 or older). Stop it once with Ctrl+C or close its window, then start again")
	}
	if errors.Is(err, lockfile.ErrReplaceTimeout) {
		return a.failf(ExitAlreadyRunning, "the running wifisentinel did not stop in time and was left running; stop it with Ctrl+C, then start again")
	}
	if err == flow.ErrNoConnection {
		return a.failf(ExitNoConnection, "no wireless connection and no target SSID configured")
	}
	if err != nil {
		// Permission failures get a dedicated exit code.
		if os.IsPermission(err) {
			return a.failf(ExitPermission, "%v", err)
		}
		return a.failf(ExitError, "%v", err)
	}
	return ExitOK
}

func configFilePermissionWarning() string {
	p, err := config.DefaultPath()
	if err != nil {
		return ""
	}
	return config.PermissionWarning(p)
}

func configFileExists() bool {
	p, err := config.DefaultPath()
	if err != nil {
		return false
	}
	_, statErr := os.Stat(p)
	return statErr == nil
}

func (a *App) cmdProbe(ctx context.Context, args []string) int {
	jsonOut := hasFlag(args, "--json")
	cfg, _, ok := a.loadConfigOrExit()
	if !ok {
		return ExitUsage
	}

	adapter := wifi.New()
	device, _ := wifi.Device(ctx, adapter, cfg.Device)

	result, err := probe.Run(ctx, adapter, device, cfg)
	if err != nil {
		return a.failf(ExitError, "probe failed: %v", err)
	}

	if jsonOut {
		return a.emitJSON(result)
	}
	a.printf("layered checks (nothing was modified):")
	a.printf("  L2 link : %s", orDefault(result.Layers.L2Link, "unknown"))
	if result.Link.Connected {
		a.printf("  network : %s", orDefault(logx.SafeSSID(result.Link.SSID), "(none)"))
	} else {
		a.printf("  network : not connected")
	}
	a.printf("  L3 ip   : %s", formatLinkIP(result.Link.IPv4, result.Link.IPv6, "no IP"))
	a.printf("  gateway : %s", orDefault(result.Link.Gateway, "unknown"))
	a.printf("  L7 dns  : %s", result.Layers.L7DNS)
	a.printf("  L7 http : %s", result.Layers.L7HTTP)
	a.printf("  L7 kind : %s", result.L7.Kind)
	if result.L7.Detail != "" {
		a.printf("  detail  : %s", result.L7.Detail)
	}
	if result.L7.Err != "" {
		a.printf("  error   : %s", result.L7.Err)
	}
	return ExitOK
}

func (a *App) cmdCurrent(ctx context.Context, args []string) int {
	jsonOut := hasFlag(args, "--json")
	adapter := wifi.New()
	cfg, _, _ := config.Load() // only for the device; a broken file is not fatal here
	status, err := adapter.Status(ctx, cfg.Device)
	if err != nil {
		return a.failf(ExitError, "status: %v", err)
	}
	if jsonOut {
		return a.emitJSON(status)
	}
	if !status.Connected {
		a.printf("not connected to any Wi-Fi network")
		return ExitOK
	}
	a.printf("network   : %s", orDefault(logx.SafeSSID(status.SSID), "(none)"))
	a.printf("device    : %s", status.Device)
	if status.BSSID != "" {
		a.printf("bssid     : [mac]")
	}
	a.printf("ipv4      : %s", status.IPv4)
	if status.IPv6 != "" {
		a.printf("ipv6      : %s", status.IPv6)
	}
	a.printf("gateway   : %s", status.Gateway)
	a.printf("rssi_dbm  : %d", status.RSSIDBM)
	return ExitOK
}

func (a *App) cmdStatus(ctx context.Context, args []string) int {
	jsonOut := hasFlag(args, "--json")

	if _, cfgPath, err := config.Load(); err != nil {
		printConfigError(a, cfgPath, err)
		return ExitUsage
	}

	paths, err := contract.Resolve(version())
	if err != nil {
		return a.failf(ExitError, "resolve paths: %v", err)
	}

	var snap contract.Snapshot
	if data, err := os.ReadFile(paths.RuntimeFile()); err == nil {
		if err := jsonUnmarshal(data, &snap); err != nil {
			snap = contract.Snapshot{}
		}
	}
	if snap.SchemaVersion == 0 {
		snap = contract.Snapshot{
			SchemaVersion: contract.SchemaVersion,
			Version:       version(),
			Running:       false,
			State:         string(stateInit),
			LastCheckAt:   "",
			LastError:     "",
			Details: contract.Details{
				Cooldowns:       map[string]int{},
				UntrustedFields: []string{"details.current_ssid", "details.target_ssid", "details.cooldowns"},
			},
		}
	}
	snap.Running = lockfile.IsLocked(paths.LockFile)

	if jsonOut {
		return a.emitJSON(snap)
	}
	a.printf("state     : %s", snap.State)
	a.printf("running   : %t", snap.Running)
	a.printf("network   : %s", orDefault(snap.Details.CurrentSSID, "(none)"))
	a.printf("target    : %s", orDefault(snap.Details.TargetSSID, "(current)"))
	a.printf("ipv4      : %s", orDefault(snap.Details.IPv4, "(none)"))
	if snap.Details.IPv6 != "" {
		a.printf("ipv6      : %s", snap.Details.IPv6)
	}
	if snap.LastCheckAt != "" {
		if t, err := time.Parse(time.RFC3339, snap.LastCheckAt); err == nil {
			a.printf("last check: %s", t.Format(time.RFC3339))
		} else {
			a.printf("last check: %s", snap.LastCheckAt)
		}
	}
	if snap.LastError != "" {
		a.printf("last error: %s", snap.LastError)
	}
	return ExitOK
}

func (a *App) cmdReconnect(ctx context.Context, args []string) int {
	cfg, _, ok := a.loadConfigOrExit()
	if !ok {
		return ExitUsage
	}

	adapter := wifi.New()
	device, _ := wifi.Device(ctx, adapter, cfg.Device)

	target := cfg.SSID
	if target == "" {
		if status, err := adapter.Status(ctx, device); err == nil {
			target = status.SSID
		}
	}
	if target == "" {
		return a.failf(ExitNoConnection, "no target network; connect once or run: wifisentinel settings set ssid \"<network>\"")
	}

	_ = adapter.Disconnect(ctx, device)
	if err := sleepShort(ctx, time.Second); err != nil {
		return ExitOK
	}
	if err := adapter.Connect(ctx, device, target, cfg.ConnectTimeout()); err != nil {
		return a.failf(ExitError, "reconnect to %s failed: %v", logx.SafeSSID(target), err)
	}
	a.printf("reconnect requested for %s", logx.SafeSSID(target))
	return ExitOK
}

func sleepShort(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (a *App) cmdPriority(ctx context.Context, args []string) int {
	if len(args) == 0 {
		return a.usageError("priority list [--json] | priority set <ssid> <rank>")
	}
	sub := args[0]
	rest := args[1:]

	cfg, _, ok := a.loadConfigOrExit()
	if !ok {
		return ExitUsage
	}
	adapter := wifi.New()
	device := cfg.Device

	switch sub {
	case "list":
		jsonOut := hasFlag(rest, "--json")
		profiles, err := adapter.ListSavedProfiles(ctx)
		if err != nil {
			return a.failf(ExitError, "list profiles: %v", err)
		}
		// sorted display
		sortProfiles(profiles)
		if jsonOut {
			if profiles == nil {
				profiles = []wifi.SavedProfile{} // [] instead of null
			}
			return a.emitJSON(profiles)
		}
		if len(profiles) == 0 {
			a.printf("no saved Wi-Fi profiles")
			return ExitOK
		}
		a.printf("%-4s %-32s %-8s %s", "", "network", "priority", "note")
		for _, p := range profiles {
			note := ""
			if p.Metered {
				note += "metered "
			}
			for _, ex := range cfg.ExcludeSSIDs {
				if ex == p.SSID {
					note += "excluded"
				}
			}
			active := ""
			if p.Active {
				active = "*"
			}
			a.printf("%-4s %-32s %-8d %s", active, truncate(logx.SafeSSID(p.SSID), 32), p.Priority, note)
		}
		_ = device
		return ExitOK

	case "set":
		if len(rest) < 2 {
			return a.usageError("priority set <ssid> <rank>")
		}
		ssid := rest[0]
		rank, err := parseInt(rest[1])
		if err != nil {
			return a.usageError("rank must be a whole number, got %q", rest[1])
		}
		if err := adapter.SetProfilePriority(ctx, ssid, rank); err != nil {
			a.printf("hint: on Linux this needs permission (e.g. polkit or NerveDispatch approval); on Windows/macOS it may be unsupported.")
			return a.failf(ExitError, "set priority: %v", err)
		}
		a.printf("priority set for %s -> %d", logx.SafeSSID(ssid), rank)
		return ExitOK

	default:
		return a.usageError("unknown priority subcommand %q. Try: list, set", sub)
	}
}

func sortProfiles(profiles []wifi.SavedProfile) {
	// stable insertion sort keeps it simple and deterministic
	for i := 1; i < len(profiles); i++ {
		for j := i; j > 0 && profiles[j-1].Priority < profiles[j].Priority; j-- {
			profiles[j-1], profiles[j] = profiles[j], profiles[j-1]
		}
	}
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func parseInt(s string) (int, error) {
	return strconv.Atoi(strings.TrimSpace(s))
}

func (a *App) cmdLogs(args []string) int {
	n := 50
	if v := flagValue(args, "--tail", ""); v != "" {
		num, err := parseInt(v)
		if err != nil || num < 1 {
			return a.usageError("--tail needs a whole number above 0, got %q", v)
		}
		n = num
	} else {
		for _, arg := range args { // `logs 20`
			if arg == "--detail" {
				continue
			}
			num, err := parseInt(arg)
			if err != nil || num < 1 {
				return a.usageError("logs: unexpected argument %q. Run \"wifisentinel help logs\".", arg)
			}
			n = num
		}
	}
	paths, err := contract.Resolve(version())
	if err != nil {
		return a.failf(ExitError, "%v", err)
	}
	cfg, _, _ := config.Load()
	logPath := cfg.LogFilePath(paths.LogDir)

	stream := logx.StreamMain
	if hasFlag(args, "--detail") {
		stream = logx.StreamDetail
	}
	lines, err := logx.Tail(logPath, stream, n)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			a.printf("no log yet in %s", filepath.Dir(logPath))
			return ExitOK
		}
		return a.failf(ExitError, "read logs: %v", err)
	}
	for _, line := range lines {
		a.emitf("%s", line)
	}
	return ExitOK
}

func (a *App) cmdLogsExport(args []string) int {
	level := flagValue(args, "--level", flagValue(args, "--redact-level", "standard"))
	if !hasFlag(args, "--level") && hasFlag(args, "--redact-level") {
		level = flagValue(args, "--redact-level", "standard")
	}
	if level != "standard" && level != "strict" {
		return a.usageError("--level must be standard or strict, got %q", level)
	}
	yes := hasFlag(args, "--yes")
	out := flagValue(args, "--out", flagValue(args, "--output", ""))

	paths, err := contract.Resolve(version())
	if err != nil {
		return a.failf(ExitError, "%v", err)
	}
	cfg, _, _ := config.Load()
	logPath := cfg.LogFilePath(paths.LogDir)

	opts := logx.ExportOptions{
		LogPath:    logPath,
		Level:      level,
		OutputPath: out,
		Yes:        yes,
		Out:        a.Out, // preview + prompts... human text; but requirement says human→stderr
		In:         a.In,
		Version:    version(),
		OS:         runtimeOS(),
		Arch:       runtimeArch(),
	}
	// Route preview to stderr; only final "Wrote" line is informational.
	opts.Out = a.ErrOut

	written, err := logx.Export(opts)
	if err != nil {
		if err == logx.ErrCancelled {
			a.printf("cancelled; nothing was written")
			return ExitOK
		}
		return a.failf(ExitError, "%v", err)
	}
	a.printf("written: %s", written)
	return ExitOK
}

func (a *App) cmdOpen(args []string) int {
	what := "config"
	if len(args) > 0 {
		what = args[0]
	}
	paths, err := contract.Resolve(version())
	if err != nil {
		return a.failf(ExitError, "%v", err)
	}
	var target string
	switch what {
	case "config":
		if p, err := config.DefaultPath(); err == nil {
			target = p
		}
	case "logs":
		target = paths.LogDir
	case "state":
		target = paths.StateDir
	case "export":
		target = "."
	default:
		return a.usageError("open [config|logs|state]")
	}
	if target == "" {
		return a.failf(ExitError, "cannot resolve path")
	}
	if _, err := os.Stat(target); errors.Is(err, os.ErrNotExist) {
		if what == "config" {
			return a.failf(ExitError, "no config file yet at %s. Create it with: wifisentinel settings init", target)
		}
		return a.failf(ExitError, "%s does not exist yet; it is created by the first \"wifisentinel run\"", target)
	}
	if err := openPath(target); err != nil {
		a.printf("path: %s", target)
		return a.failf(ExitError, "open failed: %v (path printed above)", err)
	}
	a.printf("opening %s", target)
	return ExitOK
}

func openPath(p string) error { return open.Open(p) }

func formatLinkIP(ipv4, ipv6, fallback string) string {
	switch {
	case ipv4 != "" && ipv6 != "":
		return ipv4 + ", " + ipv6
	case ipv4 != "":
		return ipv4
	case ipv6 != "":
		return ipv6
	default:
		return fallback
	}
}

func jsonUnmarshal(data []byte, v any) error { return json.Unmarshal(data, v) }

const stateInit = "init"
