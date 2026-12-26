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

	"github.com/Mefamex/wifisentinel/internal/i18n"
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
	cat    *i18n.Catalog
}

// ConsoleOptions configures a ConsoleHandler.
type ConsoleOptions struct {
	Out     io.Writer
	Level   slog.Level
	Single  bool
	Lang    string        // resolved language ("en" or "tr"); empty defaults to "en"
	Catalog *i18n.Catalog // optional pre-resolved catalog; takes precedence over Lang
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

// NewConsoleHandler writes to out in English. Colors and the live line are used
// only on a real terminal; NO_COLOR turns the colors off.
func NewConsoleHandler(out io.Writer, level slog.Level, single bool) *ConsoleHandler {
	return NewConsoleHandlerWithOptions(ConsoleOptions{
		Out:    out,
		Level:  level,
		Single: single,
	})
}

// NewConsoleHandlerWithOptions creates a ConsoleHandler with explicit options.
// Empty Lang and nil Catalog default to English.
func NewConsoleHandlerWithOptions(opts ConsoleOptions) *ConsoleHandler {
	cat := opts.Catalog
	if cat == nil {
		cat = i18n.For(opts.Lang)
	}
	tty := isTerminal(opts.Out)
	return &ConsoleHandler{level: opts.Level, screen: &screen{
		out:    opts.Out,
		color:  tty && os.Getenv("NO_COLOR") == "",
		live:   tty && !opts.Single,
		single: opts.Single,
		cat:    cat,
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

func (s *screen) catalog() *i18n.Catalog {
	if s.cat == nil {
		return i18n.For(i18n.LangEN)
	}
	return s.cat
}

// line renders one event.
func (s *screen) line(r slog.Record, v values) string {
	cat := s.catalog()
	if r.Message == "wifisentinel started" {
		if s.single {
			return cat.T("logx.banner.once", v.get("version"))
		}
		return cat.T("logx.banner.daemon", v.get("version"), v.get("interval_sec"))
	}

	tag, color := cat.T("logx.tag.info"), ""
	switch {
	case r.Level >= slog.LevelError:
		tag, color = cat.T("logx.tag.error"), ansiRed
	case r.Level >= slog.LevelWarn:
		tag, color = cat.T("logx.tag.warn"), ansiYellow
	case r.Level < slog.LevelInfo:
		tag, color = cat.T("logx.tag.debug"), ansiDim
	case goodNews[r.Message]:
		tag, color = cat.T("logx.tag.ok"), ansiGreen
	}
	if color != "" {
		tag = s.paint(color, tag)
	}
	text := r.Time.Format(time.TimeOnly) + "  " + tag + "  " + eventText(cat, r.Message, v)
	if d := v.details(cat); d != "" {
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

// staticEventKeys maps fixed English slog messages to their i18n catalog keys.
var staticEventKeys = map[string]string{
	"internet reachable": "logx.event.internet_reachable",
	"wireless link lost; giving the system time to reconnect":                        "logx.event.link_lost_grace",
	"connecting to target network":                                                   "logx.event.connecting",
	"associated but no IP address":                                                   "logx.event.no_ip",
	"associated but no IPv4 address":                                                 "logx.event.no_ip",
	"recovery action not supported on this platform; trying next step":               "logx.event.action_unsupported",
	"stopped by signal":                                                              "logx.event.stopped",
	"stop request received; shutting down gracefully":                                "logx.event.stop_request",
	"previous run did not stop cleanly":                                              "logx.event.unclean_stop",
	"could not restore runtime state; starting fresh":                                "logx.event.restore_failed",
	"weak Wi-Fi signal":                                                              "logx.event.weak_signal",
	"Wi-Fi signal is good again":                                                     "logx.event.signal_good",
	"wireless device found":                                                          "logx.event.device_found",
	"no wireless device; will retry":                                                 "logx.event.no_device_retry",
	"no wireless device found; waiting for one":                                      "logx.event.no_device_waiting",
	"no wireless device":                                                             "logx.event.no_device",
	"no wireless connection":                                                         "logx.event.no_connection",
	"status read failed":                                                             "logx.event.status_read_failed",
	"cannot read Wi-Fi details: grant location permission":                           "logx.event.permission_denied",
	"cannot parse Wi-Fi status: unrecognized system locale; skipping recovery":       "logx.event.unknown_locale",
	"DNS/VPN failure; Wi-Fi is working, skipping recovery":                           "logx.event.dns_only",
	"newly connected; waiting before checking recovery":                              "logx.event.newly_connected",
	"helper reports login done; re-checking":                                         "logx.event.helper_login_done",
	"waiting for network/portal login":                                               "logx.event.waiting_network_portal",
	"waiting for portal login":                                                       "logx.event.waiting_portal",
	"captive portal detected; waiting for login":                                     "logx.event.portal_detected",
	"portal login still required":                                                    "logx.event.portal_still_required",
	"portal network in cooldown":                                                     "logx.event.portal_cooldown",
	"portal still blocked; trying backup network":                                    "logx.event.portal_blocked_backup",
	"captive portal requires manual login; automatic recovery is paused":             "logx.event.portal_manual_login",
	"portal grace expired; trying backup network":                                    "logx.event.portal_grace_backup",
	"portal grace expired; network blocked for one cooldown period":                  "logx.event.portal_grace_blocked",
	"portal-marked network without IP address; trying backup network":                "logx.event.portal_no_ip_backup",
	"portal-marked network without IP address; waiting before the next DHCP renewal": "logx.event.portal_no_ip_wait",
	"portal-marked network without IP address; renewing DHCP":                        "logx.event.portal_no_ip_renew",
	"portal-marked network in cooldown; not recovering":                              "logx.event.portal_marked_cooldown",
	"portal-marked network; no internet; already renewed":                            "logx.event.portal_marked_renewed",
	"portal-marked network without internet; one DHCP renewal":                       "logx.event.portal_marked_renew",
	"failing over to backup network":                                                 "logx.event.failover_backup",
	"no IP address after recovery; trying backup network":                            "logx.event.no_ip_backup",
	"DHCP renewal did not produce an address; escalating":                            "logx.event.dhcp_escalating",
	"target network is cooling down":                                                 "logx.event.target_cooldown",
	"network in cooldown; waiting":                                                   "logx.event.network_cooldown",
	"waiting for slow retry":                                                         "logx.event.slow_retry_wait",
	"no internet here; returning to preferred network":                               "logx.event.no_internet_failback",
	"returning to preferred network":                                                 "logx.event.failback",
	"recovery exhausted; trying backup network":                                      "logx.event.recovery_exhausted_backup",
	"recovery exhausted; slow retry scheduled":                                       "logx.event.recovery_exhausted_slow",
	"disable power save not supported on this adapter; continuing":                   "logx.event.power_save_unsupported",
	"disable power save not supported; continuing":                                   "logx.event.power_save_unsupported",
	"disable power save not available; continuing":                                   "logx.event.power_save_unavailable",
	"disable power save failed; continuing":                                          "logx.event.power_save_unavailable",
	"restore radio after cancellation failed":                                        "logx.event.restore_radio_failed",
	"save status snapshot failed":                                                    "logx.event.save_snapshot_failed",
	"save machine state failed":                                                      "logx.event.save_machine_failed",
	"list saved profiles failed":                                                     "logx.event.list_profiles_failed",
	"keepalive failed":                                                               "logx.event.keepalive_failed",
	"update check failed":                                                            "logx.event.update_check_failed",
	"update checksums changed; resetting 72h wait":                                   "logx.event.update_checksums_changed",
	"update ready; restarting into new version":                                      "logx.event.update_ready_restart",
	"auto-update skipped":                                                            "logx.event.auto_update_skipped",
	"update rolled back":                                                             "logx.event.update_rolled_back",
}

// eventText turns a log message into a localized sentence. Values used in the
// sentence are taken out of v, so they are not repeated in the details.
func eventText(cat *i18n.Catalog, msg string, v values) string {
	switch msg {
	case "network in use":
		net := v.take("network")
		if before := v.take("previous_network"); before != "" {
			return cat.T("logx.event.network_in_use_prev", net, before)
		}
		return cat.T("logx.event.network_in_use", net)
	case "recovered: internet reachable":
		if d := v.take("offline_for"); d != "" {
			return cat.T("logx.event.recovered_after", d)
		}
		return cat.T("logx.event.recovered")
	case "recovery action done":
		v.take("reason")
		return cat.T("logx.event.action_done", actionName(cat, v.take("kind")), v.take("took"))
	case "recovery action failed":
		v.take("reason")
		return cat.T("logx.event.action_failed", actionName(cat, v.take("kind")), v.take("took"))
	case "recovery action skipped":
		v.take("reason")
		return cat.T("logx.event.action_skipped", actionName(cat, v.take("kind")))
	case "destructive-action rate limit exceeded; skipping":
		return cat.T("logx.event.rate_limited", actionName(cat, v.take("kind")))
	case "the computer was asleep":
		return cat.T("logx.event.asleep", v.take("slept_for"))
	case "still running":
		return cat.T("logx.event.still_running",
			v.take("period"), v.take("checks"), v.take("failed_checks"), v.take("outages"))
	case "update waiting":
		return cat.T("logx.event.update_waiting", v.take("latest"), v.take("installs_at"))
	case "update available":
		return cat.T("logx.event.update_available", v.take("latest"), v.take("current"))
	}

	if key, ok := staticEventKeys[msg]; ok {
		return cat.T(key)
	}

	var n, limit int
	if _, err := fmt.Sscanf(msg, "internet check failed (%d/%d)", &n, &limit); err == nil {
		return cat.T("logx.event.internet_check_failed", n, limit)
	}
	if _, err := fmt.Sscanf(msg, "internet recovery attempt %d/%d", &n, &limit); err == nil {
		return cat.T("logx.event.recovery_attempt", n, limit)
	}

	r, size := utf8.DecodeRuneInString(msg)
	return string(unicode.ToUpper(r)) + clean(msg[size:])
}

func actionName(cat *i18n.Catalog, kind string) string {
	switch kind {
	case "renew_dhcp":
		return cat.T("logx.action.renew_dhcp")
	case "connect":
		return cat.T("logx.action.connect")
	case "disconnect_connect":
		return cat.T("logx.action.disconnect_connect")
	case "reconnect_device":
		return cat.T("logx.action.reconnect_device")
	case "cycle_radio":
		return cat.T("logx.action.cycle_radio")
	case "failover":
		return cat.T("logx.action.failover")
	}
	return kind
}

// stateKeys maps machine states to their status-line i18n catalog keys.
var stateKeys = map[string]string{
	"healthy":        "logx.state.healthy",
	"no_ip":          "logx.state.no_ip",
	"portal_grace":   "logx.state.portal_grace",
	"portal_blocked": "logx.state.portal_blocked",
	"l7_degraded":    "logx.state.l7_degraded",
	"recovering":     "logx.state.recovering",
	"failover":       "logx.state.failover",
	"disconnected":   "logx.state.disconnected",
	"l7_exhausted":   "logx.state.l7_exhausted",
}

func (s *screen) statusLine(at time.Time, v values) string {
	cat := s.catalog()
	state := v.get("state")
	color := ansiYellow
	switch state {
	case "healthy":
		color = ansiGreen
	case "disconnected", "l7_exhausted":
		color = ansiRed
	}
	name := state
	if key, ok := stateKeys[state]; ok {
		name = cat.T(key)
	}
	parts := []string{s.paint(color, "● "+name)}
	if n := v.get("network"); n != "" {
		parts = append(parts, n)
	}
	if rssi := v.get("rssi_dbm"); rssi != "" {
		parts = append(parts, rssi+" dBm")
	}
	return strings.Join(append(parts, s.paint(ansiDim, cat.T("logx.status.last_check", at.Format(time.TimeOnly)))), "  ")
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

// reasonKeys maps canonical English Action.Reason values to i18n keys.
var reasonKeys = map[string]string{
	"direct connect":                         "logx.reason.direct_connect",
	"disconnect then connect":                "logx.reason.disconnect_connect",
	"radio cycle":                            "logx.reason.radio_cycle",
	"re-manage device then connect":          "logx.reason.remanage_device",
	"retry connect":                          "logx.reason.retry_connect",
	"cheap DHCP renewal":                     "logx.reason.cheap_dhcp",
	"reconnect Wi-Fi":                        "logx.reason.reconnect_wifi",
	"no IP address":                          "logx.reason.no_ip",
	"target network unavailable":             "logx.reason.target_unavailable",
	"captive portal blocked":                 "logx.reason.portal_blocked",
	"portal grace expired":                   "logx.reason.portal_grace_expired",
	"no IP address on portal-marked network": "logx.reason.portal_no_ip",
	"portal-marked network DHCP renewal":     "logx.reason.portal_dhcp",
	"network in use has no internet":         "logx.reason.network_no_internet",
	"recovery attempts exhausted":            "logx.reason.recovery_exhausted",
	"failback to preferred network":          "logx.reason.failback_preferred",
}

func reasonText(cat *i18n.Catalog, reason string) string {
	if key, ok := reasonKeys[reason]; ok {
		return cat.T(key)
	}
	return reason
}

// details joins what the sentence did not use.
func (v values) details(cat *i18n.Catalog) string {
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
			text = cat.T("logx.detail.limit_dbm", text)
		case "rssi_min_dbm":
			text = cat.T("logx.detail.rssi_min_dbm", text)
		case "reason":
			text = reasonText(cat, text)
		case "l7_detail":
			text = shortCause(cat, v["l7"], text)
		case "offline_for":
			text = cat.T("logx.detail.offline_for", text)
		case "last_check_at":
			text = cat.T("logx.detail.last_check_at", text)
		case "kind":
			text = actionName(cat, text)
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, ", ")
}

// shortCause names the reason of a failed check in a few words.
func shortCause(cat *i18n.Catalog, l7, detail string) string {
	cause := detail
	lower := strings.ToLower(detail)
	for _, c := range []struct{ find, key string }{
		{"no such host", "logx.cause.no_such_host"},
		{"connection refused", "logx.cause.connection_refused"},
		{"connection reset", "logx.cause.connection_reset"},
		{"network is unreachable", "logx.cause.network_unreachable"},
		{"no route to host", "logx.cause.no_route"},
		{"deadline exceeded", "logx.cause.timeout"},
		{"timeout", "logx.cause.timeout"},
	} {
		if strings.Contains(lower, c.find) {
			cause = cat.T(c.key)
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
