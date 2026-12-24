// Package i18n provides zero-dependency localization catalogs and OS locale
// detection for WiFi Sentinel user-facing output.
//
// It is a leaf package: it imports only the Go standard library and no other
// internal packages.
package i18n

import (
	"fmt"
	"os"
	"strings"
)

// Supported language setting values.
const (
	LangAuto = "auto"
	LangEN   = "en"
	LangTR   = "tr"
)

// IsValidSetting reports whether s is a supported language setting value
// ("auto", "en", or "tr", case-insensitive).
func IsValidSetting(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case LangAuto, LangEN, LangTR:
		return true
	default:
		return false
	}
}

// NormalizeSetting trims and lowercases a language setting value.
// An empty string normalizes to LangAuto ("auto").
func NormalizeSetting(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return LangAuto
	}
	return s
}

// NormalizeLocale parses an OS locale tag (such as "tr_TR.UTF-8", "tr-TR", or
// "tr@latin") into a supported language code ("tr" or "en").
// Ignored POSIX placeholders ("C", "POSIX", "C.UTF-8") and unsupported locales
// fall back to LangEN ("en").
func NormalizeLocale(tag string) string {
	if isIgnoredLocale(tag) {
		return LangEN
	}
	s := strings.ToLower(strings.TrimSpace(tag))
	if i := strings.IndexAny(s, ".@"); i >= 0 {
		s = s[:i]
	}
	if i := strings.IndexAny(s, "_-"); i >= 0 {
		s = s[:i]
	}
	if s == LangTR {
		return LangTR
	}
	return LangEN
}

// Resolve determines the active language ("en" or "tr") using the precedence:
// WIFISENTINEL_LANGUAGE env override > configured ("en"/"tr") > DetectSystemLang() > "en".
func Resolve(configured string) string {
	if env, ok := os.LookupEnv("WIFISENTINEL_LANGUAGE"); ok {
		if norm := strings.ToLower(strings.TrimSpace(env)); norm != "" {
			switch norm {
			case LangEN, LangTR:
				return norm
			case LangAuto:
				return DetectSystemLang()
			}
		}
	}

	switch strings.ToLower(strings.TrimSpace(configured)) {
	case LangEN:
		return LangEN
	case LangTR:
		return LangTR
	}

	return DetectSystemLang()
}

// Catalog provides localized message formatting for a resolved language.
type Catalog struct {
	lang     string
	messages map[string]string
}

var (
	catalogEN = &Catalog{lang: LangEN, messages: enCatalog}
	catalogTR = &Catalog{lang: LangTR, messages: trCatalog}
)

// For returns the Catalog for lang ("tr" or "en"). Unknown values fall back to
// English.
func For(lang string) *Catalog {
	if strings.ToLower(strings.TrimSpace(lang)) == LangTR {
		return catalogTR
	}
	return catalogEN
}

// Lang returns the catalog's resolved language code ("en" or "tr").
func (c *Catalog) Lang() string {
	if c == nil || c.lang == "" {
		return LangEN
	}
	return c.lang
}

// T looks up key in the catalog, falling back to English if missing, and
// returning key itself if absent from both. When args are provided, the
// template is formatted with fmt.Sprintf.
func (c *Catalog) T(key string, args ...any) string {
	var tmpl string
	var ok bool
	if c != nil && c.messages != nil {
		tmpl, ok = c.messages[key]
	}
	if !ok {
		tmpl, ok = enCatalog[key]
	}
	if !ok {
		tmpl = key
	}
	if len(args) == 0 {
		return tmpl
	}
	return fmt.Sprintf(tmpl, args...)
}
