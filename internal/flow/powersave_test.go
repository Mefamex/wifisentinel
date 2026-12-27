package flow

import (
	"context"
	"testing"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/logx"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

// Power saving is a setting of the computer: untouched unless asked for.
func TestPowerSaveOnlyOnRequest(t *testing.T) {
	t.Parallel()
	for _, ask := range []bool{false, true} {
		cfg := config.Default()
		cfg.SSID = "Home"
		cfg.DisablePowerSave = ask
		paths := testPaths(t)
		if err := paths.EnsureDirs(); err != nil {
			t.Fatal(err)
		}
		a := &lateAdapter{MockAdapter: wifi.NewMockAdapter(), looks: 3}
		if err := RunDaemon(context.Background(), Options{Cfg: cfg, Paths: paths, Adapter: a, Logger: logx.Discard(), Once: true, Device: "wlan0"}); err != nil {
			t.Fatal(err)
		}
		if got := len(a.powerSave) > 0; got != ask {
			t.Errorf("disable_power_save=%t: adapter called=%t", ask, got)
		}
	}
}
