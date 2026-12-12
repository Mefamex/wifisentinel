package logx

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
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

	// RotatingWriter.Path returns configured path.
	p := filepath.Join(t.TempDir(), "app.log")
	rw, err := NewRotatingWriter(p, 1024, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer rw.Close()
	if rw.Path() != p {
		t.Fatalf("Path() = %q, want %q", rw.Path(), p)
	}
}
