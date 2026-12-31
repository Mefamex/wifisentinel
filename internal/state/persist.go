package state

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"time"

	"github.com/Mefamex/wifisentinel/internal/lockfile"
)

// PersistedState is the serializable form of a Machine (runtime.json).
type PersistedState struct {
	SchemaVersion   int                  `json:"schema_version"`
	State           State                `json:"state"`
	UpdatedAt       time.Time            `json:"updated_at"`
	PortalUntil     time.Time            `json:"portal_until,omitempty"`
	PortalExtended  int                  `json:"portal_extended,omitempty"`
	LastSSID        string               `json:"last_ssid,omitempty"`
	ConnectedAt     time.Time            `json:"connected_at,omitempty"`
	Offline         int                  `json:"offline"`
	L3Fails         int                  `json:"l3_fails"`
	L7Recover       int                  `json:"l7_recover"`
	ConnectFails    int                  `json:"connect_fails"`
	ConsecutiveOK   int                  `json:"consecutive_ok"`
	Cooldowns       map[string]time.Time `json:"cooldowns"`
	PortalNetworks  map[string]time.Time `json:"portal_networks,omitempty"`
	LastRenewPortal map[string]time.Time `json:"last_renew_portal,omitempty"`
	SlowRetryMul    map[string]int       `json:"slow_retry_mul,omitempty"`
	LastRecovery    string               `json:"last_recovery,omitempty"`
	LastRecoveryAt  time.Time            `json:"last_recovery_at,omitempty"`
	LastSlowRetry   time.Time            `json:"last_slow_retry,omitempty"`
	LastFailback    time.Time            `json:"last_failback,omitempty"`
	Metered         map[string]time.Time `json:"metered_networks,omitempty"`
	FailoverFrom    string               `json:"failover_from,omitempty"`
	FailoverTo      string               `json:"failover_to,omitempty"`
	FailoverAt      time.Time            `json:"failover_at,omitempty"`
	FailoverHoldSec int                  `json:"failover_hold_sec,omitempty"`
	RateActions     []time.Time          `json:"rate_actions,omitempty"`
	RateRadioCycles []time.Time          `json:"rate_radio_cycles,omitempty"`
	Extra           map[string]any       `json:"-"`
}

// Snapshot captures the machine for persistence.
func (m *Machine) Snapshot(at time.Time) PersistedState {
	if at.IsZero() {
		at = time.Now()
	}
	cooldowns := m.Cooldowns(at)
	portalNetworks := map[string]time.Time{}
	for k, v := range m.portalNetworks {
		portalNetworks[k] = v
	}
	lastRenew := map[string]time.Time{}
	for k, v := range m.lastRenewPortal {
		lastRenew[k] = v
	}
	slow := map[string]int{}
	for k, v := range m.slowRetryMul {
		slow[k] = v
	}
	return PersistedState{
		SchemaVersion:   1,
		State:           m.State(),
		UpdatedAt:       at,
		PortalUntil:     m.portalUntil,
		PortalExtended:  m.portalExtended,
		LastSSID:        m.lastSSID,
		ConnectedAt:     m.connectedAt,
		Offline:         m.offline,
		L3Fails:         m.l3Fails,
		L7Recover:       m.l7Recover,
		ConnectFails:    m.connectFails,
		ConsecutiveOK:   m.consecutiveOK,
		Cooldowns:       cooldowns,
		PortalNetworks:  portalNetworks,
		LastRenewPortal: lastRenew,
		SlowRetryMul:    slow,
		LastRecovery:    m.lastRecovery,
		LastRecoveryAt:  m.lastRecoveryAt,
		LastSlowRetry:   m.lastSlowRetry,
		LastFailback:    m.lastFailback,
		Metered:         maps.Clone(m.metered),
		FailoverFrom:    m.failoverFrom,
		FailoverTo:      m.failoverTo,
		FailoverAt:      m.failoverAt,
		FailoverHoldSec: int(m.failoverHold / time.Second),
	}
}

// Restore rehydrates a snapshot. Unknown states are reset safely.
func (m *Machine) Restore(s PersistedState) {
	if ValidState(s.State) {
		m.state = s.State
	} else {
		m.state = Init
	}
	m.portalUntil = s.PortalUntil
	m.portalExtended = s.PortalExtended
	m.lastSSID = s.LastSSID
	m.connectedAt = s.ConnectedAt
	m.offline = s.Offline
	m.l3Fails = s.L3Fails
	m.l7Recover = s.L7Recover
	m.connectFails = s.ConnectFails
	m.consecutiveOK = s.ConsecutiveOK
	if s.Cooldowns == nil {
		m.cooldowns = map[string]time.Time{}
	} else {
		m.cooldowns = s.Cooldowns
	}
	if s.PortalNetworks == nil {
		m.portalNetworks = map[string]time.Time{}
	} else {
		m.portalNetworks = s.PortalNetworks
	}
	if s.LastRenewPortal == nil {
		m.lastRenewPortal = map[string]time.Time{}
	} else {
		m.lastRenewPortal = s.LastRenewPortal
	}
	if s.SlowRetryMul == nil {
		m.slowRetryMul = map[string]int{}
	} else {
		m.slowRetryMul = s.SlowRetryMul
	}
	m.lastRecovery = s.LastRecovery
	m.lastRecoveryAt = s.LastRecoveryAt
	m.lastSlowRetry = s.LastSlowRetry
	m.lastFailback = s.LastFailback
	m.metered = map[string]time.Time{}
	maps.Copy(m.metered, s.Metered)
	m.failoverFrom = s.FailoverFrom
	m.failoverTo = s.FailoverTo
	m.failoverAt = s.FailoverAt
	m.failoverHold = time.Duration(s.FailoverHoldSec) * time.Second
}

// LoadPersisted reads a runtime file. A missing file is not an error.
func LoadPersisted(path string) (PersistedState, error) {
	var s PersistedState
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return s, err
	}
	if len(data) == 0 {
		return s, nil
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return s, fmt.Errorf("parse %s: %w", path, err)
	}
	return s, nil
}

// SavePersisted atomically writes a runtime snapshot with mode 0600.
func SavePersisted(path string, s PersistedState) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".runtime-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return lockfile.RenameReplacing(tmpName, path)
}
