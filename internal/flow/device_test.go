package flow

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/logx"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

// lateAdapter has no Wi-Fi device until the third look, like a USB adapter or
// a driver that loads after the program started.
type lateAdapter struct {
	*wifi.MockAdapter
	looks     int
	connected []string
	powerSave []string
}

func (a *lateAdapter) DetectDevice(context.Context) (string, error) {
	if a.looks++; a.looks < 3 {
		return "", wifi.ErrNoDevice
	}
	return "wlan0", nil
}

func (a *lateAdapter) Status(_ context.Context, device string) (wifi.LinkStatus, error) {
	if device == "" {
		return wifi.LinkStatus{}, wifi.ErrNoDevice
	}
	return wifi.LinkStatus{Device: device}, nil
}

func (a *lateAdapter) Connect(_ context.Context, device, _ string, _ time.Duration) error {
	a.connected = append(a.connected, device)
	return nil
}

func (a *lateAdapter) DisablePowerSave(_ context.Context, device, _ string) error {
	a.powerSave = append(a.powerSave, device)
	return nil
}

func TestDeviceThatAppearsLaterIsUsed(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.SSID = "Home"
	cfg.IntervalSec = 1
	cfg.DisablePowerSave = true
	paths := testPaths(t)
	if err := paths.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	a := &lateAdapter{MockAdapter: wifi.NewMockAdapter()}
	// No device for one cycle, then link grace (10 s), then the first connect.
	err := RunDaemon(context.Background(), Options{Cfg: cfg, Paths: paths, Adapter: a, Logger: logx.Discard(), MaxLoops: 12})
	if err != nil {
		t.Fatal(err)
	}
	if len(a.connected) == 0 || slices.Contains(a.connected, "") {
		t.Fatalf("connect used devices %q, want wlan0", a.connected)
	}
	if !slices.Equal(a.powerSave, []string{"wlan0"}) {
		t.Fatalf("power save set on %q, want wlan0 once", a.powerSave)
	}
}
