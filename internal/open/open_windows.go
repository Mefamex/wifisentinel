//go:build windows

package open

import "path/filepath"

// platformCommand builds the Explorer invocation without invoking cmd.exe.
// Slashes are normalized so a path starting with "/" cannot be parsed as an
// Explorer command-line switch.
func platformCommand(path string) (string, []string) {
	return "explorer.exe", []string{filepath.FromSlash(path)}
}
