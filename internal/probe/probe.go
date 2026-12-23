// Package probe performs layered (L2/L3/L7) health measurements without
// changing the network.
package probe

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/contract"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

// Kind is the outcome of the L7 check.
type Kind string

const (
	KindOK      Kind = "ok"
	KindPortal  Kind = "portal"
	KindDead    Kind = "dead"
	KindDNSDead Kind = "dns_dead"
	KindDNSOnly Kind = "dns_only"
	KindSkipped Kind = "skipped"
)

// directIPTimeout bounds the direct-IP reachability probe run after a DNS
// failure to distinguish a broken resolver/VPN from a dead Wi-Fi link.
const directIPTimeout = 2 * time.Second

// directIPTargets are four independent public endpoints (two IPv4 and two IPv6) probed over raw TCP
// without DNS or HTTP proxies. One reachable target proves the Wi-Fi link and
// routing work.
var directIPTargets = []string{
	"1.1.1.1:443",
	"8.8.8.8:443",
	"[2606:4700:4700::1111]:443",
	"[2001:4860:4860::8888]:443",
}

// Seams for hermetic unit tests; production uses standard library defaults.
var (
	lookupHostFn = func(ctx context.Context, host string) ([]string, error) {
		return net.DefaultResolver.LookupHost(ctx, host)
	}
	directDialFn = func(ctx context.Context, network, address string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}
	probeURLsFn = ProbeURLs
)

// L7Result describes the internet reachability check.
type L7Result struct {
	Kind   Kind   `json:"kind"`
	URL    string `json:"url"`
	Status int    `json:"status"`
	Detail string `json:"detail"`
	Err    string `json:"err"`

	Attempts []Attempt `json:"-"` // evidence for the detailed log, one per URL tried
}

// Result is a complete layered measurement.
type Result struct {
	Link       wifi.LinkStatus `json:"link"`
	L2OK       bool            `json:"l2_ok"`
	L3OK       bool            `json:"l3_ok"`
	L7         L7Result        `json:"l7"`
	Layers     contract.Layers `json:"layers"`
	At         time.Time       `json:"at"`
	DurationMS int64           `json:"duration_ms"`
	Err        string          `json:"err"`

	Lookups []Lookup `json:"-"` // evidence for the detailed log
}

// Run measures L2, L3 and L7 in order. It never modifies the network.
func Run(ctx context.Context, adapter wifi.Adapter, device string, cfg config.Config) (Result, error) {
	start := time.Now()
	res := Result{At: start}

	status, err := adapter.Status(ctx, device)
	res.Link = status
	if err != nil {
		res.Err = err.Error()
		switch {
		case errors.Is(err, wifi.ErrLocationPermission), status.PermissionDenied:
			res.Layers.L2Link = "permission_denied"
		case errors.Is(err, wifi.ErrNoDevice):
			res.Layers.L2Link = "no_device"
		default:
			res.Layers.L2Link = "error"
		}
	} else if status.PermissionDenied {
		res.Layers.L2Link = "permission_denied"
	} else if status.Connected {
		res.Layers.L2Link = "ok"
		res.L2OK = true
	} else {
		res.Layers.L2Link = "disconnected"
	}

	if res.L2OK {
		if status.HasIP() {
			res.Layers.L3IP = "ok"
			res.L3OK = true
		} else {
			res.Layers.L3IP = "no_ip"
		}
	} else {
		res.Layers.L3IP = "skipped"
	}
	res.Link.L2Link = res.Layers.L2Link
	res.Link.L3IP = res.Layers.L3IP

	if !res.L2OK || !res.L3OK {
		res.L7 = L7Result{Kind: KindSkipped, Detail: "L2/L3 not ready"}
		res.Layers.L7DNS = "skipped"
		res.Layers.L7HTTP = "skipped"
		res.DurationMS = time.Since(start).Milliseconds()
		return res, nil
	}

	lookups, err := checkDNS(ctx, cfg.Probes, cfg.DNSTimeout())
	res.Lookups = lookups
	if err != nil {
		if checkDirectIP(ctx, directIPBudget(cfg)) {
			res.L7 = L7Result{Kind: KindDNSOnly, Err: err.Error(), Detail: "DNS resolution failed; direct IP reachable"}
		} else {
			res.L7 = L7Result{Kind: KindDNSDead, Err: err.Error(), Detail: "DNS resolution failed"}
		}
		res.Layers.L7DNS = "dead"
		res.Layers.L7HTTP = "skipped"
		res.DurationMS = time.Since(start).Milliseconds()
		return res, nil
	}
	res.Layers.L7DNS = "ok"

	l7 := probeURLsFn(ctx, cfg.Probes, cfg.HTTPTimeout())
	if l7.Kind == KindDead && allAttemptsFailedAtDNS(l7.Attempts) {
		if checkDirectIP(ctx, directIPBudget(cfg)) {
			l7.Kind = KindDNSOnly
			l7.Detail = "DNS resolution failed; direct IP reachable"
		}
	}
	res.L7 = l7
	switch l7.Kind {
	case KindOK:
		res.Layers.L7HTTP = "ok"
	case KindPortal:
		res.Layers.L7HTTP = "portal"
	case KindDead:
		res.Layers.L7HTTP = "dead"
	case KindDNSOnly:
		res.Layers.L7DNS = "dead"
		res.Layers.L7HTTP = "skipped"
	default:
		res.Layers.L7HTTP = string(l7.Kind)
	}

	res.DurationMS = time.Since(start).Milliseconds()
	return res, nil
}

// CheckDNS resolves the host of the first probe URL.
func CheckDNS(ctx context.Context, probes []string, timeout time.Duration) error {
	_, err := checkDNS(ctx, probes, timeout)
	return err
}

func checkDNS(ctx context.Context, probes []string, timeout time.Duration) (lookups []Lookup, err error) {
	if len(probes) == 0 {
		return nil, fmt.Errorf("no probes configured")
	}
	// DNS is tried on all probe hosts in order; one resolvable host is enough.
	var lastErr error
	for _, raw := range probes {
		host := probeHost(raw)
		if host == "" {
			continue
		}
		if ip := net.ParseIP(host); ip != nil {
			return lookups, nil
		}
		ctx, cancel := context.WithTimeout(ctx, timeout)
		start := time.Now()
		_, err := lookupHostFn(ctx, host)
		cancel()
		lookups = append(lookups, Lookup{Host: host, Took: time.Since(start), Error: ErrorCode(err), Server: DNSServer(err)})
		if err == nil {
			return lookups, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		return lookups, fmt.Errorf("no resolvable probe hosts")
	}
	return lookups, lastErr
}

// FirstHost returns the first probe host that needs DNS, "" when there is none.
func FirstHost(probes []string) string {
	for _, raw := range probes {
		if host := probeHost(raw); host != "" && net.ParseIP(host) == nil {
			return host
		}
	}
	return ""
}

func probeHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// KeepAlive performs one lightweight request to the first probe URL.
func KeepAlive(ctx context.Context, cfg config.Config) error {
	if len(cfg.Probes) == 0 {
		return fmt.Errorf("no probes configured")
	}
	l7 := probeURLsFn(ctx, cfg.Probes[:1], cfg.HTTPTimeout())
	if l7.Kind == KindOK {
		return nil
	}
	if l7.Err != "" {
		return errors.New(l7.Err)
	}
	return fmt.Errorf("probe returned %s", l7.Kind)
}

func directIPBudget(cfg config.Config) time.Duration {
	d := directIPTimeout
	if httpTimeout := cfg.HTTPTimeout(); httpTimeout > 0 && httpTimeout < d {
		d = httpTimeout
	}
	return d
}

// checkDirectIP dials directIPTargets in parallel over raw TCP (no DNS, no
// proxy) and returns true as soon as any target completes a handshake.
func checkDirectIP(ctx context.Context, timeout time.Duration) bool {
	if ctx.Err() != nil || len(directIPTargets) == 0 {
		return false
	}
	if timeout <= 0 {
		timeout = directIPTimeout
	}
	dialCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	dial := directDialFn
	results := make(chan bool, len(directIPTargets))
	for _, target := range directIPTargets {
		go func(addr string) {
			conn, err := dial(dialCtx, "tcp", addr)
			if err == nil {
				_ = conn.Close()
				results <- true
				return
			}
			results <- false
		}(target)
	}
	for range directIPTargets {
		if <-results {
			cancel()
			return true
		}
	}
	return false
}

func allAttemptsFailedAtDNS(attempts []Attempt) bool {
	if len(attempts) == 0 {
		return false
	}
	for _, a := range attempts {
		if a.Failed != StageDNS {
			return false
		}
	}
	return true
}
