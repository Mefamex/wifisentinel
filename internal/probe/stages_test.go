package probe

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

// stageClient returns a client whose name lookups go to dns, a fake server.
func stageClient(dns func(ctx context.Context) (net.Conn, error)) *http.Client {
	dialer := &net.Dialer{Resolver: &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) { return dns(ctx) }}}
	return &http.Client{
		Transport:     &http.Transport{DialContext: dialer.DialContext, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func silentListener(t *testing.T, answer string) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { c.Close() })
			if answer != "" {
				fmt.Fprint(c, answer)
			}
		}
	}()
	return l.Addr().String()
}

func TestAttemptNamesTheFailedStage(t *testing.T) {
	const limit = 200 * time.Millisecond
	noDNS := func(context.Context) (net.Conn, error) { return nil, errors.New("not used") }
	closed := httptest.NewServer(nil)
	closed.Close()
	untrusted := httptest.NewTLSServer(http.NotFoundHandler())
	defer untrusted.Close()
	untrusted.Config.ErrorLog = nil

	for _, c := range []struct {
		name, url string
		dns       func(context.Context) (net.Conn, error)
		stage     Stage
		code      string
		check     func(Attempt) bool
	}{
		{"dns timeout", "http://probe.invalid/generate_204", func(ctx context.Context) (net.Conn, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}, StageDNS, "timeout", func(a Attempt) bool { return a.DNS >= limit/2 && a.TCP == 0 && !a.Connected }},
		{"tcp refused", closed.URL, noDNS, StageTCP, "refused", func(a Attempt) bool { return a.Addr != "" && !a.Connected }},
		{"tls silent", "https://" + silentListener(t, ""), noDNS, StageTLS, "timeout", func(a Attempt) bool { return a.TLS >= limit/2 && a.Connected }},
		{"tls not tls", "https://" + silentListener(t, "HTTP/1.1 302 Found\r\n\r\n"), noDNS, StageTLS, "", func(a Attempt) bool { return a.Connected }},
		{"tls untrusted", untrusted.URL, noDNS, StageTLS, "cert_not_trusted", func(a Attempt) bool { return a.TLS > 0 }},
		{"no first byte", "http://" + silentListener(t, ""), noDNS, StageFirstByte, "timeout", func(a Attempt) bool { return a.FirstByte >= limit/2 && a.TLS == 0 }},
	} {
		t.Run(c.name, func(t *testing.T) {
			caseLimit := limit
			if c.code != "timeout" {
				caseLimit = 2 * time.Second
			}
			res := probeOne(context.Background(), stageClient(c.dns), c.url, caseLimit)
			if res.Kind != KindDead || len(res.Attempts) != 1 {
				t.Fatalf("result = %+v", res)
			}
			a := res.Attempts[0]
			if a.Failed != c.stage || (c.code != "" && a.Error != c.code) || !c.check(a) {
				t.Fatalf("attempt = %+v (err %q), want stage %s, error %s", a, res.Err, c.stage, c.code)
			}
		})
	}
}

func TestAttemptOfAGoodCheck(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(20 * time.Millisecond)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	res := ProbeURLs(context.Background(), []string{srv.URL + "/generate_204?key=private"}, 2*time.Second)
	if res.Kind != KindOK || len(res.Attempts) != 1 {
		t.Fatalf("result = %+v", res)
	}
	a := res.Attempts[0]
	if a.Failed != "" || a.Error != "" || a.Status != 204 || !a.Connected || a.FirstByte < 10*time.Millisecond || a.Total < a.FirstByte {
		t.Fatalf("attempt = %+v", a)
	}
	if text := fmt.Sprintf("%+v", a); strings.Contains(text, "private") || strings.Contains(text, "generate") {
		t.Fatalf("the evidence holds the path: %s", text)
	}
}

func TestEveryTriedURLIsRecorded(t *testing.T) {
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }))
	defer bad.Close()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
	defer good.Close()
	res := ProbeURLs(context.Background(), []string{bad.URL, "", good.URL, bad.URL}, 2*time.Second)
	if len(res.Attempts) != 2 || res.Attempts[0].Rule != "unexpected_status" || res.Attempts[0].Failed != StageResponse || res.Attempts[1].Kind != KindOK {
		t.Fatalf("attempts = %+v", res.Attempts)
	}
}

func TestPortalEvidence(t *testing.T) {
	for _, c := range []struct {
		path, rule, redirect, body string
		handler                    http.HandlerFunc
	}{
		{"/", "redirect", "portal.example.com", "", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", "http://portal.example.com/login?user=me")
			w.WriteHeader(302)
		}},
		{"/generate_204", "unexpected_200", "", "", func(w http.ResponseWriter, _ *http.Request) {}},
		{"/", "auth_status", "", "", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(511) }},
		{"/", "login_word", "", "", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "please login") }},
		{"/success.txt", "unexpected_text", "", "closed", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "100")
			fmt.Fprint(w, "<h1>Please log in")
		}},
	} {
		srv := httptest.NewServer(c.handler)
		res := probeOne(context.Background(), testClient(), srv.URL+c.path, time.Second)
		srv.Close()
		a := res.Attempts[0]
		if res.Kind != KindPortal || a.Rule != c.rule || a.Redirect != c.redirect || a.BodyError != c.body || a.Failed != StageResponse {
			t.Errorf("%s: %+v", c.rule, a)
		}
	}
}

func TestErrorCodeHoldsNoNames(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	client := srv.Client()
	client.Transport.(*http.Transport).TLSClientConfig.ServerName = "secret.example.org"
	_, err := client.Get(srv.URL)
	if code := ErrorCode(err); code != "cert_other_name" {
		t.Errorf("%v = %q", err, code)
	}
	for want, err := range map[string]error{
		"":                 nil,
		"name_not_found":   &net.DNSError{Err: "no such host", Name: "x", IsNotFound: true},
		"timeout":          &net.DNSError{Err: "i/o timeout", Name: "x", IsTimeout: true},
		"dns_server_error": &net.DNSError{Err: "server misbehaving", Name: "x"},
		"canceled":         context.Canceled,
		"refused":          &net.OpError{Op: "dial", Err: wsaConnRefused},
		"tls_refused":      tls.AlertError(40),
	} {
		if got := ErrorCode(err); got != want {
			t.Errorf("ErrorCode(%v) = %q, want %q", err, got, want)
		}
	}
}

func TestErrorCodeWindowsSocketErrors(t *testing.T) {
	wrapConnectEx := func(errno syscall.Errno) error {
		return &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connectex", errno)}
	}
	for _, tc := range []struct {
		name  string
		errno syscall.Errno
		want  string
	}{
		{"WSAENETUNREACH", wsaNetUnreachable, "network_unreachable"},
		{"WSAECONNABORTED", wsaConnAborted, "reset"},
		{"WSAECONNRESET", wsaConnReset, "reset"},
		{"WSAETIMEDOUT", wsaTimedOut, "timeout"},
		{"WSAECONNREFUSED", wsaConnRefused, "refused"},
		{"WSAEHOSTUNREACH", wsaHostUnreachable, "host_unreachable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ErrorCode(tc.errno); got != tc.want {
				t.Errorf("ErrorCode(raw %s) = %q, want %q", tc.name, got, tc.want)
			}
			if got := ErrorCode(wrapConnectEx(tc.errno)); got != tc.want {
				t.Errorf("ErrorCode(connectex %s) = %q, want %q", tc.name, got, tc.want)
			}
		})
	}
}

// A page that breaks off on a bad connection proves no login page: waiting for
// a login would hold back the recovery.
func TestCutOffPageIsNotALoginPage(t *testing.T) {
	for path, text := range map[string]string{"/success.txt": "succ", "/connecttest.txt": "Microsoft Con"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "100")
			fmt.Fprint(w, text)
		}))
		res := probeOne(context.Background(), testClient(), srv.URL+path, time.Second)
		srv.Close()
		if a := res.Attempts[0]; res.Kind != KindDead || a.Rule != "cut_off" || a.BodyError != "closed" || a.Failed != StageResponse {
			t.Errorf("%s: kind=%s %+v", path, res.Kind, a)
		}
	}
}
