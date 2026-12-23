package update

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCheckNewVersion(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"tag_name":"v0.2.0","html_url":"https://example.com/v0.2.0"}`)
	}))
	defer srv.Close()

	old := ReleasesURL
	ReleasesURL = srv.URL
	defer func() { ReleasesURL = old }()

	tmp := t.TempDir()
	got := Check(context.Background(), "0.1.0", tmp, true, "0.1.0")
	if !got.UpdateAvailable || got.Latest != "0.2.0" || got.URL != "https://example.com/v0.2.0" {
		t.Fatalf("%+v", got)
	}
}

func TestCheckSameVersionSilent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"tag_name":"v0.1.0","html_url":"x"}`)
	}))
	defer srv.Close()
	old := ReleasesURL
	ReleasesURL = srv.URL
	defer func() { ReleasesURL = old }()

	got := Check(context.Background(), "0.1.0", t.TempDir(), true, "0.1.0")
	if got.UpdateAvailable {
		t.Fatalf("same version reported update")
	}
	if got.Error != "" {
		t.Fatalf("error %s", got.Error)
	}
}

func TestCheckPortal302Silent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "http://portal/")
		w.WriteHeader(302)
	}))
	defer srv.Close()
	old := ReleasesURL
	ReleasesURL = srv.URL
	defer func() { ReleasesURL = old }()

	got := Check(context.Background(), "0.1.0", t.TempDir(), true, "0.1.0")
	if got.UpdateAvailable {
		t.Fatalf("portal reported update")
	}
	if !strings.Contains(got.Error, "portal or redirect") {
		t.Fatalf("expected portal redirect error, got %q", got.Error)
	}
}

func TestCheckHTML200Silent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<html>portal login</html>")
	}))
	defer srv.Close()
	old := ReleasesURL
	ReleasesURL = srv.URL
	defer func() { ReleasesURL = old }()
	got := Check(context.Background(), "0.1.0", t.TempDir(), true, "0.1.0")
	if got.UpdateAvailable {
		t.Fatalf("HTML 200 reported update")
	}
}

func TestCheckTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(time.Second) }))
	defer srv.Close()
	old := ReleasesURL
	ReleasesURL = srv.URL
	defer func() { ReleasesURL = old }()

	start := time.Now()
	got := Check(context.Background(), "0.1.0", t.TempDir(), true, "0.1.0")
	if time.Since(start) > 8*time.Second {
		t.Fatalf("timeout too long %s", time.Since(start))
	}
	if got.UpdateAvailable {
		t.Fatalf("timeout reported update")
	}
}

func TestCheck24hCache(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		fmt.Fprint(w, `{"tag_name":"v9.9.9","html_url":"x"}`)
	}))
	defer srv.Close()
	old := ReleasesURL
	ReleasesURL = srv.URL
	defer func() { ReleasesURL = old }()

	tmp := t.TempDir()
	Check(context.Background(), "0.1.0", tmp, true, "0.1.0")
	Check(context.Background(), "0.1.0", tmp, false, "0.1.0")
	if hits != 1 {
		t.Fatalf("expected 1 network hit, got %d", hits)
	}
}

func TestSemver(t *testing.T) {
	if !semverLess("0.1.0", "0.2.0") || !semverLess("v0.1.0", "v0.1.1") || semverLess("0.2.0", "0.1.9") || semverLess("1.0.0", "1.0.0") {
		t.Fatalf("semver compare")
	}
	if !semverLess("1.0.0-pre", "1.0.0") { // pre-release < release
		t.Fatalf("pre-release compare")
	}
	if semverLess("0.1.0", "0.2.0-rc1") {
		t.Fatalf("pre-release latest must be excluded")
	}
	if semverLess("1.0.0+build1", "1.0.0+build2") {
		t.Fatalf("build metadata should not trigger update")
	}
}

func TestCheckEnvOverrideDoesNotMutateGlobal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"tag_name":"v2.0.0"}`)
	}))
	defer srv.Close()

	orig := ReleasesURL
	t.Setenv("WIFISENTINEL_UPDATE_URL", srv.URL+"/releases/latest")

	got := Check(context.Background(), "1.0.0", t.TempDir(), true, "1.0.0")
	if !got.UpdateAvailable || got.Latest != "2.0.0" {
		t.Fatalf("unexpected result: %+v", got)
	}
	if !strings.HasSuffix(got.URL, "/releases/tag/v2.0.0") {
		t.Fatalf("fallback URL = %q, want /releases/tag/v2.0.0 suffix", got.URL)
	}
	if ReleasesURL != orig {
		t.Fatalf("ReleasesURL mutated to %q, want %q", ReleasesURL, orig)
	}
}

func TestCheckHTTPStatusErrors(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		wantSubstr string
	}{
		{"forbidden", http.StatusForbidden, "rate limited (403)"},
		{"too many requests", http.StatusTooManyRequests, "rate limited (429)"},
		{"not found", http.StatusNotFound, "no releases"},
		{"server error", http.StatusInternalServerError, "unexpected status 500"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
			}))
			defer srv.Close()
			t.Setenv("WIFISENTINEL_UPDATE_URL", srv.URL)

			got := Check(context.Background(), "0.1.0", t.TempDir(), true, "0.1.0")
			if got.UpdateAvailable {
				t.Fatalf("status %d should not report update", tc.status)
			}
			if !strings.Contains(got.Error, tc.wantSubstr) {
				t.Fatalf("Error = %q, want substring %q", got.Error, tc.wantSubstr)
			}
		})
	}
}

func TestCheckCorruptAndExpiredCacheRefetches(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		fmt.Fprint(w, `{"tag_name":"v1.2.3","html_url":"https://example.com/v1.2.3"}`)
	}))
	defer srv.Close()
	t.Setenv("WIFISENTINEL_UPDATE_URL", srv.URL)

	// Corrupt cache JSON.
	tmp := t.TempDir()
	cachePath := filepath.Join(tmp, cacheFile)
	if err := os.WriteFile(cachePath, []byte("{broken json"), 0o600); err != nil {
		t.Fatalf("write corrupt cache: %v", err)
	}
	got := Check(context.Background(), "1.0.0", tmp, false, "1.0.0")
	if got.Cached || !got.UpdateAvailable || got.Latest != "1.2.3" || hits != 1 {
		t.Fatalf("corrupt cache result = %+v hits=%d", got, hits)
	}

	// Expired cache (>24h old).
	stale, _ := json.Marshal(cache{
		CheckedAt: time.Now().Add(-25 * time.Hour),
		Latest:    "1.1.0",
		URL:       "https://example.com/old",
	})
	if err := os.WriteFile(cachePath, stale, 0o600); err != nil {
		t.Fatalf("write stale cache: %v", err)
	}
	got = Check(context.Background(), "1.0.0", tmp, false, "1.0.0")
	if got.Cached || got.Latest != "1.2.3" || hits != 2 {
		t.Fatalf("expired cache result = %+v hits=%d", got, hits)
	}
}

func TestCheckInvalidURLAndCancelledContext(t *testing.T) {
	t.Setenv("WIFISENTINEL_UPDATE_URL", "://bad-url")
	got := Check(context.Background(), "0.1.0", t.TempDir(), true, "0.1.0")
	if got.Error == "" || got.UpdateAvailable {
		t.Fatalf("expected invalid URL error, got %+v", got)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"tag_name":"v2.0.0"}`)
	}))
	defer srv.Close()
	t.Setenv("WIFISENTINEL_UPDATE_URL", srv.URL)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got = Check(ctx, "0.1.0", t.TempDir(), true, "0.1.0")
	if got.Error == "" || got.UpdateAvailable {
		t.Fatalf("expected cancelled context error, got %+v", got)
	}
}

func TestFetchLatestSuccessAndErrors(t *testing.T) {
	orig := ReleasesURL
	t.Cleanup(func() { ReleasesURL = orig })

	// Valid JSON.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"tag_name":"v0.9.0","html_url":"https://example.com/v0.9.0"}`)
	}))
	ReleasesURL = srv.URL
	rel, err := FetchLatest(context.Background())
	srv.Close()
	if err != nil || rel.TagName != "v0.9.0" {
		t.Fatalf("FetchLatest = (%+v, %v)", rel, err)
	}

	// Malformed JSON.
	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `not-json`)
	}))
	ReleasesURL = badSrv.URL
	_, err = FetchLatest(context.Background())
	badSrv.Close()
	if err == nil {
		t.Fatal("expected JSON error")
	}

	// Invalid URL must return error instead of panicking.
	ReleasesURL = "://bad-url"
	if _, err := FetchLatest(context.Background()); err == nil {
		t.Fatal("expected invalid URL error")
	}

	// Cancelled context.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ReleasesURL = "http://127.0.0.1:1"
	if _, err := FetchLatest(ctx); err == nil {
		t.Fatal("expected cancelled context error")
	}
}
