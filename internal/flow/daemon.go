package flow

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/contract"
	"github.com/Mefamex/wifisentinel/internal/lockfile"
	"github.com/Mefamex/wifisentinel/internal/logx"
	"github.com/Mefamex/wifisentinel/internal/probe"
	rec "github.com/Mefamex/wifisentinel/internal/recover"
	"github.com/Mefamex/wifisentinel/internal/state"
	"github.com/Mefamex/wifisentinel/internal/update"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

// ErrAlreadyRunning means another instance holds the lock.
var ErrAlreadyRunning = lockfile.ErrLocked

// ErrNoConnection means no Wi-Fi network and no target SSID (CLI exit 3).
var ErrNoConnection = fmt.Errorf("no wireless connection and no target SSID configured")

// Options configures a run.
type Options struct {
	Cfg            config.Config
	Paths          contract.Paths
	Adapter        wifi.Adapter
	Logger         *slog.Logger
	Device         string
	Once           bool
	Replace        bool
	ReplaceTimeout time.Duration // default 15s when Replace is true
	Rate           *rec.RateLimiter
	MaxLoops       int // 0 = unlimited; tests set a bound
	Probe          func(ctx context.Context, adapter wifi.Adapter, device string, cfg config.Config) (probe.Result, error)

	// UpdateCheck, when non-nil, is called at most once per 24h while the
	// state is Healthy and Cfg.UpdateCheckEnabled is true. nil disables it.
	UpdateCheck func(ctx context.Context) update.Result
}

// RunDaemon runs the protection loop. With Once it performs a single cycle.
func RunDaemon(ctx context.Context, opts Options) error {
	if opts.Adapter == nil {
		return fmt.Errorf("nil adapter")
	}
	if opts.Logger == nil {
		opts.Logger = logx.Discard()
	}
	logger := opts.Logger

	device, err := resolveDevice(ctx, opts.Adapter, opts.Cfg.Device, opts.Device)
	if err != nil {
		if opts.Once {
			return fmt.Errorf("%w: %v", ErrNoConnection, err)
		}
		logger.Warn("no wireless device; will retry", "err", err)
		device = opts.Cfg.Device
	}

	var lock *lockfile.Lock
	var meta lockfile.InstanceMeta
	if opts.Replace && !opts.Once {
		lock, meta, err = lockfile.AcquireWithReplace(ctx, opts.Paths.LockFile, opts.ReplaceTimeout)
		if err != nil {
			return err
		}
	} else {
		lock, err = lockfile.Acquire(opts.Paths.LockFile)
		if err != nil {
			if errors.Is(err, lockfile.ErrLocked) {
				return ErrAlreadyRunning
			}
			return fmt.Errorf("acquire lock %s: %w", opts.Paths.LockFile, err)
		}
		meta = lockfile.NewInstanceMeta()
		_ = lockfile.WriteMeta(opts.Paths.LockFile, meta)
	}
	defer func() {
		lockfile.RemoveMetaIfMatch(opts.Paths.LockFile, meta.InstanceID)
		_ = lock.Close()
	}()

	daemonCtx, cancelDaemon := context.WithCancel(ctx)
	watchDone := make(chan struct{})
	if !opts.Once {
		go func() {
			defer close(watchDone)
			lockfile.WatchStop(daemonCtx, opts.Paths.LockFile, meta.InstanceID, 50*time.Millisecond, func() {
				logger.Info("replacement stop request received; shutting down gracefully")
				cancelDaemon()
			})
		}()
	} else {
		close(watchDone)
	}
	defer func() {
		cancelDaemon()
		<-watchDone
	}()

	m := state.New(opts.Cfg)
	var restoredRateActions, restoredRateRadio []time.Time
	if persisted, err := state.LoadPersisted(MachineStateFile(opts.Paths)); err == nil {
		m.Restore(persisted)
		restoredRateActions = persisted.RateActions
		restoredRateRadio = persisted.RateRadioCycles
	} else {
		logger.Warn("could not restore runtime state; starting fresh", "err", err)
	}

	executor := rec.New(opts.Adapter, device, opts.Cfg, logger, opts.Rate)
	if len(restoredRateActions) > 0 || len(restoredRateRadio) > 0 {
		executor.Limiter.Restore(restoredRateActions, restoredRateRadio)
	}

	// Best-effort: keep Wi-Fi power saving off. Never blocks recovery.
	if err := opts.Adapter.DisablePowerSave(daemonCtx, device, ""); err != nil {
		if errors.Is(err, wifi.ErrNotSupported) {
			logger.Debug("disable power save not supported on this adapter; continuing", "err", err)
		} else {
			logger.Warn("disable power save not available; continuing", "err", err)
		}
	}

	logger.Info("wifisentinel started", "state", string(m.State()), "interval_sec", opts.Cfg.IntervalSec)

	var profiles []wifi.SavedProfile
	var visible []string
	refreshProfiles := func(at time.Time) {
		if p, err := opts.Adapter.ListSavedProfiles(daemonCtx); err == nil {
			profiles = p
		} else {
			logger.Debug("list saved profiles failed", "err", err)
		}
		if v, err := opts.Adapter.VisibleSSIDs(daemonCtx, device); err == nil {
			visible = v
		} else {
			visible = nil
		}
	}
	refreshProfiles(time.Now())

	// Portal reminders + keep-alive scheduling.
	var lastPortalReminder time.Time
	var lastKeepalive time.Time
	var lastUpdateCheck time.Time

	cycles := 0
	for {
		if daemonCtx.Err() != nil {
			logger.Info("stopped by signal")
			return nil
		}
		cycles++
		at := time.Now()

		status, statusErr := opts.Adapter.Status(daemonCtx, device)
		if statusErr != nil {
			// Status problems are observations, not reasons to stop the
			// protection loop; permission problems are reported.
			logger.Warn("status read failed", "err", statusErr)
		}
		l2ok := status.Connected
		// If the adapter cannot read details (e.g. permission denied) we do
		// not pretend everything is disconnected.
		if statusErr != nil && status.SSID == "" && !status.PermissionDenied && l2ok {
			l2ok = true
		}

		var pres probe.Result
		if l2ok && status.IPv4 != "" {
			probeFn := opts.Probe
			if probeFn == nil {
				probeFn = probe.Run
			}
			pres, _ = probeFn(daemonCtx, opts.Adapter, device, opts.Cfg)
			// probe.Run re-reads status; prefer its view when complete.
			if pres.Link.SSID != "" {
				status = pres.Link
			}
		}

		l7kind := probe.KindSkipped
		l7err := ""
		if pres.L7.Kind != "" {
			l7kind = pres.L7.Kind
			if pres.L7.Err != "" {
				l7err = pres.L7.Err
			} else if pres.L7.Detail != "" {
				l7err = pres.L7.Detail
			}
		}

		helper := state.HelperUnknown
		if !opts.Cfg.PortalHelperStatusCmd.Empty() &&
			(m.State() == state.PortalGrace || m.State() == state.PortalBlocked) {
			helper = RunPortalHelper(daemonCtx, opts.Cfg.PortalHelperStatusCmd)
		}

		// Candidate selection for failover/failback.
		var candidate *wifi.SavedProfile
		if cycles%10 == 1 || cycles == 1 {
			refreshProfiles(at)
		}
		candidate = SelectCandidate(profiles, opts.Cfg, m.Cooldowns(at), status.SSID, at, visible)

		obs := state.Observation{
			At:        at,
			Link:      status,
			L2OK:      l2ok,
			L3OK:      status.IPv4 != "",
			L7:        l7kind,
			L7Err:     l7err,
			Helper:    helper,
			Candidate: candidate,
			Visible:   visible,
			RSSIDBM:   status.RSSIDBM,
		}

		decision := m.Observe(obs)
		logDecision(logger, decision)

		// Execute actions in order. Recovery errors are logged; the state
		// machine retries on later cycles; they are not fatal.
		for _, action := range decision.Actions {
			if action.Kind == state.ActionNone || action.Kind == state.ActionWait {
				continue
			}
			if daemonCtx.Err() != nil {
				saveRuntime(opts, m, executor.Limiter, logger, at, status, obs, decision, probeLayers(pres, status, statusErr), pres.L7.URL, false, "")
				logger.Info("stopped by signal", "err", daemonCtx.Err())
				return nil
			}
			if err := executor.Execute(daemonCtx, action); err != nil {
				logger.Warn("recovery action failed", "kind", action.Kind, "err", err)
				if action.Kind == state.ActionConnect || action.Kind == state.ActionFailover {
					target := action.SSID
					m.NoteRecoverFailure(target, at)
				}
				if daemonCtx.Err() != nil {
					saveRuntime(opts, m, executor.Limiter, logger, at, status, obs, decision, probeLayers(pres, status, statusErr), pres.L7.URL, false, "")
					logger.Info("stopped by signal", "err", daemonCtx.Err())
					return nil
				}
			}
		}

		// Portal reminder every 10 minutes while blocked.
		if m.State() == state.PortalBlocked && at.Sub(lastPortalReminder) >= 10*time.Minute {
			logger.Info("portal login still required", "network", logx.SafeSSID(status.SSID))
			lastPortalReminder = at
		}

		// Keep-alive.
		if opts.Cfg.KeepAliveSec > 0 && m.State() == state.Healthy && at.Sub(lastKeepalive) >= time.Duration(opts.Cfg.KeepAliveSec)*time.Second {
			if err := probe.KeepAlive(daemonCtx, opts.Cfg); err != nil {
				logger.Debug("keepalive failed", "err", err)
			}
			lastKeepalive = at
		}

		// Update check: healthy only, at most once per 24h, never in --once.
		if opts.UpdateCheck != nil && opts.Cfg.UpdateCheckEnabled && !opts.Once &&
			m.State() == state.Healthy && (lastUpdateCheck.IsZero() || at.Sub(lastUpdateCheck) >= 24*time.Hour) {
			lastUpdateCheck = at
			res := opts.UpdateCheck(daemonCtx)
			switch {
			case res.Error != "":
				logger.Debug("update check failed", "err", res.Error)
			case res.UpdateAvailable:
				logger.Info("update available", "current", res.Current, "latest", res.Latest, "url", res.URL)
			}
		}

		saveRuntime(opts, m, executor.Limiter, logger, at, status, obs, decision, probeLayers(pres, status, statusErr), pres.L7.URL, !opts.Once, probeErr(pres))

		if opts.Once {
			return nil
		}
		if opts.MaxLoops > 0 && cycles >= opts.MaxLoops {
			return nil
		}

		wait := decision.Wait
		if wait <= 0 || wait > opts.Cfg.Interval() {
			wait = opts.Cfg.Interval()
		}
		// Never sleep longer than one poll interval so passive health checks
		// and runtime.json updates continue even during long slow-retry waits.
		select {
		case <-daemonCtx.Done():
			saveRuntime(opts, m, executor.Limiter, logger, time.Now(), status, obs, decision, probeLayers(pres, status, statusErr), pres.L7.URL, false, "")
			logger.Info("stopped by signal")
			return nil
		case <-time.After(wait):
		}
	}
}

func resolveDevice(ctx context.Context, adapter wifi.Adapter, configured, override string) (string, error) {
	if override != "" {
		return override, nil
	}
	if configured != "" {
		return configured, nil
	}
	return adapter.DetectDevice(ctx)
}

func logDecision(logger *slog.Logger, d state.Decision) {
	level := d.Level
	if level == "" {
		level = "info"
	}
	msg := "state"
	if d.Message != "" {
		msg = d.Message
	}
	attrs := []any{"state", string(d.State)}
	if d.Message != "" && d.Message != msg {
		attrs = append(attrs, "detail", d.Message)
	}
	if len(d.Actions) > 0 {
		kinds := make([]string, 0, len(d.Actions))
		for _, a := range d.Actions {
			kinds = append(kinds, string(a.Kind))
		}
		attrs = append(attrs, "actions", kinds)
	}
	switch level {
	case "debug":
		logger.Debug(msg, attrs...)
	case "warn":
		logger.Warn(msg, attrs...)
	case "error":
		logger.Error(msg, attrs...)
	default:
		logger.Info(msg, attrs...)
	}
}

func saveRuntime(opts Options, m *state.Machine, limiter *rec.RateLimiter, logger *slog.Logger, at time.Time, status wifi.LinkStatus, obs state.Observation, d state.Decision, layers contract.Layers, probeURL string, running bool, lastError string) {
	// Contract snapshot -> runtime.json (atomic).
	snapshot := BuildSnapshot(opts.Cfg, m, at, status, obs, d, layers, running, lastError)
	snapshot.Details.ProbeURL = probeURL
	if err := writeStatusSnapshot(opts.Paths, snapshot); err != nil {
		logger.Warn("save status snapshot failed", "err", err)
	}
	// Internal machine persistence -> machine.json (atomic).
	persisted := m.Snapshot(at)
	if limiter != nil {
		persisted.RateActions, persisted.RateRadioCycles = limiter.Export()
	}
	if err := state.SavePersisted(MachineStateFile(opts.Paths), persisted); err != nil {
		logger.Warn("save machine state failed", "err", err)
	}
}

func probeLayers(p probe.Result, status wifi.LinkStatus, statusErr error) contract.Layers {
	if p.Layers.L2Link != "" {
		return p.Layers
	}
	layers := contract.Layers{
		L7DNS:  "skipped",
		L7HTTP: "skipped",
	}
	switch {
	case statusErr != nil && (errors.Is(statusErr, wifi.ErrLocationPermission) || status.PermissionDenied):
		layers.L2Link = "permission_denied"
	case statusErr != nil && errors.Is(statusErr, wifi.ErrNoDevice):
		layers.L2Link = "no_device"
	case statusErr != nil:
		layers.L2Link = "error"
	case status.PermissionDenied:
		layers.L2Link = "permission_denied"
	case status.Connected:
		layers.L2Link = "ok"
	default:
		layers.L2Link = "disconnected"
	}
	if layers.L2Link == "ok" {
		if status.IPv4 != "" {
			layers.L3IP = "ok"
		} else {
			layers.L3IP = "no_ip"
		}
	} else {
		layers.L3IP = "skipped"
	}
	return layers
}

func probeErr(p probe.Result) string {
	if p.Err != "" {
		return p.Err
	}
	if p.L7.Err != "" {
		return p.L7.Err
	}
	return ""
}
