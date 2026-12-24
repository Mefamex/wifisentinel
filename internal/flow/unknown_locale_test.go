package flow

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

func TestDaemonUnknownLocaleNoRecoveryAndWarnsOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		mock := wifi.NewMockAdapter()
		mock.SetStatus(wifi.LinkStatus{
			Device:  "Wi-Fi",
			RadioOn: true,
			L2Link:  wifi.L2LinkUnknownLocale,
		})
		mock.Profiles = []wifi.SavedProfile{
			{Name: "HomeNet", SSID: "HomeNet", Autoconnect: true},
			{Name: "BackupNet", SSID: "BackupNet", Autoconnect: true},
		}
		mock.Visible = []string{"HomeNet", "BackupNet"}

		cfg := config.Default()
		cfg.SSID = "HomeNet"
		cfg.FailoverEnabled = true
		cfg.IntervalSec = 5

		paths := testPaths(t)
		if err := paths.EnsureDirs(); err != nil {
			t.Fatal(err)
		}

		var buf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))

		// Run 12 cycles (12 minutes of simulated time, exceeding repeatLogEvery=10m)
		// to verify zero recovery actions and strictly one WARN log.
		err := RunDaemon(context.Background(), Options{
			Cfg:      cfg,
			Paths:    paths,
			Adapter:  mock,
			Logger:   logger,
			Device:   "Wi-Fi",
			MaxLoops: 12,
		})
		if err != nil {
			t.Fatalf("RunDaemon() error = %v", err)
		}

		for _, call := range mock.TakeActions() {
			if call == "disable-power-save" {
				continue
			}
			t.Fatalf("unexpected recovery action %q during unknown_locale", call)
		}

		warnCount := 0
		for _, line := range strings.Split(buf.String(), "\n") {
			if strings.Contains(line, "level=WARN") && strings.Contains(line, "unrecognized system locale") {
				warnCount++
			}
		}
		if warnCount != 1 {
			t.Fatalf("unknown_locale WARN count = %d, want 1\nlogs:\n%s", warnCount, buf.String())
		}
	})
}
