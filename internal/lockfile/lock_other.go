//go:build !linux && !darwin && !freebsd && !netbsd && !openbsd && !solaris && !aix && !dragonfly && !windows

package lockfile

import (
	"errors"
	"os"
	"strconv"
)

// ErrLocked is returned when another process already holds the lock.
var ErrLocked = errors.New("another wifisentinel instance is already running")

// Lock uses atomic O_EXCL creation on platforms without flock support.
type Lock struct {
	path string
}

// Acquire creates the lock file exclusively.
func Acquire(path string) (*Lock, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil, ErrLocked
		}
		return nil, err
	}
	_, _ = f.WriteString(strconv.Itoa(os.Getpid()) + "\n")
	_ = f.Close()
	return &Lock{path: path}, nil
}

// Close removes the lock file.
func (l *Lock) Close() error {
	if l == nil || l.path == "" {
		return nil
	}
	err := os.Remove(l.path)
	l.path = ""
	return err
}

// IsLocked reports whether the lock file exists.
func IsLocked(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func isSharingViolation(error) bool { return false }
