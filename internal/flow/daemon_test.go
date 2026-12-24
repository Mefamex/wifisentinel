package flow

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/contract"
	"github.com/Mefamex/wifisentinel/internal/lockfile"
	"github.com/Mefamex/wifisentinel/internal/logx"
	"github.com/Mefamex/wifisentinel/internal/probe"
	"github.com/Mefamex/wifisentinel/internal/update"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

func testPaths(t *testing.T) contract.Paths {
	tmp := t.TempDir()
	return contract.Paths{
		ConfigFile: tmp + "/config.yaml",
		LogDir:     tmp + "/logs",
		StateDir:   tmp,
		LockFile:   tmp + "/wifisentinel.lock",
	}
}

func TestDaemonOnceWithMock(t *testing.T) {
	mock := wifi.NewMockAdapter()
	mock.SetStatus(wifi.LinkStatus{Device: "wlan0", SSID: "A", IPv4: "192.0.2.1", Connected: true})
	cfg := config.Default()
	cfg.IntervalSec = 1
	cfg.PortalGraceSec = 30
	paths := testPaths(t)
	if err := paths.EnsureDirs(); err != nil {
		t.Fatal(err)
	}

	// Feed a healthy observation. We can't inject probe result; rely on real
	// probe which would hit the network. Instead verify structure runs one
	// cycle + runtime saved. We accept no actions.
	err := RunDaemon(context.Background(), Options{
		Cfg: cfg, Paths: paths, Adapter: mock, Logger: logx.Discard(), Device: "wlan0", Once: true,
		Probe: func(context.Context, wifi.Adapter, string, config.Config) (probe.Result, error) {
			return probe.Result{L7: probe.L7Result{Kind: probe.KindOK}, Layers: contract.Layers{L2Link: "ok", L3IP: "ok", L7DNS: "ok", L7HTTP: "ok"}}, nil
		},
	})
	if err != nil {
		t.Fatalf("RunDaemon once error: %v", err)
	}
	if _, err := readFileCheck(paths.RuntimeFile()); err != nil {
		t.Fatalf("runtime not written: %v", err)
	}
}

func readFileCheck(path string) (string, error) {
	b, err := os.ReadFile(path)
	return string(b), err
}

func TestDaemonCancellationReturnsQuickly(t *testing.T) {
	mock := wifi.NewMockAdapter()
	mock.SetStatus(wifi.LinkStatus{Device: "wlan0", SSID: "A", IPv4: "192.0.2.1", Connected: true})
	cfg := config.Default()
	cfg.IntervalSec = 3600
	paths := testPaths(t)
	_ = paths.EnsureDirs()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		_ = RunDaemon(ctx, Options{Cfg: cfg, Paths: paths, Adapter: mock, Logger: logx.Discard(), Device: "wlan0", MaxLoops: 0})
		close(done)
	}()
	time.Sleep(200 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatalf("did not return within 500ms of cancellation")
	}
}

func TestDaemonSingleInstance(t *testing.T) {
	mock := wifi.NewMockAdapter()
	cfg := config.Default()
	paths := testPaths(t)
	_ = paths.EnsureDirs()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	// Stop the first daemon and wait for it to exit before t.TempDir cleanup;
	// otherwise it may still write state files (seen on macOS CI).
	defer func() { cancel(); <-done }()
	go func() {
		defer close(done)
		_ = RunDaemon(ctx, Options{Cfg: cfg, Paths: paths, Adapter: mock, Logger: logx.Discard(), Device: "x"})
	}()
	time.Sleep(100 * time.Millisecond)

	err := RunDaemon(context.Background(), Options{Cfg: cfg, Paths: paths, Adapter: mock, Logger: logx.Discard(), Device: "x", Once: true})
	if err != ErrAlreadyRunning {
		t.Fatalf("want ErrAlreadyRunning got %v", err)
	}
}

var _ = probe.KindOK

func TestDaemonUpdateCheckOncePerDayWhenHealthy(t *testing.T) {
	mock := wifi.NewMockAdapter()
	mock.SetStatus(wifi.LinkStatus{Connected: true, SSID: "Home", IPv4: "192.168.1.10", InterfaceUp: true, RadioOn: true})
	cfg := config.Default()
	cfg.IntervalSec = 1
	cfg.UpdateCheckEnabled = true
	paths := testPaths(t)
	_ = paths.EnsureDirs()

	calls := 0
	check := func(context.Context) update.Result {
		calls++
		return update.Result{Current: "0.1.1", Latest: "9.9.9", UpdateAvailable: true, URL: "https://example.invalid"}
	}

	err := RunDaemon(context.Background(), Options{
		Cfg: cfg, Paths: paths, Adapter: mock, Logger: logx.Discard(), Device: "wlan0", MaxLoops: 3,
		UpdateCheck: check,
		Probe: func(context.Context, wifi.Adapter, string, config.Config) (probe.Result, error) {
			return probe.Result{L7: probe.L7Result{Kind: probe.KindOK}}, nil
		},
	})
	if err != nil {
		t.Fatalf("RunDaemon error: %v", err)
	}
	if calls != 1 {
		t.Fatalf("want update check called exactly once (24h gate), got %d calls", calls)
	}
}

func TestDaemonUpdateCheckDisabled(t *testing.T) {
	mock := wifi.NewMockAdapter()
	mock.SetStatus(wifi.LinkStatus{Connected: true, SSID: "Home", IPv4: "192.168.1.10", InterfaceUp: true, RadioOn: true})
	cfg := config.Default()
	cfg.IntervalSec = 1
	cfg.UpdateCheckEnabled = false
	paths := testPaths(t)
	_ = paths.EnsureDirs()

	calls := 0
	check := func(context.Context) update.Result {
		calls++
		return update.Result{Current: "0.1.1", Latest: "9.9.9", UpdateAvailable: true, URL: "https://example.invalid"}
	}

	err := RunDaemon(context.Background(), Options{
		Cfg: cfg, Paths: paths, Adapter: mock, Logger: logx.Discard(), Device: "wlan0", MaxLoops: 3,
		UpdateCheck: check,
		Probe: func(context.Context, wifi.Adapter, string, config.Config) (probe.Result, error) {
			return probe.Result{L7: probe.L7Result{Kind: probe.KindOK}}, nil
		},
	})
	if err != nil {
		t.Fatalf("RunDaemon error: %v", err)
	}
	if calls != 0 {
		t.Fatalf("want update check never called when disabled, got %d calls", calls)
	}
}

func TestDaemonUpdateCheckSkippedInOnce(t *testing.T) {
	mock := wifi.NewMockAdapter()
	mock.SetStatus(wifi.LinkStatus{Connected: true, SSID: "Home", IPv4: "192.168.1.10", InterfaceUp: true, RadioOn: true})
	cfg := config.Default()
	cfg.IntervalSec = 1
	cfg.UpdateCheckEnabled = true
	paths := testPaths(t)
	_ = paths.EnsureDirs()

	calls := 0
	check := func(context.Context) update.Result {
		calls++
		return update.Result{Current: "0.1.1", Latest: "9.9.9", UpdateAvailable: true, URL: "https://example.invalid"}
	}

	err := RunDaemon(context.Background(), Options{
		Cfg: cfg, Paths: paths, Adapter: mock, Logger: logx.Discard(), Device: "wlan0", Once: true,
		UpdateCheck: check,
		Probe: func(context.Context, wifi.Adapter, string, config.Config) (probe.Result, error) {
			return probe.Result{L7: probe.L7Result{Kind: probe.KindOK}}, nil
		},
	})
	if err != nil {
		t.Fatalf("RunDaemon error: %v", err)
	}
	if calls != 0 {
		t.Fatalf("want update check skipped in --once, got %d calls", calls)
	}
}

func TestDaemonPopulatesProbeURLAndSkippedLayers(t *testing.T) {
	// 1. Healthy run with Probe returning URL populates details.probe_url.
	mock := wifi.NewMockAdapter()
	mock.SetStatus(wifi.LinkStatus{Device: "wlan0", SSID: "Home", IPv4: "192.0.2.10", Connected: true})
	cfg := config.Default()
	paths := testPaths(t)
	_ = paths.EnsureDirs()

	err := RunDaemon(context.Background(), Options{
		Cfg: cfg, Paths: paths, Adapter: mock, Logger: logx.Discard(), Device: "wlan0", Once: true,
		Probe: func(context.Context, wifi.Adapter, string, config.Config) (probe.Result, error) {
			return probe.Result{
				L7:     probe.L7Result{Kind: probe.KindOK, URL: "http://example.invalid/generate_204"},
				Layers: contract.Layers{L2Link: "ok", L3IP: "ok", L7DNS: "ok", L7HTTP: "ok"},
			}, nil
		},
	})
	if err != nil {
		t.Fatalf("RunDaemon once: %v", err)
	}
	raw, err := os.ReadFile(paths.RuntimeFile())
	if err != nil {
		t.Fatalf("read runtime: %v", err)
	}
	var snap contract.Snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatalf("unmarshal runtime: %v", err)
	}
	if snap.Details.ProbeURL != "http://example.invalid/generate_204" {
		t.Fatalf("probe_url = %q, want http://example.invalid/generate_204", snap.Details.ProbeURL)
	}

	// 2. Disconnected run skips L7 probe but still populates details.layers.
	mock2 := wifi.NewMockAdapter()
	mock2.SetStatus(wifi.LinkStatus{Device: "wlan0", Connected: false})
	paths2 := testPaths(t)
	_ = paths2.EnsureDirs()
	err = RunDaemon(context.Background(), Options{
		Cfg: cfg, Paths: paths2, Adapter: mock2, Logger: logx.Discard(), Device: "wlan0", Once: true,
	})
	if err != nil {
		t.Fatalf("RunDaemon disconnected once: %v", err)
	}
	raw2, err := os.ReadFile(paths2.RuntimeFile())
	if err != nil {
		t.Fatalf("read runtime2: %v", err)
	}
	var snap2 contract.Snapshot
	if err := json.Unmarshal(raw2, &snap2); err != nil {
		t.Fatalf("unmarshal runtime2: %v", err)
	}
	if snap2.Details.Layers.L2Link != "disconnected" || snap2.Details.Layers.L3IP != "skipped" || snap2.Details.Layers.L7DNS != "skipped" || snap2.Details.Layers.L7HTTP != "skipped" {
		t.Fatalf("layers when disconnected = %+v, want l2=disconnected l3/l7=skipped", snap2.Details.Layers)
	}
}

func TestDaemonCleanShutdownWritesRunningFalseAndEmptyLastError(t *testing.T) {
	mock := wifi.NewMockAdapter()
	mock.SetStatus(wifi.LinkStatus{Device: "wlan0", SSID: "Home", IPv4: "192.0.2.10", Connected: true, InterfaceUp: true, RadioOn: true})
	cfg := config.Default()
	cfg.IntervalSec = 60
	paths := testPaths(t)
	_ = paths.EnsureDirs()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- RunDaemon(ctx, Options{
			Cfg: cfg, Paths: paths, Adapter: mock, Logger: logx.Discard(), Device: "wlan0",
			Probe: func(context.Context, wifi.Adapter, string, config.Config) (probe.Result, error) {
				return probe.Result{L7: probe.L7Result{Kind: probe.KindOK}}, nil
			},
		})
	}()
	time.Sleep(150 * time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("RunDaemon error: %v", err)
	}

	raw, err := os.ReadFile(paths.RuntimeFile())
	if err != nil {
		t.Fatalf("read runtime: %v", err)
	}
	var snap contract.Snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatalf("unmarshal runtime: %v", err)
	}
	if snap.Running {
		t.Fatalf("snap.Running = true after clean shutdown, want false")
	}
	if snap.LastError != "" {
		t.Fatalf("snap.LastError = %q after clean shutdown, want empty", snap.LastError)
	}
}

func TestDaemonIPv6OnlyStaysHealthyAndWritesSnapshot(t *testing.T) {
	mock := wifi.NewMockAdapter()
	mock.SetStatus(wifi.LinkStatus{
		Device:      "wlan0",
		SSID:        "IPv6Net",
		IPv4:        "",
		IPv6:        "2001:db8::10",
		Connected:   true,
		InterfaceUp: true,
		RadioOn:     true,
	})
	cfg := config.Default()
	paths := testPaths(t)
	if err := paths.EnsureDirs(); err != nil {
		t.Fatal(err)
	}

	probed := false
	err := RunDaemon(context.Background(), Options{
		Cfg: cfg, Paths: paths, Adapter: mock, Logger: logx.Discard(), Device: "wlan0", Once: true,
		Probe: func(context.Context, wifi.Adapter, string, config.Config) (probe.Result, error) {
			probed = true
			return probe.Result{
				Link: wifi.LinkStatus{
					Device:      "wlan0",
					SSID:        "IPv6Net",
					IPv4:        "",
					IPv6:        "2001:db8::10",
					Connected:   true,
					InterfaceUp: true,
					RadioOn:     true,
					L2Link:      "ok",
					L3IP:        "ok",
				},
				L2OK:   true,
				L3OK:   true,
				L7:     probe.L7Result{Kind: probe.KindOK, URL: "http://example.invalid/generate_204"},
				Layers: contract.Layers{L2Link: "ok", L3IP: "ok", L7DNS: "ok", L7HTTP: "ok"},
			}, nil
		},
	})
	if err != nil {
		t.Fatalf("RunDaemon once: %v", err)
	}
	if !probed {
		t.Fatal("expected L7 probe to run on IPv6-only network")
	}
	for _, action := range mock.TakeActions() {
		if action != "disable-power-save" {
			t.Fatalf("unexpected recovery action on healthy IPv6-only network: %q", action)
		}
	}

	raw, err := os.ReadFile(paths.RuntimeFile())
	if err != nil {
		t.Fatalf("read runtime: %v", err)
	}
	var snap contract.Snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatalf("unmarshal runtime: %v", err)
	}
	if snap.State != "healthy" {
		t.Fatalf("state = %q, want healthy", snap.State)
	}
	if snap.Details.Layers.L3IP != "ok" {
		t.Fatalf("layers.l3_ip = %q, want ok", snap.Details.Layers.L3IP)
	}
	if snap.Details.IPv6 != "2001:db8::10" {
		t.Fatalf("details.ipv6 = %q, want 2001:db8::10", snap.Details.IPv6)
	}
	if snap.Details.IPv4 != "" {
		t.Fatalf("details.ipv4 = %q, want empty", snap.Details.IPv4)
	}
}

func TestDaemonRefreshProfilesSignalsAndFallback(t *testing.T) {
	t.Run("uses VisibleNetworks signals when available", func(t *testing.T) {
		mock := wifi.NewMockAdapter()
		mock.Profiles = []wifi.SavedProfile{
			{SSID: "Alpha", Autoconnect: true},
			{SSID: "Zeta", Autoconnect: true},
		}
		mock.VisibleSignals = []wifi.VisibleNetwork{
			{SSID: "Alpha", RSSIDBM: -82},
			{SSID: "Zeta", RSSIDBM: -52},
		}
		r := &daemonRunner{
			opts:   Options{Adapter: mock, Cfg: config.Default()},
			logger: logx.Discard(),
			device: "wlan0",
		}
		r.refreshProfiles(context.Background())
		if !slices.Equal(r.visible, []string{"Alpha", "Zeta"}) {
			t.Fatalf("visible = %v, want [Alpha Zeta]", r.visible)
		}
		if r.signals["alpha"] != -82 || r.signals["zeta"] != -52 {
			t.Fatalf("signals = %v, want alpha=-82 zeta=-52", r.signals)
		}
		got := SelectCandidateWithSignals(r.profiles, r.opts.Cfg, nil, "", time.Unix(0, 0), r.visible, r.signals)
		if got == nil || got.SSID != "Zeta" {
			t.Fatalf("candidate = %+v, want Zeta", got)
		}
	})

	t.Run("empty VisibleNetworks keeps non-nil empty visible slice", func(t *testing.T) {
		mock := wifi.NewMockAdapter()
		mock.VisibleSignals = []wifi.VisibleNetwork{}
		r := &daemonRunner{
			opts:   Options{Adapter: mock, Cfg: config.Default()},
			logger: logx.Discard(),
			device: "wlan0",
		}
		r.refreshProfiles(context.Background())
		if r.visible == nil || len(r.visible) != 0 {
			t.Fatalf("visible = %#v, want non-nil empty slice", r.visible)
		}
	})

	t.Run("falls back to VisibleSSIDs when VisibleNetworks errors", func(t *testing.T) {
		mock := wifi.NewMockAdapter()
		mock.Visible = []string{"Alpha", "Beta"}
		mock.VisibleSignalsErr = errors.New("scan failed")
		r := &daemonRunner{
			opts:    Options{Adapter: mock, Cfg: config.Default()},
			logger:  logx.Discard(),
			device:  "wlan0",
			signals: map[string]int{"stale": -50},
		}
		r.refreshProfiles(context.Background())
		if !slices.Equal(r.visible, []string{"Alpha", "Beta"}) {
			t.Fatalf("visible = %v, want [Alpha Beta]", r.visible)
		}
		if r.signals != nil {
			t.Fatalf("signals = %v, want nil after fallback", r.signals)
		}
	})
}

func TestAcquireDaemonLockSupervisedRetriesNormalFailsFast(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "daemon.lock")
	holder, err := lockfile.Acquire(lockPath)
	if err != nil {
		t.Fatalf("Acquire holder: %v", err)
	}

	// Normal `run` (LockWait == 0) must fail fast with ErrAlreadyRunning.
	start := time.Now()
	_, _, err = acquireDaemonLock(context.Background(), Options{
		Paths:    contract.Paths{LockFile: lockPath},
		LockWait: 0,
	})
	if !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("normal acquireDaemonLock err = %v, want ErrAlreadyRunning", err)
	}
	// Fail-fast bound: well below the 5s supervised retry window (a regression
	// would wait ~5s) but wide enough for loaded -race CI runners.
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("normal acquireDaemonLock waited too long: %v", elapsed)
	}

	// Supervised update handoff (LockWait > 0) retries until transient holder releases.
	go func() {
		time.Sleep(300 * time.Millisecond)
		_ = holder.Close()
	}()
	l, meta, err := acquireDaemonLock(context.Background(), Options{
		Paths:    contract.Paths{LockFile: lockPath},
		LockWait: 2 * time.Second,
	})
	if err != nil {
		t.Fatalf("supervised acquireDaemonLock failed under 300ms hold: %v", err)
	}
	lockfile.RemoveMetaIfMatch(lockPath, meta.InstanceID)
	_ = l.Close()
}
