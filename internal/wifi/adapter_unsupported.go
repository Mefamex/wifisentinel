//go:build !linux && !windows && !darwin

package wifi

import (
	"context"
	"fmt"
	"time"
)

type unsupportedAdapter struct{}

func newPlatformAdapter() Adapter { return &unsupportedAdapter{} }

func (a *unsupportedAdapter) DetectDevice(context.Context) (string, error) {
	return "", ErrNoDevice
}

func (a *unsupportedAdapter) Status(context.Context, string) (LinkStatus, error) {
	return LinkStatus{}, fmt.Errorf("%w: %s", ErrNotSupported, "wifi status")
}

func (a *unsupportedAdapter) VisibleSSIDs(context.Context, string) ([]string, error) {
	return nil, ErrNotSupported
}

func (a *unsupportedAdapter) ListSavedProfiles(context.Context) ([]SavedProfile, error) {
	return nil, ErrNotSupported
}

func (a *unsupportedAdapter) SetProfilePriority(context.Context, string, int) error {
	return ErrNotSupported
}

func (a *unsupportedAdapter) SetProfileAutoconnect(context.Context, string, bool) error {
	return ErrNotSupported
}

func (a *unsupportedAdapter) Connect(context.Context, string, string, time.Duration) error {
	return ErrNotSupported
}

func (a *unsupportedAdapter) Disconnect(context.Context, string) error { return ErrNotSupported }

func (a *unsupportedAdapter) ReconnectDevice(context.Context, string) error {
	return ErrNotSupported
}

func (a *unsupportedAdapter) RenewDHCP(context.Context, string) error { return ErrNotSupported }

func (a *unsupportedAdapter) EnsureRadioOn(context.Context) error { return ErrNotSupported }

func (a *unsupportedAdapter) CycleRadio(context.Context, string) error { return ErrNotSupported }

func (a *unsupportedAdapter) DisablePowerSave(context.Context, string, string) error {
	return ErrNotSupported
}
