package logx

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ErrCancelled means the user rejected the export preview.
var ErrCancelled = errors.New("export cancelled")

// ExportOptions controls support bundle creation.
type ExportOptions struct {
	LogPath     string
	Level       string
	OutputPath  string
	Yes         bool
	Out         io.Writer
	In          io.Reader
	Version     string
	OS          string
	Arch        string
	MaxBytes    int64
	MaxFiles    int
	MaxPreview  int
	MaxRotated  int
	CreatedAt   time.Time
	Rotator     *RotatingWriter
	ShowDetails bool // Show detailed line counts and stats
}

// Export redacts logs and writes a support bundle. Without Yes it prints a
// preview and asks for confirmation first.
func Export(opts ExportOptions) (string, error) {
	if opts.Out == nil {
		opts.Out = os.Stdout
	}
	if opts.MaxPreview <= 0 {
		opts.MaxPreview = 50
	}
	if opts.MaxRotated <= 0 {
		opts.MaxRotated = 5
	}
	if opts.CreatedAt.IsZero() {
		opts.CreatedAt = time.Now()
	}

	salt, err := NewSalt()
	if err != nil {
		return "", fmt.Errorf("generate export salt: %w", err)
	}
	redactor := NewRedactor(opts.Level, salt, opts.Rotator)
	level := redactor.Level

	files := SupportLogFiles(opts.LogPath, opts.MaxRotated)
	if len(files) == 0 {
		return "", fmt.Errorf("no log files found at %s", opts.LogPath)
	}

	type fileInfo struct {
		path     string
		lines    int
		redacted int
	}

	var fileDetails []fileInfo
	totalLines := 0
	totalRedacted := 0

	for _, path := range files {
		lines, err := readLines(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return "", fmt.Errorf("read %s: %w", path, err)
		}
		if len(lines) == 0 {
			continue
		}

		redactedCount := 0
		redactedLines := make([]string, 0, len(lines))
		for _, line := range lines {
			redacted := redactor.Line(line)
			redactedLines = append(redactedLines, redacted)
			// Count redacted occurrences (simple heuristic: line changed)
			if redacted != line {
				redactedCount++
			}
		}

		fileDetails = append(fileDetails, fileInfo{
			path:     path,
			lines:    len(lines),
			redacted: redactedCount,
		})
		totalLines += len(lines)
		totalRedacted += redactedCount
	}

	if len(fileDetails) == 0 {
		return "", fmt.Errorf("no log lines found in %s", opts.LogPath)
	}

	header := []string{
		"# WiFi Sentinel support bundle",
		"# created: " + opts.CreatedAt.Format(time.RFC3339),
		"# redaction: " + level,
		"# " + Summary(level),
		"# version: " + opts.Version,
		"# platform: " + opts.OS + "/" + opts.Arch,
		"# The per-export salt was random and is not stored; pseudonyms cannot be reversed.",
		"",
	}

	// Build the content lines
	var body []string
	body = append(body, "# --- Summary ---")
	body = append(body, fmt.Sprintf("Total lines: %d", totalLines))
	body = append(body, fmt.Sprintf("Redacted lines: %d", totalRedacted))
	body = append(body, "")
	for _, fd := range fileDetails {
		body = append(body, fmt.Sprintf("File: %s (%d lines, %d redacted)", redactor.Line(fd.path), fd.lines, fd.redacted))
	}
	body = append(body, "")

	// Add the actual log lines
	for _, fd := range fileDetails {
		body = append(body, "")
		body = append(body, "# --- "+filepath.Base(fd.path)+" ---")
		for _, line := range redactedLinesForFile(fd.path, redactor, fd.lines) {
			body = append(body, line)
		}
	}

	content := strings.Join(append(header, body...), "\n") + "\n"

	outPath := opts.OutputPath
	if outPath == "" {
		timestamp := opts.CreatedAt.Format("20060102-150405")
		outPath = filepath.Join(".", fmt.Sprintf("wifisentinel-support-%s.log", timestamp))
	}

	fmt.Fprintf(opts.Out, "Support bundle preview\n")
	fmt.Fprintf(opts.Out, "  source      : %s\n", opts.LogPath)
	fmt.Fprintf(opts.Out, "  destination : %s\n", outPath)
	fmt.Fprintf(opts.Out, "  redaction   : %s\n", Summary(level))
	fmt.Fprintf(opts.Out, "  total lines : %d\n", totalLines)
	fmt.Fprintf(opts.Out, "  redacted    : %d\n\n", totalRedacted)

	// Print preview
	preview := contentLines(content)
	if len(preview) > opts.MaxPreview {
		fmt.Fprintf(opts.Out, "Showing first %d of %d lines...\n", opts.MaxPreview, len(preview))
		preview = preview[:opts.MaxPreview]
	}
	for _, line := range preview {
		fmt.Fprintln(opts.Out, line)
	}
	if len(preview) < totalLines {
		fmt.Fprintf(opts.Out, "... (%d more lines)\n", totalLines-len(preview))
	}

	if !opts.Yes {
		if opts.In == nil {
			return "", fmt.Errorf("confirmation required: pass --yes to write the bundle")
		}
		fmt.Fprintf(opts.Out, "\nWrite this redacted bundle? [y/N] ")
		reader := bufio.NewReader(opts.In)
		answer, _ := reader.ReadString('\n')
		answer = strings.TrimSpace(strings.ToLower(answer))
		if answer != "y" && answer != "yes" {
			return "", ErrCancelled
		}
	}

	if err := os.MkdirAll(filepath.Dir(outPath), 0o700); err != nil {
		return "", err
	}
	f, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", fmt.Errorf("create support bundle: %w", err)
	}
	if _, err := io.WriteString(f, content); err != nil {
		f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	fmt.Fprintf(opts.Out, "\nWrote %s (%s)\n", outPath, HumanBytes(int64(len(content))))
	return outPath, nil
}

// redactedLinesForFile reads a file and returns redacted lines.
func redactedLinesForFile(path string, redactor *Redactor, maxLines int) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	var lines []string
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)
	count := 0
	for scanner.Scan() {
		if count >= maxLines {
			break
		}
		lines = append(lines, redactor.Line(scanner.Text()))
		count++
	}
	if err := scanner.Err(); err != nil {
		return nil
	}
	return lines
}

// ReadLastLines returns the last n lines of the current log file.
func (r *Redactor) ReadLastLines(n int) ([]string, error) {
	if n <= 0 {
		n = 50
	}
	f, err := os.Open(r.Rotator.Path())
	if err != nil {
		return nil, err
	}
	defer f.Close()

	ring := make([]string, 0, n)
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		if len(ring) == n {
			copy(ring, ring[1:])
			ring[n-1] = scanner.Text()
		} else {
			ring = append(ring, scanner.Text())
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read log: %w", err)
	}
	return ring, nil
}

// SupportLogFiles returns the current log file followed by its rotated siblings.
func SupportLogFiles(path string, maxFiles int) []string {
	files := []string{path}
	for i := 1; i <= maxFiles; i++ {
		files = append(files, fmt.Sprintf("%s.%d", path, i))
	}
	return files
}

// Summary renders a short description of the redaction level.
func Summary(level string) string {
	if strings.EqualFold(level, LevelStrict) {
		return "strict: all network names, interface names and local paths are masked"
	}
	return "standard: SSIDs pseudonymized with a per-export salt, MAC/IP/host/user masked"
}

// contentLines splits content into lines.
func contentLines(content string) []string {
	return strings.Split(strings.TrimRight(content, "\n"), "\n")
}

// readLines reads all lines from a file.
func readLines(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var lines []string
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return lines, nil
}

// HumanBytes formats a byte count.
func HumanBytes(n int64) string {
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
