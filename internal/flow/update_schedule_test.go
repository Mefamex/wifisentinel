package flow

import (
	"io"
	"log/slog"
	"testing"
	"time"
)

func TestUpdateCheckScheduleFollowsWaitingPeriod(t *testing.T) {
	start := time.Date(2026, 8, 7, 1, 0, 0, 0, time.UTC)
	r := &daemonRunner{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if !r.updateDue(start) {
		t.Fatal("first check must be due")
	}
	r.lastUpdateCheck, r.updateEvery = start, updateInterval

	r.waitForUpdate(start.Add(time.Second), "9.9.9", 8*time.Hour)
	if r.updateDue(start.Add(8 * time.Hour)) {
		t.Fatal("due before the waiting period ended")
	}
	if !r.updateDue(start.Add(8*time.Hour + 2*time.Minute)) {
		t.Fatal("not due after the waiting period ended")
	}

	// A long wait never stretches the daily check.
	r.updateEvery = updateInterval
	r.waitForUpdate(start, "9.9.9", 70*time.Hour)
	if r.updateEvery != updateInterval {
		t.Fatalf("updateEvery = %v", r.updateEvery)
	}
	if !r.updateDue(start.Add(-time.Hour)) {
		t.Fatal("a clock set back must not postpone the check")
	}
}
