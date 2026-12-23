package flow

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/contract"
	"github.com/Mefamex/wifisentinel/internal/diag"
	"github.com/Mefamex/wifisentinel/internal/logx"
	"github.com/Mefamex/wifisentinel/internal/probe"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

const outageSSID = "Kafe Net"

// outageAdapter reports commands like a real adapter does.
type outageAdapter struct{ *wifi.MockAdapter }

func (a outageAdapter) report(ctx context.Context, args string, names ...wifi.Name) {
	start := time.Now()
	time.Sleep(12 * time.Millisecond)
	wifi.ReportCommand(ctx, wifi.Command{Name: "nmcli", Args: args, Names: names, Start: start, Took: time.Since(start)})
}

func (a outageAdapter) Status(ctx context.Context, device string) (wifi.LinkStatus, error) {
	a.report(ctx, "-t radio wifi")
	a.report(ctx, "-t -f GENERAL.METERED device show <device>", wifi.Name{Key: "device", Value: "wlan0"})
	return a.MockAdapter.Status(ctx, device)
}

func (a outageAdapter) Connect(ctx context.Context, device, ssid string, d time.Duration) error {
	a.report(ctx, "--wait 45 device wifi connect <ssid> ifname <device>", wifi.Name{Key: "ssid", Value: ssid}, wifi.Name{Key: "device", Value: device})
	return a.MockAdapter.Connect(ctx, device, ssid, d)
}

// dnsOutage: checks 4 to 8 fail in the DNS stage, the others are good.
func dnsOutage(checks *int, badFrom, badTo int) func(context.Context, wifi.Adapter, string, config.Config) (probe.Result, error) {
	return func(ctx context.Context, a wifi.Adapter, device string, _ config.Config) (probe.Result, error) {
		*checks++
		link, _ := a.Status(ctx, device)
		r := probe.Result{Link: link, Layers: contract.Layers{L2Link: "ok", L3IP: "ok", L7DNS: "ok", L7HTTP: "ok"}, DurationMS: 90,
			Lookups: []probe.Lookup{{Host: "www.gstatic.com", Took: 2 * time.Millisecond}}}
		good := probe.Attempt{Host: "www.gstatic.com", Scheme: "https", Kind: probe.KindOK, Status: 204, Rule: "status_204", Connected: true,
			DNS: time.Millisecond, TCP: 21 * time.Millisecond, TLS: 25 * time.Millisecond, FirstByte: 22 * time.Millisecond, Total: 70 * time.Millisecond}
		r.L7 = probe.L7Result{Kind: probe.KindOK, URL: "https://www.gstatic.com/generate_204", Status: 204, Detail: "204 no content", Attempts: []probe.Attempt{good}}
		if *checks >= badFrom && *checks <= badTo {
			bad := probe.Attempt{Host: "www.gstatic.com", Scheme: "https", Kind: probe.KindDead, Failed: probe.StageDNS, Error: "timeout", DNS: 3 * time.Second, Total: 3 * time.Second}
			second := bad
			second.Host = "detectportal.firefox.com"
			r.L7 = probe.L7Result{Kind: probe.KindDead, URL: "https://www.gstatic.com/generate_204",
				Err: `Get "https://www.gstatic.com/generate_204": context deadline exceeded`, Attempts: []probe.Attempt{bad, second}}
			r.Layers.L7HTTP, r.DurationMS = "dead", 12040
		}
		return r, nil
	}
}

type outageLogs struct{ main, detail, screen, dir string }

// runOutage runs the daemon on a fake clock with the real log files.
func runOutage(t *testing.T, level string, loops, badFrom, badTo int) (logs outageLogs, mock *wifi.MockAdapter, diagnosed int) {
	t.Helper()
	oldLocal := time.Local
	time.Local = time.UTC
	defer func() { time.Local = oldLocal }()

	paths := testPaths(t)
	if err := paths.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(paths.LogDir, "wifisentinel.log")
	mock = wifi.NewMockAdapter()
	mock.StatusValue.SSID = outageSSID
	var screen bytes.Buffer
	synctest.Test(t, func(t *testing.T) {
		logger, closer, err := logx.New(logx.Options{LogPath: base, Level: level, Version: "9.9.9", OS: "linux", Arch: "amd64", Console: true, ConsoleWriter: &screen})
		if err != nil {
			t.Fatal(err)
		}
		checks := 0
		err = RunDaemon(context.Background(), Options{
			Cfg: config.Default(), Paths: paths, Adapter: outageAdapter{mock}, Logger: logger, Device: "wlan0", MaxLoops: loops,
			Probe: dnsOutage(&checks, badFrom, badTo),
			Diagnose: func(context.Context, wifi.LinkStatus) diag.Evidence {
				diagnosed++
				time.Sleep(2500 * time.Millisecond)
				return diag.Evidence{
					Gateway:    diag.Test{Answer: diag.Refused, Took: 3 * time.Millisecond, Server: "192.168.7.1", Detail: "refused"},
					NetworkDNS: diag.Test{Answer: diag.Timeout, Took: 2500 * time.Millisecond, Server: "192.168.7.1", Detail: "timeout"}, DNSSource: "dhcp",
					SystemDNS: diag.Test{Answer: diag.Timeout, Took: 2500 * time.Millisecond, Server: "100.100.100.100", Detail: "timeout"},
					DirectIP:  diag.Test{Answer: diag.OK, Took: 24 * time.Millisecond, Server: "1.1.1.1:443"}, Took: 2500 * time.Millisecond,
				}
			},
		})
		closer.Close()
		if err != nil {
			t.Fatal(err)
		}
	})
	file := func(prefix string) string {
		data, err := os.ReadFile(filepath.Join(paths.LogDir, prefix+"-2000-01-01.log")) // the fake clock starts here
		if err != nil {
			return ""
		}
		return string(data)
	}
	return outageLogs{main: file("wifisentinel"), detail: file("wifisentinel-debug"), screen: screen.String(), dir: paths.LogDir}, mock, diagnosed
}

// The golden file was written by the version before the diagnostic records. The
// main log and the terminal must stay byte for byte the same.
func TestDiagnosticsDoNotChangeMainLogTerminalOrRecovery(t *testing.T) {
	want, err := os.ReadFile("testdata/outage.golden")
	if err != nil {
		t.Fatal(err)
	}
	logs, mock, diagnosed := runOutage(t, "info", 12, 4, 8)
	if got := logs.main + "=====\n" + logs.screen + "=====\n"; got != strings.ReplaceAll(string(want), "\r\n", "\n") {
		t.Errorf("output changed:\n%s", got)
	}
	if got := strings.Join(mock.TakeActions(), ","); got != "disable-power-save,renew-dhcp,connect:Kafe Net,cycle-radio,connect:Kafe Net" {
		t.Errorf("recovery steps = %s", got)
	}
	if diagnosed != 5 {
		t.Errorf("extra tests ran %d times, want once per failed check", diagnosed)
	}
}

func TestDetailedLogExplainsAnOutage(t *testing.T) {
	logs, _, _ := runOutage(t, "info", 12, 4, 8)
	lines := strings.Split(strings.TrimSpace(logs.detail), "\n")
	const id = "incident=20000101-000045"
	first, last := -1, -1
	for i, line := range lines {
		if strings.Contains(line, "incident=") {
			if first < 0 {
				first = i
			}
			last = i
		}
		if strings.Contains(line, "internal/") || !strings.Contains(line, " source=flow/") && !strings.Contains(line, "msg=command") {
			t.Errorf("source wrong: %s", line)
		}
	}
	if first < 0 {
		t.Fatalf("no incident:\n%s", logs.detail)
	}
	for _, line := range lines[first : last+1] {
		if !strings.Contains(line, id) {
			t.Errorf("line of the outage without its id: %s", line)
		}
	}
	incident := strings.Join(lines[first:last+1], "\n")
	if !strings.Contains(lines[first], `msg="incident opened"`) || !strings.Contains(lines[last], `msg="incident closed"`) {
		t.Errorf("the incident is not complete:\n%s", incident)
	}
	for _, want := range []string{
		`msg="internet check"`, "probe_host=www.gstatic.com", "probe_host=detectportal.firefox.com", "failed_stage=dns error=timeout dns_ms=3000",
		"cause=network_dns ", "gateway=refused", "network_dns=no_answer", "network_dns_server=192.168.7.1", "network_dns_source=dhcp",
		"system_dns_server=100.100.100.100", "direct_ip=ok",
		"from=l7_degraded to=recovering", "offline=2->3 l7_recover=0->1", "action=cycle_radio",
		`cmd="nmcli --wait 45 device wifi connect <ssid> ifname <device>" ssid_safe="\"Kafe Net\"" device=wlan0 ms=12 exit=0`,
		`cmd="nmcli -t radio wifi"`, `msg="recovered: internet reachable"`, "duration=1m54s failed_checks=5 causes=[network_dns]",
	} {
		if !strings.Contains(incident, want) {
			t.Errorf("missing %s", want)
		}
	}
	// The same quiet command is written once per incident, not on every check.
	if n := strings.Count(incident, `cmd="nmcli -t radio wifi"`); n != 1 {
		t.Errorf("a quiet command was written %d times", n)
	}
	for _, level := range []string{logx.LevelStandard, logx.LevelStrict} {
		out := filepath.Join(t.TempDir(), "bundle.log")
		if _, err := logx.Export(logx.ExportOptions{LogPath: filepath.Join(logs.dir, "wifisentinel.log"), Level: level, OutputPath: out, Yes: true, Out: &bytes.Buffer{}}); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		private := []string{"Kafe", "192.168.7", "100.100.100", "1.1.1.1", "gstatic", "firefox", "00:11:22:33"}
		if level == logx.LevelStrict {
			private = append(private, "wlan0")
		}
		for _, p := range private {
			if strings.Contains(string(data), p) {
				t.Errorf("%s export leaked %q", level, p)
			}
		}
		if !strings.Contains(string(data), "cause=network_dns ") {
			t.Errorf("%s export lost the cause", level)
		}
	}
}

// Quiet checks: one line each, no extra tests, at most 220 bytes more.
func TestHealthyChecksStayCheap(t *testing.T) {
	const loops = 50
	logs, _, diagnosed := runOutage(t, "info", loops, 0, 0)
	if diagnosed != 0 {
		t.Errorf("extra tests ran %d times on a working network", diagnosed)
	}
	lines := strings.Split(strings.TrimSpace(logs.detail), "\n")
	if len(lines) > loops+7 { // the start writes a few more
		t.Errorf("%d lines for %d checks", len(lines), loops)
	}
	const before = 159 // bytes of the same record without the stages
	if last := lines[len(lines)-1]; len(last)+1 > before+220 || !strings.Contains(last, "first_byte_ms=22 commands=4") {
		t.Errorf("%d bytes: %s", len(last)+1, last)
	}
}

// With log_level debug the main file is the detailed one.
func TestDebugLevelWritesOneDetailedFile(t *testing.T) {
	logs, _, _ := runOutage(t, "debug", 6, 4, 8)
	if logs.detail != "" || !strings.Contains(logs.main, "cause=network_dns ") || !strings.Contains(logs.main, "source=flow/") {
		t.Errorf("main:\n%s\ndetail:\n%s", logs.main, logs.detail)
	}
	if strings.Contains(logs.screen, "cause") || strings.Contains(logs.screen, "Command") || strings.Contains(logs.screen, "Decision") {
		t.Errorf("diagnostics on the terminal:\n%s", logs.screen)
	}
}

// Nothing is measured when nobody records it.
func TestNoExtraTestsWithoutADetailedLog(t *testing.T) {
	checks, diagnosed := 0, 0
	synctest.Test(t, func(t *testing.T) {
		err := RunDaemon(context.Background(), Options{
			Cfg: config.Default(), Paths: testPaths(t), Adapter: wifi.NewMockAdapter(), Logger: logx.Discard(), Device: "wlan0", MaxLoops: 4,
			Probe:    dnsOutage(&checks, 2, 4),
			Diagnose: func(context.Context, wifi.LinkStatus) diag.Evidence { diagnosed++; return diag.Evidence{} },
		})
		if err != nil {
			t.Fatal(err)
		}
	})
	if checks != 4 || diagnosed != 0 {
		t.Fatalf("checks %d, extra tests %d", checks, diagnosed)
	}
}

// A lost link has a cause too, and there is nothing to test.
func TestLostLinkIsExplained(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: logx.LevelDetail}))
	mock := wifi.NewMockAdapter()
	mock.SetStatus(wifi.LinkStatus{Device: "wlan0"})
	mock.Visible = []string{}
	synctest.Test(t, func(t *testing.T) {
		if err := RunDaemon(context.Background(), Options{Cfg: config.Default(), Paths: testPaths(t), Adapter: mock, Logger: log, Device: "wlan0", MaxLoops: 2,
			Diagnose: func(context.Context, wifi.LinkStatus) diag.Evidence {
				t.Error("tested without a link")
				return diag.Evidence{}
			}}); err != nil {
			t.Fatal(err)
		}
	})
	if n := strings.Count(buf.String(), "cause=no_link"); n != 2 {
		t.Fatalf("got %d causes:\n%s", n, buf.String())
	}
}
