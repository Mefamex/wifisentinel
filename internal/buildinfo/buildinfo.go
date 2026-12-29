// Package buildinfo carries version metadata injected at build time.
package buildinfo

import (
	"fmt"
	"runtime/debug"
	"strings"
)

// These values are overridden with -ldflags "-X ...".
// Version is bumped with each release so plain source builds stay close.
// OfficialRelease is set to "true" ONLY by official GitHub Release builds
// (.goreleaser.yaml / release workflow). Local builds and `go install` leave
// it "false", which restricts auto-update to check-only mode.
var (
	Version         = "0.12.3"
	Commit          = "dev"
	Date            = "unknown"
	OfficialRelease = "false"
)

// IsOfficialRelease reports whether this binary was built by the official
// release pipeline (required before self-updating).
func IsOfficialRelease() bool {
	return OfficialRelease == "true"
}

// defaultVersion is the literal above; when ldflags did not change it, a
// `go install module@vX.Y.Z` build can still report its real module version.
const defaultVersion = "0.12.3"

func init() {
	if Version != defaultVersion {
		return
	}
	if v, ok := moduleVersion(); ok {
		Version = v
	}
}

// moduleVersion returns the main module version recorded by the Go toolchain
// (e.g. "0.1.1" for `go install ...@v0.1.1`). Local builds report "(devel)"
// or a pseudo-version, which are ignored.
func moduleVersion() (string, bool) {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "", false
	}
	return cleanModuleVersion(info.Main.Version)
}

func cleanModuleVersion(v string) (string, bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if v == "" || v == "(devel)" || strings.Contains(v, "-") || strings.Contains(v, "+") {
		return "", false
	}
	if strings.Count(v, ".") != 2 {
		return "", false
	}
	return v, true
}

// String returns a human readable version string.
func String() string {
	return fmt.Sprintf("%s (commit %s, built %s)", Version, Commit, Date)
}
