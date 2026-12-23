package wifi

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Command describes one finished external command for the log. Args hold
// placeholders such as <ssid> instead of names; the names are kept apart, so
// the log can escape them and an export can mask them.
type Command struct {
	Name   string
	Args   string
	Names  []Name
	Start  time.Time
	Took   time.Duration
	Exit   int    // -1 = not started or killed
	Error  string // "" = success; one bounded line
	Caller uintptr
}

// Name is a value taken out of a command line.
type Name struct {
	Key   string // ssid, profile or device
	Value string
}

type commandLogKey struct{}

// WithCommandLog makes every external command run with ctx report to fn. fn can
// be called from several goroutines.
func WithCommandLog(ctx context.Context, fn func(Command)) context.Context {
	return context.WithValue(ctx, commandLogKey{}, fn)
}

// arg is a command argument that must not be written into a log as it is.
// Plain strings are only for fixed words and numbers; cmdlog_test.go
// refuses anything else.
type arg struct {
	value string
	shown string
	name  Name
}

func hide(key, prefix, value string) arg {
	return arg{value: prefix + value, shown: prefix + "<" + key + ">", name: Name{key, value}}
}

// ofSSID, ofProfile and ofDevice wrap a name; prefix is for `name=value` forms.
func ofSSID(prefix, ssid string) arg    { return hide("ssid", prefix, ssid) }
func ofProfile(prefix, name string) arg { return hide("profile", prefix, name) }
func ofDevice(prefix, dev string) arg   { return hide("device", prefix, dev) }

// ofScript is a script that contains a device name.
func ofScript(shown, script, device string) arg {
	return arg{value: script, shown: shown, name: Name{"device", device}}
}

// commandValues returns the arguments for the operating system.
func commandValues(args []any) []string {
	out := make([]string, 0, len(args))
	for _, a := range args {
		if hidden, ok := a.(arg); ok {
			out = append(out, hidden.value)
		} else {
			out = append(out, fmt.Sprint(a))
		}
	}
	return out
}

// secretWords mark the next argument, or the text after "=", as a secret. No
// command line carries one today; this keeps a later one out of the log.
var secretWords = []string{"password", "passwd", "passphrase", "psk", "key", "keymaterial", "secret", "token", "pin"}

func isSecretWord(s string) bool {
	s = strings.ToLower(strings.TrimLeft(s, "-/"))
	if i := strings.LastIndexByte(s, '.'); i >= 0 { // 802-11-wireless-security.psk
		s = s[i+1:]
	}
	return slices.Contains(secretWords, s) || strings.HasPrefix(s, "wep-key") // wep-key0
}

// describe renders the arguments for the log. secrets are the raw values that
// must not appear in the error text either.
func describe(args []any) (shown string, names []Name, secrets []string) {
	parts := make([]string, 0, len(args))
	seen := map[Name]bool{}
	hideNext := false
	for _, a := range args {
		if hidden, ok := a.(arg); ok {
			parts = append(parts, hidden.shown)
			if hidden.name.Value != "" && !seen[hidden.name] {
				seen[hidden.name] = true
				names = append(names, hidden.name)
			}
			hideNext = false
			continue
		}
		text := fmt.Sprint(a)
		word, value, assigned := strings.Cut(text, "=")
		switch {
		case hideNext:
			parts, secrets, hideNext = append(parts, "***"), append(secrets, text), false
		case assigned && isSecretWord(word):
			parts, secrets = append(parts, word+"=***"), append(secrets, value)
		default:
			hideNext = isSecretWord(text)
			parts = append(parts, text)
		}
	}
	// Longest first: one name can be a part of another one.
	slices.SortStableFunc(names, func(a, b Name) int { return len(b.Value) - len(a.Value) })
	return strings.Join(parts, " "), names, secrets
}

// maxCommandError bounds the error text of one command.
const maxCommandError = 200

// commandError returns one safe line about a failed command. The output is used
// only when the program itself ended with an error: a killed one can leave a
// half-written list of network names.
func commandError(err error, output string, names []Name, secrets []string) string {
	var exit *exec.ExitError
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.As(err, &exit) && exit.ExitCode() >= 0:
		text := tailLine(output)
		if text == "" {
			return exit.Error()
		}
		for _, s := range secrets {
			if s != "" {
				text = strings.ReplaceAll(text, s, "***")
			}
		}
		for _, n := range names {
			text = strings.ReplaceAll(text, n.Value, "<"+n.Key+">")
		}
		text = strings.Map(func(r rune) rune {
			if !unicode.IsPrint(r) {
				return -1
			}
			return r
		}, text)
		if runes := []rune(text); len(runes) > maxCommandError {
			text = string(runes[:maxCommandError]) + "..."
		}
		return text
	default: // not found, not permitted, killed
		return err.Error()
	}
}

func reportCommand(ctx context.Context, start time.Time, name string, args []any, output string, err error) {
	if ctx.Value(commandLogKey{}) == nil {
		return
	}
	shown, names, secrets := describe(args)
	c := Command{Name: name, Args: shown, Names: names, Start: start, Took: time.Since(start), Caller: adapterCaller()}
	c.Error = commandError(err, output, names, secrets)
	if err != nil {
		c.Exit = -1
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			c.Exit = exit.ExitCode()
		}
	}
	ReportCommand(ctx, c)
}

// ReportCommand hands c to the function set by WithCommandLog, if there is one.
func ReportCommand(ctx context.Context, c Command) {
	if fn, ok := ctx.Value(commandLogKey{}).(func(Command)); ok {
		fn(c)
	}
}

// adapterCaller finds the adapter function behind runCmd and runCmdTimeout.
func adapterCaller() uintptr {
	var pcs [8]uintptr
	n := runtime.Callers(3, pcs[:]) // skip Callers, adapterCaller, reportCommand
	for _, pc := range pcs[:n] {
		frame, _ := runtime.CallersFrames([]uintptr{pc}).Next()
		if !strings.HasSuffix(frame.Function, ".runCmd") && !strings.HasSuffix(frame.Function, ".runCmdTimeout") {
			return pc
		}
	}
	return 0
}
