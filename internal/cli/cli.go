// Package cli implements the `wifisentinel` command-line interface.
package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Mefamex/wifisentinel/internal/buildinfo"
	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/i18n"
)

// Exit codes.
const (
	ExitOK             = 0
	ExitError          = 1
	ExitUsage          = 2
	ExitNoConnection   = 3
	ExitAlreadyRunning = 4
	ExitPermission     = 5
	ExitNotRunning     = 6 // `stop` found nothing to stop
)

// App carries CLI I/O and resolved language.
type App struct {
	In     io.Reader
	Out    io.Writer
	ErrOut io.Writer
	Args   []string
	Lang   string
}

func (a *App) setLang(configured string) {
	a.Lang = i18n.Resolve(configured)
}

func (a *App) cat() *i18n.Catalog {
	if a.Lang != "" {
		return i18n.For(a.Lang)
	}
	return i18n.For(i18n.Resolve(""))
}

func (a *App) t(key string, args ...any) string {
	return a.cat().T(key, args...)
}

// Main runs the CLI and returns a process exit code.
func Main(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if stdout == nil {
		stdout = os.Stdout
	}
	if stderr == nil {
		stderr = os.Stderr
	}
	app := &App{In: os.Stdin, Out: stdout, ErrOut: stderr, Args: args}

	pause := len(args) == 0
	code := app.dispatch(ctx, args)
	if pause {
		pauseBeforeClose(app.cat())
	}
	return code
}

func (a *App) dispatch(ctx context.Context, args []string) int {
	if a.Lang == "" {
		if cfg, _, err := config.Load(); err == nil {
			a.setLang(cfg.Language)
		} else {
			a.setLang("")
		}
	}

	// Global alias normalization (hidden back-compat).
	if len(args) > 0 {
		switch args[0] {
		case "--help", "-h":
			args = append([]string{"help"}, args[1:]...)
		case "--version", "-v":
			args = append([]string{"version"}, args[1:]...)
		case "--daemon":
			args = append([]string{"run"}, args[1:]...)
		case "--once":
			args = append([]string{"once"}, args[1:]...)
		case "--probe":
			args = append([]string{"probe"}, args[1:]...)
		case "--current":
			args = append([]string{"current"}, args[1:]...)
		}
	}

	if len(args) == 0 {
		return a.cmdShortSummary(ctx)
	}

	name := args[0]
	rest := args[1:]
	if name == "daemon" {
		name = "run"
	}
	if _, known := argSpecs[name]; known {
		if wantsHelp(name, rest) {
			if name == "help" {
				return a.cmdHelp("")
			}
			return a.cmdHelp(name)
		}
		if err := checkArgs(a.cat(), name, rest); err != nil {
			return a.usageError("%v", err)
		}
	}

	switch name {
	case "help":
		topic := ""
		if len(rest) > 0 {
			topic = rest[0]
		}
		return a.cmdHelp(topic)
	case "version":
		return a.cmdVersion(rest)
	case "paths":
		return a.cmdPaths(rest)
	case "status":
		return a.cmdStatus(ctx, rest)
	case "current":
		return a.cmdCurrent(ctx, rest)
	case "run":
		return a.cmdRun(ctx, rest, false)
	case "once":
		return a.cmdRun(ctx, rest, true)
	case "stop":
		return a.cmdStop(ctx)
	case "probe":
		return a.cmdProbe(ctx, rest)
	case "reconnect":
		return a.cmdReconnect(ctx, rest)
	case "priority":
		return a.cmdPriority(ctx, rest)
	case "settings":
		return a.cmdSettings(ctx, rest)
	case "logs":
		if len(rest) > 0 && (rest[0] == "export" || rest[0] == "--export") {
			return a.cmdLogsExport(rest[1:])
		}
		return a.cmdLogs(rest)
	case "open":
		return a.cmdOpen(rest)
	case "doctor":
		return a.cmdDoctor(ctx, rest)
	case "self-test":
		return a.cmdSelfTest(rest)
	case "update":
		return a.cmdUpdate(ctx, rest)
	default:
		if i := strings.IndexByte(name, '='); i > 0 && !strings.HasPrefix(name, "-") {
			return a.failf(ExitUsage, "%s", a.t("cli.err.env_arg", name, strings.ToUpper(name[:i])))
		}
		return a.failf(ExitUsage, "%s", a.t("cli.err.unknown_cmd", name))
	}
}

func (a *App) usageError(format string, args ...any) int {
	return a.failf(ExitUsage, format, args...)
}

func (a *App) failf(code int, format string, args ...any) int {
	msg := fmt.Sprintf(format, args...)
	fmt.Fprintln(a.ErrOut, a.t("common.error_fmt", msg))
	return code
}

func (a *App) printf(format string, args ...any) {
	fmt.Fprintf(a.ErrOut, format+"\n", args...) // human messages go to stderr
}

func (a *App) emitf(format string, args ...any) {
	fmt.Fprintf(a.Out, format+"\n", args...) // data/machine output goes to stdout
}

func (a *App) emitJSON(v any) int {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return a.failf(ExitError, "%s", a.t("cli.err.marshal_json", err))
	}
	fmt.Fprintln(a.Out, string(data))
	return ExitOK
}

func version() string { return buildinfo.Version }
