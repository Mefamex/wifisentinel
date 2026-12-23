package logx

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// ConsoleHandler shows log records to a person: short lines, no key=value
// noise. On a real terminal the last line is a live status that is rewritten
// on every check. The log files keep the full records.
type ConsoleHandler struct {
	screen *screen
	level  slog.Level
	attrs  []slog.Attr
}

// screen is the shared state behind all copies of one handler.
type screen struct {
	mu     sync.Mutex
	out    io.Writer
	color  bool
	live   bool   // rewrite the status line in place
	single bool   // one check only (`once`)
	status string // text of the status line, "" = none
	day    string
}

const (
	ansiReset  = "\x1b[0m"
	ansiRed    = "\x1b[31m"
	ansiGreen  = "\x1b[32m"
	ansiYellow = "\x1b[33m"
	ansiDim    = "\x1b[2m"

	clearLine = "\r\x1b[K"
	// Without automatic wrapping the terminal cuts a long status line itself.
	wrapOff = "\x1b[?7l"
	wrapOn  = "\x1b[?7h"
)

// maxConsoleValue bounds one value, so an OS error cannot fill the screen.
const maxConsoleValue = 160

// NewConsoleHandler writes to out. Colors and the live line are used only on a
// real terminal; NO_COLOR turns the colors off.
func NewConsoleHandler(out io.Writer, level slog.Level, single bool) *ConsoleHandler {
	tty := isTerminal(out)
	return &ConsoleHandler{level: level, screen: &screen{
		out:    out,
		color:  tty && os.Getenv("NO_COLOR") == "",
		live:   tty && !single,
		single: single,
	}}
}

// isTerminal reports whether out is a terminal that understands ANSI codes.
func isTerminal(out io.Writer) bool {
	f, ok := out.(*os.File)
	if !ok || os.Getenv("TERM") == "dumb" {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0 && enableANSI(f)
}

// Enabled accepts every record on a live terminal: the debug records of quiet
// checks keep the status line fresh. Diagnostic records are for the file only.
func (h *ConsoleHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level > LevelDetail && (level >= h.level || h.screen.live)
}

// WithAttrs implements slog.Handler.
func (h *ConsoleHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	c := *h
	c.attrs = append(append([]slog.Attr(nil), h.attrs...), attrs...)
	return &c
}

// WithGroup implements slog.Handler. Groups are not used in this program.
func (h *ConsoleHandler) WithGroup(string) slog.Handler { return h }

// Handle implements slog.Handler.
func (h *ConsoleHandler) Handle(_ context.Context, r slog.Record) error {
	v := values{}
	for _, a := range h.attrs {
		v.add(a)
	}
	r.Attrs(func(a slog.Attr) bool { v.add(a); return true })

	s := h.screen
	s.mu.Lock()
	defer s.mu.Unlock()

	var b strings.Builder
	if s.live && s.status != "" {
		b.WriteString(clearLine)
	}
	if r.Level >= h.level {
		if day := r.Time.Format(time.DateOnly); day != s.day {
			if s.day != "" {
				b.WriteString(s.paint(ansiDim, "--- "+day+" ---") + "\n")
			}
			s.day = day
		}
		b.WriteString(s.line(r, v))
	}
	switch {
	case r.Message == "stopped by signal":
		s.status = ""
	case v.get("l2") != "" || isCheck(r.Message, v):
		s.status = s.statusLine(r.Time, v)
	}
	if s.live && s.status != "" {
		b.WriteString(wrapOff + s.status + wrapOn)
	}
	_, err := io.WriteString(s.out, b.String())
	return err
}

// Close removes the status line, so the shell prompt starts on a clean line.
func (h *ConsoleHandler) Close() error {
	s := h.screen
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.live || s.status == "" {
		return nil
	}
	s.status = ""
	_, err := io.WriteString(s.out, clearLine)
	return err
}

// isCheck reports whether a record describes one finished check. Those are the
// state decisions; the start and hourly records carry a state too.
func isCheck(msg string, v values) bool {
	return v.get("state") != "" && msg != "wifisentinel started" && msg != "still running"
}

func (s *screen) paint(color, text string) string {
	if !s.color {
		return text
	}
	return color + text + ansiReset
}

// line renders one event.
func (s *screen) line(r slog.Record, v values) string {
	if r.Message == "wifisentinel started" {
		if s.single {
			return "WiFi Sentinel " + v.get("version") + " - one check\n\n"
		}
		return fmt.Sprintf("WiFi Sentinel %s - checking every %s s - Ctrl+C to stop\n\n", v.get("version"), v.get("interval_sec"))
	}

	tag, color := "INFO ", ""
	switch {
	case r.Level >= slog.LevelError:
		tag, color = "ERROR", ansiRed
	case r.Level >= slog.LevelWarn:
		tag, color = "WARN ", ansiYellow
	case r.Level < slog.LevelInfo:
		tag, color = "DEBUG", ansiDim
	case goodNews[r.Message]:
		tag, color = "OK   ", ansiGreen
	}
	if color != "" {
		tag = s.paint(color, tag)
	}
	text := r.Time.Format(time.TimeOnly) + "  " + tag + "  " + eventText(r.Message, v)
	if d := v.details(); d != "" {
		text += "  " + s.paint(ansiDim, d)
	}
	return text + "\n"
}

// goodNews are info messages shown as OK. A finished recovery step is not one of
// them: only the next check shows whether it helped.
var goodNews = map[string]bool{
	"internet reachable":            true,
	"recovered: internet reachable": true,
	"Wi-Fi signal is good again":    true,
	"wireless device found":         true,
}

// eventText turns a log message into a sentence. Values used in the sentence
// are taken out of v, so they are not repeated in the details.
func eventText(msg string, v values) string {
	switch msg {
	case "network in use":
		text := "Network in use: " + v.take("network")
		if before := v.take("previous_network"); before != "" {
			text += " (before: " + before + ")"
		}
		return text
	case "internet reachable":
		return "Internet works"
	case "recovered: internet reachable":
		if d := v.take("offline_for"); d != "" {
			return "Internet is back after " + d
		}
		return "Internet is back"
	case "wireless link lost; giving the system time to reconnect":
		return "Wi-Fi connection lost; giving the system time to reconnect"
	case "connecting to target network":
		return "Reconnecting"
	case "associated but no IP address", "associated but no IPv4 address":
		return "Connected, but no IP address"
	case "recovery action done":
		v.take("reason")
		return "Step finished: " + actionName(v.take("kind")) + " (" + v.take("took") + ")"
	case "recovery action failed":
		v.take("reason")
		return "Step failed: " + actionName(v.take("kind")) + " (" + v.take("took") + ")"
	case "destructive-action rate limit exceeded; skipping":
		return "Hourly limit reached; skipped: " + actionName(v.take("kind"))
	case "the computer was asleep":
		return "The computer was asleep for " + v.take("slept_for")
	case "still running":
		return fmt.Sprintf("Last %s: %s checks, %s failed, %s outages",
			v.take("period"), v.take("checks"), v.take("failed_checks"), v.take("outages"))
	case "update available":
		return "Update available: " + v.take("latest") + " (you have " + v.take("current") + ")"
	case "stopped by signal":
		return "Stopped"
	}
	r, size := utf8.DecodeRuneInString(msg)
	return string(unicode.ToUpper(r)) + clean(msg[size:])
}

func actionName(kind string) string {
	switch kind {
	case "renew_dhcp":
		return "ask for a new IP address"
	case "connect":
		return "connect"
	case "disconnect_connect":
		return "disconnect and connect"
	case "reconnect_device":
		return "restart the Wi-Fi device"
	case "cycle_radio":
		return "turn Wi-Fi off and on"
	case "failover":
		return "switch to a backup network"
	}
	return kind
}

// stateNames are the words of the status line.
var stateNames = map[string]string{
	"healthy":        "Online",
	"no_ip":          "No IP address",
	"portal_grace":   "Waiting (new network or login)",
	"portal_blocked": "Login needed",
	"l7_degraded":    "Checking the internet",
	"recovering":     "Repairing",
	"failover":       "Switching network",
	"disconnected":   "Offline",
	"l7_exhausted":   "No internet",
}

func (s *screen) statusLine(at time.Time, v values) string {
	state := v.get("state")
	color := ansiYellow
	switch state {
	case "healthy":
		color = ansiGreen
	case "disconnected", "l7_exhausted":
		color = ansiRed
	}
	name := stateNames[state]
	if name == "" {
		name = state
	}
	parts := []string{s.paint(color, "● "+name)}
	if n := v.get("network"); n != "" {
		parts = append(parts, n)
	}
	if rssi := v.get("rssi_dbm"); rssi != "" {
		parts = append(parts, rssi+" dBm")
	}
	return strings.Join(append(parts, s.paint(ansiDim, "last check "+at.Format(time.TimeOnly))), "  ")
}

// values holds the attributes of one record as display text, in order.
type values map[string]string

// fileOnly are attributes a person does not need on the screen.
var fileOnly = map[string]bool{
	"version": true, "os": true, "arch": true, "state": true, "actions": true,
	"l2": true, "l3": true, "l7": true, "check_ms": true, "repeated": true,
}

// detailOrder is the order of the values after the sentence.
var detailOrder = []string{"network", "ssid_safe", "previous_network", "rssi_dbm", "limit_dbm", "rssi_min_dbm",
	"reason", "l7_detail", "offline_for", "device", "kind", "took", "interrupted", "last_check_at", "url", "err"}

func (v values) add(a slog.Attr) {
	text := a.Value.Resolve().String()
	switch a.Key {
	case "network", "previous_network", "ssid_safe":
		text = unquoteSSID(text)
	}
	v[a.Key] = clean(text)
}

func (v values) get(key string) string { return v[key] }

func (v values) take(key string) string {
	text := v[key]
	delete(v, key)
	return text
}

// details joins what the sentence did not use.
func (v values) details() string {
	if v["network"] != "" {
		delete(v, "previous_network")
	}
	var parts []string
	for _, key := range detailOrder {
		text := v[key]
		if text == "" || fileOnly[key] {
			continue
		}
		switch key {
		case "rssi_dbm":
			text += " dBm"
		case "limit_dbm":
			text = "limit " + text + " dBm"
		case "rssi_min_dbm":
			text = "weakest " + text + " dBm"
		case "l7_detail":
			text = shortCause(v["l7"], text)
		case "offline_for":
			text = "offline for " + text
		case "last_check_at":
			text = "last check " + text
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, ", ")
}

// shortCause names the reason of a failed check in a few words.
func shortCause(l7, detail string) string {
	cause := detail
	lower := strings.ToLower(detail)
	for _, c := range []struct{ find, say string }{
		{"no such host", "name not found"},
		{"connection refused", "connection refused"},
		{"connection reset", "connection reset"},
		{"network is unreachable", "network unreachable"},
		{"no route to host", "no route"},
		{"deadline exceeded", "timeout"},
		{"timeout", "timeout"},
	} {
		if strings.Contains(lower, c.find) {
			cause = c.say
			break
		}
	}
	if l7 == "dns_dead" || l7 == "dns_only" {
		return "DNS: " + cause
	}
	return cause
}

// unquoteSSID removes the quotes SafeSSID adds. Its \xNN escapes stay.
func unquoteSSID(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(s[1 : len(s)-1])
	}
	return s
}

// clean makes text safe for a terminal: one bounded line without control or
// invisible characters. A network name can contain any of them.
func clean(s string) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n++; n > maxConsoleValue {
			b.WriteString("...")
			break
		}
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			b.WriteByte(' ')
		case unicode.IsPrint(r):
			b.WriteRune(r)
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
	}
	return b.String()
}
