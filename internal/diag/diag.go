// Package diag collects extra evidence after a failed internet check, so the
// log can say what was broken. It only opens test connections; it never changes
// the network and nothing is decided from its result.
package diag

import (
	"context"
	"errors"
	"net"
	"os"
	"strings"
	"time"

	"github.com/Mefamex/wifisentinel/internal/probe"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

// DefaultTimeout is the limit for all tests together.
const DefaultTimeout = 2500 * time.Millisecond

// Answer is the outcome of one test.
type Answer string

const (
	OK          Answer = "ok"
	Refused     Answer = "refused"     // something answered and said no
	Failed      Answer = "error"       // a DNS server answered with an error
	Timeout     Answer = "no_answer"   // nothing came back in time
	Unreachable Answer = "unreachable" // the system could not deliver the packet
	Unknown     Answer = "unknown"     // not tested, or not known on this platform
)

// Test is one answer with its details.
type Test struct {
	Answer Answer
	Took   time.Duration
	Server string // address(es) asked
	Detail string // short code
}

// Evidence is the result of all tests.
type Evidence struct {
	Gateway    Test
	NetworkDNS Test
	DNSSource  string // where the network DNS server came from
	SystemDNS  Test
	DirectIP   Test // TCP to a public address, no DNS involved
	Took       time.Duration
}

// Tester runs the tests. The zero value uses the real network.
type Tester struct {
	Timeout    time.Duration
	Dial       func(ctx context.Context, network, address string) (net.Conn, error)
	Lookup     func(ctx context.Context, host string) ([]string, error)
	PublicIPs  []string // host:port
	ResolvConf string
}

// publicTargets are two independent operators, so one of them being blocked or
// down does not look like an outage.
var publicTargets = []string{"1.1.1.1:443", "8.8.8.8:443"}

// gatewayPorts are the usual open ports of a router. A closed port that answers
// "refused" is as good as an open one.
var gatewayPorts = []string{"53", "80", "443"}

func (t Tester) withDefaults() Tester {
	if t.Timeout <= 0 {
		t.Timeout = DefaultTimeout
	}
	if t.Dial == nil {
		t.Dial = (&net.Dialer{}).DialContext
	}
	if t.Lookup == nil {
		t.Lookup = net.DefaultResolver.LookupHost
	}
	if len(t.PublicIPs) == 0 {
		t.PublicIPs = publicTargets
	}
	if t.ResolvConf == "" {
		t.ResolvConf = "/etc/resolv.conf"
	}
	return t
}

// Run performs all tests in parallel and returns within the timeout. host is
// the name to look up; "" skips the DNS tests.
func (t Tester) Run(ctx context.Context, adapter wifi.Adapter, link wifi.LinkStatus, host string) Evidence {
	t = t.withDefaults()
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, t.Timeout)
	defer cancel()

	noAnswer := Test{Answer: Timeout, Detail: "timeout"}
	ev := Evidence{Gateway: noAnswer, NetworkDNS: noAnswer, SystemDNS: noAnswer, DirectIP: noAnswer}
	ev.Gateway.Server, ev.SystemDNS.Server = link.Gateway, systemServer(t.ResolvConf)
	ev.NetworkDNS.Answer, ev.NetworkDNS.Detail = Unknown, "server_not_read_in_time"

	// Each test hands over its result as a function, so a late one is dropped
	// instead of writing into evidence that is already in use.
	results := make(chan func(*Evidence), 5)
	go func() {
		r := t.gateway(ctx, link.Gateway)
		results <- func(e *Evidence) { e.Gateway = r }
	}()
	go func() {
		r := t.systemDNS(ctx, host)
		results <- func(e *Evidence) { e.SystemDNS = r }
	}()
	go func() {
		r := t.firstAnswer(ctx, t.PublicIPs, OK)
		results <- func(e *Evidence) { e.DirectIP = r }
	}()
	go func() {
		servers, source, r := networkServers(ctx, adapter, link.Device, host)
		if len(servers) > 0 {
			asked := Test{Answer: Timeout, Detail: "timeout", Server: strings.Join(servers, ",")}
			results <- func(e *Evidence) { e.NetworkDNS, e.DNSSource = asked, source }
			r = t.askServers(ctx, servers, host)
		} else {
			results <- func(*Evidence) {}
		}
		results <- func(e *Evidence) { e.NetworkDNS = r }
	}()

	for range cap(results) {
		select {
		case set := <-results:
			set(&ev)
			continue
		case <-ctx.Done():
		}
		// The tests share ctx and end with it: give them a moment to report.
		select {
		case set := <-results:
			set(&ev)
		case <-time.After(50 * time.Millisecond):
		}
	}
	ev.Took = time.Since(start)
	return ev
}

func networkServers(ctx context.Context, adapter wifi.Adapter, device, host string) ([]string, string, Test) {
	reader, ok := adapter.(wifi.DNSReader)
	switch {
	case host == "":
		return nil, "", Test{Answer: Unknown, Detail: "no_name_to_ask"}
	case !ok:
		return nil, "", Test{Answer: Unknown, Detail: "not_supported"}
	}
	found, err := reader.NetworkDNS(ctx, device)
	if err != nil || len(found.Servers) == 0 {
		detail := "server_not_read"
		if err == nil || errors.Is(err, wifi.ErrNoNetworkDNS) {
			detail = "no_server_known"
		}
		return nil, "", Test{Answer: Unknown, Detail: detail}
	}
	return found.Servers[:min(len(found.Servers), 2)], found.Source, Test{}
}

func (t Tester) gateway(ctx context.Context, gateway string) Test {
	if gateway == "" {
		return Test{Answer: Unknown, Detail: "no_gateway_known"}
	}
	var targets []string
	for _, port := range gatewayPorts {
		targets = append(targets, net.JoinHostPort(gateway, port))
	}
	r := t.firstAnswer(ctx, targets, Refused)
	r.Server = gateway
	return r
}

// firstAnswer connects to all targets at once and returns the best result.
func (t Tester) firstAnswer(ctx context.Context, targets []string, enough Answer) Test {
	return best(ctx, targets, enough, func(ctx context.Context, target string) Test {
		start := time.Now()
		conn, err := t.Dial(ctx, "tcp", target)
		if err == nil {
			conn.Close()
		}
		return Test{Answer: dialAnswer(err), Took: time.Since(start), Server: target, Detail: probe.ErrorCode(err)}
	})
}

func (t Tester) askServers(ctx context.Context, servers []string, host string) Test {
	r := best(ctx, servers, OK, func(ctx context.Context, server string) Test { return t.askDNS(ctx, server, host) })
	if r.Answer != OK {
		r.Server = strings.Join(servers, ",")
	}
	return r
}

// answerRank orders answers by how much they prove.
var answerRank = map[Answer]int{OK: 5, Failed: 4, Refused: 3, Unreachable: 2, Timeout: 1}

// best runs one test per target in parallel and returns the strongest answer.
// It stops waiting as soon as one is at least as good as enough.
func best(ctx context.Context, targets []string, enough Answer, test func(context.Context, string) Test) Test {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan Test, len(targets))
	for _, target := range targets {
		go func() { results <- test(ctx, target) }()
	}
	top := Test{Answer: Unknown}
	for range targets {
		if r := <-results; answerRank[r.Answer] > answerRank[top.Answer] {
			top = r
		}
		if answerRank[top.Answer] >= answerRank[enough] {
			break
		}
	}
	return top
}

func dialAnswer(err error) Answer {
	switch probe.ErrorCode(err) {
	case "":
		return OK
	case "refused", "reset":
		return Refused
	case "host_unreachable", "network_unreachable":
		return Unreachable
	case "timeout", "canceled":
		return Timeout
	}
	return Unknown
}

func (t Tester) systemDNS(ctx context.Context, host string) Test {
	if host == "" {
		return Test{Answer: Unknown, Detail: "no_name_to_ask"}
	}
	start := time.Now()
	_, err := t.Lookup(ctx, host)
	r := Test{Answer: OK, Took: time.Since(start), Server: probe.DNSServer(err), Detail: probe.ErrorCode(err)}
	if r.Server == "" {
		r.Server = systemServer(t.ResolvConf)
	}
	switch r.Detail {
	case "":
	case "timeout", "canceled":
		r.Answer = Timeout
	case "refused":
		r.Answer = Refused
	case "host_unreachable", "network_unreachable":
		r.Answer = Unreachable
	default:
		r.Answer = Failed
	}
	return r
}

// systemServer returns the first server of resolv.conf, "" when there is none
// (Windows).
func systemServer(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		if f := strings.Fields(line); len(f) >= 2 && f[0] == "nameserver" {
			return f[1]
		}
	}
	return ""
}
