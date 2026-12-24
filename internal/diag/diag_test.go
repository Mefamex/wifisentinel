package diag

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/probe"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

var link = wifi.LinkStatus{Device: "wlan0", SSID: "Home", IPv4: "192.168.7.20", Gateway: "192.168.7.1", Connected: true}

// dnsAdapter names the DNS server of the network.
type dnsAdapter struct {
	*wifi.MockAdapter
	dns wifi.NetworkDNS
	err error
}

func (a dnsAdapter) NetworkDNS(context.Context, string) (wifi.NetworkDNS, error) { return a.dns, a.err }

func withDNS(servers ...string) dnsAdapter {
	return dnsAdapter{MockAdapter: wifi.NewMockAdapter(), dns: wifi.NetworkDNS{Servers: servers, Source: "dhcp"}}
}

// fakeNet answers by address: "ok", "refused", "unreachable", "noroute", a DNS
// result code for udp, or silence for everything else.
type fakeNet map[string]string

func (f fakeNet) dial(ctx context.Context, network, address string) (net.Conn, error) {
	fail := func(errno syscall.Errno) error {
		return &net.OpError{Op: "dial", Net: network, Err: os.NewSyscallError("connect", errno)}
	}
	switch rule := f[network+" "+address]; {
	case rule == "refused":
		return nil, fail(syscall.ECONNREFUSED)
	case rule == "unreachable":
		return nil, fail(syscall.EHOSTUNREACH)
	case rule == "noroute":
		return nil, fail(syscall.ENETUNREACH)
	case network == "udp":
		client, server := net.Pipe()
		go func() {
			defer server.Close()
			buf := make([]byte, 512)
			for {
				n, err := server.Read(buf)
				if err != nil {
					return
				}
				if rule == "" {
					continue // silent server
				}
				reply := append([]byte(nil), buf[:n]...)
				reply[2] |= 0x80
				if rule == "servfail" {
					reply[3] |= 2
				}
				server.Write(reply)
			}
		}()
		return client, nil
	case rule == "ok":
		client, server := net.Pipe()
		server.Close()
		return client, nil
	}
	<-ctx.Done()
	return nil, &net.OpError{Op: "dial", Net: network, Err: ctx.Err()}
}

func lookup(err error) func(context.Context, string) ([]string, error) {
	return func(ctx context.Context, _ string) ([]string, error) {
		if err == context.DeadlineExceeded {
			<-ctx.Done()
			return nil, &net.DNSError{Err: "i/o timeout", Server: "100.100.100.100:53", IsTimeout: true}
		}
		return []string{"192.0.2.1"}, err
	}
}

func connected(l7 probe.L7Result) probe.Result {
	r := probe.Result{L7: l7}
	r.Layers.L2Link, r.Layers.L3IP = "ok", "ok"
	return r
}

func TestCauseOfAFailedCheck(t *testing.T) {
	const netDNS, gw, public = "udp 192.168.7.1:53", "tcp 192.168.7.1:80", "tcp 1.1.1.1:443"
	noDNS := probe.L7Result{Kind: probe.KindDNSDead}
	dnsOnly := probe.L7Result{Kind: probe.KindDNSOnly}
	dead := func(stage probe.Stage, connected bool) probe.L7Result {
		return probe.L7Result{Kind: probe.KindDead, Attempts: []probe.Attempt{{Failed: stage, Connected: connected}}}
	}
	silent := context.DeadlineExceeded
	for _, c := range []struct {
		name    string
		net     fakeNet
		system  error
		l7      probe.L7Result
		adapter wifi.Adapter
		want    Cause
	}{
		// The real outage of 2026-12-23: only the hotspot's DNS server was silent.
		{"network dns silent", fakeNet{public: "ok", gw: "refused"}, silent, dead(probe.StageDNS, false), withDNS("192.168.7.1"), CauseNetworkDNS},
		{"network dns silent, system cache answers", fakeNet{public: "ok"}, nil, dead(probe.StageDNS, false), withDNS("192.168.7.1"), CauseNetworkDNS},
		{"network dns broken", fakeNet{public: "ok", netDNS: "servfail"}, silent, noDNS, withDNS("192.168.7.1"), CauseNetworkDNS},
		{"network dns refused", fakeNet{public: "ok", netDNS: "refused"}, silent, noDNS, withDNS("192.168.7.1"), CauseNetworkDNS},
		{"dns-only failure with working network dns", fakeNet{public: "ok", netDNS: "ok"}, silent, dnsOnly, withDNS("192.168.7.1"), CauseSystemDNS},
		{"dns-only failure with silent network dns", fakeNet{public: "ok"}, nil, dnsOnly, withDNS("192.168.7.1"), CauseNetworkDNS},
		{"vpn dns silent", fakeNet{public: "ok", netDNS: "ok"}, silent, noDNS, withDNS("192.168.7.1"), CauseSystemDNS},
		{"platform without network dns", fakeNet{public: "ok"}, silent, noDNS, wifi.NewMockAdapter(), CauseDNS},
		{"router without internet", fakeNet{netDNS: "servfail"}, silent, noDNS, withDNS("192.168.7.1"), CauseNoInternet},
		{"private ipv6 dns refuses, nothing behind", fakeNet{"udp [fd00::1]:53": "refused"}, silent, noDNS, withDNS("fd00::1"), CauseNoInternet},
		{"gateway refuses, nothing behind", fakeNet{gw: "refused"}, silent, dead(probe.StageTCP, false), wifi.NewMockAdapter(), CauseNoInternet},
		{"silence everywhere", fakeNet{}, silent, noDNS, withDNS("192.168.7.1"), CauseNothing},
		{"silent gateway alone proves nothing", fakeNet{}, silent, noDNS, wifi.NewMockAdapter(), CauseUnknown},
		{"gateway not on the link", fakeNet{"tcp 192.168.7.1:53": "unreachable", gw: "unreachable", "tcp 192.168.7.1:443": "unreachable"}, silent, noDNS, wifi.NewMockAdapter(), CauseGateway},
		{"no route", fakeNet{public: "noroute", "tcp 8.8.8.8:443": "noroute"}, silent, noDNS, withDNS("192.168.7.1"), CauseNoRoute},
		{"public dns answers, direct test blocked", fakeNet{"udp 9.9.9.9:53": "ok"}, silent, noDNS, withDNS("9.9.9.9"), CauseUnknown},
		{"check got further than the test", fakeNet{gw: "refused"}, nil, dead(probe.StageTLS, true), withDNS("192.168.7.1"), CauseUnknown},
		{"everything works again", fakeNet{public: "ok", netDNS: "ok"}, nil, dead(probe.StageTCP, false), withDNS("192.168.7.1"), CauseOnlyTheTest},
		{"login page", fakeNet{public: "ok", netDNS: "ok"}, nil, probe.L7Result{Kind: probe.KindPortal}, withDNS("192.168.7.1"), CauseLoginPage},
		{"cut-off page", fakeNet{public: "ok"}, nil, probe.L7Result{Kind: probe.KindPortal, Attempts: []probe.Attempt{{BodyError: "timeout"}}}, withDNS(), CauseUnknown},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			start := time.Now()
			ev := Tester{Timeout: 300 * time.Millisecond, Dial: c.net.dial, Lookup: lookup(c.system), ResolvConf: "-"}.
				Run(context.Background(), c.adapter, link, "probe.example")
			if took := time.Since(start); took > 2*time.Second {
				t.Errorf("tests took %s", took)
			}
			if got := Guess(connected(c.l7), ev); got != c.want {
				t.Errorf("cause = %s, want %s\n%+v", got, c.want, ev)
			}
		})
	}
	for c := range causeText {
		if c.Text() == "" {
			t.Errorf("no text for %q", c)
		}
	}
}

func TestCauseWithoutTests(t *testing.T) {
	for want, layers := range map[Cause][2]string{
		CauseNoDevice: {"no_device", "skipped"}, CauseNoLink: {"disconnected", "skipped"},
		CauseNoAddress: {"ok", "no_ip"}, CauseUnknown: {"permission_denied", "skipped"},
	} {
		var r probe.Result
		r.Layers.L2Link, r.Layers.L3IP = layers[0], layers[1]
		if got := Guess(r, Evidence{}); got != want {
			t.Errorf("%v = %s, want %s", layers, got, want)
		}
	}
	if got := Guess(connected(probe.L7Result{Kind: probe.KindDead}), Evidence{}); got != CauseUnknown {
		t.Errorf("no evidence = %s", got)
	}
}

func TestEvidenceTellsTheTwoDNSServersApart(t *testing.T) {
	conf := filepath.Join(t.TempDir(), "resolv.conf")
	if err := os.WriteFile(conf, []byte("# x\nsearch lan\nnameserver 100.100.100.100\nnameserver 9.9.9.9\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ev := Tester{Timeout: 200 * time.Millisecond, Dial: fakeNet{"udp 192.168.7.1:53": "ok"}.dial, ResolvConf: conf,
		Lookup: lookup(errors.New("x"))}.Run(context.Background(), withDNS("192.168.7.1"), link, "probe.example")
	if ev.SystemDNS.Server != "100.100.100.100" || ev.SystemDNS.Answer != Failed {
		t.Errorf("system = %+v", ev.SystemDNS)
	}
	if ev.NetworkDNS.Server != "192.168.7.1" || ev.NetworkDNS.Answer != OK || ev.DNSSource != "dhcp" {
		t.Errorf("network = %+v from %q", ev.NetworkDNS, ev.DNSSource)
	}
}

func TestUnknownNetworkDNSIsNotAFailure(t *testing.T) {
	failing := dnsAdapter{MockAdapter: wifi.NewMockAdapter(), err: wifi.ErrNoNetworkDNS}
	for detail, a := range map[string]wifi.Adapter{"not_supported": wifi.NewMockAdapter(), "no_server_known": failing} {
		ev := Tester{Timeout: 100 * time.Millisecond, Dial: fakeNet{}.dial, Lookup: lookup(nil)}.Run(context.Background(), a, link, "x.example")
		if ev.NetworkDNS.Answer != Unknown || ev.NetworkDNS.Detail != detail {
			t.Errorf("%s: %+v", detail, ev.NetworkDNS)
		}
	}
}

// A test that ignores its context must not hold up the recovery.
func TestRunEndsInTimeWithAStuckTest(t *testing.T) {
	stuck := make(chan struct{})
	defer close(stuck)
	start := time.Now()
	ev := Tester{Timeout: 100 * time.Millisecond, Dial: fakeNet{}.dial, Lookup: func(context.Context, string) ([]string, error) {
		<-stuck
		return nil, nil
	}}.Run(context.Background(), withDNS("192.168.7.1"), link, "x.example")
	if took := time.Since(start); took > time.Second || ev.SystemDNS.Answer != Timeout {
		t.Fatalf("took %s, %+v", took, ev.SystemDNS)
	}
}

func TestDNSQuestion(t *testing.T) {
	q, err := buildQuery(0x1234, "a.example.")
	want := "\x12\x34\x01\x00\x00\x01\x00\x00\x00\x00\x00\x00\x01a\x07example\x00\x00\x01\x00\x01"
	if err != nil || string(q) != want {
		t.Fatalf("query = %q, %v", q, err)
	}
	for _, bad := range []string{"", "a..b", strings.Repeat("a", 64) + ".example", strings.Repeat("abcdefgh.", 40)} {
		if _, err := buildQuery(1, bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	for _, reply := range []string{"", "\x12\x34\x01\x00\x00\x00\x00\x00\x00\x00\x00\x00", "\x99\x99\x81\x00\x00\x00\x00\x00\x00\x00\x00\x00"} {
		if _, ok := replyCode([]byte(reply), 0x1234); ok {
			t.Errorf("%q taken as an answer", reply)
		}
	}
}

func TestWindowsSocketErrorsInDiag(t *testing.T) {
	wrap := func(code uintptr) error {
		return &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connectex", syscall.Errno(code))}
	}
	for _, tc := range []struct {
		name string
		code uintptr
		want Answer
	}{
		{"WSAECONNREFUSED", 10061, Refused},
		{"WSAECONNRESET", 10054, Refused},
		{"WSAECONNABORTED", 10053, Refused},
		{"WSAEHOSTUNREACH", 10065, Unreachable},
		{"WSAENETUNREACH", 10051, Unreachable},
		{"WSAETIMEDOUT", 10060, Timeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := dialAnswer(wrap(tc.code)); got != tc.want {
				t.Errorf("dialAnswer(%s) = %q, want %q", tc.name, got, tc.want)
			}
		})
	}
}
