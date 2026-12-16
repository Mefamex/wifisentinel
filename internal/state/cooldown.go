package state

import (
	"strings"
	"time"
)

// Cooldowns returns a copy of the active per-SSID cooldowns.
func (m *Machine) Cooldowns(at time.Time) map[string]time.Time {
	out := map[string]time.Time{}
	for ssid, until := range m.cooldowns {
		if at.Before(until) {
			out[ssid] = until
		}
	}
	return out
}

func (m *Machine) addCooldown(ssid string, at time.Time) {
	if ssid == "" || m.cfg.Cooldown() <= 0 {
		return
	}
	m.cooldowns[ssid] = at.Add(m.cfg.Cooldown())
}

// AddCooldown records a cooldown for ssid, e.g. after a failed attempt.
func (m *Machine) AddCooldown(ssid string, at time.Time) { m.addCooldown(ssid, at) }

func (m *Machine) cooldownUntil(ssid string, at time.Time) (time.Time, bool) {
	for k, until := range m.cooldowns {
		if !strings.EqualFold(k, ssid) {
			continue
		}
		if !at.Before(until) {
			delete(m.cooldowns, k)
			return time.Time{}, false
		}
		return until, true
	}
	return time.Time{}, false
}

// clearCooldown ends the cooldown of a network that works again.
func (m *Machine) clearCooldown(ssid string) {
	for k := range m.cooldowns {
		if strings.EqualFold(k, ssid) {
			delete(m.cooldowns, k)
		}
	}
}

func (m *Machine) cooldownExpired(ssid string, at time.Time) bool {
	_, cooling := m.cooldownUntil(ssid, at)
	return !cooling
}

func (m *Machine) pruneCooldowns(at time.Time) {
	for ssid, until := range m.cooldowns {
		if !at.Before(until) {
			delete(m.cooldowns, ssid)
		}
	}
}
