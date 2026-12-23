package state

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/probe"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

func TestSaveAndLoadPersisted(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "machine.json")

	// Missing file returns zero state without error.
	empty, err := LoadPersisted(path)
	if err != nil {
		t.Fatalf("LoadPersisted missing: %v", err)
	}
	if empty.State != "" {
		t.Fatalf("expected empty state, got %q", empty.State)
	}

	// Empty file returns zero state without error.
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPersisted(path); err != nil {
		t.Fatalf("LoadPersisted empty: %v", err)
	}

	// Corrupted JSON returns error.
	if err := os.WriteFile(path, []byte("{bad json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPersisted(path); err == nil {
		t.Fatal("expected error for invalid JSON")
	}

	// Valid roundtrip.
	now := time.Now().UTC().Truncate(time.Second)
	in := PersistedState{
		SchemaVersion: 1,
		State:         PortalBlocked,
		UpdatedAt:     now,
		LastSSID:      "Campus",
		Offline:       2,
		L7Recover:     1,
		ConnectFails:  3,
		ConsecutiveOK: 4,
		LastRecovery:  "renew_dhcp",
		Cooldowns:     map[string]time.Time{"Campus": now.Add(time.Minute)},
	}
	if err := SavePersisted(path, in); err != nil {
		t.Fatalf("SavePersisted: %v", err)
	}
	got, err := LoadPersisted(path)
	if err != nil {
		t.Fatalf("LoadPersisted roundtrip: %v", err)
	}
	if got.State != PortalBlocked || got.LastSSID != "Campus" || got.LastRecovery != "renew_dhcp" {
		t.Fatalf("roundtrip mismatch: %+v", got)
	}
}

func TestParseStateAndValidState(t *testing.T) {
	for _, s := range []State{Init, Healthy, PortalGrace, PortalBlocked, Disconnected, NoIP, Recovering, Failover, L7Exhausted} {
		if !ValidState(s) {
			t.Errorf("ValidState(%q) = false", s)
		}
		if parsed := ParseState(string(s)); parsed != s {
			t.Errorf("ParseState(%q) = %q, want %q", s, parsed, s)
		}
	}
	if ValidState("nonsense") {
		t.Error("ValidState accepted nonsense")
	}
	if got := ParseState("nonsense"); got != Init {
		t.Errorf("ParseState(nonsense) = %q, want init", got)
	}
}

func TestCountersLastRecoveryNoteRecoverFailureAndNoIPEscalation(t *testing.T) {
	cfg := testCfg()
	cfg.OfflineLimit = 2
	cfg.SSID = "Office"
	m := New(cfg)
	at := time.Unix(1000, 0)

	// Uninitialized State() fallback on zero-value struct.
	var zero Machine
	if zero.State() != Init {
		t.Fatalf("zero.State() = %q, want init", zero.State())
	}

	m.Observe(healthyObs("Office", at))
	if off, l7, cf, okCnt := m.Counters(); off != 0 || l7 != 0 || cf != 0 || okCnt != 1 {
		t.Fatalf("unexpected counters after healthy: %d %d %d %d", off, l7, cf, okCnt)
	}
	if m.PortalRemaining(at) != 0 {
		t.Fatalf("expected 0 portal remaining after healthy")
	}

	// Escalate NoIP past OfflineLimit -> Recovering with connect action.
	noIP := func(when time.Time) Observation {
		o := healthyObs("Office", when)
		o.L3OK = false
		o.L7 = probe.KindSkipped
		o.Link.IPv4 = ""
		return o
	}
	for i := 1; i <= 2; i++ {
		d := m.Observe(noIP(at.Add(time.Duration(i) * 15 * time.Second)))
		if d.State != NoIP || !hasKind(d, ActionRenewDHCP) {
			t.Fatalf("step %d: got state=%s actions=%v", i, d.State, d.Actions)
		}
	}
	dEsc := m.Observe(noIP(at.Add(60 * time.Second)))
	if dEsc.State != Recovering || !hasKind(dEsc, ActionConnect) {
		t.Fatalf("expected escalation to Recovering+Connect, got state=%s actions=%v", dEsc.State, dEsc.Actions)
	}

	// NoteRecoverFailure adds cooldown on repeated failures.
	for i := 0; i < cfg.MaxRetries+1; i++ {
		m.NoteRecoverFailure(Action{Kind: ActionFailover, SSID: "Office"}, "failover", false, at.Add(2*time.Minute))
	}
	if len(m.Cooldowns(at.Add(2*time.Minute))) == 0 {
		t.Fatal("expected cooldown after repeated NoteRecoverFailure")
	}
	_ = m.LastRecovery()
}

func TestPortalHelperExtensionsAndFailover(t *testing.T) {
	cfg := testCfg()
	cfg.FailoverEnabled = true
	m := New(cfg)
	at := time.Unix(2000, 0)

	m.Observe(healthyObs("Hotel", at))

	// Portal detected -> grace starts; helper login_in_progress extends grace.
	o1 := portalObs("Hotel", at.Add(10*time.Second))
	o1.Helper = HelperLoginInProgress
	d1 := m.Observe(o1)
	if d1.State != PortalGrace {
		t.Fatalf("d1 state = %s, want portal_grace", d1.State)
	}
	if m.PortalRemaining(at.Add(10*time.Second)) <= 0 {
		t.Fatal("expected positive PortalRemaining during grace")
	}

	// Helper login_failed stops grace early; with backup candidate and failover enabled -> Failover.
	o2 := portalObs("Hotel", at.Add(20*time.Second))
	o2.Helper = HelperLoginFailed
	o2.Candidate = &wifi.SavedProfile{SSID: "Backup", Priority: 1}
	m.Observe(o2)
	o3 := portalObs("Hotel", at.Add(25*time.Second))
	o3.Candidate = &wifi.SavedProfile{SSID: "Backup", Priority: 1}
	d3 := m.Observe(o3)
	if d3.State != Failover && d3.State != PortalBlocked {
		t.Fatalf("expected Failover or PortalBlocked after login_failed, got %s", d3.State)
	}
}

func TestBackoffCapsAtMaxBackoff(t *testing.T) {
	cfg := testCfg()
	cfg.IntervalSec = 10
	cfg.MaxBackoffSec = 60
	m := New(cfg)
	if got := m.backoff(10); got != 60*time.Second {
		t.Fatalf("backoff(10) = %s, want 60s cap", got)
	}
}

func TestL7ExhaustedAndFailoverAndConnectionLadderEscalation(t *testing.T) {
	// 1. L7 exhaustion -> Failover when enabled and candidate present.
	cfg := testCfg()
	cfg.FailoverEnabled = true
	cfg.OfflineLimit = 1
	cfg.MaxRetries = 1
	cfg.PortalGraceSec = 0
	m := New(cfg)
	at := time.Unix(3000, 0)
	m.Observe(healthyObs("Main", at))

	var sawFailover bool
	for i := 1; i <= 6; i++ {
		o := deadObs("Main", at.Add(time.Duration(i)*20*time.Second))
		o.Candidate = &wifi.SavedProfile{SSID: "Backup", Priority: 1}
		d := m.Observe(o)
		if d.State == Failover && hasKind(d, ActionFailover) {
			sawFailover = true
			break
		}
	}
	if !sawFailover {
		t.Fatal("expected L7 failover to Backup")
	}

	// 2. L7 exhaustion without failover -> L7Exhausted slow retry.
	cfg2 := testCfg()
	cfg2.FailoverEnabled = false
	cfg2.OfflineLimit = 1
	cfg2.MaxRetries = 1
	cfg2.PortalGraceSec = 0
	m2 := New(cfg2)
	m2.Observe(healthyObs("Solo", at))
	var sawExhausted bool
	for i := 1; i <= 6; i++ {
		d := m2.Observe(deadObs("Solo", at.Add(time.Duration(i)*20*time.Second)))
		if d.State == L7Exhausted {
			sawExhausted = true
			break
		}
	}
	if !sawExhausted {
		t.Fatal("expected L7Exhausted without failover")
	}

	// 3. Link-lost failover + connectionLadder stages up to radio cycle.
	cfg3 := testCfg()
	cfg3.SSID = "Target"
	cfg3.FailoverEnabled = true
	cfg3.MaxRetries = 2
	cfg3.RadioAfter = 2
	m3 := New(cfg3)
	m3.Observe(healthyObs("Target", at))
	var sawLinkFailover bool
	for i := 1; i <= 5; i++ {
		o := Observation{
			At:        at.Add(time.Duration(i) * 20 * time.Second),
			Link:      wifi.LinkStatus{},
			L2OK:      false,
			Candidate: &wifi.SavedProfile{SSID: "Alt", Priority: 1},
		}
		d := m3.Observe(o)
		if d.State == Failover && hasKind(d, ActionFailover) {
			sawLinkFailover = true
			break
		}
	}
	if !sawLinkFailover {
		t.Fatal("expected link-lost failover")
	}

	// Direct connectionLadder stages cover connect, disconnect_connect, reconnect_device, cycle_radio.
	mLadder := New(cfg3)
	for _, attempt := range []int{1, 2, 3, 4} {
		act := mLadder.connectionLadder("Target", attempt, at)
		if act.Kind == "" {
			t.Fatalf("attempt %d returned empty action", attempt)
		}
	}
}

func TestPortalExpiryAndHelperExtensionsAndFailbackGuards(t *testing.T) {
	cfg := testCfg()
	cfg.SSID = "Primary"
	cfg.FailoverEnabled = true
	cfg.FailbackEnabled = true
	cfg.FailbackStablePolls = 2
	cfg.FailbackMinSec = 60
	m := New(cfg)
	at := time.Unix(5000, 0)

	// Mark portal network and verify 24h expiry clears it.
	m.markPortal("Cafe", at)
	if !m.isPortalNetwork("Cafe", at.Add(time.Hour)) {
		t.Fatal("Cafe should still be portal-marked after 1h")
	}
	if m.isPortalNetwork("Cafe", at.Add(25*time.Hour)) {
		t.Fatal("Cafe should expire from portalNetworks after 24h")
	}

	// Helper extension via HelperPortalLoginNeeded.
	m.Observe(healthyObs("Cafe", at))
	o := portalObs("Cafe", at.Add(5*time.Second))
	o.Helper = HelperPortalLoginNeeded
	m.Observe(o)
	m.applyHelperExtension(at.Add(10*time.Second), HelperPortalLoginNeeded)
	m.applyHelperExtension(at.Add(15*time.Second), HelperCaptchaRequired)

	// RSSIDBM is the signal of the network in use. A weak backup is a reason to
	// return home, not to stay; an invisible primary is the real blocker.
	returns := func(visible []string) bool {
		m2 := New(cfg)
		m2.failoverFrom, m2.failoverTo, m2.failoverAt = "Primary", "Backup", at
		for i := 0; i < 6; i++ {
			ob := healthyObs("Backup", at.Add(time.Duration(i)*30*time.Second))
			ob.Visible = visible
			ob.RSSIDBM = -95
			if hasKind(m2.Observe(ob), ActionConnect) {
				return true
			}
		}
		return false
	}
	if !returns([]string{"Primary"}) {
		t.Fatal("weak backup signal must not block the return to Primary")
	}
	if returns([]string{"Other"}) {
		t.Fatal("returned to a network that is not visible")
	}

	// Restore with unknown state and nil maps resets safely to Init with initialized maps.
	m3 := New(cfg)
	m3.Restore(PersistedState{State: "bogus"})
	if m3.State() != Init {
		t.Fatalf("Restore bogus state = %q, want init", m3.State())
	}
	snapEmpty := m3.Snapshot(time.Time{})
	if snapEmpty.State != Init {
		t.Fatalf("Snapshot(zero).State = %q, want init", snapEmpty.State)
	}

	// Empty SSID guards and l7Ladder escalation up to radio cycle.
	m3.addCooldown("", at)
	if _, ok := m3.cooldownUntil("", at); ok {
		t.Fatal("empty SSID should not have cooldown")
	}
	m3.NoteRecoverFailure(Action{Kind: ActionFailover}, "failover", false, at)
	m3.markPortal("", at)
	if m3.isPortalNetwork("", at) {
		t.Fatal("empty SSID should not be portal network")
	}
	for _, attempt := range []int{1, 2, 3, 4} {
		act := m3.l7Ladder("Primary", attempt, at)
		if act.Kind == "" {
			t.Fatalf("l7Ladder(%d) returned empty action", attempt)
		}
	}
	if _, ok := m3.shouldFailback(healthyObs("Primary", at), at, "Primary"); ok {
		t.Fatal("shouldFailback must not trigger when already on Primary")
	}
	// Portal-marked network with PortalGraceSec=0 goes straight to PortalBlocked / renew_dhcp guard.
	cfgNoGrace := testCfg()
	cfgNoGrace.PortalGraceSec = 0
	cfgNoGrace.PortalSSIDs = []string{"StrictPortal"}
	m4 := New(cfgNoGrace)
	m4.Observe(healthyObs("StrictPortal", at))
	d4 := m4.Observe(portalObs("StrictPortal", at.Add(10*time.Second)))
	if d4.State != PortalBlocked && d4.State != PortalGrace {
		t.Fatalf("strict portal state = %s", d4.State)
	}
	// Second portal observation within cooldown stays PortalBlocked without renew_dhcp.
	d5 := m4.Observe(portalObs("StrictPortal", at.Add(20*time.Second)))
	if d5.State != PortalBlocked || hasKind(d5, ActionRenewDHCP) {
		t.Fatalf("second portal obs within cooldown = %s actions=%v", d5.State, d5.Actions)
	}

	// ParseHelperStatus additional GSB states and empty input.
	if got := ParseHelperStatus(""); got != HelperUnknown {
		t.Fatalf("ParseHelperStatus empty = %s", got)
	}
	if got := ParseHelperStatus(`{"state":"locked"}`); got != HelperLoginFailed {
		t.Fatalf("ParseHelperStatus locked = %s", got)
	}
	if got := ParseHelperStatus(`{"state":"portal_rejected_credentials"}`); got != HelperLoginFailed {
		t.Fatalf("ParseHelperStatus portal_rejected_credentials = %s", got)
	}

	// shouldFailback blocked when primary is in cooldown.
	m5 := New(cfg)
	m5.AddCooldown("Primary", at)
	for i := 0; i < 4; i++ {
		ob := healthyObs("Backup", at.Add(time.Duration(i)*30*time.Second))
		ob.Visible = []string{"Primary"}
		ob.RSSIDBM = -50
		if d := m5.Observe(ob); hasKind(d, ActionConnect) {
			t.Fatalf("primary in cooldown should block failback at i=%d", i)
		}
	}
}
