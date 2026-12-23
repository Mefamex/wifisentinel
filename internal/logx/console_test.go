package logx

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// console returns a logger that writes to a fake terminal.
func console(live bool) (*slog.Logger, *ConsoleHandler, *bytes.Buffer) {
	var out bytes.Buffer
	h := NewConsoleHandler(&out, slog.LevelInfo, false)
	h.screen.live = live
	return slog.New(h).With("version", "1.2.3", "os", "linux", "arch", "amd64"), h, &out
}

func TestConsoleLines(t *testing.T) {
	home := SafeSSID("Kafeçi Ev")
	for _, c := range []struct {
		name string
		log  func(*slog.Logger)
		want string // after the time
	}{
		{"network", func(l *slog.Logger) { l.Info("network in use", "network", home, "previous_network", SafeSSID("Old")) },
			"INFO   Network in use: Kafeçi Ev (before: Old)"},
		{"failed check", func(l *slog.Logger) {
			l.Warn("internet check failed (1/3)", "state", "l7_degraded", "network", home, "l2", "ok", "l3", "ok", "l7", "dead",
				"l7_detail", `Get "https://example.com": context deadline exceeded`, "rssi_dbm", -66, "check_ms", 12048)
		}, "WARN   Internet check failed (1/3)  Kafeçi Ev, -66 dBm, timeout"},
		{"dns", func(l *slog.Logger) {
			l.Warn("internet check failed (1/3)", "state", "l7_degraded", "l7", "dns_dead", "l7_detail", "lookup a on [::1]:53: i/o timeout")
		}, "WARN   Internet check failed (1/3)  DNS: timeout"},
		{"dns_only", func(l *slog.Logger) {
			l.Warn("DNS/VPN failure; Wi-Fi is working, skipping recovery", "state", "l7_degraded", "network", home, "l7", "dns_only", "l7_detail", "lookup a on 100.100.100.100:53: i/o timeout")
		}, "WARN   DNS/VPN failure; Wi-Fi is working, skipping recovery  Kafeçi Ev, DNS: timeout"},
		{"back", func(l *slog.Logger) {
			l.Info("recovered: internet reachable", "state", "healthy", "network", home, "rssi_dbm", -69, "offline_for", "54s")
		}, "OK     Internet is back after 54s  Kafeçi Ev, -69 dBm"},
		{"action done", func(l *slog.Logger) {
			l.Info("recovery action done", "kind", "connect", "reason", "direct connect", "took", "2s")
		},
			"INFO   Step finished: connect (2s)"},
		{"action failed", func(l *slog.Logger) {
			l.Warn("recovery action failed", "kind", "cycle_radio", "reason", "radio cycle", "took", "3s", "err", errors.New("no\npermission"))
		}, "WARN   Step failed: turn Wi-Fi off and on (3s)  no permission"},
	} {
		log, _, out := console(false)
		c.log(log)
		got := strings.TrimSuffix(out.String(), "\n")
		if len(got) < 10 || got[10:] != c.want {
			t.Errorf("%s:\n got %q\nwant time + %q", c.name, got, c.want)
		}
	}
}

func TestConsoleIsSafeForTheTerminal(t *testing.T) {
	log, _, out := console(false)
	evil := "a\x1b[2J\u009b31m\u202eb\nc"
	log.Warn("status read failed", "network", SafeSSID(evil), "err", errors.New(evil+strings.Repeat("x", 5000)))
	got := out.String()
	if strings.ContainsAny(got, "\x1b\u009b\u202e") || strings.Count(got, "\n") != 1 {
		t.Fatalf("control characters reached the terminal: %q", got)
	}
	if len(got) > 600 {
		t.Fatalf("one error filled the screen: %d bytes", len(got))
	}
}

func TestConsoleStatusLineIsRewritten(t *testing.T) {
	log, h, out := console(true)
	check := func() {
		log.Debug("internet reachable", "state", "healthy", "network", SafeSSID("Home"), "rssi_dbm", -26)
	}
	check()
	check()
	if got := out.String(); strings.Contains(got, "\n") || strings.Count(got, "● Online  Home  -26 dBm  last check ") != 2 || !strings.Contains(got, clearLine) {
		t.Fatalf("quiet checks must only rewrite one line: %q", got)
	}
	out.Reset()
	log.Info("network in use", "network", SafeSSID("Work"))
	if got := out.String(); !strings.HasPrefix(got, clearLine) || !strings.Contains(got, "Work\n"+wrapOff+"● Online") {
		t.Fatalf("an event must replace the status line and draw it again below: %q", got)
	}
	out.Reset()
	log.Info("stopped by signal")
	if got := out.String(); strings.Contains(got, "●") || !strings.HasSuffix(got, "Stopped\n") {
		t.Fatalf("status line left behind after the stop: %q", got)
	}
	out.Reset()
	if err := h.Close(); err != nil || out.Len() != 0 {
		t.Fatalf("Close wrote %q, %v", out.String(), err)
	}
}

func TestConsoleHidesQuietChecksWithoutTerminal(t *testing.T) {
	log, _, out := console(false)
	log.Debug("internet reachable", "state", "healthy")
	if out.Len() != 0 {
		t.Fatalf("got %q", out.String())
	}
}

func TestConsoleShowsTheDateOnlyWhenItChanges(t *testing.T) {
	_, h, out := console(false)
	for _, at := range []string{"2026-12-23T23:59:00Z", "2026-12-23T23:59:59Z", "2026-12-24T00:00:10Z"} {
		when, _ := time.Parse(time.RFC3339, at)
		if err := h.Handle(t.Context(), slog.NewRecord(when, slog.LevelInfo, "x", 0)); err != nil {
			t.Fatal(err)
		}
	}
	if got := out.String(); strings.Count(got, "---") != 2 || !strings.Contains(got, "--- 2026-12-24 ---\n00:00:10") {
		t.Fatalf("got %q", got)
	}
}

// The files keep the full record; only the screen is short.
func TestConsoleDoesNotChangeTheLogFile(t *testing.T) {
	for _, json := range []bool{false, true} {
		var out bytes.Buffer
		path := t.TempDir() + "/ws.log"
		log, closer, err := New(Options{LogPath: path, Level: "info", JSON: json, Version: "1.2.3", Console: true, ConsoleWriter: &out})
		if err != nil {
			t.Fatal(err)
		}
		log.Info("network in use", "network", SafeSSID("Home"))
		closer.Close()
		lines, err := Tail(path, StreamMain, 10)
		want, screen := `level=INFO msg="network in use" version=1.2.3`, "Network in use: Home"
		if json {
			want, screen = `"level":"INFO","msg":"network in use","version":"1.2.3"`, want
			screen = `"msg":"network in use"`
		}
		if err != nil || len(lines) != 1 || !strings.Contains(lines[0], want) {
			t.Errorf("json=%v: file = %q, %v", json, lines, err)
		}
		if !strings.Contains(out.String(), screen) {
			t.Errorf("json=%v: screen = %q", json, out.String())
		}
	}
}
