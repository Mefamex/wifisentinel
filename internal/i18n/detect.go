package i18n

import (
	"os"
	"strings"
)

// DetectSystemLang detects the user's preferred language ("tr" or "en") from
// locale environment variables first, falling back to OS-specific APIs when
// env vars are unset or POSIX placeholders, and finally to LangEN ("en").
func DetectSystemLang() string {
	if lang, ok := detectFromEnv(os.Getenv); ok {
		return lang
	}
	if lang := detectOSLang(); lang != "" {
		return NormalizeLocale(lang)
	}
	return LangEN
}

// detectFromEnv checks standard POSIX/GNU gettext locale variables:
//   - Effective POSIX locale is the first non-empty of LC_ALL, LC_MESSAGES, LANG.
//   - If that locale is C/POSIX (e.g. "C", "POSIX", "C.UTF-8"), LANGUAGE is
//     ignored and English is returned (GNU gettext behavior).
//   - Otherwise, LANGUAGE (colon-separated list, set by KDE/GNOME) takes
//     precedence over LC_ALL/LC_MESSAGES/LANG; the first non-C/POSIX entry wins.
//   - If LANGUAGE yields nothing, the effective POSIX locale is used.
//   - If all four variables are empty, returns ("", false) so OS APIs can run.
func detectFromEnv(getenv func(string) string) (string, bool) {
	primary := ""
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			primary = v
			break
		}
	}
	if primary != "" && isIgnoredLocale(primary) {
		return LangEN, true
	}
	if v := strings.TrimSpace(getenv("LANGUAGE")); v != "" {
		for _, part := range strings.Split(v, ":") {
			if !isIgnoredLocale(part) {
				return NormalizeLocale(part), true
			}
		}
	}
	if primary != "" {
		return NormalizeLocale(primary), true
	}
	return "", false
}

// isIgnoredLocale reports whether tag is empty or a non-localized POSIX
// placeholder such as "C", "POSIX", or "C.UTF-8".
func isIgnoredLocale(tag string) bool {
	s := strings.ToLower(strings.TrimSpace(tag))
	if s == "" || s == "c" || s == "posix" {
		return true
	}
	return strings.HasPrefix(s, "c.") ||
		strings.HasPrefix(s, "c@") ||
		strings.HasPrefix(s, "posix.") ||
		strings.HasPrefix(s, "posix@")
}
