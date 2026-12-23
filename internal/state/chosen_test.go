package state

import (
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/probe"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

// These tests cover a configured ssid while the user is on another network
// they joined themselves (docs/ASKED/chosen-network.md).

func seen(o Observation, visible ...string) Observation {
	o.Visible = visible
	return o
}

func TestChosenNetworkIsKeptWhileItWorks(t *testing.T) {
	c := testCfg()
	c.SSID = "Home"
	m := New(c)
	at := time.Unix(100000, 0)
	for i := range 400 {
		if d := m.Observe(seen(healthyObs("Cafe", at.Add(time.Duration(i)*poll)), "Cafe", "Home")); len(d.Actions) != 0 {
			t.Fatalf("check %d: pulled away from a working network: %+v", i, d.Actions)
		}
	}
}

func TestChosenNetworkWithoutInternetReturnsHomeAfterOfflineLimit(t *testing.T) {
	c := testCfg()
	c.SSID = "Home"
	m := New(c)
	at := time.Unix(100000, 0)
	m.Observe(healthyObs("Cafe", at))
	for i := 1; i < c.OfflineLimit; i++ {
		at = at.Add(poll)
		if d := m.Observe(seen(deadObs("Cafe", at), "Cafe", "Home")); len(d.Actions) != 0 {
			t.Fatalf("failure %d: acted before offline_limit: %+v", i, d.Actions)
		}
	}
	d := m.Observe(seen(deadObs("Cafe", at.Add(poll)), "Cafe", "Home"))
	if countAction(d, ActionConnect) != 1 || d.Actions[0].SSID != "Home" {
		t.Fatalf("want connect to Home, got %s %+v", d.State, d.Actions)
	}
}

func TestChosenNetworkIsRepairedWhenHomeIsOutOfRange(t *testing.T) {
	for name, visible := range map[string][]string{"known scan": {"Cafe"}, "no scan": nil} {
		c := testCfg()
		c.SSID = "Home"
		m := New(c)
		at := time.Unix(100000, 0)
		m.Observe(healthyObs("Cafe", at))
		acted := false
		for i := 1; i <= 6; i++ {
			o := deadObs("Cafe", at.Add(time.Duration(i)*poll))
			o.Visible = visible
			for _, a := range m.Observe(o).Actions {
				acted = true
				if a.SSID == "Home" {
					t.Fatalf("%s: left for a network that is not in range: %+v", name, a)
				}
			}
		}
		if !acted {
			t.Fatalf("%s: no recovery at all", name)
		}
	}
}

func TestChosenPortalNetworkIsNeverLeft(t *testing.T) {
	for _, kind := range []probe.Kind{probe.KindDead, probe.KindPortal} {
		c := testCfg()
		c.SSID = "Home"
		c.PortalSSIDs = []string{"Cafe"}
		m := New(c)
		at := time.Unix(100000, 0)
		m.Observe(healthyObs("Cafe", at))
		for i := 1; i < 500; i++ {
			o := seen(deadObs("Cafe", at.Add(time.Duration(i)*poll)), "Cafe", "Home")
			o.L7 = kind
			o.Candidate = &wifi.SavedProfile{SSID: "Home"}
			for _, a := range m.Observe(o).Actions {
				if a.Kind != ActionRenewDHCP {
					t.Fatalf("%s, check %d: left a login network: %+v", kind, i, a)
				}
			}
		}
		if left := m.Cooldowns(at.Add(500 * poll)); !left["Home"].IsZero() {
			t.Fatalf("%s: the login page of Cafe put Home in cooldown", kind)
		}
	}
}

func TestChosenNetworkWithoutAddress(t *testing.T) {
	for want, visible := range map[string][]string{"Home": {"Cafe", "Home"}, "Cafe": {"Cafe"}} {
		c := testCfg()
		c.SSID = "Home"
		m := New(c)
		at := time.Unix(100000, 0)
		m.Observe(healthyObs("Cafe", at))
		for i := 1; i <= c.OfflineLimit; i++ {
			if d := m.Observe(seen(noIPObs("Cafe", at.Add(time.Duration(i)*poll)), visible...)); !hasKind(d, ActionRenewDHCP) {
				t.Fatalf("renewal %d missing: %+v", i, d)
			}
		}
		d := m.Observe(seen(noIPObs("Cafe", at.Add(time.Hour)), visible...))
		if len(d.Actions) != 1 || d.Actions[0].SSID != want {
			t.Fatalf("visible %v: want connect to %s, got %+v", visible, want, d.Actions)
		}
	}
}

func TestLostChosenNetworkIsRejoinedOnlyInRange(t *testing.T) {
	for want, visible := range map[string][]string{"Cafe": {"Cafe", "Home"}, "Home": {"Home"}} {
		c := testCfg()
		c.SSID = "Home"
		m := New(c)
		at := time.Unix(100000, 0)
		m.Observe(healthyObs("Cafe", at))
		m.Observe(seen(lostObs(at.Add(poll)), visible...))
		d := m.Observe(seen(lostObs(at.Add(2*poll)), visible...))
		if len(d.Actions) != 1 || d.Actions[0].SSID != want {
			t.Fatalf("visible %v: want connect to %s, got %+v", visible, want, d.Actions)
		}
	}
}

func TestNoDeviceNeverActs(t *testing.T) {
	c := testCfg()
	c.SSID = "Home"
	m := New(c)
	at := time.Unix(100000, 0)
	for i := range 50 {
		o := lostObs(at.Add(time.Duration(i) * poll))
		o.NoDevice = true
		if d := m.Observe(o); len(d.Actions) != 0 || d.State != Disconnected {
			t.Fatalf("got %s %+v without a Wi-Fi device", d.State, d.Actions)
		}
	}
	at = at.Add(time.Hour)
	if d := m.Observe(lostObs(at)); len(d.Actions) != 0 {
		t.Fatalf("the system gets its link grace after the device appears, got %+v", d.Actions)
	}
	if d := m.Observe(lostObs(at.Add(linkGrace))); !hasKind(d, ActionConnect) {
		t.Fatalf("want connect, got %+v", d)
	}
}
