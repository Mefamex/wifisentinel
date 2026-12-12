package flow

import (
	"context"
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/contract"
	"github.com/Mefamex/wifisentinel/internal/logx"
	"github.com/Mefamex/wifisentinel/internal/probe"
	rec "github.com/Mefamex/wifisentinel/internal/recover"
	"github.com/Mefamex/wifisentinel/internal/state"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

func okProbe(context.Context, wifi.Adapter, string, config.Config) (probe.Result, error) {
	return probe.Result{
		L7:     probe.L7Result{Kind: probe.KindOK},
		Layers: contract.Layers{L2Link: "ok", L3IP: "ok", L7DNS: "ok", L7HTTP: "ok"},
	}, nil
}

func TestDaemonReplaceStopsExistingAndTakesOver(t *testing.T) {
	mock := wifi.NewMockAdapter()
	mock.SetStatus(wifi.LinkStatus{Device: "wlan0", SSID: "Home", IPv4: "192.0.2.10", Connected: true})
	cfg := config.Default()
	cfg.IntervalSec = 3600 // long sleep so first daemon stays alive until replaced
	paths := testPaths(t)
	if err := paths.EnsureDirs(); err != nil {
		t.Fatal(err)
	}

	firstDone := make(chan error, 1)
	ctx1, cancel1 := context.WithCancel(context.Background())
	defer cancel1()
	go func() {
		firstDone <- RunDaemon(ctx1, Options{
			Cfg: cfg, Paths: paths, Adapter: mock, Logger: logx.Discard(),
			Device: "wlan0", Probe: okProbe,
		})
	}()

	// Wait until first daemon has acquired the lock and written runtime.json.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := readFileCheck(paths.RuntimeFile()); err == nil {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	// Plain run must still reject with ErrAlreadyRunning.
	if err := RunDaemon(context.Background(), Options{
		Cfg: cfg, Paths: paths, Adapter: mock, Logger: logx.Discard(),
		Device: "wlan0", Once: true, Probe: okProbe,
	}); err != ErrAlreadyRunning {
		t.Fatalf("plain run while active = %v, want ErrAlreadyRunning", err)
	}

	// Replacement run must gracefully stop first daemon and take over.
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	err := RunDaemon(ctx2, Options{
		Cfg: cfg, Paths: paths, Adapter: mock, Logger: logx.Discard(),
		Device: "wlan0", Replace: true, ReplaceTimeout: 5 * time.Second,
		MaxLoops: 1, Probe: okProbe,
	})
	if err != nil {
		t.Fatalf("replacement RunDaemon: %v", err)
	}

	select {
	case err1 := <-firstDone:
		if err1 != nil {
			t.Fatalf("first daemon exited with error: %v", err1)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("first daemon did not exit after replacement")
	}
}

func TestDaemonReplacePreservesRateLimiterAcrossRestart(t *testing.T) {
	mock := wifi.NewMockAdapter()
	mock.SetStatus(wifi.LinkStatus{Device: "wlan0", SSID: "Home", IPv4: "192.0.2.10", Connected: true})
	cfg := config.Default()
	cfg.IntervalSec = 3600
	cfg.MaxActionsPerHour = 6
	cfg.MaxRadioCyclesPerHour = 2
	paths := testPaths(t)
	if err := paths.EnsureDirs(); err != nil {
		t.Fatal(err)
	}

	// Pre-consume 2 actions and 1 radio cycle in the first daemon's limiter.
	limiter1 := rec.NewRateLimiter(cfg.MaxActionsPerHour, cfg.MaxRadioCyclesPerHour)
	limiter1.Allow(state.ActionRenewDHCP)
	limiter1.Allow(state.ActionCycleRadio)

	err := RunDaemon(context.Background(), Options{
		Cfg: cfg, Paths: paths, Adapter: mock, Logger: logx.Discard(),
		Device: "wlan0", Rate: limiter1, MaxLoops: 1, Probe: okProbe,
	})
	if err != nil {
		t.Fatalf("first RunDaemon: %v", err)
	}

	// Second daemon (via --replace) starts with a fresh limiter and must restore counts from machine.json.
	limiter2 := rec.NewRateLimiter(cfg.MaxActionsPerHour, cfg.MaxRadioCyclesPerHour)
	err = RunDaemon(context.Background(), Options{
		Cfg: cfg, Paths: paths, Adapter: mock, Logger: logx.Discard(),
		Device: "wlan0", Replace: true, Rate: limiter2, MaxLoops: 1, Probe: okProbe,
	})
	if err != nil {
		t.Fatalf("second RunDaemon: %v", err)
	}

	actions, radios := limiter2.Counts()
	if actions != 2 || radios != 1 {
		t.Fatalf("restored rate limiter counts = (%d, %d), want (2, 1)", actions, radios)
	}
}
