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
			lockfile.WatchStop(daemonCtx, opts.Paths.LockFile, meta.InstanceID, stopPollInterval, func() {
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
	disablePowerSave := func() {
		if err := opts.Adapter.DisablePowerSave(daemonCtx, device, ""); err != nil {
			if errors.Is(err, wifi.ErrNotSupported) {
				logger.Debug("disable power save not supported on this adapter; continuing", "err", err)
			} else {
				logger.Warn("disable power save not available; continuing", "err", err)
			}
		}
	}
	if device != "" {
		disablePowerSave()
	}

	if !opts.Once {
		reportUncleanStop(opts.Paths, logger)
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

	decisions := decisionLogger{logger: logger, rssiWarn: opts.Cfg.RSSIWarnDBM}
	statusFailures := 0
	// saveStopped rewrites the last snapshot with running=false. It stays a
	// no-op until the first complete cycle.
	saveStopped := func() {}

	cycles := 0
	resumed := false // the computer slept during the last pause
	for {
		if daemonCtx.Err() != nil {
			saveStopped()
			logger.Info("stopped by signal")
			return nil
		}
		cycles++
		at := time.Now()

		// The device can appear after the start (USB adapter, slow driver).
		if device == "" {
			if found, err := opts.Adapter.DetectDevice(daemonCtx); err == nil && found != "" {
				device, executor.Device = found, found
				logger.Info("wireless device found", "device", device)
				disablePowerSave()
			}
		}

		status, statusErr := opts.Adapter.Status(daemonCtx, device)
		noDevice := device == "" && !status.Connected
		if noDevice {
			// The state machine reports it; do not repeat it on every check.
			logger.Debug("no wireless device", "err", statusErr)
		} else if statusErr != nil {
			// Status problems are observations, not reasons to stop the
			// protection loop; permission problems are reported.
			logger.Warn("status read failed", "err", statusErr)
			// One failed OS call does not mean the link is down. Wait for
			// offline_limit failures in a row before treating it as a
			// disconnect, so a healthy connection is never torn down.
			if !opts.Once && daemonCtx.Err() == nil && !status.PermissionDenied &&
				!errors.Is(statusErr, wifi.ErrNoDevice) && !errors.Is(statusErr, wifi.ErrLocationPermission) {
				statusFailures++
				if statusFailures < opts.Cfg.OfflineLimit && (opts.MaxLoops <= 0 || cycles < opts.MaxLoops) {
					if !waitOrDone(daemonCtx, opts.Cfg.Interval()) {
						saveStopped()
						logger.Info("stopped by signal")
						return nil
					}
					continue
				}
			}
		} else {
			statusFailures = 0
		}
		l2ok := status.Connected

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

		// A stop request kills the OS commands above, which then look like a
		// lost link. Never decide or recover on such a reading.
		if daemonCtx.Err() != nil {
			saveStopped()
			logger.Info("stopped by signal")
			return nil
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
		if cycles%10 == 1 || !l2ok { // a lost link needs a fresh scan
			refreshProfiles(at)
		}
		current := status.SSID
		if current == "" {
			current = m.LostTarget(visible) // never offer the lost network as its own backup
		}
		candidate = SelectCandidate(markMetered(profiles, m.MeteredNetworks()), opts.Cfg, m.Cooldowns(at), current, at, visible)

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
			Resumed:   resumed,
			Once:      opts.Once,
			NoDevice:  noDevice,
		}

		decision := m.Observe(obs)
		layers := probeLayers(pres, status, statusErr)
		decisions.log(at, decision, layers, obs, pres.DurationMS)
		saveStopped = func() {
			saveRuntime(opts, m, executor.Limiter, logger, time.Now(), status, obs, decision, layers, pres.L7.URL, false, "")
		}

		// Execute actions in order. Recovery errors are logged; the state
		// machine retries on later cycles; they are not fatal.
		for _, action := range decision.Actions {
			if action.Kind == state.ActionNone || action.Kind == state.ActionWait {
				continue
			}
			if daemonCtx.Err() != nil {
				saveStopped()
				logger.Info("stopped by signal")
				return nil
			}
			started := time.Now()
			err := executor.Execute(daemonCtx, action)
			took := time.Since(started).Round(time.Millisecond).String()
			if err == nil {
				logger.Info("recovery action done", "kind", action.Kind, "reason", action.Reason, "took", took)
			} else if daemonCtx.Err() != nil {
				saveStopped()
				logger.Info("stopped by signal", "interrupted", action.Kind)
				return nil
			} else {
				if errors.Is(err, rec.ErrRateLimit) {
					// The executor has already warned about the limit.
					logger.Debug("recovery action skipped", "kind", action.Kind, "reason", action.Reason, "err", err)
				} else {
					logger.Warn("recovery action failed", "kind", action.Kind, "reason", action.Reason, "took", took, "err", err)
				}
				m.NoteRecoverFailure(action, decision.Recovery, errors.Is(err, rec.ErrRateLimit), at)
			}
		}

		// Portal reminder every 10 minutes while a login page blocks the way.
		if m.State() == state.PortalBlocked && l7kind == probe.KindPortal && at.Sub(lastPortalReminder) >= 10*time.Minute {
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

		saveRuntime(opts, m, executor.Limiter, logger, at, status, obs, decision, layers, pres.L7.URL, !opts.Once, probeErr(pres))

		if opts.Once {
			return nil
		}
		if opts.MaxLoops > 0 && cycles >= opts.MaxLoops {
			return nil
		}

		pause, pauseStart := sleepFor(decision, opts.Cfg.Interval()), time.Now()
		if !waitOrDone(daemonCtx, pause) {
			saveStopped()
			logger.Info("stopped by signal")
			return nil
		}
		slept := sleptFor(pauseStart, time.Now(), pause)
		resumed = slept > 0
		if resumed {
			logger.Info("the computer was asleep", "slept_for", slept.Round(time.Second).String())
		}
	}
}

// stopPollInterval is how often a running daemon looks for a replace request.
// It is short enough for `run --replace` (15 s budget) and rare enough not to
// keep a laptop CPU awake.
const stopPollInterval = 250 * time.Millisecond

// sleepFor returns the pause before the next cycle. Passive waits (cooldown,
// slow retry) are capped at one poll interval, so a network that comes back by
// itself is noticed quickly. The backoff after a recovery action is kept in
// full; otherwise max_backoff_sec would have no effect.
func sleepFor(d state.Decision, interval time.Duration) time.Duration {
	if d.Wait <= 0 {
		return interval
	}
	if len(d.Actions) == 0 && d.Wait > interval {
		return interval
	}
	return d.Wait
}

// sleepTolerance separates real sleep from a timer that fired a little late.
const sleepTolerance = 10 * time.Second

// sleptFor returns how long the computer was asleep during a pause. It compares
// wall clock times, because the monotonic clock can stop during sleep.
func sleptFor(start, end time.Time, planned time.Duration) time.Duration {
	if extra := end.Round(0).Sub(start.Round(0)) - planned; extra > sleepTolerance {
		return extra
	}
	return 0
}

// waitOrDone sleeps for d and reports false when ctx ended first.
func waitOrDone(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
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
