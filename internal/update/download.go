package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Mefamex/wifisentinel/internal/buildinfo"
)

const (
	// DefaultSoakDuration is the mandatory 72-hour soak period between first
	// seeing a release and automatically applying it. In official release
	// builds this value is fixed and cannot be overridden by config or env.
	DefaultSoakDuration = 72 * time.Hour

	maxChecksumsBytes      = 256 * 1024       // 256 KiB
	maxArchiveBytes        = 32 * 1024 * 1024 // 32 MiB
	maxBinaryBytes         = 64 * 1024 * 1024 // 64 MiB decompressed cap
	downloadTimeout        = 30 * time.Second
	archiveDownloadTimeout = 5 * time.Minute

	officialReleasesURL = "https://api.github.com/repos/Mefamex/wifisentinel/releases/latest"
)

// Sentinel errors for download and verification.
var (
	ErrAssetsIncomplete  = errors.New("release assets not yet uploaded")
	ErrReleaseNotFound   = errors.New("release not found")
	ErrNoUpdateAvailable = errors.New("already up to date")
	ErrChecksumMismatch  = errors.New("SHA-256 checksum mismatch")
	ErrDisallowedURL     = errors.New("disallowed update URL")
)

// allowedDownloadHosts is the strict HTTPS redirect allowlist for GitHub Releases.
var allowedDownloadHosts = map[string]bool{
	"api.github.com":                        true,
	"github.com":                            true,
	"objects.githubusercontent.com":         true,
	"release-assets.githubusercontent.com":  true,
	"github-releases.githubusercontent.com": true,
}

// Asset represents one downloadable file attached to a GitHub Release.
type Asset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

// ReleaseFull is the GitHub Release payload used by the auto-updater.
type ReleaseFull struct {
	TagName    string  `json:"tag_name"`
	HTMLURL    string  `json:"html_url"`
	Draft      bool    `json:"draft"`
	Prerelease bool    `json:"prerelease"`
	Assets     []Asset `json:"assets"`
	// ServerTime is the Date header of the release answer (zero if unknown).
	ServerTime time.Time `json:"-"`
}

// DownloadOptions configures release fetching and downloading.
// Security invariant: when buildinfo.IsOfficialRelease() is true, BaseURL,
// WIFISENTINEL_UPDATE_URL, AllowInsecureTestURL, and SoakDuration overrides
// are ignored so no environment variable or caller option can bypass HTTPS,
// host allowlisting, or the 72-hour soak window.
type DownloadOptions struct {
	BaseURL                 string
	AllowInsecureTestURL    bool
	UserAgent               string
	GOOS                    string
	GOARCH                  string
	Client                  *http.Client
	ExpectedChecksumsSHA256 string // when non-empty, downloaded checksums.txt must match this SHA-256
}

// effectiveReleasesURL returns the release metadata endpoint.
// Official release builds ALWAYS use officialReleasesURL and ignore
// WIFISENTINEL_UPDATE_URL and opts.BaseURL.
func effectiveReleasesURL(opts DownloadOptions) string {
	if buildinfo.IsOfficialRelease() {
		return officialReleasesURL
	}
	if u := strings.TrimSpace(opts.BaseURL); u != "" {
		return u
	}
	if env := strings.TrimSpace(os.Getenv("WIFISENTINEL_UPDATE_URL")); env != "" {
		return env
	}
	return ReleasesURL
}

func allowTestHTTP(opts DownloadOptions) bool {
	if buildinfo.IsOfficialRelease() {
		return false
	}
	return opts.AllowInsecureTestURL || strings.TrimSpace(os.Getenv("WIFISENTINEL_UPDATE_URL")) != ""
}

func validateURL(raw string, allowTest bool) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("%w: invalid URL %q", ErrDisallowedURL, raw)
	}
	if allowTest {
		if u.Scheme != "https" && u.Scheme != "http" {
			return nil, fmt.Errorf("%w: scheme %q", ErrDisallowedURL, u.Scheme)
		}
		return u, nil
	}
	if u.Scheme != "https" {
		return nil, fmt.Errorf("%w: non-HTTPS scheme %q", ErrDisallowedURL, u.Scheme)
	}
	host := strings.ToLower(u.Hostname())
	if !allowedDownloadHosts[host] {
		return nil, fmt.Errorf("%w: host %q not in allowlist", ErrDisallowedURL, host)
	}
	return u, nil
}

func newDirectHTTPClient(opts DownloadOptions) *http.Client {
	if opts.Client != nil {
		return opts.Client
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil // direct connection, never follow HTTP_PROXY/HTTPS_PROXY
	return &http.Client{
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// AssetName returns the expected GoReleaser archive filename for ver/goos/goarch.
func AssetName(ver, goos, goarch string) string {
	ver = normalizeTag(ver)
	ext := "tar.gz"
	if goos == "windows" {
		ext = "zip"
	}
	return fmt.Sprintf("wifisentinel_%s_%s_%s.%s", ver, goos, goarch, ext)
}

// BinaryName returns the executable filename inside an archive for goos.
func BinaryName(goos string) string {
	if goos == "windows" {
		return "wifisentinel.exe"
	}
	return "wifisentinel"
}

// IsStableSemver reports whether tag is a strict stable vX.Y.Z / X.Y.Z release
// with no pre-release or build metadata suffix.
func IsStableSemver(tag string) bool {
	v := normalizeTag(tag)
	if v == "" || strings.ContainsAny(v, "-+") {
		return false
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return false
	}
	for _, p := range parts {
		if p == "" {
			return false
		}
		for i := 0; i < len(p); i++ {
			if p[i] < '0' || p[i] > '9' {
				return false
			}
		}
	}
	return true
}

// FetchRelease retrieves the latest release metadata without following redirects.
func FetchRelease(ctx context.Context, opts DownloadOptions) (ReleaseFull, error) {
	endpoint := effectiveReleasesURL(opts)
	allowTest := allowTestHTTP(opts)
	if _, err := validateURL(endpoint, allowTest); err != nil {
		return ReleaseFull{}, err
	}

	reqCtx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return ReleaseFull{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	ua := opts.UserAgent
	if ua == "" {
		ua = "wifisentinel/" + buildinfo.Version
	}
	req.Header.Set("User-Agent", ua)

	client := newDirectHTTPClient(opts)
	resp, err := client.Do(req)
	if err != nil {
		return ReleaseFull{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return ReleaseFull{}, ErrReleaseNotFound
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return ReleaseFull{}, fmt.Errorf("unexpected redirect (%d) from release API", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return ReleaseFull{}, fmt.Errorf("release API status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return ReleaseFull{}, err
	}
	if len(body) > maxBodyBytes {
		return ReleaseFull{}, fmt.Errorf("release JSON exceeds %d bytes", maxBodyBytes)
	}

	var rel ReleaseFull
	if err := json.Unmarshal(body, &rel); err != nil {
		return ReleaseFull{}, fmt.Errorf("parse release JSON: %w", err)
	}
	if t, err := http.ParseTime(resp.Header.Get("Date")); err == nil {
		rel.ServerTime = t.UTC()
	}
	return rel, nil
}

// FindAsset locates a named asset in rel.Assets.
func FindAsset(rel ReleaseFull, name string) (Asset, bool) {
	for _, a := range rel.Assets {
		if a.Name == name {
			return a, true
		}
	}
	return Asset{}, false
}

// DownloadBytes fetches a release asset (at most 1 allowlisted redirect) up to maxBytes.
func DownloadBytes(ctx context.Context, rawURL string, maxBytes int64, opts DownloadOptions) ([]byte, error) {
	var buf bytes.Buffer
	if err := downloadToWriter(ctx, rawURL, maxBytes, downloadTimeout, opts, &buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// DownloadToFile downloads a release archive directly into destPath with size cap
// and a generous timeout suitable for slow Wi-Fi links.
func DownloadToFile(ctx context.Context, rawURL, destPath string, maxBytes int64, opts DownloadOptions) error {
	f, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	err = downloadToWriter(ctx, rawURL, maxBytes, archiveDownloadTimeout, opts, f)
	closeErr := f.Close()
	if err != nil {
		_ = os.Remove(destPath)
		return err
	}
	if closeErr != nil {
		_ = os.Remove(destPath)
		return closeErr
	}
	return nil
}

func downloadToWriter(ctx context.Context, rawURL string, maxBytes int64, timeout time.Duration, opts DownloadOptions, dst io.Writer) error {
	allowTest := allowTestHTTP(opts)
	if _, err := validateURL(rawURL, allowTest); err != nil {
		return err
	}

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	client := newDirectHTTPClient(opts)
	ua := opts.UserAgent
	if ua == "" {
		ua = "wifisentinel/" + buildinfo.Version
	}

	currentURL := rawURL
	for hop := 0; hop < 2; hop++ {
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, currentURL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", ua)

		resp, err := client.Do(req)
		if err != nil {
			return err
		}

		if resp.StatusCode == http.StatusFound || resp.StatusCode == http.StatusMovedPermanently ||
			resp.StatusCode == http.StatusTemporaryRedirect || resp.StatusCode == http.StatusPermanentRedirect {
			loc := resp.Header.Get("Location")
			resp.Body.Close()
			if hop == 1 {
				return fmt.Errorf("%w: too many redirects", ErrDisallowedURL)
			}
			if loc == "" {
				return fmt.Errorf("%w: empty redirect location", ErrDisallowedURL)
			}
			if _, err := validateURL(loc, allowTest); err != nil {
				return err
			}
			currentURL = loc
			continue
		}

		if resp.StatusCode == http.StatusNotFound {
			resp.Body.Close()
			return ErrAssetsIncomplete
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return fmt.Errorf("download status %d", resp.StatusCode)
		}

		if resp.ContentLength > maxBytes {
			resp.Body.Close()
			return fmt.Errorf("download size %d exceeds limit %d", resp.ContentLength, maxBytes)
		}

		n, err := io.Copy(dst, io.LimitReader(resp.Body, maxBytes+1))
		resp.Body.Close()
		if err != nil {
			return err
		}
		if n > maxBytes {
			return fmt.Errorf("download exceeded %d bytes", maxBytes)
		}
		if resp.ContentLength > 0 && n != resp.ContentLength {
			return io.ErrUnexpectedEOF
		}
		return nil
	}
	return fmt.Errorf("%w: redirect loop", ErrDisallowedURL)
}

// ParseChecksums parses a GoReleaser checksums.txt file ("<sha256>  <name>").
func ParseChecksums(data []byte) (map[string]string, error) {
	out := make(map[string]string)
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		sum := strings.ToLower(fields[0])
		if len(sum) != 64 {
			continue
		}
		if _, err := hex.DecodeString(sum); err != nil {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		out[name] = sum
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("checksums.txt contains no valid SHA-256 entries")
	}
	return out, nil
}

// SHA256Bytes returns the lowercase hex SHA-256 digest of data.
func SHA256Bytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// VerifyFileSHA256 verifies that path matches expectedHex (case-insensitive).
func VerifyFileSHA256(path, expectedHex string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	want := strings.ToLower(strings.TrimSpace(expectedHex))
	if got != want {
		return fmt.Errorf("%w: got %s, want %s", ErrChecksumMismatch, got, want)
	}
	return nil
}

// ExtractBinary extracts only the expected wifisentinel executable from a
// .tar.gz or .zip archive into destPath (mode 0755).
func ExtractBinary(archivePath, goos, destPath string) error {
	targetName := BinaryName(goos)
	if strings.HasSuffix(strings.ToLower(archivePath), ".zip") {
		return extractFromZip(archivePath, targetName, destPath)
	}
	return extractFromTarGz(archivePath, targetName, destPath)
}

func extractFromTarGz(archivePath, targetName, destPath string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("open gzip: %w", err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("read tar: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if filepath.Base(hdr.Name) != targetName {
			continue
		}
		return writeExtractedBinary(tr, destPath)
	}
	return fmt.Errorf("binary %q not found in archive", targetName)
}

func extractFromZip(archivePath, targetName, destPath string) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("open zip: %w", err)
	}
	defer zr.Close()

	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if filepath.Base(f.Name) != targetName {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		err = writeExtractedBinary(rc, destPath)
		rc.Close()
		return err
	}
	return fmt.Errorf("binary %q not found in zip archive", targetName)
}

func writeExtractedBinary(r io.Reader, destPath string) error {
	out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(r, maxBinaryBytes+1))
	syncErr := out.Sync()
	closeErr := out.Close()
	if err != nil {
		_ = os.Remove(destPath)
		return err
	}
	if n > maxBinaryBytes {
		_ = os.Remove(destPath)
		return fmt.Errorf("extracted binary exceeds %d bytes", maxBinaryBytes)
	}
	if syncErr != nil {
		_ = os.Remove(destPath)
		return syncErr
	}
	if closeErr != nil {
		_ = os.Remove(destPath)
		return closeErr
	}
	return nil
}

// DownloadAndVerifyRelease downloads checksums.txt and the platform archive for
// rel, verifies SHA-256, and extracts the binary into destBinaryPath.
func DownloadAndVerifyRelease(ctx context.Context, rel ReleaseFull, destBinaryPath string, opts DownloadOptions) error {
	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	goarch := opts.GOARCH
	if goarch == "" {
		goarch = runtime.GOARCH
	}

	ver := normalizeTag(rel.TagName)
	assetName := AssetName(ver, goos, goarch)
	asset, ok := FindAsset(rel, assetName)
	if !ok {
		return fmt.Errorf("%w: %s", ErrAssetsIncomplete, assetName)
	}
	csAsset, ok := FindAsset(rel, "checksums.txt")
	if !ok {
		return fmt.Errorf("%w: checksums.txt", ErrAssetsIncomplete)
	}

	csBytes, err := DownloadBytes(ctx, csAsset.BrowserDownloadURL, maxChecksumsBytes, opts)
	if err != nil {
		return fmt.Errorf("download checksums.txt: %w", err)
	}
	if opts.ExpectedChecksumsSHA256 != "" {
		gotCS := SHA256Bytes(csBytes)
		if gotCS != strings.ToLower(strings.TrimSpace(opts.ExpectedChecksumsSHA256)) {
			return fmt.Errorf("%w: checksums.txt digest changed (%s != %s)", ErrChecksumMismatch, gotCS, opts.ExpectedChecksumsSHA256)
		}
	}
	checksums, err := ParseChecksums(csBytes)
	if err != nil {
		return err
	}
	expectedSHA, ok := checksums[assetName]
	if !ok {
		return fmt.Errorf("%w: %s missing from checksums.txt", ErrAssetsIncomplete, assetName)
	}

	tmpDir, err := os.MkdirTemp(filepath.Dir(destBinaryPath), ".wifisentinel-dl-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	archivePath := filepath.Join(tmpDir, assetName)
	if err := DownloadToFile(ctx, asset.BrowserDownloadURL, archivePath, maxArchiveBytes, opts); err != nil {
		return fmt.Errorf("download archive %s: %w", assetName, err)
	}
	if err := VerifyFileSHA256(archivePath, expectedSHA); err != nil {
		return err
	}
	return ExtractBinary(archivePath, goos, destBinaryPath)
}
