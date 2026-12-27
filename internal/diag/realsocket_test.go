package diag

import (
	"context"
	"net"
	"runtime"
	"testing"
	"time"
)

// closedPort returns a local address that nothing listens on.
func closedPort(t *testing.T, network string) string {
	t.Helper()
	if network == "tcp" {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		l.Close()
		return l.Addr().String()
	}
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	return c.LocalAddr().String()
}

// The error numbers differ between the systems, so the classification is
// checked with errors from the real network stack.
func TestRealSocketErrors(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	r := Tester{}.withDefaults().firstAnswer(ctx, []string{closedPort(t, "tcp")}, Refused)
	if r.Answer != Refused || r.Detail != "refused" {
		t.Errorf("closed TCP port: answer=%v detail=%q", r.Answer, r.Detail)
	}

	to := func(address string) Tester {
		return Tester{Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, address)
		}}
	}
	// A closed UDP port answers with ICMP. Go does not report that on Windows,
	// so there it looks like a silent server.
	want := Refused
	if runtime.GOOS == "windows" {
		want = Timeout
	}
	short, stop := context.WithTimeout(ctx, 3*time.Second)
	defer stop()
	r = to(closedPort(t, "udp")).askDNS(short, "127.0.0.1", "example.com")
	if r.Answer != want {
		t.Errorf("closed UDP port: answer=%v detail=%q, want %v", r.Answer, r.Detail, want)
	}

	silent, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	short, cancelShort := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancelShort()
	r = to(silent.LocalAddr().String()).askDNS(short, "127.0.0.1", "example.com")
	if r.Answer != Timeout || r.Detail != "timeout" {
		t.Errorf("silent server: answer=%v detail=%q", r.Answer, r.Detail)
	}
}
