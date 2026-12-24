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

	"github.com/Mefamex/wifisentinel/internal/i18n"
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
	MaxPreview  int
	CreatedAt   time.Time
	ShowDetails bool   // Show detailed line counts and stats
	Lang        string // resolved terminal language ("en" or "tr"); empty defaults to "en"
}

type exportFileInfo struct {
	path     string
	lines    int
	redacted int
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
	if opts.CreatedAt.IsZero() {
		opts.CreatedAt = time.Now()
	}

	salt, err := NewSalt()
	if err != nil {
		return "", fmt.Errorf("generate export salt: %w", err)
	}
	redactor := NewRedactor(opts.Level, salt)
	level := redactor.Level

	files := SupportLogFiles(opts.LogPath)
	if len(files) == 0 {
		return "", fmt.Errorf("no log files found at %s", opts.LogPath)
	}

	fileDetails, totalLines, totalRedacted, err := collectExportFiles(files, redactor)
	if err != nil {
		return "", err
	}
	if len(fileDetails) == 0 {
		return "", fmt.Errorf("no log lines found in %s", opts.LogPath)
	}

	content := buildExportContent(opts, level, fileDetails, totalLines, totalRedacted, redactor)

	outPath := opts.OutputPath
	if outPath == "" {
		timestamp := opts.CreatedAt.Format("20060102-150405")
		outPath = filepath.Join(".", fmt.Sprintf("wifisentinel-support-%s.log", timestamp))
	}

	cat := i18n.For(opts.Lang)
	printExportPreview(opts, cat, level, outPath, content, totalLines, totalRedacted)

	if err := confirmExport(opts, cat); err != nil {
		return "", err
	}
	if err := writeExportFile(outPath, content); err != nil {
		return "", err
	}
	fmt.Fprint(opts.Out, cat.T("logx.export.wrote", outPath, HumanBytes(int64(len(content)))))
	return outPath, nil
}

func collectExportFiles(files []string, redactor *Redactor) ([]exportFileInfo, int, int, error) {
	var fileDetails []exportFileInfo
	totalLines := 0
	totalRedacted := 0

	for _, path := range files {
		lines, err := readLines(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, 0, 0, fmt.Errorf("read %s: %w", path, err)
		}
		if len(lines) == 0 {
			continue
		}

		redactedCount := 0
		for _, line := range lines {
			// Count redacted occurrences (simple heuristic: line changed)
			if redactor.Line(line) != line {
				redactedCount++
			}
		}

		fileDetails = append(fileDetails, exportFileInfo{
			path:     path,
			lines:    len(lines),
			redacted: redactedCount,
		})
		totalLines += len(lines)
		totalRedacted += redactedCount
	}
	return fileDetails, totalLines, totalRedacted, nil
}

func buildExportContent(opts ExportOptions, level string, fileDetails []exportFileInfo, totalLines, totalRedacted int, redactor *Redactor) string {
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

	var body []string
	body = append(body, "# --- Summary ---")
	body = append(body, fmt.Sprintf("Total lines: %d", totalLines))
	body = append(body, fmt.Sprintf("Redacted lines: %d", totalRedacted))
	body = append(body, "")
	for _, fd := range fileDetails {
		body = append(body, fmt.Sprintf("File: %s (%d lines, %d redacted)", redactor.Line(fd.path), fd.lines, fd.redacted))
	}
	body = append(body, "")

	for _, fd := range fileDetails {
		body = append(body, "")
		body = append(body, "# --- "+filepath.Base(fd.path)+" ---")
		body = append(body, redactedLinesForFile(fd.path, redactor, fd.lines)...)
	}

	return strings.Join(append(header, body...), "\n") + "\n"
}

func printExportPreview(opts ExportOptions, cat *i18n.Catalog, level, outPath, content string, totalLines, totalRedacted int) {
	fmt.Fprintln(opts.Out, cat.T("logx.export.preview_title"))
	fmt.Fprint(opts.Out, cat.T("logx.export.field_source", opts.LogPath))
	fmt.Fprint(opts.Out, cat.T("logx.export.field_dest", outPath))
	fmt.Fprint(opts.Out, cat.T("logx.export.field_redaction", SummaryForLang(level, cat.Lang())))
	fmt.Fprint(opts.Out, cat.T("logx.export.field_total_lines", totalLines))
	fmt.Fprint(opts.Out, cat.T("logx.export.field_redacted", totalRedacted))

	preview := contentLines(content)
	if len(preview) > opts.MaxPreview {
		fmt.Fprint(opts.Out, cat.T("logx.export.showing_first", opts.MaxPreview, len(preview)))
		preview = preview[:opts.MaxPreview]
	}
	for _, line := range preview {
		fmt.Fprintln(opts.Out, line)
	}
	if len(preview) < totalLines {
		fmt.Fprint(opts.Out, cat.T("logx.export.more_lines", totalLines-len(preview)))
	}
}

func confirmExport(opts ExportOptions, cat *i18n.Catalog) error {
	if opts.Yes {
		return nil
	}
	if opts.In == nil {
		return errors.New(cat.T("logx.export.confirm_required"))
	}
	fmt.Fprint(opts.Out, cat.T("logx.export.confirm_prompt"))
	reader := bufio.NewReader(opts.In)
	answer, _ := reader.ReadString('\n')
	answer = strings.TrimSpace(strings.ToLower(answer))
	if !isExportConfirmed(answer, cat.Lang()) {
		return ErrCancelled
	}
	return nil
}

func isExportConfirmed(answer, lang string) bool {
	if answer == "y" || answer == "yes" {
		return true
	}
	if lang == i18n.LangTR && (answer == "e" || answer == "evet") {
		return true
	}
	return false
}

func writeExportFile(outPath, content string) error {
	if err := os.MkdirAll(filepath.Dir(outPath), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("create support bundle: %w", err)
	}
	if _, err := io.WriteString(f, content); err != nil {
		f.Close()
		return err
	}
	return f.Close()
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

// Newest files per stream that go into a support bundle: enough to see a
// problem, small enough to share.
const (
	bundleMainFiles   = 7
	bundleDetailFiles = 2
)

// SupportLogFiles returns the files for a support bundle, oldest first.
func SupportLogFiles(base string) []string {
	files, err := ListFiles(base)
	if err != nil {
		return nil
	}
	var out []string
	for _, group := range []struct {
		stream Stream
		max    int
	}{{StreamMain, bundleMainFiles}, {StreamDetail, bundleDetailFiles}} {
		part := streamFiles(files, group.stream)
		if len(part) > group.max {
			part = part[len(part)-group.max:]
		}
		for _, f := range part {
			out = append(out, f.Path)
		}
	}
	return out
}

// Summary renders a short English description of the redaction level (used in
// exported support bundle file headers).
func Summary(level string) string {
	return SummaryForLang(level, i18n.LangEN)
}

// SummaryForLang renders a localized short description of the redaction level
// for terminal output.
func SummaryForLang(level, lang string) string {
	cat := i18n.For(lang)
	if strings.EqualFold(level, LevelStrict) {
		return cat.T("logx.export.summary_strict")
	}
	return cat.T("logx.export.summary_standard")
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
