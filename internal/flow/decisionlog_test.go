package flow

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/contract"
	"github.com/Mefamex/wifisentinel/internal/probe"
	"github.com/Mefamex/wifisentinel/internal/state"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

func infoLogger(buf *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelInfo}))
}

func TestDecisionLoggerCollapsesRepeatsAndShowsEvidence(t *testing.T) {
	var buf bytes.Buffer
	l := decisionLogger{logger: infoLogger(&buf)}
	start := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	d := state.Decision{State: state.PortalBlocked, Level: "warn", Message: "waiting"}
	obs := state.Observation{L7: probe.KindPortal, L7Err: "redirect", RSSIDBM: -60}
	for i := 0; i <= 40; i++ { // 10 minutes at 15 s
		l.log(start.Add(time.Duration(i)*15*time.Second), d, contract.Layers{L2Link: "ok", L3IP: "ok"}, obs)
	}
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want first + one repeat:\n%s", len(lines), buf.String())
	}
	for _, want := range []string{"l2=ok", "l3=ok", "l7=portal", "l7_detail=redirect", "rssi_dbm=-60"} {
		if !strings.Contains(lines[0], want) {
			t.Errorf("first line misses %s: %s", want, lines[0])
		}
	}
	if !strings.Contains(lines[1], "repeated=40") {
		t.Errorf("second line = %s, want repeated=40", lines[1])
	}
}

func TestDecisionLoggerHeartbeat(t *testing.T) {
	var buf bytes.Buffer
	l := decisionLogger{logger: infoLogger(&buf)}
	start := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	d := state.Decision{State: state.Healthy, Level: "debug", Message: "internet reachable"}
	for i := 0; i <= 120; i++ {
		l.log(start.Add(time.Duration(i)*time.Minute), d, contract.Layers{}, state.Observation{})
	}
	if n := strings.Count(buf.String(), "still running"); n != 2 {
		t.Fatalf("heartbeats in 2 h = %d, want 2:\n%s", n, buf.String())
	}
}

func TestSleepForKeepsActionBackoffButCapsPassiveWaits(t *testing.T) {
	act := []state.Action{{Kind: state.ActionConnect}}
	for _, tc := range []struct {
		name string
		d    state.Decision
		want time.Duration
	}{
		{"passive long wait", state.Decision{Wait: 15 * time.Minute}, 15 * time.Second},
		{"action backoff", state.Decision{Wait: time.Minute, Actions: act}, time.Minute},
		{"short wait", state.Decision{Wait: 2 * time.Second}, 2 * time.Second},
		{"no wait", state.Decision{}, 15 * time.Second},
	} {
		if got := sleepFor(tc.d, 15*time.Second); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// cancelOnStatus simulates Ctrl+C while the OS status command runs: the
// command is killed and the link looks disconnected.
type cancelOnStatus struct {
	*wifi.MockAdapter
	cancel context.CancelFunc
}

func (a cancelOnStatus) Status(context.Context, string) (wifi.LinkStatus, error) {
	a.cancel()
	return wifi.LinkStatus{Device: "wlan0"}, nil
}

func TestDaemonStopDuringStatusDoesNotRecover(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mock := wifi.NewMockAdapter()
	cfg := config.Default()
	cfg.SSID = "Home"
	paths := testPaths(t)
	_ = paths.EnsureDirs()
	var buf bytes.Buffer
	if err := RunDaemon(ctx, Options{Cfg: cfg, Paths: paths, Adapter: cancelOnStatus{mock, cancel}, Logger: infoLogger(&buf), Device: "wlan0"}); err != nil {
		t.Fatal(err)
	}
	for _, a := range mock.TakeActions() {
		if strings.HasPrefix(a, "connect") {
			t.Errorf("recovery ran during shutdown: %s", a)
		}
	}
	if strings.Contains(buf.String(), "connecting to target network") {
		t.Errorf("false disconnect logged:\n%s", buf.String())
	}
}

func TestDaemonToleratesShortStatusFailures(t *testing.T) {
	run := func(ctx context.Context, maxLoops int) (connected bool) {
		mock := wifi.NewMockAdapter()
		mock.StatusErr = errors.New("netsh failed")
		cfg := config.Default()
		cfg.SSID = "Home"
		cfg.OfflineLimit = 3
		cfg.IntervalSec = 1
		paths := testPaths(t)
		_ = paths.EnsureDirs()
		_ = RunDaemon(ctx, Options{Cfg: cfg, Paths: paths, Adapter: mock, Logger: slog.New(slog.DiscardHandler), Device: "wlan0", MaxLoops: maxLoops})
		for _, a := range mock.TakeActions() {
			connected = connected || strings.HasPrefix(a, "connect:")
		}
		return connected
	}

	// Two failed readings (offline_limit is 3): leave the connection alone.
	short, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	if run(short, 0) {
		t.Error("recovery started after fewer than offline_limit status failures")
	}
	// Persistent failure: recovery must still start.
	if !run(context.Background(), 4) {
		t.Error("recovery never started although every status reading failed")
	}
}
