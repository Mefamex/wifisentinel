package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/buildinfo"
)

func makeTarGz(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, content := range files {
		hdr := &tar.Header{
			Name: name,
			Mode: 0o755,
			Size: int64(len(content)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("tar header: %v", err)
		}
		if _, err := tw.Write(content); err != nil {
			t.Fatalf("tar write: %v", err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar close: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gz close: %v", err)
	}
	return buf.Bytes()
}

func makeZip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create: %v", err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatalf("zip write: %v", err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

// TestOfficialReleaseIgnoresUpdateURLEnvAndRejectsHTTP verifies that when
// buildinfo.OfficialRelease is "true", WIFISENTINEL_UPDATE_URL and opts.BaseURL
// are completely ignored, HTTP URLs are rejected, and soak duration is pinned
// to 72 hours.
func TestOfficialReleaseIgnoresUpdateURLEnvAndRejectsHTTP(t *testing.T) {
	prevOfficial := buildinfo.OfficialRelease
	buildinfo.OfficialRelease = "true"
	t.Cleanup(func() { buildinfo.OfficialRelease = prevOfficial })

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	t.Setenv("WIFISENTINEL_UPDATE_URL", srv.URL)

	opts := DownloadOptions{
		BaseURL:              srv.URL,
		AllowInsecureTestURL: true,
	}
	if got := effectiveReleasesURL(opts); got != officialReleasesURL {
		t.Fatalf("effectiveReleasesURL in official build = %q, want %q", got, officialReleasesURL)
	}
	if allowTestHTTP(opts) {
		t.Fatal("allowTestHTTP must be false in official release builds")
	}

	// Direct HTTP download must be rejected without touching the server.
	if _, err := DownloadBytes(context.Background(), srv.URL+"/checksums.txt", maxChecksumsBytes, opts); !errors.Is(err, ErrDisallowedURL) {
		t.Fatalf("DownloadBytes(http) in official build = %v, want ErrDisallowedURL", err)
	}
	// Non-allowlisted HTTPS host must also be rejected.
	if _, err := DownloadBytes(context.Background(), "https://evil.example.com/checksums.txt", maxChecksumsBytes, opts); !errors.Is(err, ErrDisallowedURL) {
		t.Fatalf("DownloadBytes(non-allowlisted host) = %v, want ErrDisallowedURL", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("fake server received %d requests in official build, want 0", hits.Load())
	}

	// Soak duration cannot be shortened in official builds.
	if got := effectiveSoakDuration(SoakOptions{SoakDuration: time.Second}); got != DefaultSoakDuration {
		t.Fatalf("effectiveSoakDuration in official build = %v, want %v", got, DefaultSoakDuration)
	}

	// update.Check must also ignore WIFISENTINEL_UPDATE_URL in official builds
	// (we cancel ctx immediately so it never hits real GitHub, and verify the
	// fake local HTTP server still gets 0 hits).
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	_ = Check(cancelCtx, "0.7.0", t.TempDir(), true, "0.7.0")
	if hits.Load() != 0 {
		t.Fatalf("update.Check hit fake server %d times in official build, want 0", hits.Load())
	}
}

func TestDownloadAndExtractSHA256MatchAndMismatch(t *testing.T) {
	fakeBin := []byte("#!/bin/sh\necho wifisentinel version 0.7.1\n")
	tgz := makeTarGz(t, map[string][]byte{"wifisentinel": fakeBin})
	tgzSHA := SHA256Bytes(tgz)

	winBin := []byte("MZ-fake-windows-binary")
	zipBytes := makeZip(t, map[string][]byte{"wifisentinel.exe": winBin})
	zipSHA := SHA256Bytes(zipBytes)

	csBody := tgzSHA + "  wifisentinel_0.7.1_linux_amd64.tar.gz\n" +
		zipSHA + "  wifisentinel_0.7.1_windows_amd64.zip\n"

	var corruptArchive atomic.Bool
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			rel := ReleaseFull{
				TagName: "v0.7.1",
				HTMLURL: srvURL + "/releases/tag/v0.7.1",
				Assets: []Asset{
					{Name: "checksums.txt", BrowserDownloadURL: srvURL + "/dl/checksums.txt"},
					{Name: "wifisentinel_0.7.1_linux_amd64.tar.gz", BrowserDownloadURL: srvURL + "/dl/linux.tar.gz"},
					{Name: "wifisentinel_0.7.1_windows_amd64.zip", BrowserDownloadURL: srvURL + "/dl/windows.zip"},
				},
			}
			_ = json.NewEncoder(w).Encode(rel)
		case "/dl/checksums.txt":
			_, _ = w.Write([]byte(csBody))
		case "/dl/linux.tar.gz":
			if corruptArchive.Load() {
				_, _ = w.Write([]byte("corrupted-archive"))
				return
			}
			_, _ = w.Write(tgz)
		case "/dl/windows.zip":
			_, _ = w.Write(zipBytes)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	opts := DownloadOptions{
		BaseURL:              srv.URL + "/releases/latest",
		AllowInsecureTestURL: true,
		GOOS:                 "linux",
		GOARCH:               "amd64",
	}

	rel, err := FetchRelease(context.Background(), opts)
	if err != nil {
		t.Fatalf("FetchRelease: %v", err)
	}

	// 1. Valid Linux tar.gz download + SHA-256 + extraction.
	dest := filepath.Join(t.TempDir(), "wifisentinel.new")
	if err := DownloadAndVerifyRelease(context.Background(), rel, dest, opts); err != nil {
		t.Fatalf("DownloadAndVerifyRelease(linux): %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(got, fakeBin) {
		t.Fatalf("extracted linux binary mismatch: err=%v got=%q", err, got)
	}

	// 2. Valid Windows zip download + SHA-256 + extraction.
	winOpts := opts
	winOpts.GOOS = "windows"
	winDest := filepath.Join(t.TempDir(), "wifisentinel.exe.new")
	if err := DownloadAndVerifyRelease(context.Background(), rel, winDest, winOpts); err != nil {
		t.Fatalf("DownloadAndVerifyRelease(windows): %v", err)
	}
	gotWin, err := os.ReadFile(winDest)
	if err != nil || !bytes.Equal(gotWin, winBin) {
		t.Fatalf("extracted windows binary mismatch: err=%v got=%q", err, gotWin)
	}

	// 3. Corrupted archive fails with ErrChecksumMismatch and leaves no dest file.
	corruptArchive.Store(true)
	badDest := filepath.Join(t.TempDir(), "wifisentinel.bad")
	err = DownloadAndVerifyRelease(context.Background(), rel, badDest, opts)
	if !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("corrupted archive err = %v, want ErrChecksumMismatch", err)
	}
	if _, statErr := os.Stat(badDest); !os.IsNotExist(statErr) {
		t.Fatalf("badDest should not exist after checksum mismatch")
	}

	// 4. Missing platform asset returns ErrAssetsIncomplete (not a fatal blacklist error).
	armOpts := opts
	armOpts.GOARCH = "arm64"
	err = DownloadAndVerifyRelease(context.Background(), rel, filepath.Join(t.TempDir(), "arm"), armOpts)
	if !errors.Is(err, ErrAssetsIncomplete) {
		t.Fatalf("missing asset err = %v, want ErrAssetsIncomplete", err)
	}
}

func TestDownloadTruncatedEOFLeavesNoDestFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Advertise 1000 bytes but close connection after writing only 10 bytes.
		w.Header().Set("Content-Length", "1000")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("0123456789"))
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		if hj, ok := w.(http.Hijacker); ok {
			if conn, _, err := hj.Hijack(); err == nil {
				_ = conn.Close()
			}
		}
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "archive.tar.gz")
	err := DownloadToFile(context.Background(), srv.URL+"/archive.tar.gz", dest, maxArchiveBytes, DownloadOptions{
		AllowInsecureTestURL: true,
	})
	if err == nil {
		t.Fatal("expected error on truncated download, got nil")
	}
	if _, statErr := os.Stat(dest); !os.IsNotExist(statErr) {
		t.Fatalf("truncated destination file should be removed, statErr=%v", statErr)
	}
}

func TestSoak72HourWaitChecksumChangeReleaseDeletedAndNewerVersion(t *testing.T) {
	stateDir := t.TempDir()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

	tag := "v0.7.1"
	csText := SHA256Bytes([]byte("v1")) + "  wifisentinel_0.7.1_linux_amd64.tar.gz\n"
	deleted := false

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Date", now.Format(http.TimeFormat))
		if deleted {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		switch r.URL.Path {
		case "/releases/latest":
			rel := ReleaseFull{
				TagName: tag,
				HTMLURL: srvURL + "/releases/tag/" + tag,
				Assets: []Asset{
					{Name: "checksums.txt", BrowserDownloadURL: srvURL + "/dl/checksums.txt"},
				},
			}
			_ = json.NewEncoder(w).Encode(rel)
		case "/dl/checksums.txt":
			_, _ = w.Write([]byte(csText))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	eval := func() SoakResult {
		t.Helper()
		res, err := EvaluateSoak(context.Background(), SoakOptions{
			CurrentVersion: "0.7.0",
			StateDir:       stateDir,
			Now:            func() time.Time { return now },
			SoakDuration:   72 * time.Hour,
			Download: DownloadOptions{
				BaseURL:              srv.URL + "/releases/latest",
				AllowInsecureTestURL: true,
			},
		})
		if err != nil {
			t.Fatalf("EvaluateSoak: %v", err)
		}
		return res
	}

	// 1. First sight -> waiting (72h remaining).
	res := eval()
	if res.Decision != SoakWaiting || res.Remaining != 72*time.Hour {
		t.Fatalf("first sight = %+v, want SoakWaiting(72h)", res)
	}

	// 2. After 71h -> still waiting (1h remaining).
	now = now.Add(71 * time.Hour)
	res = eval()
	if res.Decision != SoakWaiting || res.Remaining != time.Hour {
		t.Fatalf("at 71h = %+v, want SoakWaiting(1h)", res)
	}

	// 3. checksums.txt changes during soak -> SoakChecksumChanged + timer reset.
	csText = SHA256Bytes([]byte("tampered")) + "  wifisentinel_0.7.1_linux_amd64.tar.gz\n"
	now = now.Add(2 * time.Hour) // would have been 73h
	res = eval()
	if res.Decision != SoakChecksumChanged || res.Warning == "" {
		t.Fatalf("checksum change = %+v, want SoakChecksumChanged with warning", res)
	}

	// 4. After 10h since reset -> still waiting.
	now = now.Add(10 * time.Hour)
	res = eval()
	if res.Decision != SoakWaiting {
		t.Fatalf("10h after reset = %+v, want SoakWaiting", res)
	}

	// 5. After 72h since reset -> SoakReady.
	now = now.Add(62 * time.Hour)
	res = eval()
	if res.Decision != SoakReady || res.Version != "0.7.1" {
		t.Fatalf("72h after reset = %+v, want SoakReady(0.7.1)", res)
	}

	// 6. Newer version v0.7.2 appears -> timer resets for v0.7.2.
	tag = "v0.7.2"
	csText = SHA256Bytes([]byte("v2")) + "  wifisentinel_0.7.2_linux_amd64.tar.gz\n"
	res = eval()
	if res.Decision != SoakWaiting || res.Version != "0.7.2" {
		t.Fatalf("newer version = %+v, want SoakWaiting(0.7.2)", res)
	}

	// 7. Release deleted (404) -> SoakReleaseDeleted.
	deleted = true
	res = eval()
	if res.Decision != SoakReleaseDeleted {
		t.Fatalf("deleted release = %+v, want SoakReleaseDeleted", res)
	}
}
