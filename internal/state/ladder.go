package state

import (
	"fmt"
	"strings"
	"time"
)

// onL7Failure handles dead or DNS-broken internet on an otherwise connected,
// IP-bearing, non-portal network.
func (m *Machine) onL7Failure(obs Observation, at time.Time, current string) Decision {
	target := m.cfg.Target(current)
	if target == "" {
		target = current
	}

	// H1: portal-marked networks never enter disruptive recovery. At most one
	// renew_dhcp per cooldown period; otherwise wait.
	if m.isPortalNetwork(current, at) || m.isPortalNetwork(target, at) {
		m.state = PortalBlocked
		if m.cooldownUntilActive(target, at) {
			return m.decide(PortalBlocked, "warn", "portal-marked network in cooldown; not recovering", m.cooldownWait(), "")
		}
		last := m.lastRenewPortal[current]
		if !last.IsZero() && at.Sub(last) < m.cfg.Cooldown() {
			m.addCooldown(current, at)
			return m.decide(PortalBlocked, "warn", "portal-marked network; already renewed; waiting for login", m.cooldownWait(), "")
		}
		m.lastRenewPortal[current] = at
		m.addCooldown(current, at)
		return m.decide(PortalBlocked, "warn", "portal-marked network; one DHCP renewal; waiting for login", m.cfg.Interval(), "renew_dhcp",
			Action{Kind: ActionRenewDHCP, Reason: "portal-marked network DHCP renewal"})
	}

	m.offline++
	if m.offline < m.cfg.OfflineLimit {
		m.state = L7Degraded
		return m.decide(L7Degraded, "warn", fmt.Sprintf("internet check failed (%d/%d)", m.offline, m.cfg.OfflineLimit), m.cfg.Interval(), "")
	}

	if m.cooldownUntilActive(target, at) {
		level := "info"
		if m.state == L7Exhausted {
			level = "debug"
		}
		m.state = L7Exhausted
		return m.decide(L7Exhausted, level, "network in cooldown; waiting", m.cooldownWait(), "")
	}

	// Exhausted networks retry slowly instead of locking forever, with
	// exponential backoff doubling per network up to a four-hour ceiling.
	if m.state == L7Exhausted && !m.lastSlowRetry.IsZero() {
		required := m.slowRetryWait(target)
		if elapsed := at.Sub(m.lastSlowRetry); elapsed < required {
			return m.decide(L7Exhausted, "debug", "waiting for slow retry", required-elapsed, "")
		}
		m.slowRetryMul[target]++
		m.l7Recover = 0
		m.offline = 0
	}

	if m.l7Recover < m.cfg.MaxRetries {
		m.l7Recover++
		m.state = Recovering
		return m.decide(Recovering, "warn", fmt.Sprintf("internet recovery attempt %d/%d", m.l7Recover, m.cfg.MaxRetries), m.backoff(m.l7Recover), "l7_recover",
			m.l7Ladder(target, m.l7Recover, at))
	}

	m.addCooldown(target, at)
	m.lastRecovery = "l7_exhausted"
	m.lastSlowRetry = at
	wait := m.slowRetryWait(target)

	if m.cfg.FailoverEnabled && obs.Candidate != nil {
		m.state = Failover
		return m.decide(Failover, "warn", "recovery exhausted; trying backup network", m.cfg.Interval(), "failover",
			Action{Kind: ActionFailover, SSID: obs.Candidate.SSID, Reason: "recovery attempts exhausted"})
	}
	m.state = L7Exhausted
	return m.decide(L7Exhausted, "error", "recovery exhausted; slow retry scheduled", wait, "l7_exhausted")
}

// connectionLadder returns the disruptive-action ladder. Cooldowns have
// already been checked by callers. Portal-marked networks are handled before
// this point.
func (m *Machine) connectionLadder(target string, fails int, at time.Time) Action {
	if fails <= 0 {
		fails = 1
	}
	switch {
	case fails == 1:
		return Action{Kind: ActionConnect, SSID: target, Reason: "direct connect"}
	case fails == 2:
		return Action{Kind: ActionDisconnectConnect, SSID: target, Reason: "disconnect then connect"}
	case fails >= m.cfg.RadioAfter && fails%m.cfg.RadioAfter == 0:
		return Action{Kind: ActionCycleRadio, SSID: target, Reason: "radio cycle"}
	case fails == 3:
		return Action{Kind: ActionReconnectDevice, SSID: target, Reason: "re-manage device then connect"}
	default:
		return Action{Kind: ActionConnect, SSID: target, Reason: "retry connect"}
	}
}

func (m *Machine) l7Ladder(target string, attempt int, at time.Time) Action {
	switch {
	case attempt == 1:
		return Action{Kind: ActionRenewDHCP, Reason: "cheap DHCP renewal"}
	case attempt == 2:
		return Action{Kind: ActionConnect, SSID: target, Reason: "reconnect Wi-Fi"}
	case attempt >= m.cfg.RadioAfter:
		return Action{Kind: ActionCycleRadio, SSID: target, Reason: "radio cycle"}
	default:
		return Action{Kind: ActionDisconnectConnect, SSID: target, Reason: "disconnect then connect"}
	}
}

func (m *Machine) backoff(fails int) time.Duration {
	if fails < 1 {
		fails = 1
	}
	if fails > 12 {
		fails = 12
	}
	d := time.Duration(1<<uint(fails)) * time.Second
	if d > m.cfg.MaxBackoff() {
		d = m.cfg.MaxBackoff()
	}
	if d < 2*time.Second {
		d = 2 * time.Second
	}
	return d
}

func (m *Machine) slowRetryWait(target string) time.Duration {
	k := m.slowRetryMul[target]
	if k < 0 {
		k = 0
	}
	if k > 3 { // ceiling: slowRetry * 2^3 capped at 4 hours
		k = 3
	}
	wait := m.cfg.SlowRetry() * time.Duration(1<<uint(k))
	if wait > 4*time.Hour {
		wait = 4 * time.Hour
	}
	return wait
}

func (m *Machine) cooldownWait() time.Duration {
	wait := m.cfg.Cooldown()
	if wait <= 0 {
		wait = 60 * time.Second
	}
	if wait > 60*time.Second {
		wait = 60 * time.Second
	}
	return wait
}

func containsFold(list []string, item string) bool {
	for _, v := range list {
		if strings.EqualFold(v, item) {
			return true
		}
	}
	return false
}
