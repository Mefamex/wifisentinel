package logx

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mefamex/wifisentinel/internal/i18n"
)

func TestExportStandardStrictAndCancel(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "wifisentinel.log")
	sampleHomePath := strings.Join([]string{"", "home", "alice", "secret"}, "/")
	content := "2026-12-12T10:00:00Z INFO connected ssid=\"MyHomeWiFi\" mac=aa:bb:cc:dd:ee:ff ip=192.168.1.42 path=" + sampleHomePath + "\n" +
		"\x1b[31m2026-12-12T10:01:00Z WARN token=abc1234567890\x1b[0m\n"
	if err := os.WriteFile(logPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	// Interactive cancel returns ErrCancelled.
	var preview bytes.Buffer
	_, err := Export(ExportOptions{
		LogPath:    logPath,
		Level:      "standard",
		OutputPath: filepath.Join(dir, "cancelled.txt"),
		Yes:        false,
		In:         strings.NewReader("n\n"),
		Out:        &preview,
		Version:    "0.1.2",
	})
	if err != ErrCancelled {
		t.Fatalf("cancel Export = %v, want ErrCancelled", err)
	}

	// Standard export with --yes redacts secrets/MAC/IP/paths.
	outStd := filepath.Join(dir, "bundle-std.txt")
	written, err := Export(ExportOptions{
		LogPath:    logPath,
		Level:      "standard",
		OutputPath: outStd,
		Yes:        true,
		Out:        &bytes.Buffer{},
		Version:    "0.1.2",
		OS:         "windows",
		Arch:       "amd64",
	})
	if err != nil {
		t.Fatalf("Export standard: %v", err)
	}
	if written != outStd {
		t.Fatalf("written = %q, want %q", written, outStd)
	}
	raw, err := os.ReadFile(outStd)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, leaked := range []string{"aa:bb:cc:dd:ee:ff", "192.168.1.42", "abc1234567890", "\x1b[31m"} {
		if strings.Contains(text, leaked) {
			t.Errorf("standard export leaked %q", leaked)
		}
	}

	// Strict export also works.
	outStrict := filepath.Join(dir, "bundle-strict.txt")
	if _, err := Export(ExportOptions{
		LogPath:    logPath,
		Level:      "strict",
		OutputPath: outStrict,
		Yes:        true,
		Out:        &bytes.Buffer{},
		Version:    "0.1.2",
	}); err != nil {
		t.Fatalf("Export strict: %v", err)
	}
}

func TestHelpersParseLevelDiscardStripANSIHumanBytes(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want LogLevel
		ok   bool
	}{
		{"debug", LevelDebug, true},
		{"INFO", LevelInfo, true},
		{"warn", LevelWarn, true},
		{"error", LevelError, true},
		{"invalid", LevelInfo, false},
	} {
		got, err := ParseLevel(tc.in)
		if (err == nil) != tc.ok {
			t.Errorf("ParseLevel(%q) err=%v, want ok=%v", tc.in, err, tc.ok)
		}
		if tc.ok && got != tc.want {
			t.Errorf("ParseLevel(%q) = %v, want %v", tc.in, got, tc.want)
		}
		_ = got.String()
	}

	// Discard logger must not panic.
	Discard().Info("ignored", "ssid", SSID("Net"))

	if got := StripANSI("\x1b[32mhello\x1b[0m"); got != "hello" {
		t.Fatalf("StripANSI = %q, want hello", got)
	}
	if got := HumanBytes(500); got != "500 B" {
		t.Fatalf("HumanBytes(500) = %q", got)
	}
	if got := HumanBytes(2048); !strings.Contains(got, "KB") && !strings.Contains(got, "KiB") {
		t.Fatalf("HumanBytes(2048) = %q", got)
	}

	// SSID implements slog.LogValuer.
	var lv slog.LogValuer = SSID("MyNet")
	if lv.LogValue().String() == "" {
		t.Fatal("SafeSSIDValue.LogValue empty")
	}
}

func TestExportTurkishPreviewPromptAndEnglishBundle(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "wifisentinel.log")
	content := "2026-12-24T10:00:00Z INFO connected ssid=\"EvWiFi\" ip=192.168.1.10\n"
	if err := os.WriteFile(logPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	// Cancel with "h" in Turkish mode.
	var cancelOut bytes.Buffer
	_, err := Export(ExportOptions{
		LogPath:    logPath,
		Level:      "standard",
		OutputPath: filepath.Join(dir, "cancelled.log"),
		Yes:        false,
		In:         strings.NewReader("h\n"),
		Out:        &cancelOut,
		Version:    "0.6.0",
		Lang:       i18n.LangTR,
	})
	if err != ErrCancelled {
		t.Fatalf("cancel Export = %v, want ErrCancelled", err)
	}
	if !strings.Contains(cancelOut.String(), "Destek paketi önizlemesi") || !strings.Contains(cancelOut.String(), "[e/H]") {
		t.Errorf("Turkish preview/prompt missing expected strings:\n%s", cancelOut.String())
	}

	// Confirm with "e", "evet", and "y" in Turkish mode.
	for _, ans := range []string{"e\n", "EVET\n", "y\n"} {
		outPath := filepath.Join(dir, "bundle-"+strings.TrimSpace(strings.ToLower(ans))+".log")
		var out bytes.Buffer
		written, err := Export(ExportOptions{
			LogPath:    logPath,
			Level:      "standard",
			OutputPath: outPath,
			Yes:        false,
			In:         strings.NewReader(ans),
			Out:        &out,
			Version:    "0.6.0",
			OS:         "linux",
			Arch:       "amd64",
			Lang:       i18n.LangTR,
		})
		if err != nil {
			t.Fatalf("Export(ans=%q): %v", ans, err)
		}
		if written != outPath {
			t.Fatalf("written = %q, want %q", written, outPath)
		}
		if !strings.Contains(out.String(), "Yazıldı: "+outPath) {
			t.Errorf("terminal output missing Turkish wrote line:\n%s", out.String())
		}

		// Exported bundle file header must stay 100% English.
		raw, err := os.ReadFile(outPath)
		if err != nil {
			t.Fatal(err)
		}
		bundle := string(raw)
		for _, wantEN := range []string{
			"# WiFi Sentinel support bundle",
			"# redaction: standard",
			"# standard: SSIDs pseudonymized with a per-export salt",
			"# --- Summary ---",
			"Total lines: 1",
			"Redacted lines: 1",
		} {
			if !strings.Contains(bundle, wantEN) {
				t.Errorf("exported bundle missing English header %q:\n%s", wantEN, bundle)
			}
		}
		for _, forbidTR := range []string{"Destek paketi", "maskelenir", "toplam satır"} {
			if strings.Contains(bundle, forbidTR) {
				t.Errorf("exported bundle leaked Turkish %q:\n%s", forbidTR, bundle)
			}
		}
	}
}
