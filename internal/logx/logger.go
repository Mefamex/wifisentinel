package logx

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
)

// Options configures the application logger. LogPath is the base name; the
// files on disk carry the date (see DailyWriter).
type Options struct {
	LogPath       string
	Limits        Limits
	Level         string
	JSON          bool
	Version       string
	OS            string
	Arch          string
	Console       bool
	ConsoleWriter io.Writer
	SingleCheck   bool   // `once`: no live status line
	Lang          string // resolved terminal language ("en" or "tr"); empty defaults to "en"
}

// LogLevel represents the verbosity of logging.
type LogLevel int

const (
	LevelDebug LogLevel = iota
	LevelInfo
	LevelWarn
	LevelError
)

func (l LogLevel) String() string {
	switch l {
	case LevelDebug:
		return "debug"
	case LevelInfo:
		return "info"
	case LevelWarn:
		return "warn"
	case LevelError:
		return "error"
	default:
		return "info"
	}
}

func ParseLevel(s string) (LogLevel, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return LevelDebug, nil
	case "info":
		return LevelInfo, nil
	case "warn":
		return LevelWarn, nil
	case "error":
		return LevelError, nil
	default:
		return LevelInfo, fmt.Errorf("unknown log level %q", s)
	}
}

func slogLevel(l LogLevel) slog.Level {
	switch l {
	case LevelDebug:
		return slog.LevelDebug
	case LevelWarn:
		return slog.LevelWarn
	case LevelError:
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// New creates a new application logger. Returns the logger and a closer.
func New(opts Options) (*slog.Logger, io.Closer, error) {
	if opts.LogPath == "" {
		return nil, nil, fmt.Errorf("empty log path")
	}
	level, err := ParseLevel(opts.Level)
	if err != nil {
		return nil, nil, err
	}
	main, err := NewDailyWriter(opts.LogPath, StreamMain, opts.Limits)
	if err != nil {
		return nil, nil, err
	}
	files := closers{main}
	handlers := []slog.Handler{newHandler(main, slogLevel(level), opts.JSON)}
	if level == LevelDebug {
		handlers[0] = newDetailHandler(main, opts.JSON)
	}

	// The detailed file records every check. At log_level debug the main file
	// already does, so a second copy would only waste space.
	if level != LevelDebug {
		detail, err := NewDailyWriter(opts.LogPath, StreamDetail, opts.Limits)
		if err != nil {
			main.Close()
			return nil, nil, err
		}
		files = append(files, detail)
		handlers = append(handlers, newDetailHandler(detail, opts.JSON))
	}

	if opts.Console {
		out := opts.ConsoleWriter
		if out == nil {
			out = os.Stderr
		}
		if opts.JSON && !isTerminal(out) {
			// A log collector reads the output: keep it machine readable.
			handlers = append(handlers, newHandler(out, slogLevel(level), true))
		} else {
			console := NewConsoleHandlerWithOptions(ConsoleOptions{
				Out:    out,
				Level:  slogLevel(level),
				Single: opts.SingleCheck,
				Lang:   opts.Lang,
			})
			handlers = append(handlers, console)
			files = append(files, console)
		}
	}

	logger := slog.New(slog.NewMultiHandler(handlers...)).With(
		slog.String("version", opts.Version),
		slog.String("os", opts.OS),
		slog.String("arch", opts.Arch),
	)
	return logger, files, nil
}

// newHandler writes short records: no source and no incident id.
func newHandler(out io.Writer, level slog.Level, json bool) slog.Handler {
	return fileHandler(out, json, &slog.HandlerOptions{Level: level, ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
		if len(groups) == 0 && a.Key == incidentKey {
			return slog.Attr{}
		}
		return formatTime(groups, a)
	}})
}

// newDetailHandler writes everything, with the place in the source code.
func newDetailHandler(out io.Writer, json bool) slog.Handler {
	return fileHandler(out, json, &slog.HandlerOptions{Level: LevelDetail, AddSource: true, ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
		if len(groups) == 0 {
			switch v := a.Value.Any().(type) {
			case slog.Level:
				if a.Key == slog.LevelKey && v < slog.LevelDebug {
					return slog.String(slog.LevelKey, slog.LevelDebug.String())
				}
			case *slog.Source:
				if text := shortSource(v); text != "" {
					return slog.String(slog.SourceKey, text)
				}
				return slog.Attr{}
			}
		}
		return formatTime(groups, a)
	}})
}

func formatTime(groups []string, a slog.Attr) slog.Attr {
	if len(groups) == 0 && a.Key == slog.TimeKey {
		a.Value = slog.StringValue(a.Value.Time().Format("2006-01-02T15:04:05Z07:00"))
	}
	return a
}

func fileHandler(out io.Writer, json bool, opts *slog.HandlerOptions) slog.Handler {
	if json {
		return slog.NewJSONHandler(out, opts)
	}
	return slog.NewTextHandler(out, opts)
}

// closers closes the log files and the console as one.
type closers []io.Closer

func (c closers) Close() error {
	var errs []error
	for _, f := range c {
		errs = append(errs, f.Close())
	}
	return errors.Join(errs...)
}

// Discard returns a logger that writes nowhere (useful for tests).
func Discard() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }
