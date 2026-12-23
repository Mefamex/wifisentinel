package probe

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/Mefamex/wifisentinel/internal/buildinfo"
)

var portalMarkers = []string{
	"captive",
	"login",
	"log in",
	"sign in",
	"signin",
	"portal",
	"authentication",
	"hotspot",
	"access denied",
	"terms of service",
	"wifi login",
	"network login",
	"internet erişimi",
	"giriş yap",
}

// ProbeURLs tries each URL in order and returns the first decisive result.
// Redirects are not followed: a 30x response is the captive portal signal.
func ProbeURLs(ctx context.Context, urls []string, timeout time.Duration) L7Result {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil // always probe the direct Wi-Fi path, never an env proxy
	transport.DisableKeepAlives = true
	transport.TLSHandshakeTimeout = timeout
	transport.ResponseHeaderTimeout = timeout
	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	defer transport.CloseIdleConnections()

	last := L7Result{Kind: KindDead, Detail: "no probe URL configured"}
	var attempts []Attempt
	for _, raw := range urls {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		result := probeOne(ctx, client, raw, timeout)
		attempts = append(attempts, result.Attempts...)
		result.Attempts = attempts
		switch result.Kind {
		case KindOK, KindPortal:
			return result
		default:
			last = result
		}
		if ctx.Err() != nil {
			break
		}
	}
	if last.Err == "" && last.Detail == "" {
		last.Detail = "all probes failed"
	}
	if last.Kind == "" {
		last.Kind = KindDead
	}
	return last
}

// probeOne tries one URL. The result carries exactly one Attempt.
func probeOne(ctx context.Context, client *http.Client, raw string, timeout time.Duration) (result L7Result) {
	start := time.Now()
	result = L7Result{URL: raw, Kind: KindDead}
	var evidence Attempt
	evidence.Scheme, evidence.Host = hostLabel(raw)
	timer := &stageTimer{}
	var failure error
	defer func() {
		timer.finish(&evidence, failure)
		evidence.Kind, evidence.Status, evidence.Total = result.Kind, result.Status, time.Since(start)
		if failure == nil && result.Kind != KindOK {
			evidence.Failed = StageResponse
		}
		result.Attempts = []Attempt{evidence}
	}()
	reqCtx, cancel := context.WithTimeout(timer.trace(ctx), timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, raw, nil)
	if err != nil {
		result.Err, failure = err.Error(), err
		return result
	}
	req.Header.Set("User-Agent", "wifisentinel/"+buildinfo.Version+" (+connectivity-check)")
	req.Header.Set("Cache-Control", "no-cache, no-store")
	req.Header.Set("Pragma", "no-cache")

	resp, err := client.Do(req)
	if err != nil {
		result.Err, failure = err.Error(), err
		return result
	}
	defer resp.Body.Close()
	result.Status = resp.StatusCode

	body, bodyErr := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
	evidence.BodyError = ErrorCode(bodyErr)
	classifyL7Response(&result, &evidence, resp, strings.ToLower(string(body)), bodyErr, expectationFor(raw))
	return result
}

func classifyL7Response(result *L7Result, evidence *Attempt, resp *http.Response, lowerBody string, bodyErr error, expect expectation) {
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		result.Kind = KindPortal
		evidence.Rule, evidence.Redirect = "redirect", sanitizeLocation(resp.Header.Get("Location"))
		result.Detail = "redirect to host " + evidence.Redirect
		return
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusProxyAuthRequired || resp.StatusCode == 511 {
		result.Kind = KindPortal
		result.Detail = "authentication required"
		evidence.Rule = "auth_status"
		return
	}

	switch resp.StatusCode {
	case http.StatusNoContent:
		if expect == expect204 || expect == expectGeneric {
			result.Kind = KindOK
			result.Detail = "204 no content"
			evidence.Rule = "status_204"
			return
		}
		// 204 on an endpoint that requires a body is suspicious.
		result.Kind = KindPortal
		result.Detail = "unexpected 204 on content endpoint"
		evidence.Rule = "unexpected_204"
		return

	case http.StatusOK:
		classifyOKBody(result, evidence, lowerBody, bodyErr, expect)
		return
	}

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		result.Kind = KindOK
		result.Detail = fmt.Sprintf("%d ok", resp.StatusCode)
		evidence.Rule = "status_2xx"
		return
	}

	result.Detail = fmt.Sprintf("unexpected status %d", resp.StatusCode)
	evidence.Rule = "unexpected_status"
}

func classifyOKBody(result *L7Result, evidence *Attempt, lowerBody string, bodyErr error, expect expectation) {
	switch expect {
	case expect204:
		// generate_204 must return 204; any other 200 is a portal.
		result.Kind = KindPortal
		result.Detail = "unexpected 200 instead of 204"
		evidence.Rule = "unexpected_200"
	case expectSuccessTxt:
		if strings.TrimSpace(lowerBody) == "success" {
			result.Kind = KindOK
			result.Detail = "200 success"
			evidence.Rule = "expected_text"
			return
		}
		classifyUnexpectedBody(result, evidence, lowerBody, bodyErr, "unexpected success.txt body")
	case expectConnectTest:
		if strings.Contains(lowerBody, "microsoft connect test") {
			result.Kind = KindOK
			result.Detail = "200 microsoft connect test"
			evidence.Rule = "expected_text"
			return
		}
		classifyUnexpectedBody(result, evidence, lowerBody, bodyErr, "unexpected connecttest.txt body")
	default:
		if marker := findPortalMarker(lowerBody); marker != "" {
			result.Kind = KindPortal
			result.Detail = "portal marker: " + marker
			evidence.Rule = "login_word"
			return
		}
		result.Kind = KindOK
		result.Detail = "200 ok"
		evidence.Rule = "status_2xx"
	}
}

func classifyUnexpectedBody(result *L7Result, evidence *Attempt, lowerBody string, bodyErr error, unexpectedDetail string) {
	if bodyErr != nil && findPortalMarker(lowerBody) == "" {
		// The connection broke: no proof of a login page.
		result.Detail = "check page was cut off"
		evidence.Rule = "cut_off"
		return
	}
	result.Kind = KindPortal
	result.Detail = unexpectedDetail
	evidence.Rule = "unexpected_text"
}

type expectation int

const (
	expectGeneric expectation = iota
	expect204
	expectSuccessTxt
	expectConnectTest
)

func expectationFor(raw string) expectation {
	lower := strings.ToLower(raw)
	switch {
	case strings.Contains(lower, "generate_204"):
		return expect204
	case strings.Contains(lower, "success.txt"):
		return expectSuccessTxt
	case strings.Contains(lower, "connecttest.txt"):
		return expectConnectTest
	default:
		return expectGeneric
	}
}

// sanitizeLocation reduces a redirect target to its host, bounded and free of
// control characters, so portal-supplied data cannot inject into logs.
func sanitizeLocation(loc string) string {
	if loc == "" {
		return "(none)"
	}
	var b strings.Builder
	for _, r := range loc {
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	cleaned := strings.TrimSpace(b.String())
	// Extract host if parseable; relative redirects get no host.
	if strings.Contains(cleaned, "://") {
		if u, err := url.Parse(cleaned); err == nil && u.Host != "" {
			// url.Parse decodes %-escapes, so filter again: no invisible or
			// direction-changing characters in logs.
			cleaned = strings.Map(func(r rune) rune {
				if !unicode.IsPrint(r) || r == unicode.ReplacementChar {
					return -1
				}
				return r
			}, u.Hostname())
		} else {
			cleaned = ""
		}
	} else {
		cleaned = "" // relative redirect: no host to report
	}
	if len(cleaned) > 64 {
		cleaned = cleaned[:64]
	}
	if cleaned == "" {
		return "(none)"
	}
	return cleaned
}

func findPortalMarker(lowerBody string) string {
	for _, marker := range portalMarkers {
		if strings.Contains(lowerBody, marker) {
			return marker
		}
	}
	return ""
}
