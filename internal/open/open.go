// Package open launches the OS handler for files and folders.
package open

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// ErrInvalidPath is returned when the target path is empty or contains unsafe
// control characters.
var ErrInvalidPath = errors.New("invalid path")

// startCommand launches an OS command without waiting for it to exit.
// Tests override this variable to verify command construction hermetically
// without spawning real GUI applications.
var startCommand = func(name string, args ...string) error {
	return exec.Command(name, args...).Start()
}

// Open opens a file or directory using the platform file manager.
func Open(path string) error {
	name, args, err := commandForPath(path)
	if err != nil {
		return err
	}
	return startCommand(name, args...)
}

func commandForPath(path string) (string, []string, error) {
	if err := validatePath(path); err != nil {
		return "", nil, err
	}
	name, args := platformCommand(path)
	return name, args, nil
}

func validatePath(path string) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("%w: path is empty", ErrInvalidPath)
	}
	for _, r := range path {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%w: path contains control character", ErrInvalidPath)
		}
	}
	return nil
}
