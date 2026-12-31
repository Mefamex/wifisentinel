package flow

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/contract"
	"github.com/Mefamex/wifisentinel/internal/diag"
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

// ErrUpdateHandoff means a verified update was staged and swapped onto disk;
// the caller should hand off execution to the foreground supervisor (or return
// exit 75 if already supervised).
var ErrUpdateHandoff = fmt.Errorf("update ready; handoff requested")

// AutoUpdateResult is returned by Options.AutoUpdate.
type AutoUpdateResult struct {
	Applied     bool
	FromVersion string
	ToVersion   string
	Warning     string
	Error       string
}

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
	LockWait       time.Duration // bounded retry on ErrLocked (used by supervised update handoff; 0 = fail fast)
	Rate           *rec.RateLimiter
	MaxLoops       int // 0 = unlimited; tests set a bound
	Probe          func(ctx context.Context, adapter wifi.Adapter, device string, cfg config.Config) (probe.Result, error)

	// UpdateCheck, when non-nil, is called at most once per 24h while the
	// state is Healthy and Cfg.UpdateCheckEnabled is true. nil disables it.
	UpdateCheck func(ctx context.Context) update.Result

	// AutoUpdate, when non-nil and Cfg.UpdateCheckEnabled && Cfg.AutoUpdateEnabled,
	// runs synchronously at most once per 24h while Healthy (never in --once).
	// Prefer PrepareUpdate + CommitUpdate so downloads never block the monitor loop.
	AutoUpdate func(ctx context.Context) AutoUpdateResult

	// PrepareUpdate runs in a background goroutine (never blocking the Wi-Fi
	// monitor loop) to check soak, download, verify SHA-256, and run self-test.
	PrepareUpdate func(ctx context.Context) (*update.PreparedUpdate, error)

	// CommitUpdate runs on the main loop ONLY while Healthy to acquire the apply
	// lock, verify the on-disk binary version, and perform the atomic swap.
	CommitUpdate func(ctx context.Context, prep *update.PreparedUpdate) (AutoUpdateResult, error)

	// OnLockAcquired, when non-nil, runs once in daemon mode right after the
	// single-instance lock is acquired (e.g. cleaning interrupted update debris).
	OnLockAcquired func()

	// Diagnose collects the extra evidence after a failed check. nil runs the
	// real tests. It is not called when nothing records the result.
	Diagnose func(ctx context.Context, link wifi.LinkStatus) diag.Evidence
}

// RunDaemon runs the protection loop. With Once it performs a single cycle.
func RunDaemon(ctx context.Context, opts Options) error {
	if opts.Adapter == nil {
		return fmt.Errorf("nil adapter")
	}
	if opts.Logger == nil {
		opts.Logger = logx.Discard()
	}
	incident := &logx.Incident{}
	logger := incident.Attach(opts.Logger)
	detail := newDetailLog(logger, incident)

	lock, meta, err := acquireDaemonLock(ctx, opts)
	if err != nil {
		return err
	}
	defer func() {
		lockfile.RemoveMetaIfMatch(opts.Paths.LockFile, meta.InstanceID)
		_ = lock.Close()
	}()
	daemonCtx, cancelDaemon := context.WithCancel(detail.watch(ctx))
	defer detail.flush()
	watchDone := startStopWatcher(daemonCtx, opts, meta, logger, cancelDaemon)
	defer func() {
		cancelDaemon()
		<-watchDone
	}()

	if !opts.Once && opts.OnLockAcquired != nil {
		opts.OnLockAcquired()
	}

	// Only after the lock: these queries take seconds on some systems, and
	// `stop` must already find this instance.
	device, err := resolveDevice(daemonCtx, opts.Adapter, opts.Cfg.Device, opts.Device)
	if err != nil {
		if opts.Once {
			return fmt.Errorf("%w: %v", ErrNoConnection, err)
		}
		if daemonCtx.Err() == nil {
			logger.Warn("no wireless device; will retry", "err", err)
		}
		device = opts.Cfg.Device
	}

	m, executor := initDaemonState(opts, device, logger)
	r := &daemonRunner{
		opts:         opts,
		logger:       logger,
		detail:       detail,
		device:       device,
		m:            m,
		executor:     executor,
		decisions:    decisionLogger{logger: logger, rssiWarn: opts.Cfg.RSSIWarnDBM},
		saveStopped:  func() {},
		updatePrepCh: make(chan preparedUpdateMsg, 1),
	}
	defer func() {
		if r.pendingPrepared != nil {
			r.pendingPrepared.Cleanup()
			r.pendingPrepared = nil
		}
	}()

	if r.device != "" {
		r.disablePowerSave(daemonCtx)
	}
	if !opts.Once {
		reportUncleanStop(opts.Paths, logger)
	}
	logger.Info("wifisentinel started", "state", string(m.State()), "interval_sec", opts.Cfg.IntervalSec)

	r.refreshProfiles(daemonCtx)
	detail.flush()

	resumed := false // the computer slept during the last pause
	for {
		if daemonCtx.Err() != nil {
			r.stopAndLog()
			return nil
		}
		r.cycles++
		// Wall clock only: the monotonic clock stops during sleep, which would
		// keep cooldowns and slow retries of yesterday evening alive.
		at := time.Now().Round(0)

		r.detectLateDevice(daemonCtx)
		status, noDevice, retry, statusErr := r.readStatus(daemonCtx, at)
		if retry {
			if !waitOrDone(daemonCtx, opts.Cfg.Interval()) {
				r.stopAndLog()
				return nil
			}
			continue
		}

		l2ok := status.Connected
		pres, status, layers, checkOK := r.runProbeAndDiagnose(daemonCtx, at, status, statusErr, l2ok)

		// A stop request kills the OS commands above, which then look like a
		// lost link. Never decide or recover on such a reading.
		if daemonCtx.Err() != nil {
			r.stopAndLog()
			return nil
		}

		obs := r.buildObservation(daemonCtx, at, status, pres, l2ok, noDevice, resumed)

		detail.flush()
		before := m.Trace(at)
		decision := m.Observe(obs)
		detail.decision(before, m.Trace(at), decision, obs)
		r.decisions.log(at, decision, layers, obs, pres.DurationMS)
		if len(r.decisions.extra) > 0 { // that record also went to the main log
			detail.write("check details", r.decisions.extra...)
			r.decisions.extra = nil
		}
		if checkOK {
			detail.recovered(at)
		}
		r.saveStopped = func() {
			saveRuntime(opts, m, executor.Limiter, logger, time.Now(), status, obs, decision, layers, pres.L7.URL, false, "")
		}

		if r.executeActions(daemonCtx, at, decision) {
			return nil
		}
		r.runPeriodicTasks(daemonCtx, at, status, obs.L7)
		if r.updateHandoff {
			saveRuntime(opts, m, executor.Limiter, logger, at, status, obs, decision, layers, pres.L7.URL, false, "")
			return ErrUpdateHandoff
		}

		saveRuntime(opts, m, executor.Limiter, logger, at, status, obs, decision, layers, pres.L7.URL, !opts.Once, probeErr(pres))

		if opts.Once || (opts.MaxLoops > 0 && r.cycles >= opts.MaxLoops) {
			return nil
		}

		pause, pauseStart := sleepFor(decision, opts.Cfg.Interval()), time.Now()
		if !waitOrDone(daemonCtx, pause) {
			r.stopAndLog()
			return nil
		}
		slept := sleptFor(pauseStart, time.Now(), pause)
		resumed = slept > 0
		if resumed {
			logger.Info("the computer was asleep", "slept_for", slept.Round(time.Second).String())
		}
	}
}

type daemonRunner struct {
	opts     Options
	logger   *slog.Logger
	detail   *detailLog
	device   string
	m        *state.Machine
	executor *rec.Executor

	profiles  []wifi.SavedProfile
	visible   []string
	signals   map[string]int
	decisions decisionLogger

	statusFailures int
	cycles         int
	// saveStopped rewrites the last snapshot with running=false. It stays a
	// no-op until the first complete cycle.
	saveStopped func()

	lastPortalReminder time.Time
	lastKeepalive      time.Time
	lastUpdateCheck    time.Time // wall clock, so that sleep counts too
	updateEvery        time.Duration
	announcedWait      string // version whose waiting period was logged
	updateHandoff      bool
	updatePrepInFlight bool
	updatePrepCh       chan preparedUpdateMsg
	pendingPrepared    *update.PreparedUpdate
}

type preparedUpdateMsg struct {
	prep *update.PreparedUpdate
	err  error
}

func acquireDaemonLock(ctx context.Context, opts Options) (*lockfile.Lock, lockfile.InstanceMeta, error) {
	if opts.Replace && !opts.Once {
		return lockfile.AcquireWithReplace(ctx, opts.Paths.LockFile, opts.ReplaceTimeout)
	}
	lock, err := lockfile.AcquireWithRetry(ctx, opts.Paths.LockFile, opts.LockWait)
	if err != nil {
		if errors.Is(err, lockfile.ErrLocked) {
			return nil, lockfile.InstanceMeta{}, ErrAlreadyRunning
		}
		return nil, lockfile.InstanceMeta{}, fmt.Errorf("acquire lock %s: %w", opts.Paths.LockFile, err)
	}
	meta := lockfile.NewInstanceMeta()
	_ = lockfile.WriteMeta(opts.Paths.LockFile, meta)
	return lock, meta, nil
}

func startStopWatcher(ctx context.Context, opts Options, meta lockfile.InstanceMeta, logger *slog.Logger, cancel context.CancelFunc) <-chan struct{} {
	watchDone := make(chan struct{})
	if opts.Once {
		close(watchDone)
		return watchDone
	}
	go func() {
		defer close(watchDone)
		lockfile.WatchStop(ctx, opts.Paths.LockFile, meta.InstanceID, stopPollInterval, func() {
			logger.Info("stop request received; shutting down gracefully")
			cancel()
		})
	}()
	return watchDone
}

func initDaemonState(opts Options, device string, logger *slog.Logger) (*state.Machine, *rec.Executor) {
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
	return m, executor
}

func (r *daemonRunner) stopAndLog() {
	r.saveStopped()
	r.logger.Info("stopped by signal")
}

// disablePowerSave turns Wi-Fi power saving off if the user asked for it, on a
// best-effort basis. Never blocks recovery.
func (r *daemonRunner) disablePowerSave(ctx context.Context) {
	if !r.opts.Cfg.DisablePowerSave {
		return
	}
	err := r.detail.action(func() error { return r.opts.Adapter.DisablePowerSave(ctx, r.device, "") })
	if err == nil {
		return
	}
	if errors.Is(err, wifi.ErrNotSupported) {
		r.logger.Debug("disable power save not supported on this adapter; continuing", "err", err)
	} else {
		r.logger.Warn("disable power save not available; continuing", "err", err)
	}
}

func (r *daemonRunner) refreshProfiles(ctx context.Context) {
	if p, err := r.opts.Adapter.ListSavedProfiles(ctx); err == nil {
		r.profiles = p
	} else {
		r.logger.Debug("list saved profiles failed", "err", err)
	}
	if scanner, ok := r.opts.Adapter.(wifi.VisibleSignalScanner); ok {
		if nets, err := scanner.VisibleNetworks(ctx, r.device); err == nil {
			if nets == nil {
				r.visible = nil
				r.signals = nil
			} else {
				visible := make([]string, 0, len(nets))
				signals := make(map[string]int, len(nets))
				for _, n := range nets {
					ssid := strings.TrimSpace(n.SSID)
					if ssid == "" {
						continue
					}
					visible = append(visible, ssid)
					if n.RSSIDBM < 0 {
						signals[strings.ToLower(ssid)] = n.RSSIDBM
					}
				}
				r.visible = visible
				r.signals = signals
			}
			return
		}
	}
	r.signals = nil
	if v, err := r.opts.Adapter.VisibleSSIDs(ctx, r.device); err == nil {
		r.visible = v
	} else {
		r.visible = nil
	}
}

// detectLateDevice handles adapters that appear after start (USB adapter, slow driver).
func (r *daemonRunner) detectLateDevice(ctx context.Context) {
	if r.device != "" {
		return
	}
	if found, err := r.opts.Adapter.DetectDevice(ctx); err == nil && found != "" {
		r.device, r.executor.Device = found, found
		r.logger.Info("wireless device found", "device", r.device)
		r.disablePowerSave(ctx)
	}
}

func (r *daemonRunner) readStatus(ctx context.Context, at time.Time) (status wifi.LinkStatus, noDevice bool, retry bool, statusErr error) {
	status, statusErr = r.opts.Adapter.Status(ctx, r.device)
	noDevice = r.device == "" && !status.Connected && status.L2Link != wifi.L2LinkUnknownLocale
	if (statusErr != nil || !status.Connected || !status.HasIP()) && ctx.Err() == nil {
		r.detail.checkFailed(at)
		r.detail.flush()
	}
	if noDevice {
		// The state machine reports it; do not repeat it on every check.
		r.logger.Debug("no wireless device", "err", statusErr)
		return status, noDevice, false, statusErr
	}
	if statusErr == nil {
		r.statusFailures = 0
		return status, false, false, nil
	}
	// Status problems are observations, not reasons to stop the
	// protection loop; permission problems are reported.
	r.logger.Warn("status read failed", "err", statusErr)
	// One failed OS call does not mean the link is down. Wait for
	// offline_limit failures in a row before treating it as a
	// disconnect, so a healthy connection is never torn down.
	if r.shouldRetryTransientStatusError(ctx, status, statusErr) {
		r.detail.failure(probe.Result{Layers: probeLayers(probe.Result{}, status, statusErr)}, nil, status)
		return status, false, true, statusErr
	}
	return status, false, false, statusErr
}

func (r *daemonRunner) shouldRetryTransientStatusError(ctx context.Context, status wifi.LinkStatus, statusErr error) bool {
	if r.opts.Once || ctx.Err() != nil || status.PermissionDenied ||
		errors.Is(statusErr, wifi.ErrNoDevice) || errors.Is(statusErr, wifi.ErrLocationPermission) {
		return false
	}
	r.statusFailures++
	return r.statusFailures < r.opts.Cfg.OfflineLimit && (r.opts.MaxLoops <= 0 || r.cycles < r.opts.MaxLoops)
}

func (r *daemonRunner) runProbeAndDiagnose(ctx context.Context, at time.Time, status wifi.LinkStatus, statusErr error, l2ok bool) (probe.Result, wifi.LinkStatus, contract.Layers, bool) {
	var pres probe.Result
	if l2ok && status.HasIP() {
		probeFn := r.opts.Probe
		if probeFn == nil {
			probeFn = probe.Run
		}
		pres, _ = probeFn(ctx, r.opts.Adapter, r.device, r.opts.Cfg)
		// probe.Run re-reads status; prefer its view when complete.
		if pres.Link.SSID != "" {
			status = pres.Link
		}
	}

	layers := probeLayers(pres, status, statusErr)
	checkOK := l2ok && status.HasIP() && pres.L7.Kind == probe.KindOK
	if checkOK {
		r.detail.flush()
		r.decisions.extra = r.detail.healthy(pres)
	} else if ctx.Err() == nil {
		r.detail.checkFailed(at)
		r.detail.flush()
		evidence := diagnose(ctx, r.opts, r.detail, layers, status)
		r.detail.flush()
		seen := pres
		seen.Layers = layers
		r.detail.failure(seen, evidence, status)
	}
	return pres, status, layers, checkOK
}

func (r *daemonRunner) buildObservation(ctx context.Context, at time.Time, status wifi.LinkStatus, pres probe.Result, l2ok, noDevice, resumed bool) state.Observation {
	l7kind, l7err := extractL7Summary(pres.L7)

	helper := state.HelperUnknown
	if !r.opts.Cfg.PortalHelperStatusCmd.Empty() &&
		(r.m.State() == state.PortalGrace || r.m.State() == state.PortalBlocked) {
		helper = RunPortalHelper(ctx, r.opts.Cfg.PortalHelperStatusCmd)
	}

	if r.cycles%10 == 1 || !l2ok { // a lost link needs a fresh scan
		r.refreshProfiles(ctx)
	}
	current := status.SSID
	if current == "" {
		current = r.m.LostTarget(r.visible) // never offer the lost network as its own backup
	}
	candidate := SelectCandidateWithSignals(markMetered(r.profiles, r.m.MeteredNetworks()), r.opts.Cfg, r.m.Cooldowns(at), current, at, r.visible, r.signals)

	return state.Observation{
		At:        at,
		Link:      status,
		L2OK:      l2ok,
		L3OK:      status.HasIP(),
		L7:        l7kind,
		L7Err:     l7err,
		Helper:    helper,
		Candidate: candidate,
		Visible:   r.visible,
		RSSIDBM:   status.RSSIDBM,
		Resumed:   resumed,
		Once:      r.opts.Once,
		NoDevice:  noDevice,
	}
}

func extractL7Summary(l7 probe.L7Result) (probe.Kind, string) {
	if l7.Kind == "" {
		return probe.KindSkipped, ""
	}
	if l7.Err != "" {
		return l7.Kind, l7.Err
	}
	return l7.Kind, l7.Detail
}

// executeActions runs recovery actions in order and reports whether the daemon
// was stopped by cancellation. Recovery errors are logged; the state machine
// retries on later cycles; they are not fatal.
func (r *daemonRunner) executeActions(ctx context.Context, at time.Time, decision state.Decision) (stopped bool) {
	for _, action := range decision.Actions {
		if action.Kind == state.ActionNone || action.Kind == state.ActionWait {
			continue
		}
		if ctx.Err() != nil {
			r.stopAndLog()
			return true
		}
		started := time.Now()
		err := r.detail.action(func() error { return r.executor.Execute(ctx, action) })
		took := time.Since(started).Round(time.Millisecond).String()
		if err == nil {
			r.logger.Info("recovery action done", "kind", action.Kind, "reason", action.Reason, "took", took)
			continue
		}
		if ctx.Err() != nil {
			r.saveStopped()
			r.logger.Info("stopped by signal", "interrupted", action.Kind)
			return true
		}
		if errors.Is(err, rec.ErrRateLimit) {
			// The executor has already warned about the limit.
			r.logger.Debug("recovery action skipped", "kind", action.Kind, "reason", action.Reason, "err", err)
		} else {
			r.logger.Warn("recovery action failed", "kind", action.Kind, "reason", action.Reason, "took", took, "err", err)
		}
		r.m.NoteRecoverFailure(action, decision.Recovery, errors.Is(err, rec.ErrRateLimit), at)
	}
	return false
}

func (r *daemonRunner) runPeriodicTasks(ctx context.Context, at time.Time, status wifi.LinkStatus, l7kind probe.Kind) {
	// Portal reminder every 10 minutes while a login page blocks the way.
	if r.m.State() == state.PortalBlocked && l7kind == probe.KindPortal && at.Sub(r.lastPortalReminder) >= 10*time.Minute {
		r.logger.Info("portal login still required", "network", logx.SafeSSID(status.SSID))
		r.lastPortalReminder = at
	}

	// Keep-alive.
	if r.opts.Cfg.KeepAliveSec > 0 && r.m.State() == state.Healthy && at.Sub(r.lastKeepalive) >= time.Duration(r.opts.Cfg.KeepAliveSec)*time.Second {
		if err := probe.KeepAlive(ctx, r.opts.Cfg); err != nil {
			r.logger.Debug("keepalive failed", "err", err)
		}
		r.lastKeepalive = at
	}

	// Collect any completed background update preparation without blocking.
	select {
	case msg := <-r.updatePrepCh:
		r.updatePrepInFlight = false
		switch {
		case msg.err != nil:
			r.logger.Debug("auto-update skipped", "err", msg.err.Error())
		case msg.prep != nil && msg.prep.Warning != "":
			r.logger.Warn("update checksums changed; resetting 72h wait", "detail", msg.prep.Warning)
		case msg.prep != nil && msg.prep.Decision == update.SoakWaiting:
			r.waitForUpdate(at, msg.prep.ToVersion, msg.prep.SoakWaitLeft)
		case msg.prep != nil && msg.prep.Ready:
			if r.pendingPrepared != nil {
				r.pendingPrepared.Cleanup()
			}
			r.pendingPrepared = msg.prep
		}
	default:
	}

	// Commit a prepared update on the main loop ONLY while Healthy.
	if r.pendingPrepared != nil && r.m.State() == state.Healthy && r.opts.CommitUpdate != nil {
		prep := r.pendingPrepared
		r.pendingPrepared = nil
		au, err := r.opts.CommitUpdate(ctx, prep)
		switch {
		case err != nil:
			r.logger.Debug("auto-update skipped", "err", err.Error())
		case au.Applied:
			r.logger.Info("update ready; restarting into new version", "from", au.FromVersion, "to", au.ToVersion)
			r.updateHandoff = true
			return
		}
	}

	// Update check / auto-update: healthy only, once per 24h or when the waiting
	// period of a release ends, never in --once.
	if r.opts.Cfg.UpdateCheckEnabled && !r.opts.Once &&
		r.m.State() == state.Healthy && r.updateDue(at) {
		r.lastUpdateCheck = at.Round(0)
		r.updateEvery = updateInterval
		if r.opts.PrepareUpdate != nil && r.opts.Cfg.AutoUpdateEnabled {
			if !r.updatePrepInFlight && r.pendingPrepared == nil {
				r.updatePrepInFlight = true
				prepFn := r.opts.PrepareUpdate
				ch := r.updatePrepCh
				go func() {
					p, err := prepFn(ctx)
					ch <- preparedUpdateMsg{prep: p, err: err}
				}()
			}
		} else if r.opts.AutoUpdate != nil && r.opts.Cfg.AutoUpdateEnabled {
			au := r.opts.AutoUpdate(ctx)
			switch {
			case au.Warning != "":
				r.logger.Warn("update checksums changed; resetting 72h wait", "detail", au.Warning)
			case au.Applied:
				r.logger.Info("update ready; restarting into new version", "from", au.FromVersion, "to", au.ToVersion)
				r.updateHandoff = true
				return
			case au.Error != "":
				r.logger.Debug("auto-update skipped", "err", au.Error)
			}
		}
		if r.opts.UpdateCheck != nil {
			res := r.opts.UpdateCheck(ctx)
			switch {
			case res.Error != "":
				r.logger.Debug("update check failed", "err", res.Error)
			case res.UpdateAvailable:
				r.logger.Info("update available", "current", res.Current, "latest", res.Latest, "url", res.URL)
			}
		}
	}
}

// updateInterval is the longest pause between two update checks.
const updateInterval = 24 * time.Hour

// updateDue compares wall-clock times: the monotonic clock stands still while
// the computer sleeps. A clock set back also counts as due.
func (r *daemonRunner) updateDue(at time.Time) bool {
	now := at.Round(0)
	return r.lastUpdateCheck.IsZero() || now.Before(r.lastUpdateCheck) || now.Sub(r.lastUpdateCheck) >= r.updateEvery
}

// waitForUpdate plans the next check just after the waiting period of a new
// release, and says once when the release will be installed. Without this a
// program that runs for less than a day at a time would not install it until
// a later start.
func (r *daemonRunner) waitForUpdate(at time.Time, version string, left time.Duration) {
	if left <= 0 {
		return
	}
	ends := at.Round(0).Add(left)
	if next := ends.Add(time.Minute).Sub(r.lastUpdateCheck); next < r.updateEvery {
		r.updateEvery = next
	}
	if r.announcedWait != version {
		r.announcedWait = version
		r.logger.Info("update waiting", "latest", version, "installs_at", ends.Format("2006-01-02 15:04"))
	}
}

// diagnose runs the extra tests on a connection that has an address. nil means
// that there was nothing to test or nobody records the result.
func diagnose(ctx context.Context, opts Options, detail *detailLog, layers contract.Layers, link wifi.LinkStatus) *diag.Evidence {
	if !detail.enabled || layers.L2Link != "ok" || layers.L3IP != "ok" {
		return nil
	}
	run := opts.Diagnose
	if run == nil {
		run = func(ctx context.Context, link wifi.LinkStatus) diag.Evidence {
			return diag.Tester{}.Run(ctx, opts.Adapter, link, probe.FirstHost(opts.Cfg.Probes))
		}
	}
	evidence := run(ctx, link)
	return &evidence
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
	case status.L2Link == wifi.L2LinkUnknownLocale:
		layers.L2Link = wifi.L2LinkUnknownLocale
	case status.Connected:
		layers.L2Link = "ok"
	default:
		layers.L2Link = "disconnected"
	}
	if layers.L2Link == "ok" {
		if status.HasIP() {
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
