package update

import (
	"path/filepath"
	"time"
)

// InstallsAt returns when the waiting period of release version ends. ok is
// false when the wait timer does not know that version.
func InstallsAt(stateDir, version string) (time.Time, bool) {
	st, ok := loadSoakState(filepath.Join(stateDir, soakStateFile))
	if !ok || normalizeTag(st.Version) != normalizeTag(version) || st.FirstSeen.IsZero() {
		return time.Time{}, false
	}
	return st.FirstSeen.Add(DefaultSoakDuration), true
}
