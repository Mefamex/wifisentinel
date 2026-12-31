package flow

import (
	"context"
	"testing"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/lockfile"
	"github.com/Mefamex/wifisentinel/internal/logx"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

type deviceSpy struct {
	wifi.Adapter
	onDetect func()
}

func (s deviceSpy) DetectDevice(ctx context.Context) (string, error) {
	s.onDetect()
	return s.Adapter.DetectDevice(ctx)
}

// `stop` must find a program that is still asking the system about its
// adapter; that takes seconds on Windows.
func TestDaemonTakesItsLockBeforeAskingAboutTheAdapter(t *testing.T) {
	mock := wifi.NewMockAdapter()
	paths := testPaths(t)
	_ = paths.EnsureDirs()
	cfg := config.Default()
	cfg.IntervalSec = 1
	cfg.UpdateCheckEnabled = false

	held, asked := false, false
	spy := deviceSpy{Adapter: mock, onDetect: func() {
		if !asked {
			asked, held = true, lockfile.IsLocked(paths.LockFile)
		}
	}}
	if err := RunDaemon(context.Background(), Options{Cfg: cfg, Paths: paths, Adapter: spy, Logger: logx.Discard(), MaxLoops: 1}); err != nil {
		t.Fatal(err)
	}
	if !asked || !held {
		t.Fatalf("adapter asked = %v, lock held then = %v", asked, held)
	}
}
