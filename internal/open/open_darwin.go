//go:build darwin

package open

import "strings"

// platformCommand builds the Finder `open` invocation. Leading dashes are
// prefixed with "./" so they cannot be parsed as options.
func platformCommand(path string) (string, []string) {
	if strings.HasPrefix(path, "-") {
		path = "./" + path
	}
	return "open", []string{path}
}
