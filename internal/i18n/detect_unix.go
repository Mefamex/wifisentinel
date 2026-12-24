//go:build !windows && !darwin

package i18n

func detectOSLang() string {
	return ""
}
