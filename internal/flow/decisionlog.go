package flow

import (
	"context"
	"log/slog"
	"time"

	"github.com/Mefamex/wifisentinel/internal/contract"
	"github.com/Mefamex/wifisentinel/internal/logx"
	"github.com/Mefamex/wifisentinel/internal/state"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

const (
	// repeatLogEvery is how often an unchanged, action-free decision is
	// logged again at its own level; repeats in between go to debug.
	repeatLogEvery = 10 * time.Minute
	// heartbeatEvery proves in the log that a quiet daemon is alive.
	heartbeatEvery = time.Hour
	// weakSignalMargin is how far the signal must rise above the limit before
	// it counts as good again, so a value at the limit does not flood the log.
	weakSignalMargin = 5
)

// decisionLogger logs state decisions together with the measurements behind
// them, without repeating the same line on every poll.
type decisionLogger struct {
	logger *slog.Logger

	lastKey   string
	lastShown time.Time
	repeats   int

	heartbeatAt  time.Time
	checks       int
	failedChecks int
	outages      int
	rssiMin      int // weakest signal since the last heartbeat; 0 = unknown

	network     string    // last network in use
	failedSince time.Time // first reading of the current outage

	rssiWarn            int // rssi_warn_dbm; 0 = off
	weak                bool
	weakAt              time.Time // last weak signal warning
	unknownLocaleWarned bool      // log unknown-locale warning once per run

	// extra is added to the next record when that one goes to the detailed file
	// only. It is empty afterwards when it was used.
	extra []any
}

func (l *decisionLogger) log(at time.Time, d state.Decision, layers contract.Layers, obs state.Observation, checkMS int64) {
	current := obs.Link.SSID
	if current != "" && current != l.network {
		attrs := []any{"network", logx.SafeSSID(current)}
		if l.network != "" {
			attrs = append(attrs, "previous_network", logx.SafeSSID(l.network))
		}
		l.logger.Info("network in use", attrs...)
		l.network = current
	}
	l.signal(at, obs.RSSIDBM)

	var offlineFor time.Duration
	if d.State == state.Healthy {
		if !l.failedSince.IsZero() {
			offlineFor = at.Sub(l.failedSince)
		}
		l.failedSince = time.Time{}
	} else {
		l.failedChecks++
		if l.failedSince.IsZero() {
			l.failedSince = at
			l.outages++
		}
	}

	msg := d.Message
	if msg == "" {
		msg = "state"
	}
	level := parseDecisionLevel(d.Level)
	if obs.Link.L2Link == wifi.L2LinkUnknownLocale && level >= slog.LevelWarn {
		if l.unknownLocaleWarned {
			level = slog.LevelDebug
		} else {
			l.unknownLocaleWarned = true
		}
	}

	key := string(d.State) + "|" + msg
	repeated := 0
	if key == l.lastKey && len(d.Actions) == 0 {
		l.repeats++
		if level > slog.LevelDebug {
			if at.Sub(l.lastShown) < repeatLogEvery {
				level = slog.LevelDebug
			} else {
				repeated = l.repeats
			}
		}
	} else {
		l.lastKey = key
		l.repeats = 0
	}
	if level > slog.LevelDebug {
		l.lastShown = at
		l.repeats = 0
	}

	attrs := []any{"state", string(d.State)}
	if current != "" {
		attrs = append(attrs, "network", logx.SafeSSID(current))
	} else if l.network != "" {
		attrs = append(attrs, "previous_network", logx.SafeSSID(l.network))
	}
	if len(d.Actions) > 0 {
		kinds := make([]string, 0, len(d.Actions))
		for _, a := range d.Actions {
			kinds = append(kinds, string(a.Kind))
		}
		attrs = append(attrs, "actions", kinds, "reason", d.Actions[0].Reason)
	}
	// Evidence: which layer is broken and what the check saw.
	if level >= slog.LevelWarn || len(d.Actions) > 0 {
		attrs = append(attrs, "l2", layers.L2Link, "l3", layers.L3IP, "l7", string(obs.L7))
		if obs.L7Err != "" {
			attrs = append(attrs, "l7_detail", obs.L7Err)
		}
	}
	if obs.RSSIDBM != 0 {
		attrs = append(attrs, "rssi_dbm", obs.RSSIDBM)
	}
	if checkMS > 0 {
		attrs = append(attrs, "check_ms", checkMS)
	}
	if offlineFor > 0 {
		attrs = append(attrs, "offline_for", offlineFor.Round(time.Second).String())
	}
	if repeated > 0 {
		attrs = append(attrs, "repeated", repeated)
	}
	if level == slog.LevelDebug {
		attrs = append(attrs, l.extra...)
		l.extra = nil
	}
	l.logger.Log(context.Background(), level, msg, attrs...)
	l.heartbeat(at, d)
}

// signal reports a weak signal once, and once when it is good again.
func (l *decisionLogger) signal(at time.Time, rssi int) {
	if rssi == 0 {
		return
	}
	if l.rssiMin == 0 || rssi < l.rssiMin {
		l.rssiMin = rssi
	}
	if l.rssiWarn == 0 {
		return
	}
	switch {
	case !l.weak && rssi <= l.rssiWarn && (l.weakAt.IsZero() || at.Sub(l.weakAt) >= repeatLogEvery):
		l.weak, l.weakAt = true, at
		l.logger.Warn("weak Wi-Fi signal", "rssi_dbm", rssi, "limit_dbm", l.rssiWarn)
	case l.weak && rssi >= l.rssiWarn+weakSignalMargin:
		l.weak = false
		l.logger.Info("Wi-Fi signal is good again", "rssi_dbm", rssi)
	}
}

func (l *decisionLogger) heartbeat(at time.Time, d state.Decision) {
	if l.heartbeatAt.IsZero() {
		l.heartbeatAt = at
	}
	l.checks++
	if at.Sub(l.heartbeatAt) < heartbeatEvery {
		return
	}
	attrs := []any{"state", string(d.State), "checks", l.checks, "failed_checks", l.failedChecks, "outages", l.outages,
		"period", at.Sub(l.heartbeatAt).Round(time.Second).String()}
	if l.network != "" {
		attrs = append(attrs, "network", logx.SafeSSID(l.network))
	}
	if l.rssiMin != 0 {
		attrs = append(attrs, "rssi_min_dbm", l.rssiMin)
	}
	l.logger.Info("still running", attrs...)
	l.heartbeatAt = at
	l.checks, l.failedChecks, l.outages, l.rssiMin = 0, 0, 0, 0
}

func parseDecisionLevel(level string) slog.Level {
	switch level {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
