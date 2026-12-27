// Package wifi abstracts operating-system specific Wi-Fi control.
package wifi

import (
	"context"
	"errors"
	"time"
)

// Common adapter errors.
var (
	ErrLocationPermission = errors.New("location permission is required to read Wi-Fi details")
	ErrProfileNotFound    = errors.New("no saved profile for this network")
	ErrNotSupported       = errors.New("operation is not supported on this platform")
	ErrNoDevice           = errors.New("no wireless device found")
)

// L2LinkUnknownLocale is set in LinkStatus.L2Link when netsh output could not
// be classified because the Windows locale is unrecognized and no SSID was
// parsed. State/flow layers treat it as fail-safe (skip recovery).
const L2LinkUnknownLocale = "unknown_locale"

// LinkStatus is a read-only snapshot of the wireless link.
type LinkStatus struct {
	Device           string `json:"device"`
	SSID             string `json:"ssid"`
	BSSID            string `json:"bssid"`
	RSSIDBM          int    `json:"rssi_dbm"`
	IPv4             string `json:"ipv4"`
	IPv6             string `json:"ipv6,omitempty"`
	Gateway          string `json:"gateway"`
	InterfaceUp      bool   `json:"interface_up"`
	RadioOn          bool   `json:"radio_on"`
	RFKillBlocked    bool   `json:"rfkill_blocked"`
	Connected        bool   `json:"connected"`
	PermissionDenied bool   `json:"permission_denied"`
	Metered          bool   `json:"metered"`
	L2Link           string `json:"l2_link"` // link-layer status (ok, no_device, permission_denied, unknown_locale, error)
	L3IP             string `json:"l3_ip"`   // IP address availability (ok, no_ip, error)
}

// HasIP reports whether the interface has a usable IPv4 or global IPv6 address.
func (s LinkStatus) HasIP() bool {
	return s.IPv4 != "" || s.IPv6 != ""
}

// SavedProfile is a known Wi-Fi network.
type SavedProfile struct {
	Name        string `json:"name"`
	SSID        string `json:"ssid"`
	Priority    int    `json:"priority"`
	Active      bool   `json:"active"`
	Autoconnect bool   `json:"autoconnect"`
	Metered     bool   `json:"metered"`
	Security    string `json:"security"`
}

// Adapter is the OS-independent Wi-Fi control surface.
type Adapter interface {
	DetectDevice(ctx context.Context) (string, error)
	Status(ctx context.Context, device string) (LinkStatus, error)
	ListSavedProfiles(ctx context.Context) ([]SavedProfile, error)
	// VisibleSSIDs returns the networks in range: empty = none, nil = unknown.
	VisibleSSIDs(ctx context.Context, device string) ([]string, error)
	SetProfilePriority(ctx context.Context, ssid string, priority int) error
	// SetProfileAutoconnect changes the computer's auto-connect setting of the
	// saved network ssid. Only an explicit user command calls it.
	SetProfileAutoconnect(ctx context.Context, ssid string, on bool) error
	Connect(ctx context.Context, device, ssid string, timeout time.Duration) error
	Disconnect(ctx context.Context, device string) error
	ReconnectDevice(ctx context.Context, device string) error
	RenewDHCP(ctx context.Context, device string) error
	EnsureRadioOn(ctx context.Context) error
	CycleRadio(ctx context.Context, device string) error
	DisablePowerSave(ctx context.Context, device, ssid string) error
}

// New returns the adapter for the current platform.
func New() Adapter { return newPlatformAdapter() }

// Device returns the configured device, or the first detected one.
func Device(ctx context.Context, a Adapter, configured string) (string, error) {
	if configured != "" {
		return configured, nil
	}
	return a.DetectDevice(ctx)
}

// ApproxDBMFromPercent converts a 0-100 signal percentage to an approximate
// dBm value. Used only when the OS exposes percentages but not dBm.
func ApproxDBMFromPercent(percent int) int {
	if percent < 0 {
		percent = 0
	}
	if percent > 100 {
		percent = 100
	}
	return -100 + percent/2
}
