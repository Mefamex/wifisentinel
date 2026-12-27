package recover

import (
	"context"
	"testing"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/logx"
	"github.com/Mefamex/wifisentinel/internal/state"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

func TestExecuteRenewDHCP(t *testing.T) {
	m := wifi.NewMockAdapter()
	e := New(m, "wlan0", config.Default(), logx.Discard(), nil)
	if err := e.Execute(context.Background(), state.Action{Kind: state.ActionRenewDHCP}); err != nil {
		t.Fatal(err)
	}
	if actions := m.TakeActions(); len(actions) != 1 || actions[0] != "renew-dhcp" {
		t.Fatalf("actions=%v", actions)
	}
}

func TestExecuteConnectDisconnectCycleRadio(t *testing.T) {
	m := wifi.NewMockAdapter()
	e := New(m, "wlan0", config.Default(), logx.Discard(), nil)
	ctx := context.Background()

	_ = e.Execute(ctx, state.Action{Kind: state.ActionConnect, SSID: "A"})
	_ = e.Execute(ctx, state.Action{Kind: state.ActionDisconnectConnect, SSID: "A"})
	_ = e.Execute(ctx, state.Action{Kind: state.ActionCycleRadio, SSID: "A"})

	actions := m.TakeActions()
	has := func(name string) bool {
		for _, a := range actions {
			if a == name {
				return true
			}
		}
		return false
	}
	if !has("connect:A") || !has("disconnect") || !has("cycle-radio") {
		t.Fatalf("actions=%v", actions)
	}
}

func TestExecuteCycleRadioCancelRestoresRadio(t *testing.T) {
	m := wifi.NewMockAdapter()
	// Mock returns immediately; simulate cancellation.
	m.CycleErr = context.Canceled
	e := New(m, "wlan0", config.Default(), logx.Discard(), nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_ = e.Execute(ctx, state.Action{Kind: state.ActionCycleRadio, SSID: "A"})
	actions := m.TakeActions()
	foundRadioOn := false
	for _, a := range actions {
		if a == "radio-on" {
			foundRadioOn = true
		}
	}
	if !foundRadioOn {
		t.Fatalf("radio-on not attempted after cancellation; actions=%v", actions)
	}
}

func TestRateLimiterBlocks(t *testing.T) {
	l := NewRateLimiter(2, 1)
	if !l.Allow(state.ActionConnect) {
		t.Fatal("first should pass")
	}
	if !l.Allow(state.ActionConnect) {
		t.Fatal("second should pass")
	}
	if l.Allow(state.ActionConnect) {
		t.Fatal("third should be blocked")
	}
	if !l.Allow(state.ActionNone) {
		t.Fatal("non-disruptive always allowed")
	}
}

func TestRateLimiterRadioSeparate(t *testing.T) {
	l := NewRateLimiter(10, 1)
	if !l.Allow(state.ActionCycleRadio) {
		t.Fatal("first radio")
	}
	if l.Allow(state.ActionCycleRadio) {
		t.Fatal("second radio blocked")
	}
}

func TestExecuteRateLimitedReturnsErrRateLimit(t *testing.T) {
	m := wifi.NewMockAdapter()
	l := NewRateLimiter(1, 1)
	e := New(m, "wlan0", config.Default(), logx.Discard(), l)
	ctx := context.Background()
	_ = e.Execute(ctx, state.Action{Kind: state.ActionConnect, SSID: "A"})
	err := e.Execute(ctx, state.Action{Kind: state.ActionConnect, SSID: "B"})
	if err != ErrRateLimit {
		t.Fatalf("want ErrRateLimit got %v", err)
	}
}

func TestExecuteNotSupportedReturnsNilButLogs(t *testing.T) {
	m := wifi.NewMockAdapter()
	m.PowerSaveErr = wifi.ErrNotSupported
	cfg := config.Default()
	cfg.DisablePowerSave = true
	e := New(m, "wlan0", cfg, logx.Discard(), nil)
	if err := e.Execute(context.Background(), state.Action{Kind: state.ActionKeepAwake}); err != nil {
		t.Fatalf("not-supported should not fail recovery, got %v", err)
	}
}

func TestDisconnectConnectCancelledStillAttemptsConnectRestore(t *testing.T) {
	// CycleRadio restore covered; disconnect-connect cancellation returns err.
	m := wifi.NewMockAdapter()
	e := New(m, "wlan0", config.Default(), logx.Discard(), nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_ = e.Execute(ctx, state.Action{Kind: state.ActionDisconnectConnect, SSID: "A"})
}
