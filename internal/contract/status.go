package contract

// Layers is the per-layer diagnostic view used by status and probe.
type Layers struct {
	L2Link string `json:"l2_link"`
	L3IP   string `json:"l3_ip"`
	L7DNS  string `json:"l7_dns"`
	L7HTTP string `json:"l7_http"`
}

// Details is the extended status payload.
type Details struct {
	Device                  string         `json:"device"`
	TargetSSID              string         `json:"target_ssid"`
	CurrentSSID             string         `json:"current_ssid"`
	RSSIDBM                 int            `json:"rssi_dbm"`
	IPv4                    string         `json:"ipv4"`
	IPv6                    string         `json:"ipv6,omitempty"`
	Gateway                 string         `json:"gateway"`
	InterfaceUp             bool           `json:"interface_up"`
	RadioOn                 bool           `json:"radio_on"`
	RFKillBlocked           bool           `json:"rfkill_blocked"`
	PermissionDenied        bool           `json:"permission_denied"`
	Metered                 bool           `json:"metered"`
	Layers                  Layers         `json:"layers"`
	PortalGraceRemainingSec int            `json:"portal_grace_remaining_sec"`
	L7RecoverAttempts       int            `json:"l7_recover_attempts"`
	ConnectFailures         int            `json:"connect_failures"`
	ConsecutiveHealthy      int            `json:"consecutive_healthy"`
	Cooldowns               map[string]int `json:"cooldowns"`
	Priority                []string       `json:"priority"`
	Mode                    string         `json:"mode"`
	LastRecovery            string         `json:"last_recovery"`
	LastRecoveryAt          string         `json:"last_recovery_at"` // RFC 3339; empty = unknown
	ProbeURL                string         `json:"probe_url"`
	UntrustedFields         []string       `json:"untrusted_fields"`
}

// Snapshot is the `status --json` payload shared by every NerveDispatch plugin.
type Snapshot struct {
	SchemaVersion int     `json:"schema_version"`
	Version       string  `json:"version"`
	Running       bool    `json:"running"`
	State         string  `json:"state"`
	LastCheckAt   string  `json:"last_check_at"`
	LastError     string  `json:"last_error"`
	Details       Details `json:"details"`
}
