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

var (
	reLineField     = regexp.MustCompile(`line (\d+): field (\w+) not found(?: in type [^\n]+)?`)
	reLineUnmarshal = regexp.MustCompile("line (\\d+): cannot unmarshal !!(\\w+)(?: `([^`]*)`)? into (int64|int|bool|\\[\\]string|config\\.Cmd|string)")
	reParsePrefix   = regexp.MustCompile(`parse config [^\s:]+`)
	reEnvVar        = regexp.MustCompile(`environment (\w+):`)
	reEnvFull       = regexp.MustCompile(`^environment (\w+): (.+)$`)
	reCfgBetween    = regexp.MustCompile(`^(\S+) must be between (-?\d+) and (-?\d+) \(got (-?\d+)\)$`)
	reCfgAtLeast    = regexp.MustCompile(`^(\S+) must be at least (\d+) \(got (-?\d+)\)$`)
	reCfgLogLevel   = regexp.MustCompile(`^log_level must be one of debug, info, warn, error \(got (".*")\)$`)
	reCfgLanguage   = regexp.MustCompile(`^language must be one of auto, en, tr \(got (".*")\)$`)
	reCfgProbesURL  = regexp.MustCompile(`^probes\[(\d+)\] is not a valid http\(s\) URL: (".*")$`)
	reCfgMaxBytes   = regexp.MustCompile(`^(\S+) must be at most (\d+) bytes$`)
	reCfgCtrlChars  = regexp.MustCompile(`^(?:ssid: )?(\S+) must not contain control characters$`)
	reCfgExpIntKey  = regexp.MustCompile(`^(\S+): expected integer, got (".*")$`)
	reCfgExpInt     = regexp.MustCompile(`^expected integer, got (".*")$`)
	reCfgExpBoolK   = regexp.MustCompile(`^(\S+): expected boolean, got (".*")$`)
	reCfgExpBool    = regexp.MustCompile(`^expected boolean, got (".*")$`)
	reCfgUnkSet     = regexp.MustCompile(`^unknown setting (".*")$`)
	reCfgUnkPreset  = regexp.MustCompile(`^unknown preset (".*") \(available: (.+)\)$`)
	reCfgExists     = regexp.MustCompile(`^config already exists: (.+) \(use --force to overwrite\)$`)
	reCfgPermWarn   = regexp.MustCompile(`^config (.+) is readable by other users \(mode ([0-7]+)\); run: chmod 600 (.+)$`)
	reCfgCreateDir  = regexp.MustCompile(`^create config directory: (.+)$`)
	reCfgRead       = regexp.MustCompile(`^read config (.+): (.+)$`)
)

// translateConfigErr localizes raw English errors from package config at the
// presentation boundary while leaving package config itself English-only.
func translateConfigErr(cat *i18n.Catalog, errMsg string) string {
	s := strings.TrimSpace(errMsg)
	if strings.HasPrefix(s, "invalid configuration:\n  - ") {
		rest := strings.TrimPrefix(s, "invalid configuration:\n  - ")
		parts := strings.Split(rest, "\n  - ")
		for i, p := range parts {
			parts[i] = translateConfigProblem(cat, p)
		}
		return cat.T("cli.cfg.invalid_header") + "\n  - " + strings.Join(parts, "\n  - ")
	}
	if m := reEnvFull.FindStringSubmatch(s); len(m) == 3 {
		return cat.T("cli.cfg.env_prefix", m[1], translateConfigProblem(cat, m[2]))
	}
	return translateConfigProblem(cat, s)
}

func translateConfigProblem(cat *i18n.Catalog, s string) string {
	switch {
	case s == "probes must contain at least one http(s) URL":
		return cat.T("cli.cfg.err.probes_empty")
	case s == "ssid: must be at most 32 bytes":
		return cat.T("cli.cfg.err.ssid_max_bytes")
	case s == "ssid: must be valid UTF-8":
		return cat.T("cli.cfg.err.ssid_utf8")
	case s == "empty config path":
		return cat.T("cli.cfg.err.empty_path")
	}
	if m := reCfgBetween.FindStringSubmatch(s); len(m) == 5 {
		return cat.T("cli.cfg.err.between", m[1], m[2], m[3], m[4])
	}
	if m := reCfgAtLeast.FindStringSubmatch(s); len(m) == 4 {
		return cat.T("cli.cfg.err.at_least", m[1], m[2], m[3])
	}
	if m := reCfgLogLevel.FindStringSubmatch(s); len(m) == 2 {
		return cat.T("cli.cfg.err.log_level", m[1])
	}
	if m := reCfgLanguage.FindStringSubmatch(s); len(m) == 2 {
		return cat.T("cli.cfg.err.language", m[1])
	}
	if m := reCfgProbesURL.FindStringSubmatch(s); len(m) == 3 {
		return cat.T("cli.cfg.err.probes_url", m[1], m[2])
	}
	if m := reCfgMaxBytes.FindStringSubmatch(s); len(m) == 3 {
		return cat.T("cli.cfg.err.max_bytes", m[1], m[2])
	}
	if m := reCfgCtrlChars.FindStringSubmatch(s); len(m) == 2 {
		return cat.T("cli.cfg.err.control_chars", m[1])
	}
	if m := reCfgExpIntKey.FindStringSubmatch(s); len(m) == 3 {
		return cat.T("cli.cfg.err.expected_int_key", m[1], m[2])
	}
	if m := reCfgExpInt.FindStringSubmatch(s); len(m) == 2 {
		return cat.T("cli.cfg.err.expected_int", m[1])
	}
	if m := reCfgExpBoolK.FindStringSubmatch(s); len(m) == 3 {
		return cat.T("cli.cfg.err.expected_bool_key", m[1], m[2])
	}
	if m := reCfgExpBool.FindStringSubmatch(s); len(m) == 2 {
		return cat.T("cli.cfg.err.expected_bool", m[1])
	}
	if m := reCfgUnkSet.FindStringSubmatch(s); len(m) == 2 {
		return cat.T("cli.cfg.err.unknown_setting", m[1])
	}
	if m := reCfgUnkPreset.FindStringSubmatch(s); len(m) == 3 {
		return cat.T("cli.cfg.err.unknown_preset", m[1], m[2])
	}
	if m := reCfgExists.FindStringSubmatch(s); len(m) == 2 {
		return cat.T("cli.cfg.err.already_exists", m[1])
	}
	if m := reCfgPermWarn.FindStringSubmatch(s); len(m) == 4 {
		return cat.T("cli.cfg.err.perm_warn", m[1], m[2], m[3])
	}
	if m := reCfgCreateDir.FindStringSubmatch(s); len(m) == 2 {
		return cat.T("cli.cfg.err.create_dir", m[1])
	}
	if m := reCfgRead.FindStringSubmatch(s); len(m) == 3 {
		return cat.T("cli.cfg.err.read_config", m[1], m[2])
	}
	return s
}

func friendlyConfigErrorCat(cat *i18n.Catalog, path, errMsg string) string {
	// Parse raw English Go/yaml/config internals first, then render the
	// friendly message and hint in the active catalog language.
	out := errMsg
	out = strings.Replace(out, "yaml: unmarshal errors:\n  ", "", 1)
	out = strings.Replace(out, "yaml: unmarshal errors:", "", 1)

	hasUnknownSetting := false
	if reLineField.MatchString(out) {
		hasUnknownSetting = true
		out = reLineField.ReplaceAllStringFunc(out, func(match string) string {
			m := reLineField.FindStringSubmatch(match)
			return cat.T("cli.cfg.unknown_setting_line", m[1], m[2])
		})
	}
	if reLineUnmarshal.MatchString(out) {
		out = reLineUnmarshal.ReplaceAllStringFunc(out, func(match string) string {
			m := reLineUnmarshal.FindStringSubmatch(match)
			lineNo, yamlTag, val, target := m[1], m[2], m[3], m[4]
			if val == "" {
				val = yamlTag
			}
			switch target {
			case "int", "int64":
				return cat.T("cli.cfg.yaml_expected_int", lineNo, val)
			case "bool":
				return cat.T("cli.cfg.yaml_expected_bool", lineNo, val)
			case "[]string", "config.Cmd":
				return cat.T("cli.cfg.yaml_expected_list", lineNo, val)
			default:
				return cat.T("cli.cfg.yaml_expected_str", lineNo, val)
			}
		})
	}
	// Strip the known path first so paths containing spaces are not half-trimmed.
	if path != "" {
		out = strings.ReplaceAll(out, "parse config "+path, "parse config")
	}
	out = reParsePrefix.ReplaceAllString(out, "parse config")

	location := path
	if location == "" {
		location = cat.T("cli.cfg.unknown_path")
	}

	// Final rendering: `error: config file X ...` + hint.
	body := strings.TrimPrefix(out, "error: ")
	// Rewrite "parse config" style errors to include the real file.
	if strings.HasPrefix(out, "parse config") {
		body = strings.TrimPrefix(out, "parse config")
		body = strings.TrimPrefix(body, ":")
		body = strings.TrimSpace(body)
		return cat.T("cli.cfg.file_err_hint", location, body)
	}
	if hasUnknownSetting || strings.Contains(out, "unknown setting") || strings.Contains(out, "field") {
		return cat.T("cli.cfg.file_err_hint", location, translateConfigErr(cat, body))
	}
	if strings.Contains(out, "environment ") {
		varName := ""
		if m := reEnvVar.FindStringSubmatch(out); len(m) == 2 {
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
		return cat.T("cli.cfg.env_err", translateConfigErr(cat, body), hint)
	}
	if strings.HasPrefix(out, "invalid configuration") {
		return cat.T("cli.cfg.invalid_err", location, translateConfigErr(cat, out))
	}
	return cat.T("common.error_fmt", translateConfigErr(cat, body))
}
