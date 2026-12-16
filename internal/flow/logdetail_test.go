package flow

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/contract"
	"github.com/Mefamex/wifisentinel/internal/probe"
	"github.com/Mefamex/wifisentinel/internal/state"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

var logStart = time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)

func on(ssid string, rssi int) state.Observation {
	return state.Observation{Link: wifi.LinkStatus{SSID: ssid}, L7: probe.KindOK, RSSIDBM: rssi}
}

var (
	healthyD = state.Decision{State: state.Healthy, Level: "debug", Message: "internet reachable"}
	failedD  = state.Decision{State: state.L7Degraded, Level: "warn", Message: "internet check failed"}
)

// linesWith returns the log lines that contain s.
func linesWith(buf *bytes.Buffer, s string) (out []string) {
	for _, l := range strings.Split(buf.String(), "\n") {
		if strings.Contains(l, s) {
			out = append(out, l)
		}
	}
	return out
}

func wantParts(t *testing.T, line string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(line, p) {
			t.Errorf("missing %s in: %s", p, line)
		}
	}
}

func TestLogShowsNetworkChanges(t *testing.T) {
	var buf bytes.Buffer
	l := decisionLogger{logger: infoLogger(&buf)}
	lost := state.Decision{State: state.Disconnected, Level: "warn", Message: "wireless link lost"}
	for i, s := range []string{"Home", "Home", "Phone", "", "Phone", "Home"} {
		d := healthyD
		if s == "" {
			d = lost
		}
		l.log(logStart.Add(time.Duration(i)*15*time.Second), d, contract.Layers{}, on(s, -50), 0)
	}
	got := linesWith(&buf, "network in use")
	if len(got) != 3 {
		t.Fatalf("got %d network lines, want Home, Phone, Home:\n%s", len(got), buf.String())
	}
	wantParts(t, got[1], "Phone", "previous_network=", "Home")
	wantParts(t, linesWith(&buf, "wireless link lost")[0], "previous_network=", "Phone")
}

func TestLogShowsHowLongTheInternetWasGone(t *testing.T) {
	var buf bytes.Buffer
	l := decisionLogger{logger: infoLogger(&buf)}
	back := state.Decision{State: state.Healthy, Level: "info", Message: "recovered"}
	l.log(logStart, healthyD, contract.Layers{}, on("Home", -50), 0)
	l.log(logStart.Add(15*time.Second), failedD, contract.Layers{}, on("Home", -50), 0)
	l.log(logStart.Add(30*time.Second), failedD, contract.Layers{}, on("Home", -50), 0)
	l.log(logStart.Add(45*time.Second), back, contract.Layers{}, on("Home", -50), 0)
	wantParts(t, linesWith(&buf, "recovered")[0], "offline_for=30s")
}

func TestHeartbeatSummarizesTheHour(t *testing.T) {
	var buf bytes.Buffer
	l := decisionLogger{logger: infoLogger(&buf)}
	for i := 0; i <= 120; i++ {
		d, rssi := healthyD, -50
		if i == 10 || i == 11 || i == 30 { // two outages, three failed checks
			d, rssi = failedD, -70
		}
		l.log(logStart.Add(time.Duration(i)*time.Minute), d, contract.Layers{}, on("Home", rssi), 0)
	}
	got := linesWith(&buf, "still running")
	if len(got) != 2 {
		t.Fatalf("heartbeats = %d", len(got))
	}
	wantParts(t, got[0], "failed_checks=3", "outages=2", "rssi_min_dbm=-70", "Home")
	wantParts(t, got[1], "failed_checks=0", "outages=0", "rssi_min_dbm=-50")
}

func TestDetailedLogShowsMeasurements(t *testing.T) {
	var buf bytes.Buffer
	l := decisionLogger{logger: slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))}
	l.log(logStart, healthyD, contract.Layers{}, on("Home", -61), 84)
	wantParts(t, linesWith(&buf, "internet reachable")[0], "network=", "Home", "rssi_dbm=-61", "check_ms=84")
}

func TestWeakSignalIsReportedOnceUntilItIsGoodAgain(t *testing.T) {
	var buf bytes.Buffer
	l := decisionLogger{logger: infoLogger(&buf), rssiWarn: -75}
	for i, rssi := range []int{-60, -75, -82, 0, -73, -76, -60, -80} {
		l.log(logStart.Add(time.Duration(i)*time.Minute), healthyD, contract.Layers{}, on("Home", rssi), 0)
	}
	weak := linesWith(&buf, "weak Wi-Fi signal")
	if len(weak) != 1 { // the second drop comes within 10 minutes
		t.Fatalf("weak signal lines = %d, want 1:\n%s", len(weak), buf.String())
	}
	wantParts(t, weak[0], "level=WARN", "rssi_dbm=-75", "limit_dbm=-75")
	if n := len(linesWith(&buf, "Wi-Fi signal is good again")); n != 1 {
		t.Fatalf("good again lines = %d, want 1:\n%s", n, buf.String())
	}
	l.log(logStart.Add(30*time.Minute), healthyD, contract.Layers{}, on("Home", -60), 0)
	l.log(logStart.Add(31*time.Minute), healthyD, contract.Layers{}, on("Home", -80), 0)
	if n := len(linesWith(&buf, "weak Wi-Fi signal")); n != 2 {
		t.Fatalf("a later drop must be reported, got %d", n)
	}
}

func TestStartReportsAnUncleanPreviousStop(t *testing.T) {
	for running, want := range map[string]int{"true": 1, "false": 0} {
		paths := testPaths(t)
		if err := paths.EnsureDirs(); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(paths.RuntimeFile(), []byte(`{"running":`+running+`,"last_check_at":"2026-12-16T09:00:00Z"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if err := RunDaemon(context.Background(), Options{Cfg: config.Default(), Paths: paths, Adapter: wifi.NewMockAdapter(), Logger: infoLogger(&buf), Device: "wlan0", MaxLoops: 1, Probe: okProbe}); err != nil {
			t.Fatal(err)
		}
		got := linesWith(&buf, "previous run did not stop cleanly")
		if len(got) != want {
			t.Fatalf("running=%s: %d lines, want %d:\n%s", running, len(got), want, buf.String())
		}
		if want == 1 {
			wantParts(t, got[0], "last_check_at=2026-12-16T09:00:00Z")
		}
	}
}
