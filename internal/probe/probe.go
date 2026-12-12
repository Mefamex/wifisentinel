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
	KindSkipped Kind = "skipped"
)

// L7Result describes the internet reachability check.
type L7Result struct {
	Kind   Kind   `json:"kind"`
	URL    string `json:"url"`
	Status int    `json:"status"`
	Detail string `json:"detail"`
	Err    string `json:"err"`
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
		if status.IPv4 != "" {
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

	if err := CheckDNS(ctx, cfg.Probes, cfg.DNSTimeout()); err != nil {
		res.L7 = L7Result{Kind: KindDNSDead, Err: err.Error(), Detail: "DNS resolution failed"}
		res.Layers.L7DNS = "dead"
		res.Layers.L7HTTP = "skipped"
		res.DurationMS = time.Since(start).Milliseconds()
		return res, nil
	}
	res.Layers.L7DNS = "ok"

	l7 := ProbeURLs(ctx, cfg.Probes, cfg.HTTPTimeout())
	res.L7 = l7
	switch l7.Kind {
	case KindOK:
		res.Layers.L7HTTP = "ok"
	case KindPortal:
		res.Layers.L7HTTP = "portal"
	case KindDead:
		res.Layers.L7HTTP = "dead"
	default:
		res.Layers.L7HTTP = string(l7.Kind)
	}

	res.DurationMS = time.Since(start).Milliseconds()
	return res, nil
}

// CheckDNS resolves the host of the first probe URL.
func CheckDNS(ctx context.Context, probes []string, timeout time.Duration) error {
	if len(probes) == 0 {
		return fmt.Errorf("no probes configured")
	}
	// DNS is tried on all probe hosts in order; one resolvable host is enough.
	var lastErr error
	for _, raw := range probes {
		host := probeHost(raw)
		if host == "" {
			continue
		}
		if ip := net.ParseIP(host); ip != nil {
			return nil
		}
		ctx, cancel := context.WithTimeout(ctx, timeout)
		_, err := net.DefaultResolver.LookupHost(ctx, host)
		cancel()
		if err == nil {
			return nil
		}
		lastErr = err
	}
	if lastErr == nil {
		return fmt.Errorf("no resolvable probe hosts")
	}
	return lastErr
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
	l7 := ProbeURLs(ctx, cfg.Probes[:1], cfg.HTTPTimeout())
	if l7.Kind == KindOK {
		return nil
	}
	if l7.Err != "" {
		return errors.New(l7.Err)
	}
	return fmt.Errorf("probe returned %s", l7.Kind)
}
