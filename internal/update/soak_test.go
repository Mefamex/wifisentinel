package update

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/buildinfo"
)

// soakFeed is a fake release feed whose answer each case may change.
type soakFeed struct {
	rel      ReleaseFull
	checksum string
	status   int
	date     time.Time     // the server's clock; zero sends no Date header
	skew     time.Duration // how far the local clock is ahead of the server
	archive  atomic.Int32
}

func newSoakFeed(t *testing.T) (*soakFeed, DownloadOptions) {
	t.Helper()
	f := &soakFeed{status: http.StatusOK, date: soakStart}
	var base string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f.date.IsZero() {
			w.Header()["Date"] = nil
		} else {
			w.Header().Set("Date", f.date.Format(http.TimeFormat))
		}
		if f.status != http.StatusOK {
			w.WriteHeader(f.status)
			return
		}
		switch r.URL.Path {
		case "/releases/latest":
			rel := f.rel
			for i := range rel.Assets {
				rel.Assets[i].BrowserDownloadURL = base + "/dl/" + rel.Assets[i].Name
			}
			_ = json.NewEncoder(w).Encode(rel)
		case "/dl/checksums.txt":
			_, _ = w.Write([]byte(f.checksum))
		default:
			f.archive.Add(1)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	base = srv.URL
	f.rel = ReleaseFull{TagName: "v0.7.1", Assets: []Asset{{Name: "checksums.txt"}, {Name: "wifisentinel_0.7.1_linux_amd64.tar.gz"}}}
	f.checksum = SHA256Bytes([]byte("one")) + "  wifisentinel_0.7.1_linux_amd64.tar.gz\n"
	return f, DownloadOptions{BaseURL: srv.URL + "/releases/latest", AllowInsecureTestURL: true, GOOS: "linux", GOARCH: "amd64"}
}

var soakStart = time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

// evalAt checks at the given real time: the server says at, the local clock
// says at plus the feed's skew.
func evalAt(t *testing.T, feed *soakFeed, stateDir string, dl DownloadOptions, at time.Time) SoakResult {
	t.Helper()
	feed.date = at
	res, err := EvaluateSoak(context.Background(), SoakOptions{
		CurrentVersion: "0.7.0",
		StateDir:       stateDir,
		Now:            func() time.Time { return at.Add(feed.skew) },
		SoakDuration:   72 * time.Hour,
		Download:       dl,
	})
	if err != nil {
		t.Fatalf("EvaluateSoak: %v", err)
	}
	return res
}

func TestSoakEndsExactlyAtTheWaitingPeriod(t *testing.T) {
	feed, dl := newSoakFeed(t)
	dir := t.TempDir()
	evalAt(t, feed, dir, dl, soakStart)

	if res := evalAt(t, feed, dir, dl, soakStart.Add(72*time.Hour-time.Second)); res.Decision != SoakWaiting || res.Remaining != time.Second {
		t.Fatalf("one second early = %+v", res)
	}
	if res := evalAt(t, feed, dir, dl, soakStart.Add(72*time.Hour)); res.Decision != SoakReady {
		t.Fatalf("at 72h = %+v", res)
	}
}

func TestSoakWrongLocalClockChangesNothing(t *testing.T) {
	year := 365 * 24 * time.Hour
	// Local clock offsets at the first sight and at the later checks.
	for name, skews := range map[string][2]time.Duration{
		"stays ahead":          {4 * 24 * time.Hour, 4 * 24 * time.Hour},
		"ahead then corrected": {year, 0},
		"behind for a while":   {0, -30 * 24 * time.Hour},
		"behind then right":    {-30 * 24 * time.Hour, 0},
	} {
		feed, dl := newSoakFeed(t)
		dir := t.TempDir()
		feed.skew = skews[0]
		evalAt(t, feed, dir, dl, soakStart)
		feed.skew = skews[1]
		if res := evalAt(t, feed, dir, dl, soakStart.Add(time.Minute)); res.Decision != SoakWaiting || res.Remaining != 72*time.Hour-time.Minute {
			t.Errorf("%s: after one minute = %+v", name, res)
		}
		if res := evalAt(t, feed, dir, dl, soakStart.Add(72*time.Hour)); res.Decision != SoakReady {
			t.Errorf("%s: after 72h = %+v", name, res)
		}
	}
}

func TestSoakRepairsAFirstSightFromTheFuture(t *testing.T) {
	feed, dl := newSoakFeed(t)
	dir := t.TempDir()
	// An older version wrote the local time of a clock that was a year ahead.
	path := filepath.Join(dir, soakStateFile)
	if err := saveSoakState(path, SoakState{Version: "0.7.1", FirstSeen: soakStart.AddDate(1, 0, 0), ChecksumsSHA256: SHA256Bytes([]byte(feed.checksum))}); err != nil {
		t.Fatal(err)
	}
	if res := evalAt(t, feed, dir, dl, soakStart); res.Decision != SoakWaiting || res.Remaining != 72*time.Hour {
		t.Fatalf("first check = %+v, want a fresh 72h wait", res)
	}
	if res := evalAt(t, feed, dir, dl, soakStart.Add(72*time.Hour)); res.Decision != SoakReady {
		t.Fatalf("72h later = %+v", res)
	}
}

func TestSoakWithoutDateHeaderUsesTheLocalClock(t *testing.T) {
	feed, dl := newSoakFeed(t)
	dir := t.TempDir()
	check := func(at time.Time) SoakResult {
		t.Helper()
		feed.date = time.Time{}
		res, err := EvaluateSoak(context.Background(), SoakOptions{CurrentVersion: "0.7.0", StateDir: dir, Download: dl, SoakDuration: 72 * time.Hour, Now: func() time.Time { return at }})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	check(soakStart)
	if res := check(soakStart.Add(-30 * 24 * time.Hour)); res.Decision != SoakWaiting {
		t.Fatalf("clock behind = %+v", res)
	}
	if res := check(soakStart.Add(72 * time.Hour)); res.Decision != SoakReady {
		t.Fatalf("72h later = %+v", res)
	}
}

func TestSoakStartsOverOnUnreadableState(t *testing.T) {
	feed, dl := newSoakFeed(t)
	for _, content := range []string{"", "{", `{"version":"0.7.1"}`, `{"first_seen":"2020-01-01T00:00:00Z"}`} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, soakStateFile), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if res := evalAt(t, feed, dir, dl, soakStart); res.Decision != SoakWaiting || res.Remaining != 72*time.Hour {
			t.Fatalf("state %q = %+v, want a fresh wait", content, res)
		}
	}
}

func TestSoakIgnoresReleasesThatMustNotInstall(t *testing.T) {
	feed, dl := newSoakFeed(t)
	cases := map[string]func(){
		"draft":      func() { feed.rel.Draft = true },
		"prerelease": func() { feed.rel.Prerelease = true },
		"same":       func() { feed.rel.TagName = "v0.7.0" },
		"older":      func() { feed.rel.TagName = "v0.6.9" },
		"suffix":     func() { feed.rel.TagName = "v0.7.1-rc1" },
	}
	good := feed.rel
	for name, change := range cases {
		feed.rel = good
		change()
		dir := t.TempDir()
		if res := evalAt(t, feed, dir, dl, soakStart); res.Decision != SoakNoUpdate {
			t.Errorf("%s = %+v, want no update", name, res)
		}
		if _, ok := loadSoakState(filepath.Join(dir, soakStateFile)); ok {
			t.Errorf("%s started a waiting period", name)
		}
	}
}

func TestSoakKeepsTheTimerThroughBadAnswers(t *testing.T) {
	feed, dl := newSoakFeed(t)
	dir := t.TempDir()
	evalAt(t, feed, dir, dl, soakStart)
	good, goodSum := feed.rel, feed.checksum

	// A server error is reported, checksums.txt may be missing or be a login page.
	feed.status = http.StatusBadGateway
	if _, err := EvaluateSoak(context.Background(), SoakOptions{CurrentVersion: "0.7.0", StateDir: dir, Download: dl}); err == nil {
		t.Fatal("server error must be returned")
	}
	feed.status = http.StatusOK
	feed.rel.Assets = feed.rel.Assets[1:]
	if res := evalAt(t, feed, dir, dl, soakStart.Add(time.Hour)); res.Decision != SoakAssetsPending {
		t.Fatalf("no checksums.txt = %+v", res)
	}
	feed.rel, feed.checksum = good, "<html>sign in</html>"
	if res := evalAt(t, feed, dir, dl, soakStart.Add(2*time.Hour)); res.Decision != SoakAssetsPending {
		t.Fatalf("not a checksum list = %+v", res)
	}

	feed.checksum = goodSum
	if res := evalAt(t, feed, dir, dl, soakStart.Add(72*time.Hour)); res.Decision != SoakReady {
		t.Fatalf("after the bad answers = %+v, want the first timer to count", res)
	}
}

func TestAutoApplyDownloadsNothingBeforeItMayInstall(t *testing.T) {
	feed, dl := newSoakFeed(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "wifisentinel")
	if err := os.WriteFile(exe, []byte("OLD"), 0o755); err != nil {
		t.Fatal(err)
	}
	at := soakStart
	opts := ApplyOptions{
		CurrentVersion: "0.7.0", ExePath: exe, StateDir: filepath.Join(dir, "state"),
		AllowNonOfficial: true, SoakDuration: 72 * time.Hour, Download: dl,
		Now: func() time.Time { return at },
	}

	for _, wait := range []time.Duration{0, 24 * time.Hour, 72*time.Hour - time.Second} {
		at = soakStart.Add(wait)
		feed.date = at
		prep, err := PrepareUpdate(context.Background(), opts)
		if err != nil || prep.Ready || prep.Decision != SoakWaiting {
			t.Fatalf("after %s = (%+v, %v), want waiting", wait, prep, err)
		}
	}

	// A version that failed before is refused after the wait, without a download.
	if err := BlacklistVersion(opts.StateDir, "0.7.1", "test"); err != nil {
		t.Fatal(err)
	}
	at = soakStart.Add(72 * time.Hour)
	feed.date = at
	if _, err := PrepareUpdate(context.Background(), opts); !errors.Is(err, ErrBlacklistedVersion) {
		t.Fatalf("blacklisted version: err = %v", err)
	}
	if n := feed.archive.Load(); n != 0 {
		t.Fatalf("archive requested %d times", n)
	}
	if got, _ := os.ReadFile(exe); !strings.EqualFold(string(got), "OLD") {
		t.Fatalf("binary changed: %q", got)
	}
}

func TestOfficialBuildAlwaysWaits72Hours(t *testing.T) {
	prev := buildinfo.OfficialRelease
	buildinfo.OfficialRelease = "true"
	t.Cleanup(func() { buildinfo.OfficialRelease = prev })

	if got := effectiveSoakDuration(SoakOptions{SoakDuration: time.Second}); got != 72*time.Hour {
		t.Fatalf("soak = %s, want 72h", got)
	}
}
