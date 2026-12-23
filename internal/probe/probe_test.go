package probe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

// slowAdapter delays Status so Run has a measurable duration.
type slowAdapter struct {
	*wifi.MockAdapter
	delay time.Duration
}

func (s slowAdapter) Status(ctx context.Context, device string) (wifi.LinkStatus, error) {
	time.Sleep(s.delay)
	return s.MockAdapter.Status(ctx, device)
}

func TestRunDurationIsMilliseconds(t *testing.T) {
	mock := wifi.NewMockAdapter()
	mock.StatusValue.Connected = false // stop after L2: no network access in tests
	adapter := slowAdapter{MockAdapter: mock, delay: 50 * time.Millisecond}

	res, err := Run(context.Background(), adapter, "", config.Default())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	// 50ms of work must be reported as ~50, not 50_000_000 (nanoseconds).
	if res.DurationMS < 40 || res.DurationMS > 5000 {
		t.Fatalf("DurationMS = %d, want milliseconds in [40, 5000]", res.DurationMS)
	}

	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded struct {
		DurationMS int64 `json:"duration_ms"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.DurationMS != res.DurationMS {
		t.Fatalf("duration_ms = %d, want %d", decoded.DurationMS, res.DurationMS)
	}
}

func TestRunPopulatesLinkLayerFields(t *testing.T) {
	mock := wifi.NewMockAdapter()
	mock.SetStatus(wifi.LinkStatus{Device: "wlan0", SSID: "Home", Connected: true, IPv4: ""})

	res, err := Run(context.Background(), mock, "wlan0", config.Default())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Link.L2Link != "ok" || res.Layers.L2Link != "ok" {
		t.Fatalf("L2Link link=%q layers=%q, want ok", res.Link.L2Link, res.Layers.L2Link)
	}
	if res.Link.L3IP != "no_ip" || res.Layers.L3IP != "no_ip" {
		t.Fatalf("L3IP link=%q layers=%q, want no_ip", res.Link.L3IP, res.Layers.L3IP)
	}
}

func TestRunIPv6OnlyTreatsL3AsOK(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	mock := wifi.NewMockAdapter()
	mock.SetStatus(wifi.LinkStatus{
		Device:    "wlan0",
		SSID:      "IPv6Net",
		Connected: true,
		IPv4:      "",
		IPv6:      "2001:db8::10",
	})
	cfg := config.Default()
	cfg.Probes = []string{srv.URL + "/generate_204"}

	res, err := Run(context.Background(), mock, "wlan0", cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !res.L2OK {
		t.Fatalf("L2OK = false, want true")
	}
	if !res.L3OK {
		t.Fatalf("L3OK = false on IPv6-only network, want true")
	}
	if res.Link.L3IP != "ok" || res.Layers.L3IP != "ok" {
		t.Fatalf("L3IP link=%q layers=%q, want ok", res.Link.L3IP, res.Layers.L3IP)
	}
	if res.L7.Kind != KindOK {
		t.Fatalf("L7.Kind = %q, want %q (err=%q)", res.L7.Kind, KindOK, res.L7.Err)
	}
}
