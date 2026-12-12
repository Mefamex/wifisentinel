//go:build windows

package open

import (
	"os/exec"
)

// Open opens a file or directory in Explorer without invoking cmd.exe.
func Open(path string) error {
	cmd := exec.Command("explorer.exe", path)
	return cmd.Start()
}
