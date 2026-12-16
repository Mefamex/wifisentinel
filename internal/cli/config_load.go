package cli

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/Mefamex/wifisentinel/internal/config"
)

// loadConfigTolerant loads config, returning an error instead of exiting.
func loadConfigTolerant() (config.Config, string, error) {
	return config.Load()
}

// loadConfigOrExit loads config or prints a friendly error + hint.
func (a *App) loadConfigOrExit() (config.Config, string, bool) {
	cfg, path, err := config.Load()
	if err != nil {
		printConfigError(a, path, err)
		return cfg, path, false
	}
	return cfg, path, true
}

func printConfigError(a *App, path string, err error) {
	if path == "" {
		if p, pErr := config.DefaultPath(); pErr == nil {
			path = p
		}
	}
	msg := friendlyConfigError(path, err.Error())
	fmt.Fprintln(a.ErrOut, msg)
}

func friendlyConfigError(path, errMsg string) string {
	// Convert Go/yaml internals into actionable user messages.
	out := errMsg
	if i := strings.Index(out, "parse config "); i >= 0 {
		// strip Go package paths
	}
	out = strings.Replace(out, "yaml: unmarshal errors:\n  ", "", 1)
	out = strings.Replace(out, "yaml: unmarshal errors:", "", 1)
	reLineField := regexp.MustCompile(`line (\d+): field (\w+) not found in type config\.Config`)
	if m := reLineField.FindStringSubmatch(out); len(m) == 3 {
		out = reLineField.ReplaceAllString(out, `line `+m[1]+`: unknown setting "`+m[2]+`".`)
	}
	reLineField2 := regexp.MustCompile(`line (\d+): field (\w+) not found`)
	if m := reLineField2.FindStringSubmatch(out); len(m) == 3 {
		out = reLineField2.ReplaceAllString(out, `line `+m[1]+`: unknown setting "`+m[2]+`".`)
	}
	reParsePrefix := regexp.MustCompile(`parse config [^\s:]+`)
	out = reParsePrefix.ReplaceAllString(out, "parse config")

	location := path
	if location == "" {
		location = "(unknown path)"
	}
	// Strip a duplicated path inside the message body.
	if path != "" {
		out = strings.ReplaceAll(out, "parse config "+path, "parse config")
	}
	out = strings.Replace(out, "parse config", "parse config", 1)

	// Final rendering: `error: config file X ...` + hint.
	body := strings.TrimPrefix(out, "error: ")
	body = strings.TrimPrefix(body, "invalid configuration:\n  - ")
	// Rewrite "parse config" style errors to include the real file.
	if strings.HasPrefix(out, "parse config") {
		body = strings.TrimPrefix(out, "parse config")
		body = strings.TrimPrefix(body, ":")
		body = strings.TrimSpace(body)
		return fmt.Sprintf("error: config file %s %s\nhint: run \"wifisentinel settings keys\" to list valid settings, or \"wifisentinel settings init --force\" to recreate the file.", location, body)
	}
	if strings.Contains(out, "unknown setting") || strings.Contains(out, "field") {
		return fmt.Sprintf("error: config file %s %s\nhint: run \"wifisentinel settings keys\" to list valid settings, or \"wifisentinel settings init --force\" to recreate the file.", location, body)
	}
	if strings.Contains(out, "environment ") {
		varName := ""
		if m := regexp.MustCompile(`environment (\w+):`).FindStringSubmatch(out); len(m) == 2 {
			varName = m[1]
		}
		hint := "hint: unset the variable or set it to a valid value."
		if varName != "" {
			if strings.Contains(out, "integer") {
				hint = "hint: unset " + varName + " or set it to a whole number."
			} else {
				hint = "hint: unset " + varName + " or set it to a valid value."
			}
		}
		return fmt.Sprintf("error: %s\n%s", body, hint)
	}
	if strings.HasPrefix(out, "invalid configuration") {
		return fmt.Sprintf("error: config file %s\n%s\nhint: run \"wifisentinel settings keys\" to list valid settings.", location, out)
	}
	return "error: " + body
}
