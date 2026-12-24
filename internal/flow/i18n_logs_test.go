package flow

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/contract"
	"github.com/Mefamex/wifisentinel/internal/i18n"
	"github.com/Mefamex/wifisentinel/internal/logx"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

// TestTurkishConsoleKeepsDiskLogsEnglish runs the real daemon loop with
// language: tr and a simulated outage + recovery on MockAdapter, verifying
// that terminal output is Turkish while on-disk main and debug logs remain
// strictly English.
func TestTurkishConsoleKeepsDiskLogsEnglish(t *testing.T) {
	dir := t.TempDir()
	paths := contract.Paths{
		App:        contract.App,
		Version:    "0.6.0",
		OS:         "linux",
		Arch:       "amd64",
		ConfigFile: filepath.Join(dir, "config.yaml"),
		LogDir:     filepath.Join(dir, "logs"),
		StateDir:   filepath.Join(dir, "state"),
		LockFile:   filepath.Join(dir, "wifisentinel.lock"),
	}
	if err := paths.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}

	cfg := config.Default()
	cfg.SSID = "HomeWiFi"
	cfg.Language = i18n.LangTR
	cfg.IntervalSec = 1
	cfg.OfflineLimit = 1
	cfg.MaxRetries = 2
	cfg.UpdateCheckEnabled = false

	var console bytes.Buffer
	logPath := cfg.LogFilePath(paths.LogDir)
	logger, closer, err := logx.New(logx.Options{
		LogPath:       logPath,
		Limits:        logx.Limits{FileBytes: cfg.LogMaxBytes, TotalBytes: cfg.LogMaxTotalBytes, Files: cfg.LogMaxFiles},
		Level:         "info",
		Version:       "0.6.0",
		OS:            "linux",
		Arch:          "amd64",
		Console:       true,
		ConsoleWriter: &console,
		SingleCheck:   true,
		Lang:          i18n.LangTR,
	})
	if err != nil {
		t.Fatalf("logx.New: %v", err)
	}

	// Simulate an outage: disconnected from target SSID; Connect succeeds.
	mock := &wifi.MockAdapter{
		StatusValue: wifi.LinkStatus{
			Device:    "wlan0",
			RadioOn:   true,
			Connected: false,
		},
		Profiles: []wifi.SavedProfile{
			{SSID: "HomeWiFi", Autoconnect: true, Priority: 10},
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := RunDaemon(ctx, Options{
		Cfg:     cfg,
		Paths:   paths,
		Adapter: mock,
		Logger:  logger,
		Device:  "wlan0",
		Once:    true,
	}); err != nil {
		t.Fatalf("RunDaemon: %v", err)
	}
	if err := closer.Close(); err != nil {
		t.Fatalf("closer.Close: %v", err)
	}

	// 1. Console output must be Turkish.
	term := console.String()
	for _, want := range []string{"tek kontrol", "UYARI", "Yeniden bağlanılıyor", "Adım tamamlandı: bağlan"} {
		if !strings.Contains(term, want) {
			t.Errorf("Turkish console missing %q:\n%s", want, term)
		}
	}

	// 2. On-disk main and debug log files must be 100% English.
	entries, err := os.ReadDir(paths.LogDir)
	if err != nil {
		t.Fatalf("ReadDir logs: %v", err)
	}
	if len(entries) < 2 {
		t.Fatalf("expected main + debug log files, got %d", len(entries))
	}

	var mainLog, allLogs strings.Builder
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(paths.LogDir, e.Name()))
		if err != nil {
			t.Fatalf("ReadFile %s: %v", e.Name(), err)
		}
		allLogs.Write(data)
		if !strings.Contains(e.Name(), "-debug-") {
			mainLog.Write(data)
		}
	}

	for _, wantEN := range []string{
		"wifisentinel started",
		"connecting to target network",
		"recovery action done",
	} {
		if !strings.Contains(mainLog.String(), wantEN) {
			t.Errorf("disk main log missing English message %q:\n%s", wantEN, mainLog.String())
		}
	}

	turkishForbidden := []string{
		"BİLGİ", "UYARI", "TAMAM", "HATA ", "AYIKL",
		"tek kontrol", "Yeniden bağlanılıyor", "Adım tamamlandı",
		"İnternet", "Durduruldu", "Giriş sayfası", "bağlan",
	}
	combined := allLogs.String()
	for _, bad := range turkishForbidden {
		if strings.Contains(combined, bad) {
			t.Errorf("disk log leaked Turkish %q:\n%s", bad, combined)
		}
	}
}
