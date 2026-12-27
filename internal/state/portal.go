package state

import (
	"strings"
	"time"

	"github.com/Mefamex/wifisentinel/internal/probe"
)

// markPortal records that this network presented a captive portal recently.
func (m *Machine) markPortal(ssid string, at time.Time) {
	if ssid == "" {
		return
	}
	m.portalNetworks[ssid] = at
}

// isPortalNetwork reports whether ssid was seen with a portal in the last 24h
// or is listed in the portal_ssids setting.
func (m *Machine) isPortalNetwork(ssid string, at time.Time) bool {
	if ssid == "" {
		return false
	}
	for _, p := range m.cfg.PortalSSIDs {
		if strings.EqualFold(strings.TrimSpace(p), ssid) {
			return true
		}
	}
	if seen, ok := m.portalNetworks[ssid]; ok {
		if at.Sub(seen) < 24*time.Hour {
			return true
		}
		delete(m.portalNetworks, ssid)
	}
	// Case-insensitive match for auto-learned entries.
	for k, v := range m.portalNetworks {
		if strings.EqualFold(k, ssid) {
			if at.Sub(v) < 24*time.Hour {
				return true
			}
			delete(m.portalNetworks, k)
		}
	}
	return false
}

// onPortal handles captive portal observations. A portal network never
// receives disconnect/connect/radio recovery; waiting and at most one
// renew_dhcp per cooldown period are the only options.
func (m *Machine) onPortal(obs Observation, at time.Time, current string) (Decision, bool) {
	if obs.L7 != probe.KindPortal {
		return Decision{}, false
	}
	ssid := current
	if ssid == "" {
		ssid = m.cfg.Target(current)
	}
	m.markPortal(ssid, at)

	if m.cooldownUntilActive(ssid, at) {
		m.state = PortalBlocked
		return m.decide(PortalBlocked, "warn", "portal network in cooldown", m.cooldownWait(), ""), true
	}

	if m.state == PortalBlocked {
		if m.mayLeavePortal(obs, current) {
			// Switching now would cut off a login that is running.
			if obs.Helper == HelperLoginInProgress && m.loginHolds < maxLoginHolds {
				m.loginHolds++
				return m.decide(PortalBlocked, "info", "waiting for portal login", m.cfg.Interval(), ""), true
			}
			return m.failover(obs.Candidate.SSID, ssid, at, 0, "portal still blocked; trying backup network", "captive portal blocked"), true
		}
		return m.decide(PortalBlocked, "warn", "captive portal requires manual login; automatic recovery is paused", m.cooldownWait(), ""), true
	}

	if m.state != PortalGrace {
		// Newly discovered portal; start grace. (new-network grace may have
		// already created a portalUntil; keep whichever is later.)
		if !at.Before(m.portalUntil) {
			m.portalUntil = at.Add(m.cfg.PortalGrace())
			m.portalExtended = 0
			m.loginHolds = 0
		}
		m.state = PortalGrace
		return m.decide(PortalGrace, "info", "captive portal detected; waiting for login", m.cfg.Interval(), ""), true
	}

	m.applyHelperExtension(at, obs.Helper)

	// Helper says login done: re-probe immediately.
	if obs.Helper == HelperConnected {
		m.portalUntil = at
		m.state = PortalGrace
		return m.decide(PortalGrace, "info", "helper reports login done; re-checking", 0, ""), true
	}
	// Helper says login failed/captcha: stop waiting.
	if obs.Helper == HelperCaptchaRequired || obs.Helper == HelperLoginFailed {
		m.portalUntil = at
	}

	if at.Before(m.portalUntil) {
		remaining := m.PortalRemaining(at)
		wait := m.cfg.Interval()
		if remaining > 0 && remaining < wait {
			wait = remaining
		}
		return m.decide(PortalGrace, "info", "waiting for portal login", wait, ""), true
	}

	m.addCooldown(ssid, at)
	if m.mayLeavePortal(obs, current) {
		return m.failover(obs.Candidate.SSID, ssid, at, 0, "portal grace expired; trying backup network", "portal grace expired"), true
	}
	m.state = PortalBlocked
	return m.decide(PortalBlocked, "warn", "portal grace expired; network blocked for one cooldown period", m.cooldownWait(), "portal_blocked"), true
}

// maxLoginHolds bounds how many checks a running login can delay leaving a
// blocked portal, so that a stuck helper cannot hold the network forever.
const maxLoginHolds = 8

// waitPortalNoIP handles a portal-marked network that gave no IP address.
// Without an address the user cannot log in either, so keep asking for one:
// one renew_dhcp per cooldown period. When portal_failover_enabled is on and a
// backup is available, fail over after DHCP renewal fails to produce an address
// instead of staying blocked.
func (m *Machine) waitPortalNoIP(obs Observation, at time.Time, current string) Decision {
	m.l3Fails++
	last := m.lastRenewPortal[current]
	inRenewCooldown := !last.IsZero() && at.Sub(last) < m.cfg.Cooldown()
	if (m.l3Fails > 1 || inRenewCooldown) && m.mayLeavePortal(obs, current) && !m.cooldownUntilActive(current, at) {
		m.l3Fails = 0
		m.addCooldown(current, at)
		return m.failover(obs.Candidate.SSID, current, at, m.backupHold(current),
			"portal-marked network without IP address; trying backup network",
			"no IP address on portal-marked network")
	}
	m.state = PortalBlocked
	if inRenewCooldown {
		return m.decide(PortalBlocked, "warn", "portal-marked network without IP address; waiting before the next DHCP renewal", m.cooldownWait(), "")
	}
	m.lastRenewPortal[current] = at
	return m.decide(PortalBlocked, "warn", "portal-marked network without IP address; renewing DHCP", m.cfg.Interval(), "renew_dhcp",
		Action{Kind: ActionRenewDHCP, Reason: "no IP address on portal-marked network"})
}

// mayLeavePortal reports whether failover may leave a login page. The user may
// be logging in, so this needs its own setting - unless failover itself chose
// this network.
func (m *Machine) mayLeavePortal(obs Observation, current string) bool {
	return m.cfg.FailoverEnabled && obs.Candidate != nil &&
		(m.cfg.PortalFailoverEnabled || m.onBackup(current))
}

func (m *Machine) applyHelperExtension(at time.Time, helper HelperStatus) {
	switch helper {
	case HelperLoginInProgress, HelperPortalLoginNeeded:
		grace := m.cfg.PortalGrace()
		if m.portalExtended < 3 && m.portalUntil.Sub(at) < grace/2 {
			m.portalUntil = at.Add(grace / 2)
			m.portalExtended++
		}
	case HelperCaptchaRequired, HelperLoginFailed:
		m.portalUntil = at
	}
}

func (m *Machine) cooldownUntilActive(ssid string, at time.Time) bool {
	_, cooling := m.cooldownUntil(ssid, at)
	return cooling
}
