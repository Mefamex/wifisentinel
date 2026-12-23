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

func TestNoIPSwitchesToBackupAndReturnsHome(t *testing.T) {
	cfg := config.Default()
	m := New(cfg)
	at := t0
	step(m, at, online("Home", probe.KindOK), false)

	obs := noIPObs("Home", at)
	obs.Visible = []string{"Home", "Backup"}
	obs.Candidate = &wifi.SavedProfile{SSID: "Backup"}

	var renewals, escalations int
	var d Decision
	for range 20 {
		at = at.Add(15 * time.Second)
		d = step(m, at, obs, false)
		if d.State == Failover {
			break
		}
		for _, a := range d.Actions {
			switch a.Kind {
			case ActionRenewDHCP:
				renewals++
			case ActionConnect, ActionDisconnectConnect, ActionReconnectDevice, ActionCycleRadio:
				escalations++
			}
		}
	}
	if renewals != cfg.OfflineLimit {
		t.Fatalf("renewals = %d, want %d", renewals, cfg.OfflineLimit)
	}
	if escalations != cfg.MaxRetries {
		t.Fatalf("escalations = %d, want %d", escalations, cfg.MaxRetries)
	}
	if d.State != Failover || len(d.Actions) != 1 || d.Actions[0].Kind != ActionFailover || d.Actions[0].SSID != "Backup" {
		t.Fatalf("want failover to Backup after max_retries, got %+v", d)
	}
	if m.l3Fails != 0 {
		t.Fatalf("l3Fails = %d after failover, want 0", m.l3Fails)
	}
	switched := at

	// Restart must keep failoverFrom so failback returns to Home.
	restored := New(cfg)
	restored.Restore(m.Snapshot(at))
	m = restored

	for at = at.Add(15 * time.Second); at.Sub(switched) < time.Hour; at = at.Add(15 * time.Second) {
		d = step(m, at, online("Backup", probe.KindOK), false)
		if len(d.Actions) > 0 {
			break
		}
	}
	if d.Recovery != "failback" || len(d.Actions) != 1 || d.Actions[0].SSID != "Home" {
		t.Fatalf("never returned home: %+v", d)
	}
	if stay := at.Sub(switched); stay < cfg.Cooldown() {
		t.Fatalf("returned after %s, want at least %s", stay, cfg.Cooldown())
	}
}

func TestNoIPDoesNotFailoverWhenDisabledOrNoCandidate(t *testing.T) {
	for _, tc := range []struct {
		name      string
		enabled   bool
		candidate *wifi.SavedProfile
	}{
		{"failover disabled", false, &wifi.SavedProfile{SSID: "Backup"}},
		{"no candidate", true, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Default()
			cfg.FailoverEnabled = tc.enabled
			m := New(cfg)
			at := t0
			step(m, at, online("Home", probe.KindOK), false)

			obs := noIPObs("Home", at)
			obs.Candidate = tc.candidate
			for range 30 {
				at = at.Add(15 * time.Second)
				d := step(m, at, obs, false)
				if d.State == Failover || hasKind(d, ActionFailover) {
					t.Fatalf("unexpected failover: %+v", d)
				}
			}
		})
	}
}

func TestNoIPPortalFailoverRespectsSetting(t *testing.T) {
	t.Run("portal_failover_enabled off never leaves", func(t *testing.T) {
		cfg := config.Default()
		cfg.PortalSSIDs = []string{"Cafe"}
		cfg.FailoverEnabled = true
		cfg.PortalFailoverEnabled = false
		m := New(cfg)
		at := t0
		step(m, at, online("Cafe", probe.KindOK), false)

		obs := noIPObs("Cafe", at)
		obs.Candidate = &wifi.SavedProfile{SSID: "Backup"}
		for end := at.Add(2 * time.Hour); at.Before(end); {
			d := step(m, at, obs, false)
			for _, a := range d.Actions {
				if a.Kind != ActionRenewDHCP {
					t.Fatalf("disruptive or failover action with portal_failover_enabled=false: %+v", d)
				}
			}
			at = at.Add(d.Wait)
		}
	})

	t.Run("failover_enabled off never leaves even with portal_failover_enabled on", func(t *testing.T) {
		cfg := config.Default()
		cfg.PortalSSIDs = []string{"Cafe"}
		cfg.FailoverEnabled = false
		cfg.PortalFailoverEnabled = true
		m := New(cfg)
		at := t0
		step(m, at, online("Cafe", probe.KindOK), false)

		obs := noIPObs("Cafe", at)
		obs.Candidate = &wifi.SavedProfile{SSID: "Backup"}
		for range 20 {
			at = at.Add(15 * time.Second)
			d := step(m, at, obs, false)
			if d.State == Failover || hasKind(d, ActionFailover) {
				t.Fatalf("unexpected failover with failover_enabled=false: %+v", d)
			}
		}
	})

	for _, cooldown := range []int{300, 0} {
		name := "renews once then fails over"
		if cooldown == 0 {
			name = "renews once then fails over with zero cooldown"
		}
		t.Run(name, func(t *testing.T) {
			cfg := config.Default()
			cfg.PortalSSIDs = []string{"Cafe"}
			cfg.FailoverEnabled = true
			cfg.PortalFailoverEnabled = true
			cfg.CooldownSec = cooldown
			m := New(cfg)
			at := t0
			step(m, at, online("Cafe", probe.KindOK), false)

			obs := noIPObs("Cafe", at)
			obs.Candidate = &wifi.SavedProfile{SSID: "Backup"}

			// First no-IP check must try DHCP renewal first.
			at = at.Add(15 * time.Second)
			d1 := step(m, at, obs, false)
			if d1.State != PortalBlocked || !hasKind(d1, ActionRenewDHCP) {
				t.Fatalf("first check = %+v, want portal_blocked + renew_dhcp", d1)
			}

			// Second check with still no IP fails over to Backup.
			at = at.Add(d1.Wait)
			d2 := step(m, at, obs, false)
			if d2.State != Failover || len(d2.Actions) != 1 || d2.Actions[0].Kind != ActionFailover || d2.Actions[0].SSID != "Backup" {
				t.Fatalf("second check = %+v, want failover to Backup", d2)
			}
		})
	}
}

func TestNoIPFailoverMultiHourSimulation(t *testing.T) {
	t.Run("repeated no-IP grows hold time without flapping", func(t *testing.T) {
		for _, portal := range []bool{false, true} {
			cfg := config.Default()
			cfg.FailoverEnabled = true
			if portal {
				cfg.PortalSSIDs = []string{"Home"}
				cfg.PortalFailoverEnabled = true
			}
			m := New(cfg)
			at := t0
			step(m, at, online("Home", probe.KindOK), false)

			current := "Home"
			var stays []time.Duration
			var switchedAt time.Time

			for end := t0.Add(4 * time.Hour); at.Before(end); {
				var obs Observation
				if current == "Home" {
					obs = noIPObs("Home", at)
					obs.Visible = []string{"Home", "Backup"}
					obs.Candidate = &wifi.SavedProfile{SSID: "Backup"}
				} else {
					obs = online("Backup", probe.KindOK)
				}
				d := step(m, at, obs, false)
				for _, a := range d.Actions {
					if a.Kind == ActionFailover && a.SSID == "Backup" {
						current = "Backup"
						switchedAt = at
					} else if a.Kind == ActionConnect && a.SSID == "Home" && d.Recovery == "failback" {
						stays = append(stays, at.Sub(switchedAt))
						current = "Home"
					}
				}
				wait := d.Wait
				if wait <= 0 {
					wait = cfg.Interval()
				}
				at = at.Add(wait)
			}
			if len(stays) < 3 {
				t.Fatalf("portal=%v: stays = %v, want at least 3 failback cycles in 4h", portal, stays)
			}
			if stays[0] < cfg.Cooldown() {
				t.Fatalf("portal=%v: first stay %s < cooldown %s", portal, stays[0], cfg.Cooldown())
			}
			if stays[1] < 2*cfg.Cooldown() {
				t.Fatalf("portal=%v: second stay %s < 2*cooldown %s", portal, stays[1], 2*cfg.Cooldown())
			}
			if stays[2] < 4*cfg.Cooldown() {
				t.Fatalf("portal=%v: third stay %s < 4*cooldown %s", portal, stays[2], 4*cfg.Cooldown())
			}
		}
	})

	t.Run("stuck on no-IP after failover stays bounded and never stalls", func(t *testing.T) {
		for _, portal := range []bool{false, true} {
			cfg := config.Default()
			cfg.FailoverEnabled = true
			if portal {
				cfg.PortalSSIDs = []string{"Home"}
				cfg.PortalFailoverEnabled = true
			}
			m := New(cfg)
			at := t0
			step(m, at, online("Home", probe.KindOK), false)

			obs := noIPObs("Home", at)
			obs.Visible = []string{"Home", "Backup"}
			obs.Candidate = &wifi.SavedProfile{SSID: "Backup"}

			var failovers []time.Time
			for end := t0.Add(2 * time.Hour); at.Before(end); {
				d := step(m, at, obs, false)
				if hasKind(d, ActionFailover) {
					failovers = append(failovers, at)
				}
				if portal {
					for _, a := range d.Actions {
						if a.Kind != ActionRenewDHCP && a.Kind != ActionFailover {
							t.Fatalf("portal=%v: forbidden action %+v", portal, a)
						}
					}
				}
				wait := d.Wait
				if wait <= 0 {
					wait = cfg.Interval()
				}
				at = at.Add(wait)
			}
			if len(failovers) < 5 {
				t.Fatalf("portal=%v: only %d failovers in 2h; appears stalled", portal, len(failovers))
			}
			for i := 1; i < len(failovers); i++ {
				if gap := failovers[i].Sub(failovers[i-1]); gap < cfg.Cooldown() {
					t.Fatalf("portal=%v: failover spam %s apart, want at least %s", portal, gap, cfg.Cooldown())
				}
			}
		}
	})
}
