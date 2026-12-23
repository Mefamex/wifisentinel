package state

import (
	"fmt"
	"strings"
	"time"

	"github.com/Mefamex/wifisentinel/internal/probe"
)

// onDNSOnly handles a DNS/VPN failure where direct IP reachability confirms
// the Wi-Fi link and internet path still work. Log the problem and leave the
// Wi-Fi untouched (docs/ASKED/dns-failure.md).
func (m *Machine) onDNSOnly(obs Observation) (Decision, bool) {
	if obs.L7 != probe.KindDNSOnly {
		return Decision{}, false
	}
	m.offline = 0
	if m.state != PortalBlocked {
		m.state = L7Degraded
	}
	return m.decide(m.state, "warn", "DNS/VPN failure; Wi-Fi is working, skipping recovery", m.cfg.Interval(), ""), true
}

// onL7Failure handles dead or DNS-broken internet on an otherwise connected,
// IP-bearing, non-portal network.
func (m *Machine) onL7Failure(obs Observation, at time.Time, current string) Decision {
	target := current // repair the network in use, also when it is not ssid

	// One failed check is not a reason to act, on any kind of network.
	portal := m.isPortalNetwork(current, at)
	m.offline++
	if m.offline < m.cfg.OfflineLimit && !(portal && m.state == PortalBlocked) {
		m.state = L7Degraded
		return m.decide(L7Degraded, "warn", fmt.Sprintf("internet check failed (%d/%d)", m.offline, m.cfg.OfflineLimit), m.cfg.Interval(), "")
	}

	// H1: portal-marked networks never enter disruptive recovery. At most one
	// renew_dhcp per cooldown period; otherwise wait.
	if portal {
		m.state = PortalBlocked
		if m.cooldownUntilActive(target, at) {
			return m.decide(PortalBlocked, "warn", "portal-marked network in cooldown; not recovering", m.cooldownWait(), "")
		}
		last := m.lastRenewPortal[current]
		if !last.IsZero() && at.Sub(last) < m.cfg.Cooldown() {
			m.addCooldown(current, at)
			return m.decide(PortalBlocked, "warn", "portal-marked network; no internet; already renewed", m.cooldownWait(), "")
		}
		m.lastRenewPortal[current] = at
		m.addCooldown(current, at)
		return m.decide(PortalBlocked, "warn", "portal-marked network without internet; one DHCP renewal", m.cfg.Interval(), "renew_dhcp",
			Action{Kind: ActionRenewDHCP, Reason: "portal-marked network DHCP renewal"})
	}

	// The user joined another network than ssid and it has no internet.
	if m.preferredInRange(obs, at, current) {
		m.offline = 0
		m.state = Recovering
		return m.decide(Recovering, "warn", "no internet here; returning to preferred network", m.cfg.Interval(), "failback",
			Action{Kind: ActionConnect, SSID: m.cfg.SSID, Reason: "network in use has no internet"})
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
	m.lastSlowRetry = at
	wait := m.slowRetryWait(target)

	if m.cfg.FailoverEnabled && obs.Candidate != nil {
		// The network is visible but has no internet. Stay on the backup
		// longer each time, so the two networks do not alternate forever.
		m.slowRetryMul[target]++
		return m.failover(obs.Candidate.SSID, target, at, wait, "recovery exhausted; trying backup network", "recovery attempts exhausted")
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

// firstBackoff is the pause after the first failed attempt. A router needs
// longer than a few seconds to come back, so shorter pauses only waste the
// hourly action budget.
const firstBackoff = 10 * time.Second

// backoff returns 10, 20, 40 ... seconds, up to max_backoff_sec.
func (m *Machine) backoff(fails int) time.Duration {
	if fails < 1 {
		fails = 1
	}
	if fails > 12 {
		fails = 12
	}
	return min(firstBackoff<<uint(fails-1), m.cfg.MaxBackoff())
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
