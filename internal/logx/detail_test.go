package logx

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func read(t *testing.T, base string, stream Stream) string {
	t.Helper()
	lines, err := Tail(base, stream, 1000)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(lines, "\n")
}

// Diagnostic records, the incident id and the source belong to the detailed
// file. The main log and the terminal must not change.
func TestDetailStaysInTheDetailedFile(t *testing.T) {
	for _, json := range []bool{false, true} {
		for _, level := range []string{"info", "debug"} {
			var out bytes.Buffer
			base := filepath.Join(t.TempDir(), "ws.log")
			raw, closer, err := New(Options{LogPath: base, Level: level, JSON: json, Version: "1", OS: "linux", Arch: "amd64", Console: true, ConsoleWriter: &out})
			if err != nil {
				t.Fatal(err)
			}
			incident := &Incident{}
			l := incident.Attach(raw).With("extra", "kept")
			incident.Open("20261223-210902")
			l.Warn("check failed")
			l.Log(context.Background(), LevelDetail, "evidence", "cause", "network_dns")
			incident.Close()
			l.Info("fine")
			closer.Close()

			detail := StreamDetail
			if level == "debug" {
				detail = StreamMain // there is only one file, the detailed one
			} else if main := read(t, base, StreamMain); strings.Contains(main, "incident") || strings.Contains(main, "source") || strings.Contains(main, "evidence") ||
				strings.Count(main, "\n") != 1 || !strings.Contains(main, "check failed") {
				t.Errorf("json=%v: main log changed:\n%s", json, main)
			}
			lines := strings.Split(read(t, base, detail), "\n")
			if len(lines) != 3 {
				t.Fatalf("json=%v level=%s: %d lines", json, level, len(lines))
			}
			for i, line := range lines {
				if strings.Contains(line, "20261223-210902") != (i < 2) {
					t.Errorf("incident id wrong in: %s", line)
				}
				if !regexp.MustCompile(`source"?[=:]"?logx/detail_test\.go:\d+\(TestDetailStaysInTheDetailedFile\)`).MatchString(line) || strings.Contains(line, "internal/logx") {
					t.Errorf("source wrong in: %s", line)
				}
			}
			if !strings.Contains(lines[1], "DEBUG") || strings.Contains(lines[1], "DEBUG-1") {
				t.Errorf("level wrong in: %s", lines[1])
			}
			if s := out.String(); strings.Contains(s, "evidence") || strings.Contains(s, "20261223") || strings.Contains(s, "detail_test") {
				t.Errorf("json=%v level=%s: terminal shows details:\n%s", json, level, s)
			}
		}
	}
}

func TestLiveTerminalIgnoresDetail(t *testing.T) {
	log, _, out := console(true)
	log.Debug("internet reachable", "state", "healthy")
	out.Reset()
	log.Log(context.Background(), LevelDetail, "decision", "from", "healthy")
	if out.Len() != 0 {
		t.Fatalf("got %q", out.String())
	}
}

func TestShortSourceHasNoBuildPath(t *testing.T) {
	root := strings.Join([]string{"", "home", "somebody", "src"}, "/") // not a literal: check-leaks.sh
	for want, s := range map[string]*slog.Source{
		"flow/daemon.go:12(RunDaemon.func3)":           {File: root + "/x/internal/flow/daemon.go", Line: 12, Function: "github.com/Mefamex/wifisentinel/internal/flow.RunDaemon.func3"},
		"flow/decisionlog.go:3(decisionLogger.log)":    {File: "github.com/Mefamex/wifisentinel/internal/flow/decisionlog.go", Line: 3, Function: "github.com/Mefamex/wifisentinel/internal/flow.(*decisionLogger).log"},
		"wifi/adapter_linux.go:7(linuxAdapter.Status)": {File: "C:/x/wifi/adapter_linux.go", Line: 7, Function: "x/wifi.(*linuxAdapter).Status"},
		"": {},
	} {
		if got := shortSource(s); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// Every new field that can hold a name or an address, as the daemon writes it.
func TestExportMasksDiagnosticFields(t *testing.T) {
	const ssid, profile, backup = "Kafe Net", "Kafe Profile", `Say"Hi"`
	private := []string{"Kafe", "Say", "Hi", "192.168.7", "100.100", "2001:db8", "fe80", "aa:bb", "AA-BB", "0011aabb", "example", "hotel", "secretkey"}
	strictOnly := []string{"wlp0s20f3", "Wi-Fi 2", "eth9"}
	for _, json := range []bool{false, true} {
		base := filepath.Join(t.TempDir(), "ws.log")
		l, closer, err := New(Options{LogPath: base, Level: "info", JSON: json})
		if err != nil {
			t.Fatal(err)
		}
		d := func(msg string, attrs ...any) { l.Log(context.Background(), LevelDetail, msg, attrs...) }
		d("command", "cmd", "nmcli device wifi connect <ssid> ifname <device>", "ssid_safe", SafeSSID(ssid), "device", "wlp0s20f3", "err", "Error: no network with SSID 'Kafe Net' found.")
		d("command", "cmd", "netsh wlan connect name=<profile>", "profile_safe", SafeSSID(profile), "device", "Wi-Fi 2")
		d("command", "cmd", "iw dev <device> link", "device", "wlx0011aabbccdd")
		d("internet check", "probe_host", "probe.example.com:8080", "redirect_host", "login.hotel.example", "addr", "[2001:db8::5]:443", "dns_server", "100.100.100.100:53")
		d("probable cause", "cause", "network_dns", "gateway_server", "192.168.7.1", "network_dns_server", "192.168.7.1,fe80::1%eth9", "system_dns_server", "::1", "bssid", "aa:bb:cc:dd:ee:ff", "other", "AA-BB-CC-DD-EE-FF")
		d("decision", "backup_ssid", SafeSSID(backup), "ssid_safe", SafeSSID(ssid))
		l.Warn("internet check failed", "l7_detail", `Get "https://probe.example.com/x?k=secretkey": context deadline exceeded`)
		l.Warn("internet check failed", "l7_detail", "lookup probe.example.com on 100.100.100.100:53: i/o timeout")
		l.Warn("internet check failed", "l7_detail", "redirect to host login.hotel.example")
		l.Warn("internet check failed", "l7_detail", "tls: x509: certificate is valid for *.hotel.example, hotel.example, not probe.example.com")
		closer.Close()

		for _, level := range []string{LevelStandard, LevelStrict} {
			out := filepath.Join(t.TempDir(), "bundle.log")
			if _, err := Export(ExportOptions{LogPath: base, Level: level, OutputPath: out, Yes: true, Out: &bytes.Buffer{}}); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(out)
			if err != nil {
				t.Fatal(err)
			}
			hidden := private
			if level == LevelStrict {
				hidden = append(append([]string(nil), private...), strictOnly...)
			}
			for _, line := range strings.Split(string(data), "\n") {
				for _, p := range hidden {
					if strings.Contains(line, p) {
						t.Errorf("json=%v %s leaked %q: %s", json, level, p, line)
					}
				}
			}
			text := string(data)
			for _, keep := range []string{"nmcli device wifi connect <ssid> ifname <device>", "context deadline exceeded", "i/o timeout", "source", "cause"} {
				if !strings.Contains(text, keep) {
					t.Errorf("json=%v %s lost %q", json, level, keep)
				}
			}
			if hosts := regexp.MustCompile(`host_[0-9a-f]{4}`).FindAllString(text, -1); level == LevelStandard && (len(hosts) < 6 || hosts[0] != hosts[1]) {
				t.Errorf("json=%v: one host must keep one pseudonym: %v", json, hosts)
			}
		}
	}
}

func TestAddressRulesDoNotOverlap(t *testing.T) {
	r := NewRedactor(LevelStandard, []byte("s"))
	for in, want := range map[string]string{
		"bssid=aa:bb:cc:dd:ee:ff":                    "bssid=xx:xx:xx:xx:xx:xx",
		"addr=[2001:db8::5]:443":                     "addr=[[REDACTED_IP]]:443",
		"server=fe80::1%wlan0 next":                  "server=[REDACTED_IP] next",
		"time=2026-12-23T21:09:02+03:00 level=DEBUG": "time=2026-12-23T21:09:02+03:00 level=DEBUG",
		"source=flow/daemon.go:231(RunDaemon)":       "source=flow/daemon.go:231(RunDaemon)",
		"no route to host":                           "no route to host",
	} {
		if got := r.Line(in); got != want {
			t.Errorf("%s = %s, want %s", in, got, want)
		}
	}
}
