package recover

import (
	"context"
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/wifi"
)

// disconnectCancels cancels while disconnecting, like Ctrl+C at that moment.
type disconnectCancels struct {
	*wifi.MockAdapter
	cancel   context.CancelFunc
	restored *bool
}

func (a disconnectCancels) Disconnect(context.Context, string) error { a.cancel(); return nil }

func (a disconnectCancels) EnsureRadioOn(ctx context.Context) error {
	*a.restored = ctx.Err() == nil
	return nil
}

func TestCancelledDisconnectAndConnectRestoresRadio(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	restored := false
	e := &Executor{Adapter: disconnectCancels{wifi.NewMockAdapter(), cancel, &restored}}
	if err := e.disconnectAndConnect(ctx, "Home"); err == nil {
		t.Error("a cancelled action must report an error")
	}
	if !restored {
		t.Error("the radio was not turned on again")
	}
}
