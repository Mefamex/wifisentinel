// Package update checks GitHub Releases for a newer wifisentinel version.
//
// It only ever *reports*; it never downloads, replaces or executes anything.
// Any future self-update must verify SHA-256 against checksums.txt from the
// same release over HTTPS before touching any file; that rule is recorded in
// docs/NOTES.md. Checks are silent on failure, rate-limited to one network
// call per 24 hours per machine, and can be disabled.
package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Mefamex/wifisentinel/internal/buildinfo"
)

// ReleasesURL is the GitHub Releases endpoint. Overridable for tests with
// WIFISENTINEL_UPDATE_URL (hidden, never committed).
var ReleasesURL = "https://api.github.com/repos/Mefamex/wifisentinel/releases/latest"

const (
	maxAge       = 24 * time.Hour
	httpTimeout  = 5 * time.Second
	maxBodyBytes = 512 * 1024
	cacheFile    = "update-check.json"
)

// CheckedAt/Latest/URL cache.
type cache struct {
	CheckedAt time.Time `json:"checked_at"`
	Latest    string    `json:"latest"`
	URL       string    `json:"url"`
}

// Release is the subset of GitHub release JSON we read.
type Release struct {
	TagName string `json:"tag_name"`
	HTMLURL string `json:"html_url"`
}

// Result describes an update check.
type Result struct {
	Current         string `json:"current"`
	Latest          string `json:"latest"`
	UpdateAvailable bool   `json:"update_available"`
	URL             string `json:"url"`
	CheckedAt       string `json:"checked_at"`
	Cached          bool   `json:"cached"`
	Error           string `json:"-"`
}

// Check returns the update status. `force` bypasses the 24h cache.
// `cacheDir` is typically `<state_dir>`. Errors are returned in Result.Error,
// not as a Go error, so callers can fail silently.
func Check(ctx context.Context, current, cacheDir string, force bool, version string) Result {
	releasesURL := ReleasesURL
	allowTest := false
	if buildinfo.IsOfficialRelease() {
		releasesURL = officialReleasesURL
	} else if env := strings.TrimSpace(os.Getenv("WIFISENTINEL_UPDATE_URL")); env != "" {
		releasesURL = env
		allowTest = true
	} else if releasesURL != officialReleasesURL {
		allowTest = true
	}

	result := Result{Current: current}
	cachePath := filepath.Join(cacheDir, cacheFile)
	var cached cache
	if data, err := os.ReadFile(cachePath); err == nil {
		_ = json.Unmarshal(data, &cached)
	}

	if !force && !cached.CheckedAt.IsZero() && time.Since(cached.CheckedAt) < maxAge {
		result.Latest = cached.Latest
		result.URL = cached.URL
		result.CheckedAt = cached.CheckedAt.Format(time.RFC3339)
		result.Cached = true
		result.UpdateAvailable = result.Latest != "" && semverLess(current, result.Latest)
		return result
	}

	if _, err := validateURL(releasesURL, allowTest); err != nil {
		result.Error = err.Error()
		return result
	}

	// Fetch.
	fetchCtx, cancel := context.WithTimeout(ctx, httpTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, releasesURL, nil)
	if err != nil {
		result.Error = err.Error()
		saveCache(cachePath, cache{CheckedAt: time.Now(), Latest: cached.Latest, URL: cached.URL})
		return result
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "wifisentinel/"+version)

	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	client := &http.Client{
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		result.Error = err.Error()
		saveCache(cachePath, cache{CheckedAt: time.Now(), Latest: cached.Latest, URL: cached.URL})
		return result
	}
	defer resp.Body.Close()

	// Portal arkasında veya hata durumlarında sessizce pas geç.
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		result.Error = fmt.Sprintf("rate limited (%d); will retry later", resp.StatusCode)
		saveCache(cachePath, cache{CheckedAt: time.Now(), Latest: cached.Latest, URL: cached.URL})
		return result
	}
	if resp.StatusCode == http.StatusNotFound {
		result.Error = "no releases"
		saveCache(cachePath, cache{CheckedAt: time.Now(), Latest: cached.Latest, URL: cached.URL})
		return result
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		result.Error = "portal or redirect; check skipped"
		saveCache(cachePath, cache{CheckedAt: time.Now(), Latest: cached.Latest, URL: cached.URL})
		return result
	}
	if resp.StatusCode != http.StatusOK {
		result.Error = fmt.Sprintf("unexpected status %d", resp.StatusCode)
		saveCache(cachePath, cache{CheckedAt: time.Now(), Latest: cached.Latest, URL: cached.URL})
		return result
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		result.Error = err.Error()
		saveCache(cachePath, cache{CheckedAt: time.Now(), Latest: cached.Latest, URL: cached.URL})
		return result
	}

	var release Release
	if err := json.Unmarshal(body, &release); err != nil {
		// HTML 200 portal page or malformed JSON: silently skip.
		result.Error = "could not parse release JSON"
		saveCache(cachePath, cache{CheckedAt: time.Now(), Latest: cached.Latest, URL: cached.URL})
		return result
	}

	latest := normalizeTag(release.TagName)
	url := release.HTMLURL
	if url == "" {
		url = strings.TrimSuffix(releasesURL, "/releases/latest") + "/releases/tag/" + release.TagName
	}

	result.Latest = latest
	result.URL = url
	result.UpdateAvailable = latest != "" && semverLess(current, latest)
	result.CheckedAt = time.Now().Format(time.RFC3339)

	saveCache(cachePath, cache{CheckedAt: time.Now(), Latest: latest, URL: url})
	return result
}

func saveCache(path string, c cache) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(path, data, 0o600)
}

func normalizeTag(tag string) string {
	tag = strings.TrimSpace(tag)
	tag = strings.TrimPrefix(tag, "v")
	return tag
}

// semverLess reports whether current < latest using semver precedence.
// Pre-releases are excluded from "update available" by default.
func semverLess(current, latest string) bool {
	curParts, curPre := parseSemver(current)
	latParts, latPre := parseSemver(latest)
	if latPre {
		return false
	}
	for i := 0; i < 3; i++ {
		if curParts[i] != latParts[i] {
			return curParts[i] < latParts[i]
		}
	}
	// Same numeric version: release > pre-release.
	return curPre
}

func parseSemver(v string) ([3]int, bool) {
	var parts [3]int
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	pre := false
	if i := strings.IndexByte(v, '-'); i >= 0 {
		pre = true
		v = v[:i]
	}
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i]
	}
	segs := strings.Split(v, ".")
	for i := 0; i < 3 && i < len(segs); i++ {
		n, _ := strconv.Atoi(segs[i])
		parts[i] = n
	}
	return parts, pre
}

// FetchLatest is a test helper hitting ReleasesURL directly.
func FetchLatest(ctx context.Context) (Release, error) {
	fetchCtx, cancel := context.WithTimeout(ctx, httpTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, ReleasesURL, nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "wifisentinel")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return Release{}, err
	}
	var r Release
	if err := json.Unmarshal(body, &r); err != nil {
		return Release{}, err
	}
	return r, nil
}
