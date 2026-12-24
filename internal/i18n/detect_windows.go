//go:build windows

package i18n

import "syscall"

// langIDTurkish is the Windows primary language identifier for Turkish (LANG_TURKISH).
const langIDTurkish = 0x1F

// detectOSLang queries kernel32.dll GetUserDefaultUILanguage to determine the
// Windows display language (not regional format).
func detectOSLang() string {
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage")
	if err := proc.Find(); err != nil {
		return ""
	}
	r, _, _ := proc.Call()
	langID := uint16(r)
	if langID == 0 {
		return ""
	}
	if langID&0x03FF == langIDTurkish {
		return LangTR
	}
	return LangEN
}
