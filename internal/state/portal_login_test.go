package state

import (
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/wifi"
)

// A blocked portal network is left for a backup, but not while the helper is
// logging in; a helper that never finishes must not hold it forever.
func TestBlockedPortalWaitsForARunningLogin(t *testing.T) {
	cfg := testCfg()
	cfg.FailoverEnabled, cfg.PortalFailoverEnabled = true, true
	m := New(cfg)
	at := time.Unix(1000, 0)
	m.Observe(portalObs("dorm", at))
	at = at.Add(cfg.PortalGrace() + time.Second)
	if d := m.Observe(portalObs("dorm", at)); d.State != PortalBlocked {
		t.Fatalf("setup: state = %v", d.State)
	}

	at = at.Add(cfg.Cooldown()) // failover is possible again after this

	observe := func() Decision {
		at = at.Add(15 * time.Second)
		o := portalObs("dorm", at)
		o.Helper = HelperLoginInProgress
		o.Candidate = &wifi.SavedProfile{SSID: "backup"}
		return m.Observe(o)
	}
	for i := range maxLoginHolds {
		if d := observe(); len(d.Actions) != 0 {
			t.Fatalf("check %d during login: %+v", i, d.Actions)
		}
	}
	if d := observe(); len(d.Actions) == 0 {
		t.Fatal("a login that never ends must not block failover forever")
	}
}
