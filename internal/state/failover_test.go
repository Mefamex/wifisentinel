package state

import (
	"slices"
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/probe"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

var t0 = time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

func online(ssid string, l7 probe.Kind) Observation {
	return Observation{Link: wifi.LinkStatus{SSID: ssid, Connected: true, IPv4: "192.0.2.1"}, L2OK: true, L3OK: true, L7: l7, Visible: []string{"Home", "Backup"}}
}

// step feeds one observation and, like the daemon, reports failed actions.
func step(m *Machine, at time.Time, obs Observation, fail bool) Decision {
	obs.At = at
	d := m.Observe(obs)
	for _, a := range d.Actions {
		if fail {
			m.NoteRecoverFailure(a, d.Recovery, false, at)
		}
	}
	return d
}

func TestReconnectKeepsTryingBeforeCooldown(t *testing.T) {
	cfg := config.Default()
	cfg.SSID = "Home"
	m := New(cfg)
	at := t0
	at = at.Add(step(m, at, Observation{L7: probe.KindSkipped}, true).Wait) // link grace
	var waits []time.Duration
	for range 3 {
		d := step(m, at, Observation{L7: probe.KindSkipped}, true)
		if len(d.Actions) == 0 {
			t.Fatalf("no reconnect action at %s: %+v", at.Sub(t0), d)
		}
		waits = append(waits, d.Wait)
		at = at.Add(d.Wait)
	}
	if want := []time.Duration{10 * time.Second, 20 * time.Second, 40 * time.Second}; !slices.Equal(waits, want) {
		t.Fatalf("pauses = %v, want %v", waits, want)
	}
	if d := step(m, at, Observation{L7: probe.KindSkipped}, true); len(d.Actions) != 0 {
		t.Fatalf("want cooldown after max_retries failures, got %+v", d)
	}
	if d := step(m, at.Add(cfg.Cooldown()), Observation{L7: probe.KindSkipped}, true); len(d.Actions) == 0 {
		t.Fatalf("no new attempt after the cooldown: %+v", d)
	}
}

func TestLostLinkSwitchesToBackupAndReturnsHome(t *testing.T) {
	cfg := config.Default() // no ssid: the usual setup
	m := New(cfg)
	step(m, t0, online("Home", probe.KindOK), false)
	at := t0.Add(time.Minute)
	lost := Observation{L7: probe.KindSkipped, Candidate: &wifi.SavedProfile{SSID: "Backup"}}
	for range 1 + cfg.MaxRetries { // link grace, then the attempts
		at = at.Add(step(m, at, lost, true).Wait)
	}
	d := step(m, at, lost, false)
	if d.State != Failover || d.Actions[0].SSID != "Backup" {
		t.Fatalf("want failover to Backup right after max_retries, got %+v", d)
	}
	switched := at

	// A restart (or run --replace) must not forget where home is.
	restored := New(cfg)
	restored.Restore(m.Snapshot(at))
	m = restored

	for at = at.Add(15 * time.Second); at.Sub(switched) < time.Hour; at = at.Add(15 * time.Second) {
		d = step(m, at, online("Backup", probe.KindOK), false)
		if len(d.Actions) > 0 {
			break
		}
	}
	if d.Recovery != "failback" || d.Actions[0].SSID != "Home" {
		t.Fatalf("never returned home: %+v", d)
	}
	if stay := at.Sub(switched); stay < cfg.Cooldown() {
		t.Fatalf("returned after %s, want at least %s", stay, cfg.Cooldown())
	}
}

func TestNetworkWithoutInternetIsRetriedLessOften(t *testing.T) {
	cfg := config.Default()
	m := New(cfg)
	at := t0
	step(m, at, online("Home", probe.KindOK), false)

	stay := func() time.Duration {
		home := online("Home", probe.KindDead)
		home.Candidate = &wifi.SavedProfile{SSID: "Backup"}
		for range 200 {
			at = at.Add(15 * time.Second)
			if d := step(m, at, home, false); d.State == Failover {
				break
			}
		}
		if m.State() != Failover {
			t.Fatalf("no failover, state %s", m.State())
		}
		start := at
		for range 2000 {
			at = at.Add(15 * time.Second)
			if d := step(m, at, online("Backup", probe.KindOK), false); d.Recovery == "failback" {
				return at.Sub(start)
			}
		}
		t.Fatal("no failback")
		return 0
	}
	first, second := stay(), stay()
	if first < cfg.SlowRetry() || second < 2*cfg.SlowRetry() {
		t.Fatalf("stayed %s then %s on the backup, want at least %s then %s", first, second, cfg.SlowRetry(), 2*cfg.SlowRetry())
	}
}

func TestPortalLoginIsNotInterruptedByFailover(t *testing.T) {
	run := func(cfg config.Config, m *Machine, ssid string) bool {
		obs := online(ssid, probe.KindPortal)
		obs.Candidate = &wifi.SavedProfile{SSID: "Other"}
		for i := range 200 {
			if d := step(m, t0.Add(time.Duration(i)*15*time.Second), obs, false); d.State == Failover {
				return true
			}
		}
		return false
	}
	cfg := config.Default()
	if run(cfg, New(cfg), "Cafe") {
		t.Error("left the login page although portal_failover_enabled is off")
	}
	cfg.PortalFailoverEnabled = true
	if !run(cfg, New(cfg), "Cafe") {
		t.Error("portal_failover_enabled has no effect")
	}
	// A login page on a network failover chose itself is not the user's login.
	cfg.PortalFailoverEnabled = false
	m := New(cfg)
	m.failoverFrom, m.failoverTo, m.failoverAt = "Home", "Cafe", t0
	m.state = Failover
	if !run(cfg, m, "Cafe") {
		t.Error("stuck on a backup that needs a login")
	}
}

func TestUserChoiceEndsBackupMode(t *testing.T) {
	cfg := config.Default()
	m := New(cfg)
	m.failoverFrom, m.failoverTo, m.failoverAt = "Home", "Backup", t0
	step(m, t0.Add(time.Minute), online("Backup", probe.KindOK), false)
	for i := range 400 { // the user joins a third network
		d := step(m, t0.Add(time.Hour+time.Duration(i)*15*time.Second), online("Work", probe.KindOK), false)
		if len(d.Actions) > 0 {
			t.Fatalf("pulled the user away from their own choice: %+v", d)
		}
	}
}

func TestMeteredNetworksAreLearned(t *testing.T) {
	m := New(config.Default())
	obs := online("Phone", probe.KindOK)
	obs.Link.Metered = true
	step(m, t0, obs, false)
	step(m, t0.Add(time.Minute), online("Home", probe.KindOK), false)
	restored := New(config.Default())
	restored.Restore(m.Snapshot(t0.Add(2 * time.Minute)))
	if got := restored.MeteredNetworks(); !slices.Equal(got, []string{"Phone"}) {
		t.Fatalf("MeteredNetworks = %v, want [Phone]", got)
	}
}

func TestFailedReturnWaitsLongerEachTime(t *testing.T) {
	cfg := config.Default()
	m := New(cfg)
	m.failoverFrom, m.failoverTo, m.failoverAt = "Home", "Backup", t0
	var attempts []time.Duration
	for i := 1; i < 700; i++ {
		after := time.Duration(i) * 15 * time.Second
		if d := step(m, t0.Add(after), online("Backup", probe.KindOK), true); d.Recovery == "failback" {
			attempts = append(attempts, after)
		}
	}
	if len(attempts) < 4 {
		t.Fatalf("return attempts = %v, want at least 4", attempts)
	}
	for i := 2; i < 4; i++ {
		if attempts[i]-attempts[i-1] < (attempts[i-1]-attempts[i-2])*3/2 {
			t.Fatalf("gaps do not grow: %v", attempts)
		}
	}
}
