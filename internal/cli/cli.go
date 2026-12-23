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
)

// Exit codes.
const (
	ExitOK             = 0
	ExitError          = 1
	ExitUsage          = 2
	ExitNoConnection   = 3
	ExitAlreadyRunning = 4
	ExitPermission     = 5
)

// App carries CLI I/O.
type App struct {
	In     io.Reader
	Out    io.Writer
	ErrOut io.Writer
	Args   []string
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
		pauseBeforeClose()
	}
	return code
}

func (a *App) dispatch(ctx context.Context, args []string) int {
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
		if err := checkArgs(name, rest); err != nil {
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
	case "update":
		return a.cmdUpdate(ctx, rest)
	default:
		if i := strings.IndexByte(name, '='); i > 0 && !strings.HasPrefix(name, "-") {
			return a.failf(ExitUsage, "unknown argument %q. This is an environment variable; use: WIFISENTINEL_%s=... wifisentinel run",
				name, strings.ToUpper(name[:i]))
		}
		return a.failf(ExitUsage, "unknown command %q. Run \"wifisentinel help\".", name)
	}
}

func (a *App) usageError(format string, args ...any) int {
	return a.failf(ExitUsage, format, args...)
}

func (a *App) failf(code int, format string, args ...any) int {
	fmt.Fprintf(a.ErrOut, "error: "+format+"\n", args...)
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
		return a.failf(ExitError, "marshal JSON: %v", err)
	}
	fmt.Fprintln(a.Out, string(data))
	return ExitOK
}

func version() string { return buildinfo.Version }
