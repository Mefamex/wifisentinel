package logx

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func names(t *testing.T, base string) []string {
	t.Helper()
	files, err := ListFiles(base)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, f := range files {
		out = append(out, filepath.Base(f.Path))
	}
	return out
}

func TestDailyWriterSplitsByDayAndSize(t *testing.T) {
	base := filepath.Join(t.TempDir(), "ws.log")
	now := time.Date(2026, 12, 12, 23, 59, 0, 0, time.Local)
	clock := func() time.Time { return now }
	w, err := newDailyWriter(base, StreamMain, Limits{FileBytes: 10}, clock)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprint(w, "12345678\n")
	fmt.Fprint(w, "second\n") // too large for part 1
	now = now.Add(2 * time.Minute)
	fmt.Fprint(w, "next day\n")
	w.Close()
	want := []string{"ws-2026-12-12.log", "ws-2026-12-12.2.log", "ws-2026-12-13.log"}
	if got := names(t, base); !slices.Equal(got, want) {
		t.Fatalf("files = %v, want %v", got, want)
	}
	lines, err := Tail(base, StreamMain, 2)
	if err != nil || !slices.Equal(lines, []string{"second", "next day"}) {
		t.Fatalf("Tail across days = %v, %v", lines, err)
	}
	// A restart continues the same file.
	w, err = newDailyWriter(base, StreamMain, Limits{FileBytes: 100}, clock)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if filepath.Base(w.Path()) != "ws-2026-12-13.log" {
		t.Fatalf("restart opened %s", w.Path())
	}
}

func TestPruneKeepsLimitsAndForeignFiles(t *testing.T) {
	setup := func() (string, string) {
		dir := t.TempDir()
		for _, name := range []string{
			"ws.log.1", "ws.log", "ws-2026-12-10.log", "ws-debug-2026-12-10.log", "ws-2026-12-11.log",
			"ws-debug-2026-12-12.log", "ws-2026-12-12.log", "ws-notes.log", "ws-2026-12-10.txt", "other.log",
		} {
			if err := os.WriteFile(filepath.Join(dir, name), bytes.Repeat([]byte("x"), 100), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return dir, filepath.Join(dir, "ws.log")
	}
	check := func(limits Limits, want []string) {
		t.Helper()
		dir, base := setup()
		prune(base, limits)
		if got := names(t, base); !slices.Equal(got, want) {
			t.Errorf("limits %+v left %v, want %v", limits, got, want)
		}
		for _, foreign := range []string{"ws-notes.log", "ws-2026-12-10.txt", "other.log"} {
			if _, err := os.Stat(filepath.Join(dir, foreign)); err != nil {
				t.Errorf("foreign file removed: %s", foreign)
			}
		}
	}
	newest := []string{"ws-debug-2026-12-12.log", "ws-2026-12-12.log"}
	check(Limits{Files: 3, TotalBytes: 1 << 20}, append([]string{"ws-2026-12-11.log"}, newest...))
	check(Limits{Files: 100, TotalBytes: 450}, []string{"ws-2026-12-10.log", "ws-2026-12-11.log", newest[0], newest[1]})
	check(Limits{Files: 1, TotalBytes: 1}, newest) // never the files in use
}

func TestLoggerWritesShortAndDetailedFile(t *testing.T) {
	base := filepath.Join(t.TempDir(), "ws.log")
	logger, closer, err := New(Options{LogPath: base, Level: "info"})
	if err != nil {
		t.Fatal(err)
	}
	logger.Info("important")
	logger.Debug("every check")
	if err := closer.Close(); err != nil {
		t.Fatal(err)
	}
	main, _ := Tail(base, StreamMain, 10)
	detail, _ := Tail(base, StreamDetail, 10)
	if len(main) != 1 || !strings.Contains(main[0], "important") {
		t.Errorf("main = %v", main)
	}
	if len(detail) != 2 {
		t.Errorf("detail = %v, want both lines", detail)
	}
}
