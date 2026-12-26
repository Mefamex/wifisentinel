package recover

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/state"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

// A limiter time with a monotonic reading would not age during sleep.
func TestRateLimiterUsesTheWallClock(t *testing.T) {
	now := NewRateLimiter(1, 1).now()
	if now != now.Round(0) {
		t.Fatalf("limiter clock keeps a monotonic reading: %v", now)
	}
}

func TestRateLimiterSurvivesAClockThatMovesBack(t *testing.T) {
	r := NewRateLimiter(1, 1)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	r.now = func() time.Time { return now }
	if !r.Allow(state.ActionConnect) || r.Allow(state.ActionConnect) {
		t.Fatal("limit of one per hour not applied")
	}
	now = now.Add(-2 * time.Hour)
	if !r.Allow(state.ActionConnect) {
		t.Fatal("an entry from the future still blocks recovery")
	}
}

type cancelDuringCycle struct {
	wifi.Adapter
	cancel context.CancelFunc
}

func (a cancelDuringCycle) CycleRadio(context.Context, string) error { a.cancel(); return nil }
func (a cancelDuringCycle) EnsureRadioOn(context.Context) error      { return nil }

func TestCancelledRadioCycleIsNotReportedAsDone(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e := &Executor{Adapter: cancelDuringCycle{cancel: cancel}}
	if err := e.cycleRadioAndConnect(ctx, "Home"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}
