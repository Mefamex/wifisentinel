package flow

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/contract"
	"github.com/Mefamex/wifisentinel/internal/logx"
	"github.com/Mefamex/wifisentinel/internal/probe"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

func dnsOnlyProbe(checks *int, failFrom, failTo int, failKind probe.Kind) func(context.Context, wifi.Adapter, string, config.Config) (probe.Result, error) {
	return func(ctx context.Context, a wifi.Adapter, device string, _ config.Config) (probe.Result, error) {
		*checks++
		link, _ := a.Status(ctx, device)
		if *checks >= failFrom && *checks <= failTo {
			return probe.Result{
				Link:       link,
				L2OK:       true,
				L3OK:       true,
				Layers:     contract.Layers{L2Link: "ok", L3IP: "ok", L7DNS: "dead", L7HTTP: "skipped"},
				DurationMS: 45,
				L7: probe.L7Result{
					Kind:   failKind,
					Err:    "lookup www.gstatic.com on 100.100.100.100:53: i/o timeout",
					Detail: "DNS resolution failed; direct IP reachable",
				},
			}, nil
		}
		return probe.Result{
			Link:       link,
			L2OK:       true,
			L3OK:       true,
			Layers:     contract.Layers{L2Link: "ok", L3IP: "ok", L7DNS: "ok", L7HTTP: "ok"},
			DurationMS: 20,
			L7: probe.L7Result{
				Kind:   probe.KindOK,
				URL:    "https://www.gstatic.com/generate_204",
				Status: 204,
				Detail: "204 no content",
			},
		}, nil
	}
}

func TestDaemonDNSOnlySkipsRecoveryAndRecoversCleanly(t *testing.T) {
	oldLocal := time.Local
	time.Local = time.UTC
	defer func() { time.Local = oldLocal }()

	paths := testPaths(t)
	if err := paths.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(paths.LogDir, "wifisentinel.log")
	mock := wifi.NewMockAdapter()
	mock.StatusValue.SSID = "Home"
	mock.Profiles = []wifi.SavedProfile{
		{SSID: "Home", Autoconnect: true},
		{SSID: "Backup", Autoconnect: true},
	}
	mock.Visible = []string{"Home", "Backup"}

	cfg := config.Default()
	cfg.FailoverEnabled = true
	cfg.OfflineLimit = 2
	cfg.MaxRetries = 2

	var screen bytes.Buffer
	synctest.Test(t, func(t *testing.T) {
		logger, closer, err := logx.New(logx.Options{
			LogPath: base, Level: "info", Version: "9.9.9", OS: "linux", Arch: "amd64",
			Console: true, ConsoleWriter: &screen,
		})
		if err != nil {
			t.Fatal(err)
		}
		checks := 0
		err = RunDaemon(context.Background(), Options{
			Cfg: cfg, Paths: paths, Adapter: mock, Logger: logger, Device: "wlan0", MaxLoops: 12,
			Probe: dnsOnlyProbe(&checks, 3, 10, probe.KindDNSOnly),
		})
		closer.Close()
		if err != nil {
			t.Fatal(err)
		}
	})

	// Only initial disable-power-save should run; zero Wi-Fi recovery or failover actions.
	if got := strings.Join(mock.TakeActions(), ","); got != "disable-power-save" {
		t.Fatalf("actions = %q, want only disable-power-save", got)
	}

	mainLog, err := os.ReadFile(filepath.Join(paths.LogDir, "wifisentinel-2000-01-01.log"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(mainLog)
	if n := strings.Count(text, `msg="DNS/VPN failure; Wi-Fi is working, skipping recovery"`); n != 1 {
		t.Fatalf("DNS/VPN warning logged %d times in main log, want 1 (deduplicated):\n%s", n, text)
	}
	if !strings.Contains(text, `l7=dns_only`) {
		t.Fatalf("main log missing l7=dns_only:\n%s", text)
	}
	if !strings.Contains(text, `msg="recovered: internet reachable"`) {
		t.Fatalf("main log missing recovery message after DNS came back:\n%s", text)
	}
	if !strings.Contains(screen.String(), "DNS/VPN failure; Wi-Fi is working, skipping recovery") || !strings.Contains(screen.String(), "DNS: timeout") {
		t.Fatalf("console output missing DNS/VPN notice:\n%s", screen.String())
	}
}

func TestDaemonDNSDeadRunsRecoveryLadder(t *testing.T) {
	paths := testPaths(t)
	if err := paths.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	mock := wifi.NewMockAdapter()
	mock.StatusValue.SSID = "Home"

	cfg := config.Default()
	cfg.OfflineLimit = 2
	cfg.MaxRetries = 2

	synctest.Test(t, func(t *testing.T) {
		checks := 0
		err := RunDaemon(context.Background(), Options{
			Cfg: cfg, Paths: paths, Adapter: mock, Logger: logx.Discard(), Device: "wlan0", MaxLoops: 6,
			Probe: dnsOnlyProbe(&checks, 2, 6, probe.KindDNSDead),
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	got := strings.Join(mock.TakeActions(), ",")
	if !strings.Contains(got, "renew-dhcp") || !strings.Contains(got, "connect:Home") {
		t.Fatalf("actions = %q, want renew-dhcp and connect:Home when direct IP also fails", got)
	}
}
