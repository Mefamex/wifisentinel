package wifi

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// MockAdapter is a deterministic in-memory adapter for tests and dry runs.
type MockAdapter struct {
	mu sync.Mutex

	StatusValue       LinkStatus
	StatusErr         error
	Profiles          []SavedProfile
	Visible           []string
	VisibleSignals    []VisibleNetwork
	VisibleSignalsErr error
	ProfilesErr       error

	ConnectErr    error
	DisconnectErr error
	ReconnectErr  error
	RenewErr      error
	RadioErr      error
	CycleErr      error
	PowerSaveErr  error
	PriorityErr   error

	Actions []string
}

// NewMockAdapter returns a mock with a healthy connected link.
func NewMockAdapter() *MockAdapter {
	return &MockAdapter{
		StatusValue: LinkStatus{
			Device:      "wlan0",
			SSID:        "TestNet",
			BSSID:       "00:11:22:33:44:55",
			RSSIDBM:     -55,
			IPv4:        "192.0.2.10",
			Gateway:     "192.0.2.1",
			InterfaceUp: true,
			RadioOn:     true,
			Connected:   true,
		},
	}
}

func (m *MockAdapter) record(action string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Actions = append(m.Actions, action)
}

// TakeActions returns and clears recorded actions.
func (m *MockAdapter) TakeActions() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := append([]string(nil), m.Actions...)
	m.Actions = nil
	return out
}

// SetStatus replaces the fake link status.
func (m *MockAdapter) SetStatus(s LinkStatus) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.StatusValue = s
}

func (m *MockAdapter) DetectDevice(context.Context) (string, error) {
	if m.StatusValue.Device == "" {
		return "", ErrNoDevice
	}
	return m.StatusValue.Device, nil
}

func (m *MockAdapter) Status(context.Context, string) (LinkStatus, error) {
	if m.StatusErr != nil {
		return LinkStatus{}, m.StatusErr
	}
	return m.StatusValue, nil
}

func (m *MockAdapter) VisibleSSIDs(context.Context, string) ([]string, error) {
	return append([]string(nil), m.Visible...), nil
}

func (m *MockAdapter) VisibleNetworks(context.Context, string) ([]VisibleNetwork, error) {
	if m.VisibleSignalsErr != nil {
		return nil, m.VisibleSignalsErr
	}
	if m.VisibleSignals != nil {
		out := make([]VisibleNetwork, len(m.VisibleSignals))
		copy(out, m.VisibleSignals)
		return out, nil
	}
	if m.Visible == nil {
		return nil, nil
	}
	out := make([]VisibleNetwork, 0, len(m.Visible))
	for _, ssid := range m.Visible {
		out = append(out, VisibleNetwork{SSID: ssid})
	}
	return out, nil
}

func (m *MockAdapter) ListSavedProfiles(context.Context) ([]SavedProfile, error) {
	if m.ProfilesErr != nil {
		return nil, m.ProfilesErr
	}
	return append([]SavedProfile(nil), m.Profiles...), nil
}

func (m *MockAdapter) SetProfilePriority(_ context.Context, ssid string, priority int) error {
	m.record(fmt.Sprintf("priority:%s=%d", ssid, priority))
	return m.PriorityErr
}

func (m *MockAdapter) SetProfileAutoconnect(_ context.Context, ssid string, on bool) error {
	m.record(fmt.Sprintf("autoconnect:%s=%t", ssid, on))
	return m.PriorityErr
}

func (m *MockAdapter) Connect(_ context.Context, _, ssid string, _ time.Duration) error {
	m.record("connect:" + ssid)
	if m.ConnectErr != nil {
		return m.ConnectErr
	}
	m.mu.Lock()
	m.StatusValue.SSID = ssid
	m.StatusValue.Connected = true
	m.mu.Unlock()
	return nil
}

func (m *MockAdapter) Disconnect(context.Context, string) error {
	m.record("disconnect")
	return m.DisconnectErr
}

func (m *MockAdapter) ReconnectDevice(context.Context, string) error {
	m.record("reconnect-device")
	return m.ReconnectErr
}

func (m *MockAdapter) RenewDHCP(context.Context, string) error {
	m.record("renew-dhcp")
	return m.RenewErr
}

func (m *MockAdapter) EnsureRadioOn(context.Context) error {
	m.record("radio-on")
	return m.RadioErr
}

func (m *MockAdapter) CycleRadio(context.Context, string) error {
	m.record("cycle-radio")
	return m.CycleErr
}

func (m *MockAdapter) DisablePowerSave(context.Context, string, string) error {
	m.record("disable-power-save")
	return m.PowerSaveErr
}
