package recover

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/state"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

func TestExecutorAllActionBranchesAndRateLimiterDefaults(t *testing.T) {
	// Non-positive rate limiter bounds fall back to safe defaults.
	rl := NewRateLimiter(0, 0)
	if a, r := rl.Counts(); a != 0 || r != 0 {
		t.Fatalf("initial counts = (%d, %d), want (0, 0)", a, r)
	}

	mock := wifi.NewMockAdapter()
	cfg := config.Default()
	cfg.SSID = "Home"
	cfg.MaxActionsPerHour = 20
	cfg.MaxRadioCyclesPerHour = 5
	exec := New(mock, "wlan0", cfg, nil, nil)
	ctx := context.Background()

	// No-op actions.
	for _, kind := range []state.ActionKind{state.ActionNone, state.ActionWait, state.ActionSlowRetry, state.ActionKeepAwake} {
		if err := exec.Execute(ctx, state.Action{Kind: kind}); err != nil {
			t.Fatalf("Execute(%s): %v", kind, err)
		}
	}

	// Guarded actions.
	for _, act := range []state.Action{
		{Kind: state.ActionRenewDHCP},
		{Kind: state.ActionConnect, SSID: "Home"},
		{Kind: state.ActionFailover, SSID: "Backup"},
		{Kind: state.ActionDisconnectConnect, SSID: "Home"},
		{Kind: state.ActionReconnectDevice, SSID: "Home"},
	} {
		if err := exec.Execute(ctx, act); err != nil {
			t.Fatalf("Execute(%s): %v", act.Kind, err)
		}
	}

	// Missing SSID errors.
	execNoSSID := New(mock, "wlan0", config.Default(), nil, nil)
	if err := execNoSSID.Execute(ctx, state.Action{Kind: state.ActionConnect}); err == nil {
		t.Fatal("ActionConnect with empty SSID should error")
	}
	if err := execNoSSID.Execute(ctx, state.Action{Kind: state.ActionFailover}); err == nil {
		t.Fatal("ActionFailover with empty SSID should error")
	}

	// Unknown action errors.
	if err := exec.Execute(ctx, state.Action{Kind: "bogus"}); err == nil {
		t.Fatal("unknown action should error")
	}

	// ErrNotSupported is logged and swallowed so ladder can advance.
	mock.RenewErr = wifi.ErrNotSupported
	if err := exec.Execute(ctx, state.Action{Kind: state.ActionRenewDHCP}); err != nil {
		t.Fatalf("ErrNotSupported should not fail Execute, got %v", err)
	}
	mock.RenewErr = errors.New("boom")
	if err := exec.Execute(ctx, state.Action{Kind: state.ActionRenewDHCP}); err == nil {
		t.Fatal("non-ErrNotSupported error should propagate")
	}
}

func TestRateLimiterRestoreDropsFutureTimestamps(t *testing.T) {
	now := time.Now()
	r := NewRateLimiter(6, 2)
	r.Restore([]time.Time{now.Add(-time.Minute), now.Add(5 * time.Hour)}, []time.Time{now.Add(5 * time.Hour)})
	if a, c := r.Counts(); a != 1 || c != 0 {
		t.Fatalf("Counts = %d, %d; want 1, 0 (future entries dropped)", a, c)
	}
}
