//go:build darwin

package i18n

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

const darwinDetectTimeout = 500 * time.Millisecond

// detectOSLang queries macOS user defaults for AppleLanguages and falls back
// to AppleLocale. This covers GUI/Finder launches where LANG is unset.
func detectOSLang() string {
	if out, err := readDarwinDefault("AppleLanguages"); err == nil {
		if tag := parseAppleLanguagesFirst(out); tag != "" && !isIgnoredLocale(tag) {
			return NormalizeLocale(tag)
		}
	}
	if out, err := readDarwinDefault("AppleLocale"); err == nil {
		tag := strings.TrimSpace(out)
		if tag != "" && !isIgnoredLocale(tag) {
			return NormalizeLocale(tag)
		}
	}
	return ""
}

func readDarwinDefault(key string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), darwinDetectTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "defaults", "read", "-g", key).Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// parseAppleLanguagesFirst extracts the first language tag from the output of
// `defaults read -g AppleLanguages`, e.g.:
//
//	(
//	    "tr-TR",
//	    "en-US"
//	)
func parseAppleLanguagesFirst(raw string) string {
	for _, line := range strings.Split(raw, "\n") {
		s := strings.TrimSpace(line)
		if s == "" || s == "(" || s == ")" {
			continue
		}
		s = strings.TrimRight(s, ",")
		s = strings.Trim(s, `"' `)
		if s != "" {
			return s
		}
	}
	return ""
}
