package logx

import (
	"context"
	"log/slog"
	"path"
	"strconv"
	"strings"
	"sync/atomic"
)

// LevelDetail is for diagnostic records. They are written as DEBUG, but only to
// the detailed file: never to the terminal, also not with log_level debug.
const LevelDetail = slog.LevelDebug - 1

// incidentKey is kept in the detailed file only.
const incidentKey = "incident"

// Incident gives all records of one outage the same id.
type Incident struct{ id atomic.Pointer[string] }

// Open sets the id. Close removes it. ID returns "" when none is open.
func (i *Incident) Open(id string) { i.id.Store(&id) }
func (i *Incident) Close()         { i.id.Store(nil) }
func (i *Incident) ID() string {
	if id := i.id.Load(); id != nil {
		return *id
	}
	return ""
}

// Attach returns a logger that adds the id of the open incident to its records.
func (i *Incident) Attach(l *slog.Logger) *slog.Logger {
	return slog.New(&incidentHandler{Handler: l.Handler(), incident: i})
}

type incidentHandler struct {
	slog.Handler
	incident *Incident
}

func (h *incidentHandler) Handle(ctx context.Context, r slog.Record) error {
	if id := h.incident.ID(); id != "" {
		r = r.Clone()
		r.AddAttrs(slog.String(incidentKey, id))
	}
	return h.Handler.Handle(ctx, r)
}

func (h *incidentHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &incidentHandler{Handler: h.Handler.WithAttrs(attrs), incident: h.incident}
}

func (h *incidentHandler) WithGroup(name string) slog.Handler {
	return &incidentHandler{Handler: h.Handler.WithGroup(name), incident: h.incident}
}

// shortSource renders folder/file:line(function). The full path would show
// where the program was built.
func shortSource(s *slog.Source) string {
	if s == nil || s.File == "" {
		return ""
	}
	file := path.Join(path.Base(path.Dir(s.File)), path.Base(s.File))
	fn := path.Base(s.Function) // "flow.(*decisionLogger).log"
	if _, after, ok := strings.Cut(fn, "."); ok {
		fn = after
	}
	fn = strings.NewReplacer("(*", "", ")", "").Replace(fn)
	return file + ":" + strconv.Itoa(s.Line) + "(" + fn + ")"
}
