package flow

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/contract"
	"github.com/Mefamex/wifisentinel/internal/probe"
	"github.com/Mefamex/wifisentinel/internal/state"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

func TestSleptFor(t *testing.T) {
	start := time.Now()
	for _, c := range []struct{ passed, planned, want time.Duration }{
		{15 * time.Second, 15 * time.Second, 0},
		{18 * time.Second, 15 * time.Second, 0}, // a busy computer, not sleep
		{2 * time.Hour, 15 * time.Second, 2*time.Hour - 15*time.Second},
		{-time.Hour, 15 * time.Second, 0}, // clock set back
	} {
		if got := sleptFor(start, start.Add(c.passed), c.planned); got != c.want {
			t.Errorf("passed %s: slept %s, want %s", c.passed, got, c.want)
		}
	}
}

// "portal login still required" must only appear when a login page was seen.
func TestPortalReminderNeedsALoginPage(t *testing.T) {
	for kind, want := range map[probe.Kind]bool{probe.KindPortal: true, probe.KindDead: false} {
		paths := testPaths(t)
		m := state.New(config.Default())
		s := m.Snapshot(time.Now())
		s.State, s.LastSSID = state.PortalBlocked, "TestNet"
		s.PortalNetworks = map[string]time.Time{"TestNet": time.Now()}
		if err := state.SavePersisted(MachineStateFile(paths), s); err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		err := RunDaemon(context.Background(), Options{Cfg: config.Default(), Paths: paths, Adapter: wifi.NewMockAdapter(), Logger: infoLogger(&buf), Device: "wlan0", MaxLoops: 1,
			Probe: func(context.Context, wifi.Adapter, string, config.Config) (probe.Result, error) {
				return probe.Result{L7: probe.L7Result{Kind: kind}}, nil
			}})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(buf.String(), "portal login still required"); got != want {
			t.Errorf("%s: reminder = %v, want %v\n%s", kind, got, want, buf.String())
		}
	}
}

func TestSnapshotShowsWhenTheLastRecoveryRan(t *testing.T) {
	cfg := config.Default()
	m := state.New(cfg)
	if s := BuildSnapshot(cfg, m, time.Now(), wifi.LinkStatus{}, state.Observation{}, state.Decision{}, contract.Layers{}, true, ""); s.Details.LastRecoveryAt != "" {
		t.Fatalf("no recovery yet, got %q", s.Details.LastRecoveryAt)
	}
	at := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	m.Restore(state.PersistedState{State: state.Healthy, LastRecovery: "connect", LastRecoveryAt: at})
	if s := BuildSnapshot(cfg, m, time.Now(), wifi.LinkStatus{}, state.Observation{}, state.Decision{}, contract.Layers{}, true, ""); s.Details.LastRecoveryAt != at.Format(time.RFC3339) {
		t.Fatalf("got %q", s.Details.LastRecoveryAt)
	}
}
