package cli

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/i18n"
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
	a.setLang(cfg.Language)
	return cfg, path, true
}

func printConfigError(a *App, path string, err error) {
	if path == "" {
		if p, pErr := config.DefaultPath(); pErr == nil {
			path = p
		}
	}
	msg := friendlyConfigErrorCat(a.cat(), path, err.Error())
	fmt.Fprintln(a.ErrOut, msg)
}

func friendlyConfigError(path, errMsg string) string {
	return friendlyConfigErrorCat(i18n.For(i18n.Resolve("")), path, errMsg)
}

func friendlyConfigErrorCat(cat *i18n.Catalog, path, errMsg string) string {
	// Parse raw English Go/yaml/config internals first, then render the
	// friendly message and hint in the active catalog language.
	out := errMsg
	out = strings.Replace(out, "yaml: unmarshal errors:\n  ", "", 1)
	out = strings.Replace(out, "yaml: unmarshal errors:", "", 1)

	hasUnknownSetting := false
	reLineField := regexp.MustCompile(`line (\d+): field (\w+) not found in type config\.Config`)
	if m := reLineField.FindStringSubmatch(out); len(m) == 3 {
		hasUnknownSetting = true
		out = reLineField.ReplaceAllString(out, cat.T("cli.cfg.unknown_setting_line", m[1], m[2]))
	}
	reLineField2 := regexp.MustCompile(`line (\d+): field (\w+) not found`)
	if m := reLineField2.FindStringSubmatch(out); len(m) == 3 {
		hasUnknownSetting = true
		out = reLineField2.ReplaceAllString(out, cat.T("cli.cfg.unknown_setting_line", m[1], m[2]))
	}
	// Strip the known path first so paths containing spaces are not half-trimmed.
	if path != "" {
		out = strings.ReplaceAll(out, "parse config "+path, "parse config")
	}
	reParsePrefix := regexp.MustCompile(`parse config [^\s:]+`)
	out = reParsePrefix.ReplaceAllString(out, "parse config")

	location := path
	if location == "" {
		location = cat.T("cli.cfg.unknown_path")
	}

	// Final rendering: `error: config file X ...` + hint.
	body := strings.TrimPrefix(out, "error: ")
	body = strings.TrimPrefix(body, "invalid configuration:\n  - ")
	// Rewrite "parse config" style errors to include the real file.
	if strings.HasPrefix(out, "parse config") {
		body = strings.TrimPrefix(out, "parse config")
		body = strings.TrimPrefix(body, ":")
		body = strings.TrimSpace(body)
		return cat.T("cli.cfg.file_err_hint", location, body)
	}
	if hasUnknownSetting || strings.Contains(out, "unknown setting") || strings.Contains(out, "field") {
		return cat.T("cli.cfg.file_err_hint", location, body)
	}
	if strings.Contains(out, "environment ") {
		varName := ""
		if m := regexp.MustCompile(`environment (\w+):`).FindStringSubmatch(out); len(m) == 2 {
			varName = m[1]
		}
		hint := cat.T("cli.cfg.env_hint_generic")
		if varName != "" {
			if strings.Contains(out, "integer") {
				hint = cat.T("cli.cfg.env_hint_int", varName)
			} else {
				hint = cat.T("cli.cfg.env_hint_var", varName)
			}
		}
		return cat.T("cli.cfg.env_err", body, hint)
	}
	if strings.HasPrefix(out, "invalid configuration") {
		return cat.T("cli.cfg.invalid_err", location, out)
	}
	return cat.T("common.error_fmt", body)
}
