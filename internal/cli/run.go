package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/contract"
	"github.com/Mefamex/wifisentinel/internal/flow"
	"github.com/Mefamex/wifisentinel/internal/i18n"
	"github.com/Mefamex/wifisentinel/internal/lockfile"
	"github.com/Mefamex/wifisentinel/internal/logx"
	"github.com/Mefamex/wifisentinel/internal/open"
	"github.com/Mefamex/wifisentinel/internal/probe"
	"github.com/Mefamex/wifisentinel/internal/supervisor"
	"github.com/Mefamex/wifisentinel/internal/update"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

func (a *App) cmdRun(ctx context.Context, args []string, once bool) (exitCode int) {
	// Capture the executable path BEFORE any swap happens: on Linux, calling
	// os.Executable() after an atomic rename over the running binary returns
	// "... (deleted)" via /proc/self/exe and breaks supervisor handoff.
	initialExePath, _ := os.Executable()

	// Record startup attempt BEFORE loading config or touching Wi-Fi adapters
	// so even an early crash or config-parse failure is counted for rollback.
	earlyPaths, earlyErr := contract.Resolve(version())
	recordedAttempt := false
	if earlyErr == nil && !once {
		if rolled, fromVer, rbErr := update.RecordStartupAttempt(earlyPaths.StateDir, version()); rolled {
			earlyLogPath := config.Default().LogFilePath(earlyPaths.LogDir)
			if rbErr != nil && !errors.Is(rbErr, update.ErrBlacklistWriteFailed) {
				return a.failf(ExitError, "%s", a.t("cli.update.rollback_err", rbErr))
			}
			update.WriteRollbackDiskLog(earlyLogPath, version(), fromVer, "repeated startup failures before health window elapsed")
			if rbErr != nil {
				a.printf("%s", a.t("cli.settings.warning", rbErr.Error()))
			}
			a.printf("%s", a.t("cli.update.rolled_back", version(), fromVer))
			return ExitError
		}
		recordedAttempt = true
		defer func() {
			// Clean exits (0, already running, or handoff) never count as crashes.
			// Under the foreground supervisor, the supervisor itself decrements
			// Attempts on clean exit so we do not double-decrement.
			if recordedAttempt && os.Getenv(supervisor.EnvSupervised) != "1" &&
				(exitCode == ExitOK || exitCode == ExitAlreadyRunning || exitCode == supervisor.ExitUpdateHandoff) {
				update.DecrementStartupAttempt(earlyPaths.StateDir, version())
			}
		}()
	}

	testMaybeCrashOnRun(version())

	cfg, _, ok := a.loadConfigOrExit()
	if !ok {
		return ExitUsage
	}
	if warn := configFilePermissionWarning(); warn != "" {
		a.printf("%s", a.t("cli.settings.warning", translateConfigErr(a.cat(), warn)))
	}

	paths, err := contract.Resolve(version())
	if err != nil {
		return a.failf(ExitError, "%s", a.t("cli.paths.resolve_err", err))
	}
	if err := paths.EnsureDirs(); err != nil {
		return a.failf(ExitError, "%s", a.t("cli.run.create_dirs_err", err))
	}

	adapter := testOverrideAdapter(wifi.New())

	// First run: no config file yet; run on safe defaults + tell the user.
	firstRunNotice := func() {
		if !configFileExists() {
			a.printf("%s", a.t("cli.run.using_defaults"))
		}
	}
	// noConnection reports a start without any network to work with.
	noConnection := func(c context.Context) bool {
		device, _ := wifi.Device(c, adapter, cfg.Device)
		status, _ := adapter.Status(c, device)
		// A cancelled query (Ctrl+C) says nothing about the connection.
		return c.Err() == nil && !status.Connected && !status.PermissionDenied && cfg.SSID == ""
	}
	// The daemon asks only after it holds its lock (see OnLockAcquired), so
	// that `stop` finds it while the system is still answering.
	if once {
		firstRunNotice()
		if noConnection(ctx) {
			return a.failf(ExitNoConnection, "%s", a.t("cli.run.once_no_conn"))
		}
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
		Lang:          a.cat().Lang(),
	})
	if err != nil {
		return a.failf(ExitError, "%s", a.t("cli.run.init_logger_err", err))
	}
	defer closer.Close()

	// Cancellation.
	signals := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) { // closing the terminal, unless started with nohup
		signals = append(signals, syscall.SIGHUP)
	}
	runCtx, stop := signal.NotifyContext(ctx, signals...)
	defer stop()

	// macOS: if running under the foreground supervisor, exit cleanly if the
	// parent supervisor dies unexpectedly.
	supervisor.WatchParentPipe(runCtx, stop)

	// If this process started with a pending update (e.g. after a reboot
	// without the original supervisor), mark it healthy once the 90s window
	// elapses without crashing.
	if !once {
		testSignalReady(version())
		if p, ok := update.LoadPending(paths.StateDir); ok && p.ToVersion == version() {
			hw := update.EffectiveHealthWindow(testOverrideHealthWindow())
			healthTimer := time.AfterFunc(hw, func() {
				_ = update.CompletePending(paths.StateDir, p.ToVersion)
			})
			defer healthTimer.Stop()
		}
	}

	replace := false
	var lockWait time.Duration
	if !once {
		replace = hasFlag(args, "--replace")
		if os.Getenv(supervisor.EnvSupervised) == "1" {
			// Give a finishing parent or transient Windows AV/indexer handle a
			// brief window to release the lock during update handoff. Plain `run`
			// keeps lockWait=0 and exits 4 immediately if another instance runs.
			lockWait = 5 * time.Second
		}
	}
	err = flow.RunDaemon(runCtx, flow.Options{
		Cfg:      cfg,
		Paths:    paths,
		Adapter:  adapter,
		Logger:   logger,
		Once:     once,
		Replace:  replace,
		LockWait: lockWait,
		Probe:    testOverrideProbe(),
		OnLockAcquired: func() {
			update.CleanupOnStartup(initialExePath, paths.StateDir)
			firstRunNotice()
			if noConnection(runCtx) {
				a.printf("%s", a.t("cli.run.warn_no_conn"))
			}
		},
		UpdateCheck: func(c context.Context) update.Result {
			// With auto-update the wait timer asks GitHub itself; a day-old
			// cache here would make the two disagree.
			return update.Check(c, version(), paths.StateDir, cfg.AutoUpdateEnabled, version())
		},
		PrepareUpdate: func(c context.Context) (*update.PreparedUpdate, error) {
			p, pErr := update.PrepareUpdate(c, update.ApplyOptions{
				CurrentVersion:   version(),
				ExePath:          initialExePath,
				StateDir:         paths.StateDir,
				ApplyNow:         false,
				AllowNonOfficial: testAllowNonOfficial(),
				SoakDuration:     testOverrideSoakDuration(),
				HealthWindow:     testOverrideHealthWindow(),
			})
			if pErr != nil {
				return nil, pErr
			}
			return &p, nil
		},
		CommitUpdate: func(c context.Context, prep *update.PreparedUpdate) (flow.AutoUpdateResult, error) {
			res, cErr := update.CommitPreparedUpdate(c, prep)
			if cErr != nil {
				return flow.AutoUpdateResult{Error: cErr.Error()}, cErr
			}
			return flow.AutoUpdateResult{
				Applied:     res.Applied,
				FromVersion: res.FromVersion,
				ToVersion:   res.ToVersion,
				Warning:     res.Warning,
			}, nil
		},
	})

	if errors.Is(err, flow.ErrUpdateHandoff) {
		closer.Close()
		if os.Getenv(supervisor.EnvSupervised) == "1" {
			return supervisor.ExitUpdateHandoff
		}
		// Never call os.Executable() after swapping (Linux /proc/self/exe
		// appends " (deleted)" once the original inode is unlinked).
		exePath := initialExePath
		if p, ok := update.LoadPending(paths.StateDir); ok && p.BinaryPath != "" {
			exePath = p.BinaryPath
		}
		if exePath == "" {
			return a.failf(ExitError, "cannot resolve updated binary path")
		}
		childArgs := append([]string{"run"}, args...)
		return supervisor.Run(ctx, supervisor.Options{
			BinaryPath:   exePath,
			Args:         childArgs,
			StateDir:     paths.StateDir,
			LogPath:      logPath,
			HealthWindow: testOverrideHealthWindow(),
			Stdin:        a.In,
			Stdout:       a.Out,
			Stderr:       a.ErrOut,
			OnRollback: func(failedVer, restoredVer string) {
				a.printf("%s", a.t("cli.update.rolled_back", failedVer, restoredVer))
			},
		})
	}

	if err == flow.ErrAlreadyRunning {
		return a.failf(ExitAlreadyRunning, "%s", a.t("cli.run.already_running"))
	}
	if errors.Is(err, lockfile.ErrUnverifiedInstance) {
		return a.failf(ExitAlreadyRunning, "%s", a.t("cli.run.unverified_instance"))
	}
	if errors.Is(err, lockfile.ErrReplaceTimeout) {
		return a.failf(ExitAlreadyRunning, "%s", a.t("cli.run.replace_timeout"))
	}
	if err == flow.ErrNoConnection {
		return a.failf(ExitNoConnection, "%s", a.t("cli.run.no_connection"))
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

	adapter := testOverrideAdapter(wifi.New())
	device, _ := wifi.Device(ctx, adapter, cfg.Device)

	result, err := probe.Run(ctx, adapter, device, cfg)
	if err != nil {
		return a.failf(ExitError, "%s", a.t("cli.probe.failed", err))
	}

	if jsonOut {
		return a.emitJSON(result)
	}
	a.printf("%s", a.t("cli.probe.header"))
	a.printf("%s", a.t("cli.probe.l2_link", orDefault(result.Layers.L2Link, a.t("common.unknown"))))
	if result.Link.Connected {
		a.printf("%s", a.t("cli.probe.network", orDefault(logx.SafeSSID(result.Link.SSID), a.t("cli.status.none"))))
	} else {
		a.printf("%s", a.t("cli.probe.not_connected"))
	}
	a.printf("%s", a.t("cli.probe.l3_ip", formatLinkIP(result.Link.IPv4, result.Link.IPv6, a.t("cli.probe.no_ip"))))
	a.printf("%s", a.t("cli.probe.gateway", orDefault(result.Link.Gateway, a.t("common.unknown"))))
	a.printf("%s", a.t("cli.probe.l7_dns", result.Layers.L7DNS))
	a.printf("%s", a.t("cli.probe.l7_http", result.Layers.L7HTTP))
	a.printf("%s", a.t("cli.probe.l7_kind", result.L7.Kind))
	if result.L7.Detail != "" {
		a.printf("%s", a.t("cli.probe.detail", result.L7.Detail))
	}
	if result.L7.Err != "" {
		a.printf("%s", a.t("cli.probe.error", result.L7.Err))
	}
	return ExitOK
}

func (a *App) cmdCurrent(ctx context.Context, args []string) int {
	jsonOut := hasFlag(args, "--json")
	adapter := testOverrideAdapter(wifi.New())
	if cfg, _, err := config.Load(); err == nil { // only for the device; a broken file is not fatal here
		a.setLang(cfg.Language)
		return a.cmdCurrentWithDevice(ctx, adapter, cfg.Device, jsonOut)
	}
	return a.cmdCurrentWithDevice(ctx, adapter, "", jsonOut)
}

func (a *App) cmdCurrentWithDevice(ctx context.Context, adapter wifi.Adapter, device string, jsonOut bool) int {
	status, err := adapter.Status(ctx, device)
	if err != nil {
		return a.failf(ExitError, "%s", a.t("cli.current.status_err", err))
	}
	if jsonOut {
		return a.emitJSON(status)
	}
	if !status.Connected {
		a.printf("%s", a.t("cli.current.not_connected"))
		return ExitOK
	}
	a.printf("%s", a.t("cli.current.network", orDefault(logx.SafeSSID(status.SSID), a.t("cli.status.none"))))
	a.printf("%s", a.t("cli.current.device", status.Device))
	if status.BSSID != "" {
		a.printf("%s", a.t("cli.current.bssid"))
	}
	a.printf("%s", a.t("cli.current.ipv4", status.IPv4))
	if status.IPv6 != "" {
		a.printf("%s", a.t("cli.current.ipv6", status.IPv6))
	}
	a.printf("%s", a.t("cli.current.gateway", status.Gateway))
	a.printf("%s", a.t("cli.current.rssi", status.RSSIDBM))
	return ExitOK
}

func (a *App) cmdStatus(ctx context.Context, args []string) int {
	jsonOut := hasFlag(args, "--json")

	if cfg, cfgPath, err := config.Load(); err != nil {
		printConfigError(a, cfgPath, err)
		return ExitUsage
	} else {
		a.setLang(cfg.Language)
	}

	paths, err := contract.Resolve(version())
	if err != nil {
		return a.failf(ExitError, "%s", a.t("cli.paths.resolve_err", err))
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
	noneVal := a.t("cli.status.none")
	stateLabel := statusStateLabel(a.cat(), snap.State)
	runningLabel := a.t("cli.status.running_false")
	if snap.Running {
		runningLabel = a.t("cli.status.running_true")
	}
	if !snap.Running && snap.LastCheckAt != "" {
		// The snapshot is from an earlier run: never show it as the current state.
		stateLabel = a.t("cli.status.state_stale", stateLabel)
	}
	a.printf("%s", a.t("cli.status.state", stateLabel))
	a.printf("%s", a.t("cli.status.running", runningLabel))
	a.printf("%s", a.t("cli.status.network", orDefault(snap.Details.CurrentSSID, noneVal)))
	a.printf("%s", a.t("cli.status.target", orDefault(snap.Details.TargetSSID, a.t("cli.status.target_current"))))
	a.printf("%s", a.t("cli.status.ipv4", orDefault(snap.Details.IPv4, noneVal)))
	if snap.Details.IPv6 != "" {
		a.printf("%s", a.t("cli.status.ipv6", snap.Details.IPv6))
	}
	if snap.LastCheckAt != "" {
		if t, err := time.Parse(time.RFC3339, snap.LastCheckAt); err == nil {
			a.printf("%s", a.t("cli.status.last_check", t.Format(time.RFC3339)))
		} else {
			a.printf("%s", a.t("cli.status.last_check", snap.LastCheckAt))
		}
	}
	if snap.LastError != "" {
		a.printf("%s", a.t("cli.status.last_error", snap.LastError))
	}
	return ExitOK
}

func (a *App) cmdReconnect(ctx context.Context, args []string) int {
	cfg, _, ok := a.loadConfigOrExit()
	if !ok {
		return ExitUsage
	}

	adapter := testOverrideAdapter(wifi.New())
	device, _ := wifi.Device(ctx, adapter, cfg.Device)

	target := cfg.SSID
	if target == "" {
		if status, err := adapter.Status(ctx, device); err == nil {
			target = status.SSID
		}
	}
	if target == "" {
		return a.failf(ExitNoConnection, "%s", a.t("cli.reconnect.no_target"))
	}

	_ = adapter.Disconnect(ctx, device)
	if err := sleepShort(ctx, time.Second); err != nil {
		// On some systems disconnecting turns the radio off.
		restore, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_ = adapter.EnsureRadioOn(restore)
		return ExitOK
	}
	if err := adapter.Connect(ctx, device, target, cfg.ConnectTimeout()); err != nil {
		return a.failf(ExitError, "%s", a.t("cli.reconnect.failed", logx.SafeSSID(target), err))
	}
	a.printf("%s", a.t("cli.reconnect.requested", logx.SafeSSID(target)))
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
		return a.usageError("%s", a.t("cli.priority.usage"))
	}
	sub := args[0]
	rest := args[1:]

	cfg, path, ok := a.loadConfigOrExit()
	if !ok {
		return ExitUsage
	}
	adapter := testOverrideAdapter(wifi.New())

	switch sub {
	case "list":
		jsonOut := hasFlag(rest, "--json")
		profiles, err := adapter.ListSavedProfiles(ctx)
		if err != nil {
			return a.failf(ExitError, "%s", a.t("cli.priority.list_err", err))
		}
		if paths, err := contract.Resolve(version()); err == nil {
			profiles = flow.RememberedMetered(profiles, paths)
		}
		ranked := flow.RankProfiles(profiles, cfg)
		if jsonOut {
			return a.emitJSON(ranked)
		}
		if len(ranked) == 0 {
			a.printf("%s", a.t("cli.priority.empty"))
			return ExitOK
		}
		a.printPriority(ranked, cfg.ExcludeSSIDs)
		return ExitOK

	case "set":
		if len(rest) != 2 {
			return a.usageError("%s", a.t("cli.priority.set_usage"))
		}
		position, err := parseInt(rest[1])
		if err != nil || position < 1 {
			return a.usageError("%s", a.t("cli.priority.rank_int", rest[1]))
		}
		return a.movePriority(ctx, adapter, path, rest[0], position)

	case "remove":
		if len(rest) != 1 {
			return a.usageError("%s", a.t("cli.priority.remove_usage"))
		}
		return a.movePriority(ctx, adapter, path, rest[0], 0)

	case "system":
		// The only priority command that changes the computer.
		if len(rest) != 2 {
			return a.usageError("%s", a.t("cli.priority.system_usage"))
		}
		value, err := parseInt(rest[1])
		if err != nil {
			return a.usageError("%s", a.t("cli.priority.system_int", rest[1]))
		}
		if err := adapter.SetProfilePriority(ctx, rest[0], value); err != nil {
			if errors.Is(err, wifi.ErrProfileNotFound) {
				return a.failf(ExitError, "%s", a.t("cli.priority.not_found", logx.SafeSSID(rest[0])))
			}
			a.printf("%s", a.t("cli.priority.set_hint"))
			return a.failf(ExitError, "%s", a.t("cli.priority.set_err", err))
		}
		ok := "cli.priority.system_ok"
		if runtime.GOOS == "windows" {
			ok = "cli.priority.system_ok_position"
		}
		a.printf("%s", a.t(ok, logx.SafeSSID(rest[0]), value))
		return ExitOK

	case "autoconnect":
		// Changes the computer, like "system".
		if len(rest) != 2 || rest[0] == "" || (rest[1] != "on" && rest[1] != "off") {
			return a.usageError("%s", a.t("cli.priority.autoconnect_usage"))
		}
		on := rest[1] == "on"
		if err := adapter.SetProfileAutoconnect(ctx, rest[0], on); err != nil {
			if errors.Is(err, wifi.ErrProfileNotFound) {
				return a.failf(ExitError, "%s", a.t("cli.priority.not_found", logx.SafeSSID(rest[0])))
			}
			a.printf("%s", a.t("cli.priority.set_hint"))
			return a.failf(ExitError, "%s", a.t("cli.priority.autoconnect_err", err))
		}
		a.printf("%s", a.t("cli.priority.autoconnect_"+rest[1], logx.SafeSSID(rest[0])))
		if !on {
			a.printf("%s", a.t("cli.priority.autoconnect_still_used"))
		}
		return ExitOK

	default:
		return a.usageError("%s", a.t("cli.priority.unknown_sub", sub))
	}
}

// movePriority changes WiFi Sentinel's own network order; position 0 removes.
func (a *App) movePriority(ctx context.Context, adapter wifi.Adapter, path, ssid string, position int) int {
	ssid = strings.TrimSpace(ssid)
	if ssid == "" {
		return a.usageError("%s", a.t("cli.priority.usage"))
	}
	if path == "" {
		p, err := config.DefaultPath()
		if err != nil {
			return a.failf(ExitError, "%s", a.t("cli.priority.set_err", err))
		}
		path = p
	}
	list, err := config.MovePriority(path, ssid, position)
	if err != nil {
		return a.failf(ExitError, "%s", a.t("cli.priority.set_err", err))
	}
	if len(list) == 0 {
		a.printf("%s", a.t("cli.priority.order_empty"))
	} else {
		shown := make([]string, len(list))
		for i, name := range list {
			shown[i] = fmt.Sprintf("%d. %s", i+1, logx.SafeSSID(name))
		}
		a.printf("%s", a.t("cli.priority.order", strings.Join(shown, ", ")))
	}
	if position > 0 {
		if profiles, err := adapter.ListSavedProfiles(ctx); err == nil && !slices.ContainsFunc(profiles, func(p wifi.SavedProfile) bool { return strings.EqualFold(p.SSID, ssid) }) {
			a.printf("%s", a.t("cli.priority.not_saved", logx.SafeSSID(ssid)))
		}
	}
	if os.Getenv("WIFISENTINEL_PRIORITY") != "" {
		a.printf("%s", a.t("cli.priority.env_wins"))
	}
	a.printf("%s", a.t("cli.priority.own_only"))
	return ExitOK
}

func (a *App) printPriority(ranked []flow.RankedProfile, excluded []string) {
	w := tabwriter.NewWriter(a.ErrOut, 0, 2, 2, ' ', 0)
	fmt.Fprintf(w, "\t%s\t%s\t%s\t%s\n", a.t("cli.priority.col_order"), a.t("cli.priority.col_network"), a.t("cli.priority.col_system"), a.t("cli.priority.col_note"))
	for _, p := range ranked {
		var notes []string
		if p.Metered {
			notes = append(notes, a.t("cli.priority.note_metered"))
		}
		if p.Saved && !p.Autoconnect {
			notes = append(notes, a.t("cli.priority.note_manual"))
		}
		if slices.ContainsFunc(excluded, func(n string) bool { return strings.EqualFold(n, p.SSID) }) {
			notes = append(notes, a.t("cli.priority.note_excluded"))
		}
		active, position, system := "", "-", "-"
		if p.Active {
			active = "*"
		}
		if p.Position > 0 {
			position = strconv.Itoa(p.Position)
		}
		if p.Saved {
			system = strconv.Itoa(p.Priority)
			if !p.Usable {
				notes = append(notes, a.t("cli.priority.note_never"))
			}
		} else {
			notes = append(notes, a.t("cli.priority.note_unsaved"))
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", active, position, truncate(logx.SafeSSID(p.SSID), 32), system, strings.Join(notes, ", "))
	}
	w.Flush()
	a.printf("%s", a.t("cli.priority.legend"))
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
			return a.usageError("%s", a.t("cli.logs.tail_int", v))
		}
		n = num
	} else {
		for _, arg := range args { // `logs 20`
			if arg == "--detail" || arg == "--json" {
				continue
			}
			num, err := parseInt(arg)
			if err != nil || num < 1 {
				return a.usageError("%s", a.t("cli.logs.unexpected", arg))
			}
			n = num
		}
	}
	paths, err := contract.Resolve(version())
	if err != nil {
		return a.failf(ExitError, "%v", err)
	}
	cfg, _, cfgErr := config.Load()
	if cfgErr == nil {
		a.setLang(cfg.Language)
	}
	logPath := cfg.LogFilePath(paths.LogDir)

	stream := logx.StreamMain
	if hasFlag(args, "--detail") {
		stream = logx.StreamDetail
	}
	lines, err := logx.Tail(logPath, stream, n)
	jsonOut := hasFlag(args, "--json")
	if jsonOut && errors.Is(err, os.ErrNotExist) {
		return a.emitJSON([]string{})
	}
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			a.printf("%s", a.t("cli.logs.no_log", filepath.Dir(logPath)))
			return ExitOK
		}
		return a.failf(ExitError, "%s", a.t("cli.logs.read_err", err))
	}
	if jsonOut {
		// Machine readers may show or forward these lines: always masked.
		salt, err := logx.NewSalt()
		if err != nil {
			return a.failf(ExitError, "%v", err)
		}
		redactor := logx.NewRedactor(logx.LevelStandard, salt)
		masked := make([]string, 0, len(lines))
		for _, line := range lines {
			masked = append(masked, redactor.Line(line))
		}
		return a.emitJSON(masked)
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
		return a.usageError("%s", a.t("cli.logs.level_invalid", level))
	}
	yes := hasFlag(args, "--yes")
	out := flagValue(args, "--out", flagValue(args, "--output", ""))

	paths, err := contract.Resolve(version())
	if err != nil {
		return a.failf(ExitError, "%v", err)
	}
	cfg, _, cfgErr := config.Load()
	if cfgErr == nil {
		a.setLang(cfg.Language)
	}
	logPath := cfg.LogFilePath(paths.LogDir)

	opts := logx.ExportOptions{
		LogPath:    logPath,
		Level:      level,
		OutputPath: out,
		Yes:        yes,
		Out:        a.ErrOut,
		In:         a.In,
		Version:    version(),
		OS:         runtimeOS(),
		Arch:       runtimeArch(),
		Lang:       a.cat().Lang(),
	}

	written, err := logx.Export(opts)
	if err != nil {
		if err == logx.ErrCancelled {
			a.printf("%s", a.t("cli.logs.cancelled"))
			return ExitOK
		}
		return a.failf(ExitError, "%v", err)
	}
	a.printf("%s", a.t("cli.logs.written", written))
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
		return a.usageError("%s", a.t("cli.open.usage"))
	}
	if target == "" {
		return a.failf(ExitError, "%s", a.t("cli.open.no_path"))
	}
	if _, err := os.Stat(target); errors.Is(err, os.ErrNotExist) {
		if what == "config" {
			return a.failf(ExitError, "%s", a.t("cli.open.no_config", target))
		}
		return a.failf(ExitError, "%s", a.t("cli.open.not_exist", target))
	}
	if err := openPath(target); err != nil {
		a.printf("%s", a.t("cli.open.path_line", target))
		return a.failf(ExitError, "%s", a.t("cli.open.failed", err))
	}
	a.printf("%s", a.t("cli.open.opening", target))
	return ExitOK
}

var openPath = open.Open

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

func statusStateLabel(cat *i18n.Catalog, st string) string {
	key := "cli.status.state." + st
	if val := cat.T(key); val != key {
		return val
	}
	return st
}
