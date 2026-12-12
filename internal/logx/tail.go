package logx

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// Tail returns the last n lines of one stream, reading back across days.
// The error is os.ErrNotExist when nothing has been logged yet.
func Tail(base string, stream Stream, n int) ([]string, error) {
	if n <= 0 {
		n = 50
	}
	files, err := ListFiles(base)
	if err != nil {
		return nil, err
	}
	files = streamFiles(files, stream)
	if len(files) == 0 {
		return nil, fmt.Errorf("%s: %w", base, os.ErrNotExist)
	}
	var lines []string
	for i := len(files) - 1; i >= 0 && len(lines) < n; i-- {
		part, err := readLines(files[i].Path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("read log: %w", err)
		}
		lines = append(part, lines...)
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines, nil
}

// TailHumanBytes formats a byte count.
func TailHumanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

// TailStripANSI removes ANSI escape sequences from a line.
func TailStripANSI(s string) string {
	if !strings.Contains(s, "\x1b") {
		return s
	}
	var b strings.Builder
	esc := false
	for _, r := range s {
		if esc {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				esc = false
			}
			continue
		}
		if r == 0x1b {
			esc = true
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// TailFormatLogLine formats a log line with timestamp and level.
func TailFormatLogLine(level LogLevel, timestamp time.Time, message string) string {
	levelStr := level.String()
	if levelStr == "" {
		levelStr = "info"
	}
	return fmt.Sprintf("[%s] [%s] %s", timestamp.Format("2006-01-02T15:04:05"), levelStr, message)
}
