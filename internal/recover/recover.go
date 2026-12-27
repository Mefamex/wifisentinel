// Package recover applies recovery actions chosen by the state machine.
// It never decides which action to take; it only executes one.
package recover

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/logx"
	"github.com/Mefamex/wifisentinel/internal/state"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

// ErrRateLimit is returned when a disruptive action is blocked by the
// per-hour safety rate limiter.
var ErrRateLimit = errors.New("destructive-action rate limit exceeded")

// ErrNotSupported wraps adapter ErrNotSupported.
var ErrNotSupported = wifi.ErrNotSupported

// RateLimiter bounds disruptive actions per rolling hour. Global, per
// process; shared across networks. Radio cycles are counted separately.
type RateLimiter struct {
	mu          sync.Mutex
	actions     []time.Time
	radioCycles []time.Time
	maxActions  int
	maxRadio    int
	now         func() time.Time
}

// NewRateLimiter creates a limiter. Non-positive limits use safe defaults
// (6 actions/hour, 2 radio cycles/hour).
func NewRateLimiter(maxActionsPerHour, maxRadioCyclesPerHour int) *RateLimiter {
	if maxActionsPerHour <= 0 {
		maxActionsPerHour = 6
	}
	if maxRadioCyclesPerHour <= 0 {
		maxRadioCyclesPerHour = 2
	}
	return &RateLimiter{maxActions: maxActionsPerHour, maxRadio: maxRadioCyclesPerHour, now: wallClock}
}

// wallClock drops the monotonic reading, so that time asleep counts toward the
// hourly limit.
func wallClock() time.Time { return time.Now().Round(0) }

func (r *RateLimiter) prune(now time.Time) {
	cutoff := now.Add(-time.Hour)
	// The clock may have moved back while running, too.
	r.actions = filterTimes(dropFuture(r.actions, now), cutoff)
	r.radioCycles = filterTimes(dropFuture(r.radioCycles, now), cutoff)
}

func filterTimes(in []time.Time, cutoff time.Time) []time.Time {
	out := in[:0]
	for _, t := range in {
		if t.After(cutoff) {
			out = append(out, t)
		}
	}
	return out
}

// Allow checks (and reserves) a disruptive action slot.
func (r *RateLimiter) Allow(kind state.ActionKind) bool {
	if kind == state.ActionNone || kind == state.ActionWait || kind == state.ActionKeepAwake || kind == state.ActionSlowRetry {
		return true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	r.prune(now)
	if len(r.actions) >= r.maxActions {
		return false
	}
	r.actions = append(r.actions, now)
	if kind == state.ActionCycleRadio {
		if len(r.radioCycles) >= r.maxRadio {
			r.actions = r.actions[:len(r.actions)-1]
			return false
		}
		r.radioCycles = append(r.radioCycles, now)
	}
	return true
}

// Counts returns current usage (for tests/status).
func (r *RateLimiter) Counts() (actions, radioCycles int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.prune(r.now())
	return len(r.actions), len(r.radioCycles)
}

// Export returns copies of active rolling-hour timestamps for persistence.
func (r *RateLimiter) Export() (actions, radioCycles []time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.prune(r.now())
	if len(r.actions) > 0 {
		actions = append([]time.Time(nil), r.actions...)
	}
	if len(r.radioCycles) > 0 {
		radioCycles = append([]time.Time(nil), r.radioCycles...)
	}
	return actions, radioCycles
}

// Restore loads previously persisted rolling-hour timestamps and prunes expired entries.
func (r *RateLimiter) Restore(actions, radioCycles []time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	r.actions = append([]time.Time(nil), actions...)
	r.radioCycles = append([]time.Time(nil), radioCycles...)
	r.prune(now)
}

// dropFuture copies in without timestamps later than now. After the system
// clock moves back, such entries would otherwise block recovery for too long.
func dropFuture(in []time.Time, now time.Time) []time.Time {
	var out []time.Time
	for _, t := range in {
		if !t.After(now) {
			out = append(out, t)
		}
	}
	return out
}

// Executor applies actions.
type Executor struct {
	Adapter wifi.Adapter
	Device  string
	Cfg     config.Config
	Log     *slog.Logger
	Limiter *RateLimiter
}

// New creates an executor. If limiter is nil, one is created from cfg.
func New(adapter wifi.Adapter, device string, cfg config.Config, log *slog.Logger, limiter *RateLimiter) *Executor {
	if log == nil {
		log = slog.Default()
	}
	if limiter == nil {
		limiter = NewRateLimiter(cfg.MaxActionsPerHour, cfg.MaxRadioCyclesPerHour)
	}
	return &Executor{Adapter: adapter, Device: device, Cfg: cfg, Log: log, Limiter: limiter}
}

func (e *Executor) log() *slog.Logger { return e.Log }

// Execute applies one action. Renewal/reconnect/radio actions are subject to
// the global safety rate limiter. Unsupported adapter operations are logged
// and reported, not panicked.
func (e *Executor) Execute(ctx context.Context, action state.Action) error {
	switch action.Kind {
	case state.ActionNone, state.ActionWait, state.ActionSlowRetry:
		return nil

	case state.ActionKeepAwake:
		return e.keepAwake(ctx)

	case state.ActionRenewDHCP:
		return e.guarded(ctx, action, func() error { return e.Adapter.RenewDHCP(ctx, e.Device) })

	case state.ActionConnect:
		ssid := e.fallbackSSID(action.SSID)
		if ssid == "" {
			ssid = e.Cfg.Target("")
		}
		if ssid == "" {
			return fmt.Errorf("connect: no target SSID")
		}
		return e.guarded(ctx, action, func() error { return e.Adapter.Connect(ctx, e.Device, ssid, e.Cfg.ConnectTimeout()) })

	case state.ActionFailover:
		if action.SSID == "" {
			return fmt.Errorf("failover: no backup SSID")
		}
		return e.guarded(ctx, action, func() error { return e.Adapter.Connect(ctx, e.Device, action.SSID, e.Cfg.ConnectTimeout()) })

	case state.ActionDisconnectConnect:
		ssid := e.fallbackSSID(action.SSID)
		return e.guarded(ctx, action, func() error { return e.disconnectAndConnect(ctx, ssid) })

	case state.ActionReconnectDevice:
		ssid := e.fallbackSSID(action.SSID)
		return e.guarded(ctx, action, func() error { return e.reconnectAndConnect(ctx, ssid) })

	case state.ActionCycleRadio:
		ssid := e.fallbackSSID(action.SSID)
		return e.guarded(ctx, action, func() error { return e.cycleRadioAndConnect(ctx, ssid) })

	default:
		return fmt.Errorf("unknown recovery action %q", action.Kind)
	}
}

func (e *Executor) fallbackSSID(actionSSID string) string {
	if actionSSID != "" {
		return actionSSID
	}
	return e.Cfg.SSID
}

func (e *Executor) keepAwake(ctx context.Context) error {
	if !e.Cfg.DisablePowerSave {
		return nil
	}
	if err := e.Adapter.DisablePowerSave(ctx, e.Device, ""); err != nil {
		if errors.Is(err, wifi.ErrNotSupported) {
			e.log().Warn("disable power save not supported; continuing", "err", err)
			return nil
		}
		e.log().Warn("disable power save failed; continuing", "err", err)
	}
	return nil
}

func (e *Executor) disconnectAndConnect(ctx context.Context, ssid string) error {
	_ = e.Adapter.Disconnect(ctx, e.Device)
	// On some systems disconnecting turns the radio off.
	defer func() {
		if ctx.Err() != nil {
			e.restoreRadio(ctx)
		}
	}()
	if err := sleepCtx(ctx, time.Second); err != nil {
		return err
	}
	if ssid == "" {
		// Reconnect whatever the OS would normally choose.
		return e.Adapter.ReconnectDevice(ctx, e.Device)
	}
	return e.Adapter.Connect(ctx, e.Device, ssid, e.Cfg.ConnectTimeout())
}

func (e *Executor) reconnectAndConnect(ctx context.Context, ssid string) error {
	if err := e.Adapter.ReconnectDevice(ctx, e.Device); err != nil {
		return err
	}
	if ssid == "" {
		return nil
	}
	if err := sleepCtx(ctx, time.Second); err != nil {
		return err
	}
	return e.Adapter.Connect(ctx, e.Device, ssid, e.Cfg.ConnectTimeout())
}

func (e *Executor) guarded(ctx context.Context, action state.Action, fn func() error) error {
	if !e.Limiter.Allow(action.Kind) {
		e.log().Warn("destructive-action rate limit exceeded; skipping", "kind", action.Kind, "ssid_safe", safeName(action.SSID))
		return ErrRateLimit
	}
	if err := fn(); err != nil {
		if errors.Is(err, wifi.ErrNotSupported) {
			e.log().Warn("recovery action not supported on this platform; trying next step", "kind", action.Kind, "err", err)
			return nil
		}
		return err
	}
	return nil
}

func (e *Executor) cycleRadioAndConnect(ctx context.Context, ssid string) error {
	err := e.Adapter.CycleRadio(ctx, e.Device)
	// Cancellation in the middle of a radio cycle must still leave radio on.
	if ctx.Err() != nil {
		e.restoreRadio(ctx)
		if err == nil {
			err = ctx.Err() // an interrupted action is not a completed one
		}
		return err
	}
	if err != nil {
		return err
	}
	if ssid == "" {
		return nil
	}
	if err := sleepCtx(ctx, time.Second); err != nil {
		return err
	}
	return e.Adapter.Connect(ctx, e.Device, ssid, e.Cfg.ConnectTimeout())
}

// restoreRadio turns the radio on again after ctx was cancelled.
func (e *Executor) restoreRadio(ctx context.Context) {
	restoreCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := e.Adapter.EnsureRadioOn(restoreCtx); err != nil {
		e.log().Warn("restore radio after cancellation failed", "err", err)
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func safeName(s string) string { return logx.SafeSSID(s) }
