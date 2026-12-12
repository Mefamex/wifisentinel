package flow

import (
	"context"
	"log/slog"
	"time"

	"github.com/Mefamex/wifisentinel/internal/contract"
	"github.com/Mefamex/wifisentinel/internal/state"
)

const (
	// repeatLogEvery is how often an unchanged, action-free decision is
	// logged again at its own level; repeats in between go to debug.
	repeatLogEvery = 10 * time.Minute
	// heartbeatEvery proves in the log that a quiet daemon is alive.
	heartbeatEvery = time.Hour
)

// decisionLogger logs state decisions together with the measurements behind
// them, without repeating the same line on every poll.
type decisionLogger struct {
	logger *slog.Logger

	lastKey   string
	lastShown time.Time
	repeats   int

	heartbeatAt time.Time
	checks      int
}

func (l *decisionLogger) log(at time.Time, d state.Decision, layers contract.Layers, obs state.Observation) {
	msg := d.Message
	if msg == "" {
		msg = "state"
	}
	level := parseDecisionLevel(d.Level)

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
		if obs.RSSIDBM != 0 {
			attrs = append(attrs, "rssi_dbm", obs.RSSIDBM)
		}
	}
	if repeated > 0 {
		attrs = append(attrs, "repeated", repeated)
	}
	l.logger.Log(context.Background(), level, msg, attrs...)
	l.heartbeat(at, d)
}

func (l *decisionLogger) heartbeat(at time.Time, d state.Decision) {
	if l.heartbeatAt.IsZero() {
		l.heartbeatAt = at
	}
	l.checks++
	if at.Sub(l.heartbeatAt) < heartbeatEvery {
		return
	}
	l.logger.Info("still running", "state", string(d.State), "checks", l.checks, "period", at.Sub(l.heartbeatAt).Round(time.Second).String())
	l.heartbeatAt = at
	l.checks = 0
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
