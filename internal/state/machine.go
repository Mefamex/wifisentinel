package state

import (
	"strings"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/probe"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

// Machine is the pure state machine.
type Machine struct {
	cfg config.Config

	state           State
	portalUntil     time.Time
	portalExtended  int
	loginHolds      int // checks a running login has delayed a switch
	lastSSID        string
	connectedAt     time.Time
	linkLostAt      time.Time // first reading without a link; zero = connected
	offline         int
	l3Fails         int
	l7Recover       int
	connectFails    int
	consecutiveOK   int
	cooldowns       map[string]time.Time
	portalNetworks  map[string]time.Time // SSID -> last portal seen
	lastRenewPortal map[string]time.Time
	slowRetryMul    map[string]int
	lastRecovery    string
	lastRecoveryAt  time.Time
	lastSlowRetry   time.Time
	lastFailback    time.Time
	observed        bool
	metered         map[string]time.Time // SSID -> last seen metered while connected

	// Set while a backup network chosen by failover is in use.
	failoverFrom string
	failoverTo   string
	failoverAt   time.Time
	failoverHold time.Duration // stay on the backup at least this long
}

// New creates a machine in the INIT state.
func New(cfg config.Config) *Machine {
	return &Machine{
		cfg:             cfg,
		state:           Init,
		cooldowns:       map[string]time.Time{},
		portalNetworks:  map[string]time.Time{},
		lastRenewPortal: map[string]time.Time{},
		slowRetryMul:    map[string]int{},
		metered:         map[string]time.Time{},
	}
}

// State returns the current state.
func (m *Machine) State() State {
	if m.state == "" {
		return Init
	}
	return m.state
}

// SetState forces a state (used by restore and tests).
func (m *Machine) SetState(s State) {
	if ValidState(s) {
		m.state = s
	}
}

// PortalRemaining returns the remaining grace seconds.
func (m *Machine) PortalRemaining(at time.Time) time.Duration {
	if m.portalUntil.IsZero() || !at.Before(m.portalUntil) {
		return 0
	}
	return m.portalUntil.Sub(at)
}

// LastRecovery returns the last recovery label.
func (m *Machine) LastRecovery() string { return m.lastRecovery }

// LastRecoveryAt returns when the last recovery started; zero = unknown.
func (m *Machine) LastRecoveryAt() time.Time { return m.lastRecoveryAt }

// Counters exposes internal counters for status.
func (m *Machine) Counters() (offline, l7Recover, connectFails, consecutiveOK int) {
	return m.offline, m.l7Recover, m.connectFails, m.consecutiveOK
}

func (m *Machine) decide(state State, level, msg string, wait time.Duration, recovery string, actions ...Action) Decision {
	if actions == nil {
		actions = []Action{}
	}
	return Decision{State: state, Actions: actions, Message: msg, Level: level, Wait: wait, Recovery: recovery}
}

// Observe advances the machine by one observation.
func (m *Machine) Observe(obs Observation) Decision {
	if obs.At.IsZero() {
		obs.At = time.Now()
	}
	d := m.observe(obs)
	if d.Recovery != "" {
		m.lastRecovery, m.lastRecoveryAt = d.Recovery, obs.At
	}
	return d
}

func (m *Machine) observe(obs Observation) Decision {
	at := obs.At
	if obs.RSSIDBM == 0 {
		obs.RSSIDBM = obs.Link.RSSIDBM
	}
	m.pruneCooldowns(at)

	current := obs.Link.SSID
	connected := obs.L2OK && current != ""

	// Permission problems must never trigger destructive recovery.
	if obs.Link.PermissionDenied {
		return m.decide(m.State(), "warn", "cannot read Wi-Fi details: grant location permission", 60*time.Second, "")
	}

	// Unrecognized OS locale output must never trigger destructive recovery.
	if obs.Link.L2Link == wifi.L2LinkUnknownLocale {
		return m.decide(m.State(), "warn", "cannot parse Wi-Fi status: unrecognized system locale; skipping recovery", 60*time.Second, "")
	}

	// Without a device every action would fail and use up the hourly limit.
	if obs.NoDevice {
		m.linkLostAt = time.Time{} // link grace starts when the device appears
		m.consecutiveOK = 0
		m.state = Disconnected
		return m.decide(Disconnected, "warn", "no wireless device found; waiting for one", m.cfg.Interval(), "")
	}

	wasObserved := m.observed
	m.observed = true

	if connected {
		m.linkLostAt = time.Time{}
		m.noteNetwork(current, obs.Link.Metered, at)
	} else if m.linkLostAt.IsZero() || obs.Resumed {
		m.linkLostAt = at
	}

	newlyConnected := connected && !strings.EqualFold(current, m.lastSSID)
	if newlyConnected {
		m.lastSSID = current
		m.connectedAt = at
		m.connectFails = 0
		m.l3Fails = 0
		m.offline = 0
		m.l7Recover = 0
		if m.cfg.PortalGraceSec > 0 {
			m.portalUntil = at.Add(m.cfg.PortalGrace())
			m.portalExtended = 0
			m.loginHolds = 0
		}
	}

	if d, ok := m.onHealthy(obs, at, current, connected, wasObserved); ok {
		return d
	}
	m.consecutiveOK = 0
	if newlyConnected {
		m.state = PortalGrace
		return m.decide(PortalGrace, "info", "newly connected; waiting before checking recovery", m.cfg.Interval(), "")
	}
	if d, ok := m.onPortal(obs, at, current); ok {
		return d
	}
	if d, ok := m.onGrace(obs, at); ok {
		return d
	}
	if d, ok := m.onLinkLost(obs, at, current, connected); ok {
		return d
	}
	if d, ok := m.onNoIP(obs, at, current); ok {
		return d
	}
	if d, ok := m.onDNSOnly(obs); ok {
		return d
	}
	return m.onL7Failure(obs, at, current)
}

func (m *Machine) onHealthy(obs Observation, at time.Time, current string, connected, wasObserved bool) (Decision, bool) {
	if !(connected && obs.L3OK && obs.L7 == probe.KindOK) {
		return Decision{}, false
	}
	m.offline = 0
	m.l7Recover = 0
	m.l3Fails = 0
	m.connectFails = 0
	m.consecutiveOK++
	m.portalUntil = time.Time{}
	m.portalExtended = 0
	m.loginHolds = 0
	if ssid := current; ssid != "" {
		m.slowRetryMul[ssid] = 0
		m.clearCooldown(ssid)
	}

	if d, ok := m.shouldFailback(obs, at, current); ok {
		return d, true
	}

	previous := m.state
	m.state = Healthy
	msg := "internet reachable"
	level := "info"
	if previous == Healthy && wasObserved {
		level = "debug"
	} else if previous != Healthy && previous != Init && wasObserved {
		msg = "recovered: internet reachable"
	}
	return m.decide(Healthy, level, msg, m.cfg.Interval(), ""), true
}

func (m *Machine) onGrace(obs Observation, at time.Time) (Decision, bool) {
	if !(obs.L2OK && obs.Link.SSID != "") {
		return Decision{}, false
	}
	if m.state == PortalBlocked || m.portalUntil.IsZero() || !at.Before(m.portalUntil) {
		return Decision{}, false
	}
	if obs.Helper == HelperConnected {
		m.portalUntil = at
		m.state = PortalGrace
		return m.decide(PortalGrace, "info", "helper reports login done; re-checking", 0, ""), true
	}
	m.applyHelperExtension(at, obs.Helper)
	if m.portalUntil.IsZero() || !at.Before(m.portalUntil) {
		return Decision{}, false
	}
	m.state = PortalGrace
	remaining := m.PortalRemaining(at)
	wait := m.cfg.Interval()
	if remaining > 0 && remaining < wait {
		wait = remaining
	}
	return m.decide(PortalGrace, "info", "waiting for network/portal login", wait, ""), true
}

// linkGrace is how long a lost link is left to the user and the OS before the
// first reconnect attempt.
const linkGrace = 10 * time.Second

func (m *Machine) onLinkLost(obs Observation, at time.Time, current string, connected bool) (Decision, bool) {
	// Being on another network than ssid is a choice (of the user, the OS or
	// failover), not a lost link.
	if connected {
		return Decision{}, false
	}
	target := m.LostTarget(obs.Visible)
	if m.cfg.SSID == "" && current != "" {
		target = current
	}

	if target == "" {
		m.state = Disconnected
		return m.decide(Disconnected, "warn", "no wireless connection", m.cfg.Interval(), ""), true
	}

	// The user or the OS may be switching networks right now; connecting at
	// once would cancel that.
	if !obs.Once {
		if left := linkGrace - at.Sub(m.linkLostAt); left > 0 {
			m.state = Disconnected
			return m.decide(Disconnected, "warn", "wireless link lost; giving the system time to reconnect", left, ""), true
		}
	}

	// The link is gone, so switching cannot interrupt anything. This comes
	// before the cooldown check: a backup must not wait for the lost network.
	if m.cfg.FailoverEnabled && obs.Candidate != nil && m.connectFails > 0 && m.connectFails >= m.cfg.MaxRetries {
		m.addCooldown(target, at)
		return m.failover(obs.Candidate.SSID, target, at, m.backupHold(target), "failing over to backup network", "target network unavailable"), true
	}

	if until, cooling := m.cooldownUntil(target, at); cooling {
		m.state = Disconnected
		remaining := until.Sub(at)
		wait := m.cfg.Interval()
		if remaining < wait {
			wait = remaining
		}
		if wait < time.Second {
			wait = time.Second
		}
		return m.decide(Disconnected, "info", "target network is cooling down", wait, ""), true
	}

	m.connectFails++
	m.state = Recovering
	if m.connectFails == 1 {
		m.state = Disconnected
	}
	return m.decide(m.state, "warn", "connecting to target network", m.backoff(m.connectFails), "connect",
		m.connectionLadder(target, m.connectFails, at)), true
}

func (m *Machine) onNoIP(obs Observation, at time.Time, current string) (Decision, bool) {
	if obs.L3OK {
		return Decision{}, false
	}
	// Portal-marked networks are never cut. A backup chosen by failover may be
	// left: nobody is logging in on a network without an address.
	if m.isPortalNetwork(current, at) && !m.onBackup(current) {
		return m.waitPortalNoIP(obs, at, current), true
	}
	m.l3Fails++
	if m.l3Fails <= m.cfg.OfflineLimit {
		m.state = NoIP
		return m.decide(NoIP, "warn", "associated but no IP address", m.cfg.Interval(), "renew_dhcp",
			Action{Kind: ActionRenewDHCP, Reason: "no IP address"}), true
	}
	if m.cfg.FailoverEnabled && obs.Candidate != nil && m.connectFails > 0 && m.connectFails >= m.cfg.MaxRetries {
		m.connectFails = 0
		m.l3Fails = 0
		m.addCooldown(current, at)
		return m.failover(obs.Candidate.SSID, current, at, m.backupHold(current),
			"no IP address after recovery; trying backup network", "no IP address"), true
	}
	target := current
	switch {
	case m.onBackup(current): // a backup without an address is useless; go back
		target = m.cfg.Target(m.failoverFrom)
	case m.preferredInRange(obs, at, current):
		target = m.cfg.SSID
	}
	if !m.onBackup(current) {
		if until, cooling := m.cooldownUntil(target, at); cooling {
			m.state = NoIP
			remaining := until.Sub(at)
			wait := m.cfg.Interval()
			if remaining < wait {
				wait = remaining
			}
			if wait < time.Second {
				wait = time.Second
			}
			return m.decide(NoIP, "info", "target network is cooling down", wait, ""), true
		}
	}
	m.connectFails++
	m.state = Recovering
	return m.decide(Recovering, "warn", "DHCP renewal did not produce an address; escalating", m.backoff(m.connectFails), "connect",
		m.connectionLadder(target, m.connectFails, at)), true
}
