package probe

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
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

func stubProbeSeams(t *testing.T,
	lookup func(context.Context, string) ([]string, error),
	dial func(context.Context, string, string) (net.Conn, error),
	urls func(context.Context, []string, time.Duration) L7Result,
) {
	t.Helper()
	origLookup, origDial, origURLs := lookupHostFn, directDialFn, probeURLsFn
	if lookup != nil {
		lookupHostFn = lookup
	}
	if dial != nil {
		directDialFn = dial
	}
	if urls != nil {
		probeURLsFn = urls
	}
	t.Cleanup(func() {
		lookupHostFn, directDialFn, probeURLsFn = origLookup, origDial, origURLs
	})
}

func fakePipeConn() net.Conn {
	c1, c2 := net.Pipe()
	_ = c2.Close()
	return c1
}

func TestRunDNSOnlyWhenDirectIPReachable(t *testing.T) {
	mock := wifi.NewMockAdapter()
	mock.SetStatus(wifi.LinkStatus{Device: "wlan0", SSID: "Home", Connected: true, IPv4: "192.168.1.50"})

	var dialCalls atomic.Int32
	stubProbeSeams(t,
		func(context.Context, string) ([]string, error) {
			return nil, &net.DNSError{Err: "i/o timeout", Name: "www.gstatic.com", Server: "100.100.100.100:53", IsTimeout: true}
		},
		func(_ context.Context, network, _ string) (net.Conn, error) {
			if network != "tcp" {
				t.Errorf("direct dial network = %q, want tcp", network)
			}
			dialCalls.Add(1)
			return fakePipeConn(), nil
		},
		nil,
	)

	cfg := config.Default()
	cfg.Probes = []string{"https://www.gstatic.com/generate_204"}
	res, err := Run(context.Background(), mock, "wlan0", cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.L7.Kind != KindDNSOnly {
		t.Fatalf("L7.Kind = %q, want %q (res=%+v)", res.L7.Kind, KindDNSOnly, res)
	}
	if res.Layers.L7DNS != "dead" || res.Layers.L7HTTP != "skipped" {
		t.Fatalf("layers = %+v, want l7_dns=dead l7_http=skipped", res.Layers)
	}
	if dialCalls.Load() == 0 {
		t.Fatal("expected direct-IP dial check to run after DNS failure")
	}
}

func TestRunDNSDeadWhenDirectIPFails(t *testing.T) {
	mock := wifi.NewMockAdapter()
	mock.SetStatus(wifi.LinkStatus{Device: "wlan0", SSID: "Home", Connected: true, IPv4: "192.168.1.50"})

	stubProbeSeams(t,
		func(context.Context, string) ([]string, error) {
			return nil, &net.DNSError{Err: "i/o timeout", Name: "www.gstatic.com", IsTimeout: true}
		},
		func(context.Context, string, string) (net.Conn, error) {
			return nil, errors.New("network is unreachable")
		},
		nil,
	)

	cfg := config.Default()
	cfg.Probes = []string{"https://www.gstatic.com/generate_204"}
	res, err := Run(context.Background(), mock, "wlan0", cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.L7.Kind != KindDNSDead {
		t.Fatalf("L7.Kind = %q, want %q (res=%+v)", res.L7.Kind, KindDNSDead, res)
	}
	if res.Layers.L7DNS != "dead" || res.Layers.L7HTTP != "skipped" {
		t.Fatalf("layers = %+v, want l7_dns=dead l7_http=skipped", res.Layers)
	}
}

func TestRunProbeURLsAllDNSStageChecksDirectIP(t *testing.T) {
	mock := wifi.NewMockAdapter()
	mock.SetStatus(wifi.LinkStatus{Device: "wlan0", SSID: "Home", Connected: true, IPv4: "192.168.1.50"})
	cfg := config.Default()
	cfg.Probes = []string{"https://www.gstatic.com/generate_204"}

	dnsAttempts := L7Result{
		Kind: KindDead,
		URL:  "https://www.gstatic.com/generate_204",
		Err:  "lookup www.gstatic.com: i/o timeout",
		Attempts: []Attempt{
			{Host: "www.gstatic.com", Scheme: "https", Kind: KindDead, Failed: StageDNS, Error: "timeout"},
		},
	}

	t.Run("direct IP succeeds -> KindDNSOnly", func(t *testing.T) {
		stubProbeSeams(t,
			func(context.Context, string) ([]string, error) { return []string{"142.250.0.1"}, nil },
			func(context.Context, string, string) (net.Conn, error) { return fakePipeConn(), nil },
			func(context.Context, []string, time.Duration) L7Result { return dnsAttempts },
		)
		res, err := Run(context.Background(), mock, "wlan0", cfg)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if res.L7.Kind != KindDNSOnly {
			t.Fatalf("L7.Kind = %q, want %q", res.L7.Kind, KindDNSOnly)
		}
		if res.Layers.L7DNS != "dead" || res.Layers.L7HTTP != "skipped" {
			t.Fatalf("layers = %+v, want l7_dns=dead l7_http=skipped", res.Layers)
		}
	})

	t.Run("direct IP fails -> KindDead", func(t *testing.T) {
		stubProbeSeams(t,
			func(context.Context, string) ([]string, error) { return []string{"142.250.0.1"}, nil },
			func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("timeout") },
			func(context.Context, []string, time.Duration) L7Result { return dnsAttempts },
		)
		res, err := Run(context.Background(), mock, "wlan0", cfg)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if res.L7.Kind != KindDead {
			t.Fatalf("L7.Kind = %q, want %q", res.L7.Kind, KindDead)
		}
		if res.Layers.L7HTTP != "dead" {
			t.Fatalf("layers = %+v, want l7_http=dead", res.Layers)
		}
	})
}

func TestRunNonDNSFailureSkipsDirectIP(t *testing.T) {
	mock := wifi.NewMockAdapter()
	mock.SetStatus(wifi.LinkStatus{Device: "wlan0", SSID: "Home", Connected: true, IPv4: "192.168.1.50"})
	cfg := config.Default()
	cfg.Probes = []string{"https://www.gstatic.com/generate_204"}

	var dialCalls atomic.Int32
	stubProbeSeams(t,
		func(context.Context, string) ([]string, error) { return []string{"142.250.0.1"}, nil },
		func(context.Context, string, string) (net.Conn, error) {
			dialCalls.Add(1)
			return fakePipeConn(), nil
		},
		func(context.Context, []string, time.Duration) L7Result {
			return L7Result{
				Kind: KindDead,
				Err:  "connection refused",
				Attempts: []Attempt{
					{Host: "www.gstatic.com", Scheme: "https", Kind: KindDead, Failed: StageTCP, Error: "refused"},
				},
			}
		},
	)

	res, err := Run(context.Background(), mock, "wlan0", cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.L7.Kind != KindDead {
		t.Fatalf("L7.Kind = %q, want %q", res.L7.Kind, KindDead)
	}
	if dialCalls.Load() != 0 {
		t.Fatalf("directDialFn called %d times on TCP failure, want 0", dialCalls.Load())
	}
}

func TestCheckDirectIPFirstSuccessCancelsSlowTarget(t *testing.T) {
	slowCanceled := make(chan struct{})
	stubProbeSeams(t, nil, func(ctx context.Context, _, addr string) (net.Conn, error) {
		if addr == directIPTargets[0] {
			<-ctx.Done()
			close(slowCanceled)
			return nil, ctx.Err()
		}
		return fakePipeConn(), nil
	}, nil)

	start := time.Now()
	if !checkDirectIP(context.Background(), 2*time.Second) {
		t.Fatal("checkDirectIP = false, want true when second target succeeds")
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("checkDirectIP waited %v instead of returning on first success", elapsed)
	}
	select {
	case <-slowCanceled:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("slow dial was not canceled after first success")
	}
}
