package state

import (
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/probe"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

func TestUnknownLocaleSkipsRecovery(t *testing.T) {
	cfg := config.Default()
	cfg.SSID = "HomeNet"
	cfg.FailoverEnabled = true
	m := New(cfg)

	start := time.Date(2026, 12, 24, 4, 0, 0, 0, time.UTC)
	for i := range 10 {
		d := m.Observe(Observation{
			At: start.Add(time.Duration(i) * time.Minute),
			Link: wifi.LinkStatus{
				Device:  "Wi-Fi",
				RadioOn: true,
				L2Link:  wifi.L2LinkUnknownLocale,
			},
			L2OK:      false,
			L3OK:      false,
			L7:        probe.KindSkipped,
			Candidate: &wifi.SavedProfile{SSID: "BackupNet", Autoconnect: true},
			Visible:   []string{"HomeNet", "BackupNet"},
		})
		if len(d.Actions) != 0 {
			t.Fatalf("poll %d emitted actions %+v on unknown_locale, want zero", i, d.Actions)
		}
		if d.Level != "warn" {
			t.Fatalf("poll %d level = %q, want warn", i, d.Level)
		}
	}
}
