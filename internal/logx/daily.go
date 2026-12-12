package logx

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Stream selects one of the two log files written per day.
type Stream string

const (
	// StreamMain is the short, readable log (log_level).
	StreamMain Stream = ""
	// StreamDetail is the detailed log with every single check.
	StreamDetail Stream = "debug"
)

// Limits bounds the disk space used by all log files together. The newest
// file of each stream is always kept.
type Limits struct {
	FileBytes  int64 // start a new part of the day above this size
	TotalBytes int64 // delete the oldest files above this size
	Files      int   // delete the oldest files above this count
}

func (l Limits) withDefaults() Limits {
	if l.FileBytes <= 0 {
		l.FileBytes = 2 * 1024 * 1024
	}
	if l.TotalBytes <= 0 {
		l.TotalBytes = 50 * 1024 * 1024
	}
	if l.Files <= 0 {
		l.Files = 60
	}
	return l
}

// LogFile is one file on disk that belongs to the log.
type LogFile struct {
	Path   string
	Stream Stream
	Day    string // YYYY-MM-DD; empty for files written by v0.2.0 and older
	Part   int
	Size   int64
}

// dayPath builds "<stem>[-debug]-YYYY-MM-DD[.N].log" from a "<stem>.log" base.
func dayPath(base string, stream Stream, day string, part int) string {
	name := strings.TrimSuffix(base, filepath.Ext(base))
	if stream != StreamMain {
		name += "-" + string(stream)
	}
	name += "-" + day
	if part > 1 {
		name += "." + strconv.Itoa(part)
	}
	return name + filepath.Ext(base)
}

// ListFiles returns every log file that belongs to base, oldest first. Only
// exact name matches count, so other files in the folder are never touched.
func ListFiles(base string) ([]LogFile, error) {
	dir, file := filepath.Split(base)
	if dir == "" {
		dir = "."
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	ext := filepath.Ext(file)
	stem := regexp.QuoteMeta(strings.TrimSuffix(file, ext))
	dated := regexp.MustCompile(`^` + stem + `(-debug)?-(\d{4}-\d{2}-\d{2})(?:\.(\d+))?` + regexp.QuoteMeta(ext) + `$`)
	legacy := regexp.MustCompile(`^` + regexp.QuoteMeta(file) + `(?:\.(\d+))?$`)

	var files []LogFile
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		f := LogFile{Path: filepath.Join(dir, entry.Name()), Part: 1}
		if m := dated.FindStringSubmatch(entry.Name()); m != nil {
			if m[1] != "" {
				f.Stream = StreamDetail
			}
			f.Day = m[2]
			if m[3] != "" {
				f.Part, _ = strconv.Atoi(m[3])
			}
		} else if m := legacy.FindStringSubmatch(entry.Name()); m != nil {
			// wifisentinel.log is newer than wifisentinel.log.1, and so on.
			f.Part = 0
			if m[1] != "" {
				n, _ := strconv.Atoi(m[1])
				f.Part = -n
			}
		} else {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue // removed meanwhile
		}
		f.Size = info.Size()
		files = append(files, f)
	}
	sort.Slice(files, func(i, j int) bool {
		a, b := files[i], files[j]
		if a.Day != b.Day {
			return a.Day < b.Day
		}
		if a.Stream != b.Stream {
			return a.Stream == StreamDetail // the detailed file goes first
		}
		return a.Part < b.Part
	})
	return files, nil
}

// streamFiles keeps only one stream of files.
func streamFiles(files []LogFile, stream Stream) []LogFile {
	var out []LogFile
	for _, f := range files {
		if f.Stream == stream {
			out = append(out, f)
		}
	}
	return out
}

// prune deletes the oldest files until both limits hold.
func prune(base string, limits Limits) {
	files, err := ListFiles(base)
	if err != nil {
		return
	}
	newest := map[Stream]string{}
	var total int64
	for _, f := range files {
		newest[f.Stream] = f.Path
		total += f.Size
	}
	count := len(files)
	for _, f := range files {
		if count <= limits.Files && total <= limits.TotalBytes {
			return
		}
		if newest[f.Stream] == f.Path {
			continue
		}
		if os.Remove(f.Path) == nil {
			count--
			total -= f.Size
		}
	}
}

// DailyWriter appends to one file per local day and splits a day into parts
// when a file grows too large.
type DailyWriter struct {
	mu     sync.Mutex
	base   string
	stream Stream
	limits Limits
	now    func() time.Time

	file   *os.File
	day    string
	part   int
	size   int64
	closed bool
}

// NewDailyWriter opens (or creates) today's file for appending.
func NewDailyWriter(base string, stream Stream, limits Limits) (*DailyWriter, error) {
	return newDailyWriter(base, stream, limits, time.Now)
}

func newDailyWriter(base string, stream Stream, limits Limits, now func() time.Time) (*DailyWriter, error) {
	if err := os.MkdirAll(filepath.Dir(base), 0o700); err != nil {
		return nil, fmt.Errorf("create log directory: %w", err)
	}
	w := &DailyWriter{base: base, stream: stream, limits: limits.withDefaults(), now: now}
	if err := w.openLocked(now().Format(time.DateOnly), w.lastPart(now().Format(time.DateOnly))); err != nil {
		return nil, err
	}
	return w, nil
}

// lastPart finds the part to continue after a restart.
func (w *DailyWriter) lastPart(day string) int {
	part := 1
	files, _ := ListFiles(w.base)
	for _, f := range files {
		if f.Stream == w.stream && f.Day == day && f.Part > part {
			part = f.Part
		}
	}
	return part
}

func (w *DailyWriter) openLocked(day string, part int) error {
	path := dayPath(w.base, w.stream, day, part)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open log file %s: %w", path, err)
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	if w.file != nil {
		_ = w.file.Close()
	}
	w.file, w.day, w.part, w.size = f, day, part, info.Size()
	prune(w.base, w.limits)
	return nil
}

// Write implements io.Writer.
func (w *DailyWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0, os.ErrClosed
	}

	// If the new file cannot be opened, keep writing to the old one.
	var openErr error
	if day := w.now().Format(time.DateOnly); day != w.day {
		openErr = w.openLocked(day, w.lastPart(day))
	}
	if openErr == nil && w.size > 0 && w.size+int64(len(p)) > w.limits.FileBytes {
		_ = w.openLocked(w.day, w.part+1)
	}
	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
}

// Close closes the current file.
func (w *DailyWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil
	}
	w.closed = true
	return w.file.Close()
}

// Path returns the file currently written to.
func (w *DailyWriter) Path() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return dayPath(w.base, w.stream, w.day, w.part)
}
