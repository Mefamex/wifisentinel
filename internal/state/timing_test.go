package state

import (
	"reflect"
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/probe"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

const poll = 15 * time.Second

func lostObs(at time.Time) Observation { return Observation{At: at} }

// The user (or the OS after sleep) is often switching networks at the moment
// the link disappears. Acting at once cancels that switch.
func TestLostLinkWaitsBeforeReconnecting(t *testing.T) {
	m := New(testCfg())
	at := time.Unix(100000, 0)
	m.Observe(healthyObs("Home", at))

	at = at.Add(poll)
	d := m.Observe(lostObs(at))
	if len(d.Actions) != 0 || d.State != Disconnected {
		t.Fatalf("first lost reading must only wait, got %s %v", d.State, d.Actions)
	}
	if d.Wait <= 0 || d.Wait > 10*time.Second {
		t.Fatalf("wait = %s, want up to 10s", d.Wait)
	}
	if d = m.Observe(lostObs(at.Add(d.Wait))); !hasKind(d, ActionConnect) {
		t.Fatalf("link still gone after the wait, want connect, got %v", d.Actions)
	}
}

func TestSwitchToAnotherNetworkDuringLinkGraceIsLeftAlone(t *testing.T) {
	m := New(testCfg())
	at := time.Unix(100000, 0)
	m.Observe(healthyObs("Home", at))
	m.Observe(lostObs(at.Add(poll)))
	d := m.Observe(healthyObs("Phone", at.Add(poll+8*time.Second)))
	if len(d.Actions) != 0 || d.State != Healthy {
		t.Fatalf("got %s %v", d.State, d.Actions)
	}
	// A later loss gets its own full wait.
	if d = m.Observe(lostObs(at.Add(10 * time.Minute))); len(d.Actions) != 0 {
		t.Fatalf("second loss must wait too, got %v", d.Actions)
	}
}

func TestWakeUpRestartsLinkGrace(t *testing.T) {
	m := New(testCfg())
	at := time.Unix(100000, 0)
	m.Observe(healthyObs("Home", at))
	m.Observe(lostObs(at.Add(poll))) // just before sleep
	obs := lostObs(at.Add(2 * time.Hour))
	obs.Resumed = true
	if d := m.Observe(obs); len(d.Actions) != 0 {
		t.Fatalf("first reading after sleep must wait, got %v", d.Actions)
	}
}

func TestSingleRunReconnectsWithoutLinkGrace(t *testing.T) {
	m := New(testCfg())
	m.lastSSID = "Home"
	obs := lostObs(time.Unix(100000, 0))
	obs.Once = true
	if d := m.Observe(obs); !hasKind(d, ActionConnect) {
		t.Fatalf("run --once has only one chance, want connect, got %v", d.Actions)
	}
}

func TestPortalNetworkNeedsRepeatedFailuresBeforeRenewal(t *testing.T) {
	c := testCfg()
	m := New(c)
	at := time.Unix(100000, 0)
	m.markPortal("Dorm", at)
	m.Observe(healthyObs("Dorm", at))
	for i := 1; i < c.OfflineLimit; i++ {
		at = at.Add(poll)
		if d := m.Observe(deadObs("Dorm", at)); len(d.Actions) != 0 || d.State != L7Degraded {
			t.Fatalf("failure %d: got %s %v", i, d.State, d.Actions)
		}
	}
	if d := m.Observe(deadObs("Dorm", at.Add(poll))); countAction(d, ActionRenewDHCP) != 1 || d.State != PortalBlocked {
		t.Fatalf("failure %d: got %s %v", c.OfflineLimit, d.State, d.Actions)
	}
}

func TestWorkingInternetEndsCooldownButNotRenewalLimit(t *testing.T) {
	c := testCfg()
	m := New(c)
	at := time.Unix(100000, 0)
	m.markPortal("Dorm", at)
	m.Observe(healthyObs("Dorm", at))
	renewals := 0
	fail := func() {
		for i := 0; i < c.OfflineLimit; i++ {
			at = at.Add(poll)
			renewals += countAction(m.Observe(deadObs("Dorm", at)), ActionRenewDHCP)
		}
	}
	fail()
	at = at.Add(poll)
	m.Observe(healthyObs("dorm", at))
	if left := m.Cooldowns(at); len(left) != 0 {
		t.Fatalf("cooldown must end when the internet works, left %v", left)
	}
	fail() // still inside cooldown_sec of the first renewal
	if renewals != 1 {
		t.Fatalf("renewals = %d, want one per cooldown period", renewals)
	}
}

func TestFailureResetsConsecutiveHealthy(t *testing.T) {
	m := New(testCfg())
	at := time.Unix(100000, 0)
	m.Observe(healthyObs("Home", at))
	m.Observe(healthyObs("Home", at.Add(poll)))
	m.Observe(deadObs("Home", at.Add(2*poll)))
	if _, _, _, ok := m.Counters(); ok != 0 {
		t.Fatalf("consecutive healthy = %d after a failure", ok)
	}
}

func TestLastRecoveryHasKindAndTime(t *testing.T) {
	m := New(testCfg())
	at := time.Unix(100000, 0)
	m.Observe(healthyObs("Home", at))
	m.Observe(noIPObs("Home", at.Add(poll)))
	want := at.Add(poll)
	if m.LastRecovery() != "renew_dhcp" || !m.LastRecoveryAt().Equal(want) {
		t.Fatalf("got %q at %s", m.LastRecovery(), m.LastRecoveryAt())
	}
	m.Observe(healthyObs("Home", at.Add(2*poll)))
	r := New(testCfg())
	r.Restore(m.Snapshot(at.Add(2 * poll)))
	if !r.LastRecoveryAt().Equal(want) {
		t.Fatalf("time lost after restart: %s", r.LastRecoveryAt())
	}
}

// The log reads the counters between two decisions; that must change nothing.
func TestTraceChangesNothing(t *testing.T) {
	cfg := config.Default()
	plain, traced := New(cfg), New(cfg)
	at := time.Date(2026, 12, 23, 21, 0, 0, 0, time.UTC)
	for i := range 200 {
		kind := probe.KindDead
		if i < 2 || i%40 == 0 {
			kind = probe.KindOK
		}
		obs := Observation{At: at, Link: wifi.LinkStatus{SSID: "Home"}, L2OK: true, L3OK: i%7 != 0, L7: kind}
		traced.Trace(at)
		a, b := plain.Observe(obs), traced.Observe(obs)
		if got := traced.Trace(at); !reflect.DeepEqual(a, b) || got.State != b.State {
			t.Fatalf("step %d: %+v / %+v / %+v", i, a, b, got)
		}
		at = at.Add(15 * time.Second)
	}
}
