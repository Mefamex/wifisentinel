package state

import (
	"strings"
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/probe"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

func dnsObs(ssid string, kind probe.Kind, at time.Time, candidate *wifi.SavedProfile) Observation {
	return Observation{
		At: at,
		Link: wifi.LinkStatus{
			Device:      "wlan0",
			SSID:        ssid,
			Connected:   true,
			IPv4:        "192.168.1.50",
			InterfaceUp: true,
			RadioOn:     true,
		},
		L2OK:      true,
		L3OK:      true,
		L7:        kind,
		L7Err:     "lookup www.gstatic.com on 100.100.100.100:53: i/o timeout",
		Candidate: candidate,
	}
}

func TestDNSOnlySkipsRecoveryAcrossManyPolls(t *testing.T) {
	cfg := config.Default()
	cfg.FailoverEnabled = true
	cfg.OfflineLimit = 3
	cfg.MaxRetries = 3
	m := New(cfg)
	backup := &wifi.SavedProfile{SSID: "Backup", Autoconnect: true}

	at := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	if d := m.Observe(dnsObs("Home", probe.KindOK, at, backup)); d.State != Healthy {
		t.Fatalf("initial state = %s, want healthy", d.State)
	}

	for i := 1; i <= 20; i++ {
		at = at.Add(cfg.Interval())
		d := m.Observe(dnsObs("Home", probe.KindDNSOnly, at, backup))
		if d.State != L7Degraded {
			t.Fatalf("poll %d: state = %s, want %s", i, d.State, L7Degraded)
		}
		if d.Level != "warn" {
			t.Fatalf("poll %d: level = %q, want warn", i, d.Level)
		}
		if !strings.Contains(d.Message, "DNS/VPN") {
			t.Fatalf("poll %d: message = %q, want DNS/VPN notice", i, d.Message)
		}
		if len(d.Actions) != 0 {
			t.Fatalf("poll %d: actions = %+v, want none", i, d.Actions)
		}
		if d.Recovery != "" {
			t.Fatalf("poll %d: recovery = %q, want empty", i, d.Recovery)
		}
	}
	if len(m.Cooldowns(at)) != 0 {
		t.Fatalf("cooldowns = %+v, want none", m.Cooldowns(at))
	}
}

func TestDNSOnlyRecoversCleanlyToHealthy(t *testing.T) {
	cfg := config.Default()
	m := New(cfg)
	at := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	m.Observe(dnsObs("Home", probe.KindOK, at, nil))
	at = at.Add(cfg.Interval())
	d := m.Observe(dnsObs("Home", probe.KindDNSOnly, at, nil))
	if d.State != L7Degraded || len(d.Actions) != 0 {
		t.Fatalf("dns-only decision = %+v", d)
	}

	at = at.Add(cfg.Interval())
	d = m.Observe(dnsObs("Home", probe.KindOK, at, nil))
	if d.State != Healthy {
		t.Fatalf("recovered state = %s, want healthy", d.State)
	}
	if d.Message != "recovered: internet reachable" {
		t.Fatalf("recovered message = %q, want recovered: internet reachable", d.Message)
	}
	if len(d.Actions) != 0 {
		t.Fatalf("recovered actions = %+v, want none", d.Actions)
	}
}

func TestDNSDeadStillRunsRecoveryLadder(t *testing.T) {
	cfg := config.Default()
	cfg.OfflineLimit = 3
	m := New(cfg)
	at := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	m.Observe(dnsObs("Home", probe.KindOK, at, nil))

	for i := 1; i < cfg.OfflineLimit; i++ {
		at = at.Add(cfg.Interval())
		d := m.Observe(dnsObs("Home", probe.KindDNSDead, at, nil))
		if d.State != L7Degraded || len(d.Actions) != 0 {
			t.Fatalf("poll %d: decision = %+v, want l7_degraded without actions", i, d)
		}
	}

	at = at.Add(cfg.Interval())
	d := m.Observe(dnsObs("Home", probe.KindDNSDead, at, nil))
	if d.State != Recovering || len(d.Actions) != 1 || d.Actions[0].Kind != ActionRenewDHCP {
		t.Fatalf("threshold poll: decision = %+v, want recovering with renew_dhcp", d)
	}
}

func TestDNSOnlyFollowedByRealOutageTriggersRecovery(t *testing.T) {
	cfg := config.Default()
	cfg.OfflineLimit = 2
	m := New(cfg)
	at := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	m.Observe(dnsObs("Home", probe.KindOK, at, nil))

	// Several DNS-only polls do not accumulate offline count or trigger recovery.
	for range 5 {
		at = at.Add(cfg.Interval())
		if d := m.Observe(dnsObs("Home", probe.KindDNSOnly, at, nil)); len(d.Actions) != 0 {
			t.Fatalf("unexpected action during DNS-only failure: %+v", d)
		}
	}

	// Now direct IP fails too (KindDNSDead): recovery starts after OfflineLimit.
	at = at.Add(cfg.Interval())
	if d := m.Observe(dnsObs("Home", probe.KindDNSDead, at, nil)); len(d.Actions) != 0 || d.State != L7Degraded {
		t.Fatalf("first dead poll = %+v, want l7_degraded without actions", d)
	}
	at = at.Add(cfg.Interval())
	if d := m.Observe(dnsObs("Home", probe.KindDNSDead, at, nil)); d.State != Recovering || len(d.Actions) != 1 || d.Actions[0].Kind != ActionRenewDHCP {
		t.Fatalf("second dead poll = %+v, want recovering with renew_dhcp", d)
	}
}

func TestDNSOnlyPreservesPortalBlockedState(t *testing.T) {
	cfg := config.Default()
	m := New(cfg)
	at := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	if d := m.Observe(dnsObs("Cafe", probe.KindPortal, at, nil)); d.State != PortalGrace {
		t.Fatalf("first portal state = %s, want %s", d.State, PortalGrace)
	}
	at = at.Add(cfg.PortalGrace() + time.Second)
	if d := m.Observe(dnsObs("Cafe", probe.KindPortal, at, nil)); d.State != PortalBlocked {
		t.Fatalf("portal state after grace = %s, want %s", d.State, PortalBlocked)
	}

	at = at.Add(cfg.Interval())
	d := m.Observe(dnsObs("Cafe", probe.KindDNSOnly, at, nil))
	if d.State != PortalBlocked || m.State() != PortalBlocked {
		t.Fatalf("after dns_only: decision=%s machine=%s, want %s", d.State, m.State(), PortalBlocked)
	}
	if len(d.Actions) != 0 {
		t.Fatalf("after dns_only: actions = %+v, want none", d.Actions)
	}
}
