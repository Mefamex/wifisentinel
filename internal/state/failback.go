package state

import (
	"strings"
	"time"
)

// shouldFailback implements hysteresis for returning to the preferred network.
// It never disrupts a working backup connection unless:
//   - failover and failback are both enabled,
//   - the hold time set by the last failover has passed,
//   - the preferred network is currently visible in the last scan,
//   - it is not in cooldown,
//   - enough consecutive healthy polls have elapsed on the backup,
//   - the minimum wait since the last failback/failover has passed.
func (m *Machine) shouldFailback(obs Observation, at time.Time, current string) (Decision, bool) {
	primary := m.cfg.SSID
	if primary == "" && m.onBackup(current) {
		// No ssid configured: return to the network failover started from.
		primary = m.failoverFrom
	}
	if primary == "" || current == "" || strings.EqualFold(current, primary) {
		return Decision{}, false
	}
	if !m.cfg.FailoverEnabled || !m.cfg.FailbackEnabled {
		return Decision{}, false
	}
	if !m.cooldownExpired(primary, at) {
		return Decision{}, false
	}
	if m.onBackup(current) && at.Sub(m.failoverAt) < m.failoverHold {
		return Decision{}, false
	}
	if m.consecutiveOK < m.cfg.FailbackStablePolls {
		return Decision{}, false
	}
	if !m.lastFailback.IsZero() && at.Sub(m.lastFailback) < m.cfg.FailbackMin() {
		return Decision{}, false
	}
	if obs.Visible != nil {
		if !containsFold(obs.Visible, primary) {
			return Decision{}, false
		}
	} else {
		// Cannot verify visibility -> do not disrupt a working backup.
		return Decision{}, false
	}
	m.lastFailback = at
	m.consecutiveOK = 0
	m.state = Recovering
	return m.decide(Recovering, "info", "returning to preferred network", m.cfg.Interval(), "failback",
		Action{Kind: ActionConnect, SSID: primary, Reason: "failback to preferred network"}), true
}

// NoteRecoverFailure records a failed recovery action. Reconnecting to the
// current target keeps trying with growing pauses; the network gets a cooldown
// only after max_retries failures. A failed switch to another network (or an
// action refused by the hourly limit) gets the cooldown at once.
func (m *Machine) NoteRecoverFailure(action Action, recovery string, refused bool, at time.Time) {
	ssid := action.SSID
	if ssid == "" {
		ssid = m.cfg.Target(m.lastSSID)
	}
	switch action.Kind {
	case ActionFailover:
		m.failoverFrom, m.failoverTo, m.failoverHold = "", "", 0
		m.addCooldown(ssid, at)
	case ActionConnect, ActionDisconnectConnect, ActionReconnectDevice, ActionCycleRadio:
		if refused || recovery == "failback" || (recovery == "connect" && m.connectFails >= m.cfg.MaxRetries) {
			m.addCooldown(ssid, at)
		}
		if recovery == "failback" {
			// Every failed return interrupts a working backup; wait longer.
			m.failoverAt, m.failoverHold = at, m.backupHold(ssid)
		}
	}
}

// backupHold is how long to stay on a backup after the link to ssid was lost.
// It doubles while ssid keeps failing (cooldown_sec, 2x, 4x, 8x), so a network
// at the edge of its range does not pull the user back and forth.
func (m *Machine) backupHold(ssid string) time.Duration {
	k := min(max(m.slowRetryMul[ssid], 0), 3)
	m.slowRetryMul[ssid]++
	return m.cfg.Cooldown() << uint(k)
}

// LostTarget is the network the machine reconnects to when no link exists.
func (m *Machine) LostTarget() string { return m.cfg.Target(m.lastSSID) }

// failover starts a switch from one network to a backup and remembers where to
// return to.
func (m *Machine) failover(to, from string, at time.Time, hold time.Duration, msg, reason string) Decision {
	if m.failoverFrom == "" || !strings.EqualFold(from, m.failoverTo) {
		m.failoverFrom = from
	}
	if strings.EqualFold(m.failoverFrom, to) {
		m.failoverFrom = "" // going back to where we started
	}
	m.failoverTo, m.failoverAt, m.failoverHold = to, at, hold
	m.consecutiveOK = 0
	m.state = Failover
	return m.decide(Failover, "warn", msg, m.cfg.Interval(), "failover",
		Action{Kind: ActionFailover, SSID: to, Reason: reason})
}

// onBackup reports whether ssid is the backup network failover switched to.
func (m *Machine) onBackup(ssid string) bool {
	return ssid != "" && m.failoverFrom != "" && strings.EqualFold(ssid, m.failoverTo)
}

// noteNetwork learns from the network in use: whether it is metered, and
// whether the user (or the OS) has left the backup network.
func (m *Machine) noteNetwork(ssid string, metered bool, at time.Time) {
	for k := range m.metered {
		if strings.EqualFold(k, ssid) {
			delete(m.metered, k)
		}
	}
	if metered {
		m.metered[ssid] = at
	}
	if m.failoverTo != "" && !strings.EqualFold(ssid, m.failoverTo) && m.state != Failover {
		m.failoverFrom, m.failoverTo, m.failoverHold = "", "", 0
	}
}

// MeteredNetworks lists networks that were metered when last used. Phone
// hotspots usually show this only after connecting.
func (m *Machine) MeteredNetworks() []string {
	out := make([]string, 0, len(m.metered))
	for ssid := range m.metered {
		out = append(out, ssid)
	}
	return out
}
