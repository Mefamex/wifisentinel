// Package state implements the deterministic WiFi Sentinel state machine.
// It never touches the network; it only turns observations into actions.
package state

import (
	"strings"
	"time"

	"github.com/Mefamex/wifisentinel/internal/probe"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

// State is the externally visible daemon state.
type State string

const (
	Init          State = "init"
	Healthy       State = "healthy"
	NoIP          State = "no_ip"
	PortalGrace   State = "portal_grace"
	PortalBlocked State = "portal_blocked"
	L7Degraded    State = "l7_degraded"
	Recovering    State = "recovering"
	Failover      State = "failover"
	Disconnected  State = "disconnected"
	L7Exhausted   State = "l7_exhausted"
)

// ValidState reports whether s is a known state.
func ValidState(s State) bool {
	switch s {
	case Init, Healthy, NoIP, PortalGrace, PortalBlocked, L7Degraded, Recovering, Failover, Disconnected, L7Exhausted:
		return true
	default:
		return false
	}
}

// ParseState converts a persisted string to a State, defaulting to Init.
func ParseState(s string) State {
	st := State(strings.ToLower(strings.TrimSpace(s)))
	if ValidState(st) {
		return st
	}
	return Init
}

// ActionKind is a recovery command for the executor.
type ActionKind string

const (
	ActionNone              ActionKind = "none"
	ActionWait              ActionKind = "wait"
	ActionRenewDHCP         ActionKind = "renew_dhcp"
	ActionConnect           ActionKind = "connect"
	ActionDisconnectConnect ActionKind = "disconnect_connect"
	ActionReconnectDevice   ActionKind = "reconnect_device"
	ActionCycleRadio        ActionKind = "cycle_radio"
	ActionFailover          ActionKind = "failover"
	ActionKeepAwake         ActionKind = "keep_awake"
	ActionSlowRetry         ActionKind = "slow_retry"
)

// Action is one executor instruction.
type Action struct {
	Kind   ActionKind `json:"kind"`
	SSID   string     `json:"ssid,omitempty"`
	Reason string     `json:"reason,omitempty"`
}

// Decision is the output of one state machine step.
type Decision struct {
	State    State         `json:"state"`
	Actions  []Action      `json:"actions"`
	Message  string        `json:"message"`
	Level    string        `json:"level"`
	Wait     time.Duration `json:"wait"`
	Recovery string        `json:"recovery,omitempty"`
}

// Observation is one measured cycle.
type Observation struct {
	At        time.Time
	Link      wifi.LinkStatus
	L2OK      bool
	L3OK      bool
	L7        probe.Kind
	L7Err     string
	Helper    HelperStatus
	Candidate *wifi.SavedProfile
	Visible   []string // SSIDs visible in the last scan; nil = unknown
	RSSIDBM   int      // current RSSI; 0 = unknown
	Resumed   bool     // first reading after the computer slept
	Once      bool     // single run: there is no later cycle to wait for
	NoDevice  bool     // no wireless device exists right now
}
