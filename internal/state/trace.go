package state

import (
	"strings"
	"time"
)

// Trace holds the values behind a decision. They are copied out for the log;
// nothing in this package reads them back.
type Trace struct {
	State         State
	Offline       int // failed internet checks in a row
	NoIP          int // checks without an IPv4 address in a row
	L7Recover     int // internet recovery attempts
	ConnectFails  int
	ConsecutiveOK int
	LinkLostFor   time.Duration
	PortalLeft    time.Duration // rest of the login waiting time
	Cooldown      time.Duration // rest of the cooldown of the network in question
	OnBackup      bool          // on a network that failover chose
}

// Trace returns the counters at a point in time without changing anything.
func (m *Machine) Trace(at time.Time) Trace {
	t := Trace{
		State: m.State(), Offline: m.offline, NoIP: m.l3Fails, L7Recover: m.l7Recover,
		ConnectFails: m.connectFails, ConsecutiveOK: m.consecutiveOK,
		PortalLeft: m.PortalRemaining(at), OnBackup: m.onBackup(m.lastSSID),
	}
	if !m.linkLostAt.IsZero() {
		t.LinkLostFor = at.Sub(m.linkLostAt)
	}
	for ssid, until := range m.cooldowns {
		if strings.EqualFold(ssid, m.lastSSID) && until.After(at) {
			t.Cooldown = until.Sub(at)
		}
	}
	return t
}
