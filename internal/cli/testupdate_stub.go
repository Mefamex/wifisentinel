//go:build !wifisentinel_testupdate

package cli

import (
	"context"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/probe"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

func testOverrideAdapter(a wifi.Adapter) wifi.Adapter { return a }

func testOverrideProbe() func(context.Context, wifi.Adapter, string, config.Config) (probe.Result, error) {
	return nil
}

func testOverrideHealthWindow() time.Duration { return 0 }
func testOverrideSoakDuration() time.Duration { return 0 }
func testAllowNonOfficial() bool              { return false }
func testMaybeCrashOnRun(_ string)            {}
func testSignalReady(_ string)                {}
