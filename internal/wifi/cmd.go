package wifi

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

// runCmdTimeout runs a command with a bounded deadline and LC_ALL=C so parser
// output is deterministic. On Linux this is also used to avoid locale-specific
// nmcli and iw messages.
func runCmdTimeout(ctx context.Context, timeout time.Duration, name string, args ...string) (string, error) {
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return string(out), context.DeadlineExceeded
	}
	return string(out), err
}

func runCmd(ctx context.Context, name string, args ...string) (string, error) {
	return runCmdTimeout(ctx, 20*time.Second, name, args...)
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func tailLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) == 0 {
		return ""
	}
	return lines[len(lines)-1]
}

// terseValue unescapes one value printed by nmcli -t or -g ("a\\:b" is "a:b").
func terseValue(s string) string { return strings.Join(splitTerse(strings.TrimSpace(s)), ":") }

// splitTerse splits nmcli terse output on unescaped colons.
func splitTerse(line string) []string {
	var fields []string
	var b strings.Builder
	escaped := false
	for _, r := range line {
		if escaped {
			b.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' {
			escaped = true
			continue
		}
		if r == ':' {
			fields = append(fields, b.String())
			b.Reset()
			continue
		}
		b.WriteRune(r)
	}
	fields = append(fields, b.String())
	return fields
}
