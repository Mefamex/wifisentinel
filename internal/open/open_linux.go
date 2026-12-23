//go:build linux

package open

import "strings"

// platformCommand builds the xdg-open invocation. Leading dashes are prefixed
// with "./" so they cannot be parsed as options.
func platformCommand(path string) (string, []string) {
	if strings.HasPrefix(path, "-") {
		path = "./" + path
	}
	return "xdg-open", []string{path}
}
