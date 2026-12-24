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

// detectFromEnv checks standard POSIX locale variables in precedence order:
// LC_ALL > LC_MESSAGES > LANG > LANGUAGE (first non-ignored entry).
// C, POSIX, and C.UTF-8 are ignored.
func detectFromEnv(getenv func(string) string) (string, bool) {
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		v := getenv(key)
		if !isIgnoredLocale(v) {
			return NormalizeLocale(v), true
		}
	}
	if v := getenv("LANGUAGE"); strings.TrimSpace(v) != "" {
		for _, part := range strings.Split(v, ":") {
			if !isIgnoredLocale(part) {
				return NormalizeLocale(part), true
			}
		}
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
