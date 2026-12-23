package probe

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http/httptrace"
	"net/url"
	"sync"
	"syscall"
	"time"
)

// Stage is one step of an internet check.
type Stage string

const (
	StageDNS       Stage = "dns"
	StageTCP       Stage = "tcp"
	StageTLS       Stage = "tls"
	StageFirstByte Stage = "first_byte"
	StageResponse  Stage = "response" // an answer came, but not the expected one
	StageRequest   Stage = "request"  // failed before the network was used
)

// Attempt is the evidence of one probe URL: how long each stage took and which
// one failed. It holds no URL path and no page text, so it can be logged.
type Attempt struct {
	Host      string // host of the probe URL, with the port when it is not the default
	Scheme    string
	Kind      Kind
	Status    int
	Failed    Stage  // "" = no stage failed
	Error     string // short code from ErrorCode
	DNSServer string // server that did not answer, when known
	Addr      string // address of the last connection attempt
	Rule      string // which rule decided the result
	Redirect  string // sanitized redirect host
	BodyError string // the page text could not be read completely

	DNS, TCP, TLS, FirstByte time.Duration // 0 = not reached or not needed
	Total                    time.Duration
	Connected                bool // TCP worked
}

// Lookup is the evidence of one name lookup before the probe URLs are tried.
type Lookup struct {
	Host   string
	Took   time.Duration
	Error  string
	Server string
}

// stageTimer collects httptrace events. The transport can report events from
// other goroutines, also after the request has ended.
type stageTimer struct {
	mu   sync.Mutex
	done bool

	dnsStart, tcpStart, tlsStart, wrote time.Time
	dns, tcp, tls, firstByte            time.Duration
	dnsOK, tcpOK, tlsOK, gotByte        bool
	addr                                string
}

func (s *stageTimer) event(fn func(now time.Time)) {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.done {
		fn(now)
	}
}

func (s *stageTimer) trace(ctx context.Context) context.Context {
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		DNSStart: func(httptrace.DNSStartInfo) { s.event(func(now time.Time) { s.dnsStart = now }) },
		DNSDone: func(i httptrace.DNSDoneInfo) {
			s.event(func(now time.Time) { s.dns, s.dnsOK = now.Sub(s.dnsStart), i.Err == nil })
		},
		// Several addresses can be tried, also at the same time: count from the
		// first start to the first success.
		ConnectStart: func(_, addr string) {
			s.event(func(now time.Time) {
				if s.tcpStart.IsZero() {
					s.tcpStart = now
				}
				if !s.tcpOK {
					s.addr = addr
				}
			})
		},
		ConnectDone: func(_, addr string, err error) {
			s.event(func(now time.Time) {
				if s.tcpOK {
					return
				}
				s.tcp, s.tcpOK = now.Sub(s.tcpStart), err == nil
				if s.tcpOK {
					s.addr = addr
				}
			})
		},
		TLSHandshakeStart: func() { s.event(func(now time.Time) { s.tlsStart = now }) },
		TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
			s.event(func(now time.Time) { s.tls, s.tlsOK = now.Sub(s.tlsStart), err == nil })
		},
		WroteRequest: func(httptrace.WroteRequestInfo) { s.event(func(now time.Time) { s.wrote = now }) },
		GotFirstResponseByte: func() {
			s.event(func(now time.Time) {
				s.gotByte = true
				if !s.wrote.IsZero() {
					s.firstByte = now.Sub(s.wrote)
				}
			})
		},
	})
}

// finish copies the timings into a and names the stage that failed. An
// unfinished stage gets the time it had been running.
func (s *stageTimer) finish(a *Attempt, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.done = true
	now := time.Now()
	if err != nil {
		switch {
		case s.gotByte:
			a.Failed = StageResponse
		case !s.tlsStart.IsZero() && !s.tlsOK:
			a.Failed, s.tls = StageTLS, max(s.tls, now.Sub(s.tlsStart))
		case s.tcpOK:
			a.Failed = StageFirstByte
			if !s.wrote.IsZero() {
				s.firstByte = now.Sub(s.wrote)
			}
		case !s.tcpStart.IsZero():
			a.Failed, s.tcp = StageTCP, max(s.tcp, now.Sub(s.tcpStart))
		case !s.dnsStart.IsZero() && !s.dnsOK:
			a.Failed, s.dns = StageDNS, max(s.dns, now.Sub(s.dnsStart))
		default:
			a.Failed = StageRequest
		}
		a.Error = ErrorCode(err)
		if a.Failed == StageDNS {
			a.DNSServer = DNSServer(err)
		}
	}
	a.DNS, a.TCP, a.TLS, a.FirstByte = s.dns, s.tcp, s.tls, s.firstByte
	a.Addr, a.Connected = s.addr, s.tcpOK
}

// DNSServer returns the server named in a failed lookup, "" when unknown.
func DNSServer(err error) string {
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return dns.Server
	}
	return ""
}

// Windows reports socket errors with its own numbers, which the syscall
// constants do not match.
const (
	wsaNetUnreachable  = syscall.Errno(10051)
	wsaConnAborted     = syscall.Errno(10053)
	wsaConnReset       = syscall.Errno(10054)
	wsaTimedOut        = syscall.Errno(10060)
	wsaConnRefused     = syscall.Errno(10061)
	wsaHostUnreachable = syscall.Errno(10065)
)

// ErrorCode turns a network error into a short code without names or
// addresses. The full text can hold host names from a foreign certificate.
func ErrorCode(err error) string {
	if err == nil {
		return ""
	}
	var (
		dns       *net.DNSError
		errno     syscall.Errno
		name      x509.HostnameError
		authority x509.UnknownAuthorityError
		invalid   x509.CertificateInvalidError
		record    tls.RecordHeaderError
		alert     tls.AlertError
		op        *net.OpError
		timeout   net.Error
	)
	switch {
	case errors.As(err, &dns) && dns.IsNotFound:
		return "name_not_found"
	case errors.As(err, &name):
		return "cert_other_name"
	case errors.As(err, &authority):
		return "cert_not_trusted"
	case errors.As(err, &invalid):
		if invalid.Reason == x509.Expired {
			return "cert_expired_or_clock_wrong"
		}
		return "cert_invalid"
	case errors.As(err, &record):
		return "not_tls"
	case errors.As(err, &alert):
		return "tls_refused"
	case errors.As(err, &errno):
		switch errno {
		case syscall.ECONNREFUSED, wsaConnRefused:
			return "refused"
		case syscall.ECONNRESET, wsaConnReset, syscall.ECONNABORTED, wsaConnAborted:
			return "reset"
		case syscall.EHOSTUNREACH, wsaHostUnreachable:
			return "host_unreachable"
		case syscall.ENETUNREACH, wsaNetUnreachable:
			return "network_unreachable"
		case syscall.ETIMEDOUT, wsaTimedOut:
			return "timeout"
		}
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "closed"
	case dns != nil:
		return "dns_server_error"
	case errors.As(err, &op):
		return "other_" + op.Op
	}
	for inner := err; inner != nil; inner = errors.Unwrap(inner) {
		err = inner
	}
	return fmt.Sprintf("other(%T)", err)
}

// hostLabel names the server of a probe URL without its path or query, which
// can hold a private key.
func hostLabel(raw string) (scheme, host string) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", ""
	}
	return u.Scheme, u.Host
}
