package logx

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Mefamex/wifisentinel/internal/i18n"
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

func consoleWithLang(live, single bool, lang string) (*slog.Logger, *ConsoleHandler, *bytes.Buffer) {
	var out bytes.Buffer
	h := NewConsoleHandlerWithOptions(ConsoleOptions{
		Out:    &out,
		Level:  slog.LevelInfo,
		Single: single,
		Lang:   lang,
	})
	h.screen.live = live
	return slog.New(h).With("version", "1.2.3", "os", "linux", "arch", "amd64"), h, &out
}

func TestConsoleLevelTagsFixedWidth(t *testing.T) {
	keys := []string{"logx.tag.info", "logx.tag.ok", "logx.tag.warn", "logx.tag.error", "logx.tag.debug"}
	for _, lang := range []string{i18n.LangEN, i18n.LangTR} {
		cat := i18n.For(lang)
		for _, k := range keys {
			tag := cat.T(k)
			if got := utf8.RuneCountInString(tag); got != 5 {
				t.Errorf("lang=%s key=%s tag=%q rune count = %d, want 5", lang, k, tag, got)
			}
		}
	}
}

func TestConsoleTurkishBannerAndStatusLine(t *testing.T) {
	logDaemon, _, outDaemon := consoleWithLang(false, false, i18n.LangTR)
	logDaemon.Info("wifisentinel started", "state", "init", "interval_sec", 5)
	wantDaemon := "WiFi Sentinel 1.2.3 - her 5 sn kontrol - durdurmak için Ctrl+C\n\n"
	if outDaemon.String() != wantDaemon {
		t.Errorf("daemon banner:\n got %q\nwant %q", outDaemon.String(), wantDaemon)
	}

	logOnce, _, outOnce := consoleWithLang(false, true, i18n.LangTR)
	logOnce.Info("wifisentinel started", "state", "init", "interval_sec", 5)
	wantOnce := "WiFi Sentinel 1.2.3 - tek kontrol\n\n"
	if outOnce.String() != wantOnce {
		t.Errorf("once banner:\n got %q\nwant %q", outOnce.String(), wantOnce)
	}

	logLive, _, outLive := consoleWithLang(true, false, i18n.LangTR)
	logLive.Debug("internet reachable", "state", "healthy", "network", SafeSSID("EvWiFi"), "rssi_dbm", -52)
	gotLive := outLive.String()
	if !strings.Contains(gotLive, "● Çevrimiçi  EvWiFi  -52 dBm  son kontrol ") {
		t.Errorf("live status line = %q, want Turkish Online status", gotLive)
	}
}

func TestConsoleTurkishEvents(t *testing.T) {
	home := SafeSSID("Kafeçi Ev")
	for _, c := range []struct {
		name string
		log  func(*slog.Logger)
		want string // after "HH:MM:SS  " (10 bytes)
	}{
		{"network", func(l *slog.Logger) {
			l.Info("network in use", "network", home, "previous_network", SafeSSID("Eski"))
		}, "BİLGİ  Kullanılan ağ: Kafeçi Ev (önceki: Eski)"},
		{"failed check counter", func(l *slog.Logger) {
			l.Warn("internet check failed (2/3)", "state", "l7_degraded", "network", home, "l2", "ok", "l3", "ok", "l7", "dead",
				"l7_detail", `Get "https://example.com": context deadline exceeded`, "rssi_dbm", -66)
		}, "UYARI  İnternet kontrolü başarısız (2/3)  Kafeçi Ev, -66 dBm, zaman aşımı"},
		{"recovery attempt counter", func(l *slog.Logger) {
			l.Warn("internet recovery attempt 1/4", "state", "recovering", "network", home, "reason", "cheap DHCP renewal")
		}, "UYARI  İnternet kurtarma denemesi 1/4  Kafeçi Ev, hızlı DHCP yenileme"},
		{"dns_only", func(l *slog.Logger) {
			l.Warn("DNS/VPN failure; Wi-Fi is working, skipping recovery", "state", "l7_degraded", "network", home, "l7", "dns_only", "l7_detail", "lookup a on 100.100.100.100:53: i/o timeout")
		}, "UYARI  DNS/VPN hatası; Wi-Fi çalışıyor, kurtarma atlanıyor  Kafeçi Ev, DNS: zaman aşımı"},
		{"unknown_locale", func(l *slog.Logger) {
			l.Warn("cannot parse Wi-Fi status: unrecognized system locale; skipping recovery", "state", "init")
		}, "UYARI  Wi-Fi durumu okunamıyor: tanınmayan sistem dili; kurtarma atlanıyor"},
		{"portal", func(l *slog.Logger) {
			l.Info("captive portal detected; waiting for login", "state", "portal_grace", "network", SafeSSID("OtelWiFi"))
		}, "BİLGİ  Giriş sayfası algılandı; oturum açılması bekleniyor  OtelWiFi"},
		{"failover", func(l *slog.Logger) {
			l.Warn("failing over to backup network", "state", "failover", "reason", "target network unavailable")
		}, "UYARI  Yedek ağa geçiliyor  hedef ağ kullanılamıyor"},
		{"failback", func(l *slog.Logger) {
			l.Info("returning to preferred network", "state", "recovering", "reason", "failback to preferred network")
		}, "BİLGİ  Tercih edilen ağa dönülüyor  tercih edilen ağa geri dönüş"},
		{"recovered", func(l *slog.Logger) {
			l.Info("recovered: internet reachable", "state", "healthy", "network", home, "rssi_dbm", -61, "offline_for", "42s")
		}, "TAMAM  42s sonra internet geri geldi  Kafeçi Ev, -61 dBm"},
		{"action failed", func(l *slog.Logger) {
			l.Warn("recovery action failed", "kind", "cycle_radio", "reason", "radio cycle", "took", "3s", "err", errors.New("no permission"))
		}, "UYARI  Adım başarısız: Wi-Fi'yi kapatıp aç (3s)  no permission"},
		{"update available", func(l *slog.Logger) {
			l.Info("update available", "current", "v0.5.0", "latest", "v0.6.0", "url", "https://example.com")
		}, "BİLGİ  Güncelleme mevcut: v0.6.0 (mevcut sürüm: v0.5.0)  https://example.com"},
		{"exhausted error", func(l *slog.Logger) {
			l.Error("recovery exhausted; slow retry scheduled", "state", "l7_exhausted")
		}, "HATA   Kurtarma denemeleri tükendi; yavaş yeniden deneme planlandı"},
		{"stopped", func(l *slog.Logger) {
			l.Info("stopped by signal")
		}, "BİLGİ  Durduruldu"},
	} {
		log, _, out := consoleWithLang(false, false, i18n.LangTR)
		c.log(log)
		got := strings.TrimSuffix(out.String(), "\n")
		if len(got) < 10 || got[10:] != c.want {
			t.Errorf("%s:\n got %q\nwant time + %q", c.name, got, c.want)
		}
	}
}

func TestConsoleTurkishKeepsFileLogsEnglish(t *testing.T) {
	var out bytes.Buffer
	path := t.TempDir() + "/ws.log"
	log, closer, err := New(Options{
		LogPath:       path,
		Level:         "info",
		Version:       "0.6.0",
		OS:            "linux",
		Arch:          "amd64",
		Console:       true,
		ConsoleWriter: &out,
		Lang:          i18n.LangTR,
	})
	if err != nil {
		t.Fatal(err)
	}
	log.Info("network in use", "network", SafeSSID("EvWiFi"))
	log.Warn("internet check failed (1/3)", "state", "l7_degraded", "l7", "dead", "l7_detail", "context deadline exceeded")
	log.Info("recovered: internet reachable", "state", "healthy", "offline_for", "12s")
	if err := closer.Close(); err != nil {
		t.Fatal(err)
	}

	// Terminal output must be Turkish.
	screen := out.String()
	for _, want := range []string{
		"Kullanılan ağ: EvWiFi",
		"İnternet kontrolü başarısız (1/3)",
		"12s sonra internet geri geldi",
	} {
		if !strings.Contains(screen, want) {
			t.Errorf("console output missing Turkish %q:\n%s", want, screen)
		}
	}

	// File logs (both main and detail) must remain 100% English.
	for _, stream := range []Stream{StreamMain, StreamDetail} {
		lines, err := Tail(path, stream, 20)
		if err != nil {
			t.Fatalf("Tail(%v): %v", stream, err)
		}
		joined := strings.Join(lines, "\n")
		for _, wantEN := range []string{
			`msg="network in use"`,
			`msg="internet check failed (1/3)"`,
			`msg="recovered: internet reachable"`,
		} {
			if !strings.Contains(joined, wantEN) {
				t.Errorf("stream %v missing English %q:\n%s", stream, wantEN, joined)
			}
		}
		for _, forbidTR := range []string{"Kullanılan ağ", "İnternet kontrolü", "geri geldi"} {
			if strings.Contains(joined, forbidTR) {
				t.Errorf("stream %v leaked Turkish %q:\n%s", stream, forbidTR, joined)
			}
		}
	}
}
