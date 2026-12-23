package flow

import (
	"context"
	"log/slog"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Mefamex/wifisentinel/internal/diag"
	"github.com/Mefamex/wifisentinel/internal/logx"
	"github.com/Mefamex/wifisentinel/internal/probe"
	"github.com/Mefamex/wifisentinel/internal/state"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

const (
	// slowCommand is the duration from which a command is always logged.
	slowCommand = 2 * time.Second
	// maxPendingCommands bounds the commands held back during one check.
	maxPendingCommands = 500
)

// detailLog writes the diagnostic records of the detailed file. It decides
// nothing; without a detailed file it does nothing.
type detailLog struct {
	logger   *slog.Logger
	enabled  bool
	incident *logx.Incident

	// The current outage.
	since  time.Time
	checks int
	causes []string

	mu       sync.Mutex // commands can finish in several goroutines
	live     bool       // write commands at once
	pending  []wifi.Command
	seen     map[string]string // read-only command -> last result
	count    int
	failed   int
	duration time.Duration
}

func newDetailLog(logger *slog.Logger, incident *logx.Incident) *detailLog {
	return &detailLog{
		logger: logger, incident: incident, seen: map[string]string{},
		enabled: logger.Enabled(context.Background(), logx.LevelDetail),
	}
}

func (d *detailLog) write(msg string, attrs ...any) { d.record(time.Now(), msg, attrs...) }

func (d *detailLog) record(at time.Time, msg string, attrs ...any) {
	if !d.enabled {
		return
	}
	var pc [1]uintptr
	runtime.Callers(3, pc[:]) // the caller of write is the source, not this helper
	r := slog.NewRecord(at, logx.LevelDetail, msg, pc[0])
	r.Add(attrs...)
	_ = d.logger.Handler().Handle(context.Background(), r)
}

// watch returns a context that reports every external command to d.
func (d *detailLog) watch(ctx context.Context) context.Context {
	if !d.enabled {
		return ctx
	}
	return wifi.WithCommandLog(ctx, d.command)
}

// command receives one finished command. During a check it waits for flush,
// because only the result of the check shows whether it matters.
func (d *detailLog) command(c wifi.Command) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.count++
	d.duration += c.Took
	if c.Error != "" {
		d.failed++
	}
	if d.live {
		d.writeCommand(c)
	} else if len(d.pending) < maxPendingCommands {
		d.pending = append(d.pending, c)
	}
}

// action runs fn and writes its commands at once: these change the network.
func (d *detailLog) action(fn func() error) error {
	d.flush()
	d.setLive(true)
	defer d.setLive(false)
	return fn()
}

func (d *detailLog) setLive(on bool) {
	d.mu.Lock()
	d.live = on
	d.mu.Unlock()
}

// flush writes the commands held back. The same few run on every check, so one
// is written only when its result is new, or when it was slow.
func (d *detailLog) flush() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, c := range d.pending {
		key := c.Name + " " + c.Args
		for _, n := range c.Names {
			key += "\x00" + n.Value
		}
		result := strconv.Itoa(c.Exit) + c.Error
		if last, known := d.seen[key]; !known || last != result || c.Took >= slowCommand {
			d.writeCommand(c)
		}
		d.seen[key] = result
	}
	d.pending = nil
}

func (d *detailLog) writeCommand(c wifi.Command) {
	// The record gets the time of the command and the adapter function that ran
	// it, not the place of this line.
	r := slog.NewRecord(c.Start, logx.LevelDetail, "command", c.Caller)
	r.AddAttrs(slog.String("cmd", strings.TrimSpace(c.Name+" "+c.Args)))
	for _, n := range c.Names {
		switch n.Key {
		case "ssid":
			r.AddAttrs(slog.String("ssid_safe", logx.SafeSSID(n.Value)))
		case "profile":
			r.AddAttrs(slog.String("profile_safe", logx.SafeSSID(n.Value)))
		default:
			r.AddAttrs(slog.String(n.Key, n.Value))
		}
	}
	r.AddAttrs(slog.Int64("ms", c.Took.Milliseconds()), slog.Int("exit", c.Exit))
	if c.Error != "" {
		r.AddAttrs(slog.String("err", c.Error))
	}
	_ = d.logger.Handler().Handle(context.Background(), r)
}

// commandTotals returns the counts since the last call.
func (d *detailLog) commandTotals() []any {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.count == 0 {
		return nil
	}
	attrs := []any{"commands", d.count, "commands_ms", d.duration.Milliseconds()}
	if d.failed > 0 {
		attrs = append(attrs, "commands_failed", d.failed)
	}
	d.count, d.failed, d.duration = 0, 0, 0
	return attrs
}

// checkFailed opens the incident at the first failed check. The commands of
// that check are written in full, also when they gave the usual result.
func (d *detailLog) checkFailed(at time.Time) {
	if !d.enabled {
		return
	}
	if d.since.IsZero() {
		d.since, d.checks, d.causes = at, 0, nil
		d.incident.Open(at.Format("20060102-150405"))
		d.mu.Lock()
		clear(d.seen)
		d.mu.Unlock()
		d.openedAt(at)
	}
}

// openedAt writes the first line of an incident with the time of the check.
func (d *detailLog) openedAt(at time.Time) { d.record(at, "incident opened") }

// recovered closes the incident after the record of the first good check.
func (d *detailLog) recovered(at time.Time) {
	if d.since.IsZero() {
		return
	}
	d.write("incident closed", "duration", at.Sub(d.since).Round(time.Second).String(), "failed_checks", d.checks, "causes", d.causes)
	d.since = time.Time{}
	d.incident.Close()
}

// probeAttrs describes one probe URL.
func probeAttrs(a probe.Attempt) []any {
	attrs := []any{"probe_host", a.Host}
	if a.Scheme != "" && a.Kind != probe.KindOK {
		attrs = append(attrs, "scheme", a.Scheme, "result", string(a.Kind))
	}
	if a.Failed != "" {
		attrs = append(attrs, "failed_stage", string(a.Failed))
	}
	add := func(key, value string) {
		if value != "" {
			attrs = append(attrs, key, value)
		}
	}
	add("error", a.Error)
	if a.Status != 0 {
		attrs = append(attrs, "status", a.Status)
	}
	if a.Kind != probe.KindOK {
		add("rule", a.Rule)
	}
	add("redirect_host", a.Redirect)
	add("body_error", a.BodyError)
	for _, s := range []struct {
		key  string
		took time.Duration
	}{{"dns_ms", a.DNS}, {"tcp_ms", a.TCP}, {"tls_ms", a.TLS}, {"first_byte_ms", a.FirstByte}} {
		if s.took > 0 {
			attrs = append(attrs, s.key, s.took.Milliseconds())
		}
	}
	if a.Kind != probe.KindOK {
		attrs = append(attrs, "total_ms", a.Total.Milliseconds())
		add("addr", a.Addr)
		add("dns_server", a.DNSServer)
	}
	return attrs
}

// healthy returns the stages of a good check, to be added to its record.
// Attempts that failed before the good one are written on their own.
func (d *detailLog) healthy(res probe.Result) []any {
	if !d.enabled {
		return nil
	}
	var attrs []any
	if n := len(res.Lookups); n > 0 {
		d.lookups(res.Lookups[:n-1])
		attrs = append(attrs, "lookup_ms", res.Lookups[n-1].Took.Milliseconds())
	}
	if n := len(res.L7.Attempts); n > 0 {
		d.attempts(res.L7.Attempts[:n-1])
		attrs = append(attrs, probeAttrs(res.L7.Attempts[n-1])...)
	}
	return append(attrs, d.commandTotals()...)
}

func (d *detailLog) lookups(all []probe.Lookup) {
	for _, l := range all {
		attrs := []any{"probe_host", l.Host, "ms", l.Took.Milliseconds()}
		if l.Error != "" {
			attrs = append(attrs, "error", l.Error)
		}
		if l.Server != "" {
			attrs = append(attrs, "dns_server", l.Server)
		}
		d.write("name lookup", attrs...)
	}
}

func (d *detailLog) attempts(all []probe.Attempt) {
	for _, a := range all {
		d.write("internet check", probeAttrs(a)...)
	}
}

// failure writes the stages of a failed check, the extra tests and the cause.
func (d *detailLog) failure(res probe.Result, ev *diag.Evidence, link wifi.LinkStatus) {
	if !d.enabled {
		return
	}
	d.checks++
	d.lookups(res.Lookups)
	d.attempts(res.L7.Attempts)

	var tested diag.Evidence
	if ev != nil {
		tested = *ev
	}
	cause := diag.Guess(res, tested)
	if !slices.Contains(d.causes, string(cause)) {
		d.causes = append(d.causes, string(cause))
	}
	attrs := []any{"cause", string(cause), "meaning", cause.Text()}
	if ev != nil {
		for _, t := range []struct {
			key  string
			test diag.Test
		}{{"gateway", ev.Gateway}, {"network_dns", ev.NetworkDNS}, {"system_dns", ev.SystemDNS}, {"direct_ip", ev.DirectIP}} {
			attrs = append(attrs, t.key, string(t.test.Answer))
			if t.test.Took > 0 {
				attrs = append(attrs, t.key+"_ms", t.test.Took.Milliseconds())
			}
			if t.test.Server != "" {
				attrs = append(attrs, t.key+"_server", t.test.Server)
			}
			if t.test.Detail != "" {
				attrs = append(attrs, t.key+"_detail", t.test.Detail)
			}
		}
		if ev.DNSSource != "" {
			attrs = append(attrs, "network_dns_source", ev.DNSSource)
		}
		attrs = append(attrs, "tests_ms", ev.Took.Milliseconds())
	}
	if link.BSSID != "" {
		attrs = append(attrs, "bssid", link.BSSID)
	}
	d.write("probable cause", append(attrs, d.commandTotals()...)...)
}

// decision writes what the state machine did with a check. A quiet good check
// has nothing to explain.
func (d *detailLog) decision(before, after state.Trace, dec state.Decision, obs state.Observation) {
	if !d.enabled || (before.State == state.Healthy && after.State == state.Healthy && len(dec.Actions) == 0) {
		return
	}
	attrs := []any{"from", string(before.State), "to", string(after.State), "because", dec.Message}
	for _, c := range []struct {
		key      string
		was, now int
	}{
		{"offline", before.Offline, after.Offline}, {"no_ip", before.NoIP, after.NoIP},
		{"l7_recover", before.L7Recover, after.L7Recover}, {"connect_fails", before.ConnectFails, after.ConnectFails},
		{"consecutive_ok", before.ConsecutiveOK, after.ConsecutiveOK},
	} {
		switch {
		case c.was != c.now:
			attrs = append(attrs, c.key, strconv.Itoa(c.was)+"->"+strconv.Itoa(c.now))
		case c.now != 0:
			attrs = append(attrs, c.key, c.now)
		}
	}
	for _, t := range []struct {
		key  string
		left time.Duration
	}{{"link_lost_for", after.LinkLostFor}, {"login_wait_left", after.PortalLeft}, {"cooldown_left", after.Cooldown}, {"wait", dec.Wait}} {
		if t.left > 0 {
			attrs = append(attrs, t.key, t.left.Round(time.Second).String())
		}
	}
	if after.OnBackup {
		attrs = append(attrs, "on_backup", true)
	}
	if obs.Resumed {
		attrs = append(attrs, "after_sleep", true)
	}
	if obs.Helper != state.HelperUnknown {
		attrs = append(attrs, "helper", string(obs.Helper))
	}
	if obs.Candidate != nil {
		attrs = append(attrs, "backup_ssid", logx.SafeSSID(obs.Candidate.SSID))
	}
	for _, a := range dec.Actions {
		attrs = append(attrs, "action", string(a.Kind), "reason", a.Reason)
		if a.SSID != "" {
			attrs = append(attrs, "ssid_safe", logx.SafeSSID(a.SSID))
		}
	}
	d.write("decision", attrs...)
}
