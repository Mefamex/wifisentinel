package probe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"
)

func testClient() *http.Client {
	return &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func runOne(server *httptest.Server, url string) L7Result {
	return probeOne(context.Background(), testClient(), url, 3*time.Second)
}

func TestExpectGenerate204(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer srv.Close()
	url := srv.URL + "/generate_204"
	if got := runOne(srv, url); got.Kind != KindOK {
		t.Fatalf("204 on generate_204 should be ok, got %+v", got)
	}
	// 200 on generate_204 -> portal
}

func TestGenerate204Requires204(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer srv.Close()
	url := srv.URL + "/generate_204"
	if got := runOne(srv, url); got.Kind != KindPortal {
		t.Fatalf("200 on generate_204 should be portal, got %+v", got)
	}
}

func TestSuccessTxt(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("success"))
	}))
	defer srv.Close()
	url := srv.URL + "/success.txt"
	if got := runOne(srv, url); got.Kind != KindOK {
		t.Fatalf("success.txt 200 success should be ok, got %+v", got)
	}
}

func TestSuccessTxtWrongBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("hello login"))
	}))
	defer srv.Close()
	url := srv.URL + "/success.txt"
	if got := runOne(srv, url); got.Kind != KindPortal {
		t.Fatalf("wrong body on success.txt should be portal, got %+v", got)
	}
}

func TestConnectTest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("Microsoft Connect Test"))
	}))
	defer srv.Close()
	url := srv.URL + "/connecttest.txt"
	if got := runOne(srv, url); got.Kind != KindOK {
		t.Fatalf("Microsoft Connect Test should be ok, got %+v", got)
	}
}

func TestConnectTestWrongBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("x")) }))
	defer srv.Close()
	url := srv.URL + "/connecttest.txt"
	if got := runOne(srv, url); got.Kind != KindPortal {
		t.Fatalf("wrong body on connecttest.txt should be portal, got %+v", got)
	}
}

func TestGeneric200OK(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("hello")) }))
	defer srv.Close()
	if got := runOne(srv, srv.URL); got.Kind != KindOK {
		t.Fatalf("generic 200 should be ok, got %+v", got)
	}
}

func TestGeneric200PortalMarker(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("<html>Please login to continue</html>"))
	}))
	defer srv.Close()
	if got := runOne(srv, srv.URL); got.Kind != KindPortal {
		t.Fatalf("portal marker should trigger portal, got %+v", got)
	}
}

func TestRedirect3xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "http://portal.example.com/login?x=1")
		w.WriteHeader(302)
	}))
	defer srv.Close()
	if got := runOne(srv, srv.URL); got.Kind != KindPortal {
		t.Fatalf("3xx should be portal, got %+v", got)
	}
}

func TestSanitizeLocation(t *testing.T) {
	cases := map[string]string{
		"http://portal.example.com/login?x=1": "portal.example.com",
		"http://portal.example.com/a\nb":      "portal.example.com",
		"/relative/path":                      "(none)",
		"":                                    "(none)",
	}
	for in, want := range cases {
		if got := sanitizeLocation(in); got != want {
			t.Fatalf("sanitizeLocation(%q)=%q want %q", in, got, want)
		}
	}
	// long host truncated
	long := "http://" + repeat("a", 100) + ".com/"
	if len(sanitizeLocation(long)) > 64 {
		t.Fatalf("not truncated")
	}
	// control chars inside host are removed
	if sanitizeLocation("http://po\nrtal.example.com/") != "portal.example.com" {
		t.Fatalf("control char not removed")
	}
}

func repeat(s string, n int) string {
	out := ""
	for i := 0; i < n; i++ {
		out += s
	}
	return out
}

func TestServerErrorDead(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	defer srv.Close()
	if got := runOne(srv, srv.URL); got.Kind != KindDead {
		t.Fatalf("500 should be dead, got %+v", got)
	}
}

func TestTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(500 * time.Millisecond) }))
	defer srv.Close()
	if got := probeOne(context.Background(), testClient(), srv.URL, 50*time.Millisecond); got.Kind != KindDead {
		t.Fatalf("timeout should be dead, got %+v", got)
	}
}

func TestSanitizeLocationIPv6AndRelative(t *testing.T) {
	cases := map[string]string{
		"http://[2001:db8::1]:8080/login": "2001:db8::1",
		"https://portal.example:8443/a?b": "portal.example",
		"http://user:pass@captive.local/": "captive.local",
		" http://portal.example/":         "portal.example",
		"http://x%C2%85y.example/":        "xy.example",
		"http://x%E2%80%AEy.example/":     "xy.example",
		"/relative/login":                 "(none)",
		"":                                "(none)",
	}
	for in, want := range cases {
		if got := sanitizeLocation(in); got != want {
			t.Errorf("sanitizeLocation(%q) = %q, want %q", in, got, want)
		}
	}
}

// Go never uses a proxy for local addresses and reads the environment only
// once, so the proxy is set on the default transport and the URL is not local.
func TestProbeURLsIgnoresProxy(t *testing.T) {
	var hits atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer proxy.Close()
	proxyURL, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	def := http.DefaultTransport.(*http.Transport)
	old := def.Proxy
	def.Proxy = http.ProxyURL(proxyURL)
	defer func() { def.Proxy = old }()

	res := ProbeURLs(context.Background(), []string{"http://probe.invalid/generate_204"}, 2*time.Second)
	if hits.Load() != 0 || res.Kind == KindOK {
		t.Fatalf("probe went through the proxy: hits=%d result=%+v", hits.Load(), res)
	}
}
