package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Mefamex/wifisentinel/internal/buildinfo"

	"github.com/Mefamex/wifisentinel/internal/lockfile"
)

const soakStateFile = "update-soak.json"

// soakClockSlack is how far a stored first sight may be ahead of the server.
const soakClockSlack = time.Hour

// SoakDecision describes the outcome of EvaluateSoak.
type SoakDecision string

const (
	SoakNoUpdate        SoakDecision = "no_update"
	SoakWaiting         SoakDecision = "waiting"
	SoakChecksumChanged SoakDecision = "checksum_changed"
	SoakReleaseDeleted  SoakDecision = "release_deleted"
	SoakAssetsPending   SoakDecision = "assets_pending"
	SoakReady           SoakDecision = "ready"
)

// SoakState is persisted in state_dir/update-soak.json to track when a release
// was first observed locally and pin its checksums.txt SHA-256 digest.
type SoakState struct {
	Version         string    `json:"version"`
	FirstSeen       time.Time `json:"first_seen"`
	ChecksumsSHA256 string    `json:"checksums_sha256"`
	ReleaseURL      string    `json:"release_url,omitempty"`
}

// SoakResult is returned by EvaluateSoak.
type SoakResult struct {
	Decision        SoakDecision
	Release         ReleaseFull
	Version         string
	ChecksumsSHA256 string
	Remaining       time.Duration
	Warning         string
}

// SoakOptions configures EvaluateSoak.
// When buildinfo.IsOfficialRelease() is true, SoakDuration is always forced to
// DefaultSoakDuration (72h) regardless of what the caller passes.
type SoakOptions struct {
	CurrentVersion string
	StateDir       string
	Now            func() time.Time
	SoakDuration   time.Duration
	Download       DownloadOptions
}

func effectiveSoakDuration(opts SoakOptions) time.Duration {
	if buildinfo.IsOfficialRelease() || opts.SoakDuration <= 0 {
		return DefaultSoakDuration
	}
	return opts.SoakDuration
}

// EvaluateSoak checks the latest stable release against the 72-hour soak
// window, checksums.txt SHA-256 pin, and live release availability.
func EvaluateSoak(ctx context.Context, opts SoakOptions) (SoakResult, error) {
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	soakDur := effectiveSoakDuration(opts)

	rel, err := FetchRelease(ctx, opts.Download)
	if err != nil {
		if errors.Is(err, ErrReleaseNotFound) {
			return SoakResult{Decision: SoakReleaseDeleted}, nil
		}
		return SoakResult{}, err
	}

	// The wait is measured by the server's clock at both ends, so a local clock
	// that is wrong neither shortens nor extends it. The local clock is used
	// only when the answer has no Date header.
	now := rel.ServerTime
	if now.IsZero() {
		now = nowFn().UTC()
	}

	if rel.Draft || rel.Prerelease || !IsStableSemver(rel.TagName) {
		return SoakResult{Decision: SoakNoUpdate}, nil
	}
	latest := normalizeTag(rel.TagName)
	if !semverLess(opts.CurrentVersion, latest) {
		return SoakResult{Decision: SoakNoUpdate, Version: latest}, nil
	}

	csAsset, ok := FindAsset(rel, "checksums.txt")
	if !ok {
		return SoakResult{Decision: SoakAssetsPending, Version: latest, Release: rel}, nil
	}
	csBytes, err := DownloadBytes(ctx, csAsset.BrowserDownloadURL, maxChecksumsBytes, opts.Download)
	if err != nil {
		if errors.Is(err, ErrAssetsIncomplete) {
			return SoakResult{Decision: SoakAssetsPending, Version: latest, Release: rel}, nil
		}
		return SoakResult{}, fmt.Errorf("download checksums.txt: %w", err)
	}
	if _, err := ParseChecksums(csBytes); err != nil {
		return SoakResult{Decision: SoakAssetsPending, Version: latest, Release: rel}, nil
	}
	csDigest := SHA256Bytes(csBytes)

	soakPath := filepath.Join(opts.StateDir, soakStateFile)
	stored, hasStored := loadSoakState(soakPath)

	// First time seeing this version (or a newer version superseded the previous one).
	if !hasStored || stored.Version != latest {
		next := SoakState{
			Version:         latest,
			FirstSeen:       now,
			ChecksumsSHA256: csDigest,
			ReleaseURL:      rel.HTMLURL,
		}
		if err := saveSoakState(soakPath, next); err != nil {
			return SoakResult{}, err
		}
		return SoakResult{
			Decision:  SoakWaiting,
			Release:   rel,
			Version:   latest,
			Remaining: soakDur,
		}, nil
	}

	// Same version, but checksums.txt changed during the soak window -> abort & reset timer.
	if stored.ChecksumsSHA256 != csDigest {
		next := SoakState{
			Version:         latest,
			FirstSeen:       now,
			ChecksumsSHA256: csDigest,
			ReleaseURL:      rel.HTMLURL,
		}
		if err := saveSoakState(soakPath, next); err != nil {
			return SoakResult{}, err
		}
		return SoakResult{
			Decision:  SoakChecksumChanged,
			Release:   rel,
			Version:   latest,
			Remaining: soakDur,
			Warning:   fmt.Sprintf("checksums.txt for v%s changed during soak window; resetting 72h wait", latest),
		}, nil
	}

	// A first sight written with a clock that was ahead would make the wait
	// last until that date. Only the server's time may move it.
	if !rel.ServerTime.IsZero() && stored.FirstSeen.After(now.Add(soakClockSlack)) {
		stored.FirstSeen = now
		if err := saveSoakState(soakPath, stored); err != nil {
			return SoakResult{}, err
		}
	}
	elapsed := now.Sub(stored.FirstSeen)
	if elapsed < soakDur {
		return SoakResult{
			Decision:  SoakWaiting,
			Release:   rel,
			Version:   latest,
			Remaining: soakDur - elapsed,
		}, nil
	}

	// Soak window elapsed and checksums.txt digest still matches.
	return SoakResult{
		Decision:        SoakReady,
		Release:         rel,
		Version:         latest,
		ChecksumsSHA256: csDigest,
	}, nil
}

func loadSoakState(path string) (SoakState, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return SoakState{}, false
	}
	var st SoakState
	if err := json.Unmarshal(data, &st); err != nil || st.Version == "" || st.FirstSeen.IsZero() {
		return SoakState{}, false
	}
	return st, true
}

func saveSoakState(path string, st SoakState) error {
	return writeJSONAtomic(path, st)
}

func writeJSONAtomic(path string, v any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".wifisentinel-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return lockfile.RenameReplacing(tmpName, path)
}
