//go:build wifisentinel_testupdate

package cli

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/contract"
	"github.com/Mefamex/wifisentinel/internal/probe"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

func testOverrideAdapter(a wifi.Adapter) wifi.Adapter {
	if os.Getenv("WIFISENTINEL_TEST_MOCK_ADAPTER") != "1" {
		return a
	}
	return wifi.NewMockAdapter()
}

func testOverrideProbe() func(context.Context, wifi.Adapter, string, config.Config) (probe.Result, error) {
	if os.Getenv("WIFISENTINEL_TEST_MOCK_ADAPTER") != "1" {
		return nil
	}
	return func(_ context.Context, _ wifi.Adapter, device string, _ config.Config) (probe.Result, error) {
		return probe.Result{
			Link: wifi.LinkStatus{
				Device:      device,
				SSID:        "TestNet",
				BSSID:       "00:11:22:33:44:55",
				RSSIDBM:     -55,
				IPv4:        "192.0.2.10",
				Gateway:     "192.0.2.1",
				InterfaceUp: true,
				RadioOn:     true,
				Connected:   true,
			},
			Layers: contract.Layers{
				L2Link: "ok",
				L3IP:   "ok",
				L7DNS:  "ok",
				L7HTTP: "ok",
			},
			L7: probe.L7Result{
				Kind: probe.KindOK,
				URL:  "http://test.invalid/generate_204",
			},
			DurationMS: 1,
		}, nil
	}
}

func testOverrideHealthWindow() time.Duration {
	if ms, err := strconv.Atoi(strings.TrimSpace(os.Getenv("WIFISENTINEL_TEST_HEALTH_MS"))); err == nil && ms > 0 {
		return time.Duration(ms) * time.Millisecond
	}
	return 0
}

func testOverrideSoakDuration() time.Duration {
	if ms, err := strconv.Atoi(strings.TrimSpace(os.Getenv("WIFISENTINEL_TEST_SOAK_MS"))); err == nil && ms > 0 {
		return time.Duration(ms) * time.Millisecond
	}
	return 0
}

func testAllowNonOfficial() bool {
	return os.Getenv("WIFISENTINEL_TEST_ALLOW_NON_OFFICIAL") == "1"
}

func testMaybeCrashOnRun(ver string) {
	if crashVer := strings.TrimSpace(os.Getenv("WIFISENTINEL_TEST_CRASH_VER")); crashVer != "" && crashVer == ver {
		os.Exit(1)
	}
}

func testSignalReady(ver string) {
	if p := strings.TrimSpace(os.Getenv("WIFISENTINEL_TEST_READY_LOG")); p != "" {
		f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err == nil {
			fmt.Fprintf(f, "running:%s\n", ver)
			_ = f.Close()
		}
	}
}
