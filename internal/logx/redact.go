package logx

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Redaction levels.
const (
	LevelStandard = "standard"
	LevelStrict   = "strict"
)

// Redactor anonymizes a log line. Standard mode keeps correlatable
// pseudonyms within one export; strict mode removes the data entirely.
type Redactor struct {
	Level   string
	Salt    []byte
	Home    string
	Rotator *RotatingWriter // Reference to the rotating writer
}

// NewSalt returns a fresh 32-byte random salt for one export run.
func NewSalt() ([]byte, error) {
	salt := make([]byte, 32)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	return salt, nil
}

// NewRedactor builds a redactor for the given level.
func NewRedactor(level string, salt []byte, rotator *RotatingWriter) *Redactor {
	level = strings.ToLower(strings.TrimSpace(level))
	if level != LevelStrict {
		level = LevelStandard
	}
	home, _ := os.UserHomeDir()
	return &Redactor{Level: level, Salt: salt, Home: filepath.Clean(home), Rotator: rotator}
}

// Line redacts a single log line.
func (r *Redactor) Line(line string) string {
	line = StripANSI(line)
	line = reSecret.ReplaceAllString(line, "${1}=***")

	if r.Level == LevelStrict {
		line = reSSID.ReplaceAllStringFunc(line, func(m string) string {
			sub := reSSID.FindStringSubmatch(m)
			if len(sub) < 4 {
				return "ssid=***"
			}
			return sub[1] + sub[2] + `"***"`
		})
		line = reSSIDPhrase.ReplaceAllString(line, `${1}${2}***`)
		line = reMAC.ReplaceAllString(line, "[REDACTED_MAC]")
		line = reIPv4.ReplaceAllString(line, "[REDACTED_IP]")
		line = reIPv6.ReplaceAllString(line, "[REDACTED_IP]")
		line = reHost.ReplaceAllString(line, "${1}=***")
		line = reUser.ReplaceAllString(line, "${1}=***")
		line = reIface.ReplaceAllString(line, "if***")
		return r.redactPaths(line, true)
	}

	line = reMAC.ReplaceAllStringFunc(line, func(string) string {
		return "00:00:00:xx:xx:xx"
	})
	line = reIPv4.ReplaceAllString(line, "[REDACTED_IP]")
	line = reIPv6.ReplaceAllString(line, "[REDACTED_IP]")
	line = reSSID.ReplaceAllStringFunc(line, func(m string) string {
		sub := reSSID.FindStringSubmatch(m)
		if len(sub) < 4 {
			return "ssid=ssid_redacted"
		}
		return sub[1] + sub[2] + r.pseudonym(sub[3])
	})
	line = reSSIDPhrase.ReplaceAllStringFunc(line, func(m string) string {
		sub := reSSIDPhrase.FindStringSubmatch(m)
		if len(sub) < 4 {
			return "ssid_redacted"
		}
		return sub[1] + sub[2] + r.pseudonym(strings.Trim(sub[3], `\"'`))
	})
	line = reHost.ReplaceAllString(line, "${1}=[REDACTED_HOST]")
	line = reUser.ReplaceAllString(line, "${1}=[REDACTED_USER]")
	return r.redactPaths(line, false)
}

func (r *Redactor) pseudonym(raw string) string {
	quoted := strings.HasPrefix(raw, `"`) && strings.HasSuffix(raw, `"`)
	// Trim escapes too, so one network keeps one pseudonym in every log format.
	value := strings.Trim(raw, `\"`)
	mac := hmac.New(sha256.New, r.Salt)
	mac.Write([]byte(value))
	sum := hex.EncodeToString(mac.Sum(nil))
	name := "ssid_" + sum[:4]
	if quoted {
		return `"` + name + `"`
	}
	return name
}

func (r *Redactor) redactPaths(line string, strict bool) string {
	if strict {
		if r.Home != "" {
			line = strings.ReplaceAll(line, r.Home, "[REDACTED_PATH]")
		}
		return rePathAll.ReplaceAllString(line, "[REDACTED_PATH]")
	}
	if r.Home != "" {
		line = strings.ReplaceAll(line, r.Home, "~")
	}
	line = reUnixUsr.ReplaceAllString(line, `/$1/[REDACTED_USER]`)
	line = reWinUsr.ReplaceAllString(line, `${1}[REDACTED_USER]`)
	return line
}

// StripANSI removes ANSI escape sequences from a line.
func StripANSI(s string) string {
	if !strings.Contains(s, "\x1b") {
		return s
	}
	var b strings.Builder
	esc := false
	for _, r := range s {
		if esc {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				esc = false
			}
			continue
		}
		if r == 0x1b {
			esc = true
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// RedactionSummary renders a short description of the redaction level.
func RedactionSummary(level string) string {
	if strings.EqualFold(level, LevelStrict) {
		return "strict: all network names, interface names and local paths are masked"
	}
	return "standard: SSIDs pseudonymized with a per-export salt, MAC/IP/host/user masked"
}

// reSecret matches sensitive key=value pairs.
var reSecret = regexp.MustCompile(`(?i)\b(password|passwd|token|api[_-]?key|secret|private[_-]?key)=("[^"]*"|[^\s,}]+)`)

// reMAC matches MAC addresses.
var reMAC = regexp.MustCompile(`(?i)\b[0-9a-f]{2}(?::[0-9a-f]{2}){5}\b`)

// reIPv4 matches IPv4 addresses.
var reIPv4 = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)

// reIPv6 matches IPv6 addresses.
var reIPv6 = regexp.MustCompile(`(?i)(?:\b(?:[0-9a-f]{1,4}:){2,7}[0-9a-f]{1,4}\b|\b::1\b)`)

// reSSID matches SSID and related fields in text (key=value) and JSON
// ("key":"value") logs. Quoted values may contain escaped quotes, because
// SafeSSID quotes the name and slog quotes it again.
var reSSID = regexp.MustCompile(`(?i)\b(ssid_safe|ssid|target_ssid|current_ssid|network)("?[=:])("(?:[^"\\]|\\.)*"|[^\s,}]+)`)

// reSSIDPhrase matches network names inside messages, e.g.
// `connect to "Home"` from an adapter or `SSID 'Home'` from nmcli. The name
// may be quoted plainly or escaped once by slog.
var reSSIDPhrase = regexp.MustCompile(`(?i)\b(connect to|priority for|network|ssid|connection|profile)(\s+)(\\"(?:[^"\\]|\\\\(?:\\"|\\\\|[^"\\]))*\\"|"(?:[^"\\]|\\.)*"|'[^']*')`)

// reHost matches hostname fields.
var reHost = regexp.MustCompile(`(?i)\b(hostname)=("[^"]*"|[^\s,}]+)`)

// reUser matches username fields.
var reUser = regexp.MustCompile(`(?i)\b(username|user)=("[^"]*"|[^\s,}]+)`)

// reIface matches interface names.
var reIface = regexp.MustCompile(`\b(?:wlan\d+|wlp\w*\d+|en\d+|enp\w*\d+|eth\d+|wl\w+\d+)\b`)

// rePathAll matches local file paths.
var rePathAll = regexp.MustCompile(`(?i)(?:[A-Z]:\\Users\\[^\s"']+|/(?:home|Users)/[^\s"']+)`)

// reUnixUsr matches Unix-style user paths.
var reUnixUsr = regexp.MustCompile(`/(home|Users)/[^/\s"']+`)

// reWinUsr matches Windows-style user paths.
var reWinUsr = regexp.MustCompile(`(?i)([A-Z]:\\Users\\)[^\\\s"']+`)

// rePathSegment matches individual path segments for partial redaction.
var rePathSegment = regexp.MustCompile(`/([^/\s]+)`)

// redactPathSegment redacts a single path segment.
func redactPathSegment(match string) string {
	return "/[REDACTED]"
}
