package wifi

import (
	"strings"
	"unicode/utf8"
)

// The Turkish letters of code page 857, the OEM code page of a Turkish Windows
// console.
var cp857Turkish = map[byte]rune{
	0x80: 'Ç', 0x81: 'ü', 0x87: 'ç', 0x8D: 'ı', 0x94: 'ö', 0x98: 'İ',
	0x99: 'Ö', 0x9A: 'Ü', 0x9E: 'Ş', 0x9F: 'ş', 0xA6: 'Ğ', 0xA7: 'ğ',
}

// netshWord prepares a netsh label or value for matching: trimmed, lower case,
// and read as code page 857 when it is not UTF-8. Only for the program's own
// vocabulary - never for network or profile names, which are kept as printed.
func netshWord(s string) string {
	if !utf8.ValidString(s) {
		var b strings.Builder
		for i := 0; i < len(s); i++ {
			if r, ok := cp857Turkish[s[i]]; ok {
				b.WriteRune(r)
			} else {
				b.WriteByte(s[i])
			}
		}
		s = b.String()
	}
	return strings.ToLower(strings.TrimSpace(s))
}
