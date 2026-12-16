package logx

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Network names must not survive an export, whatever way they were logged.
func TestRedactorHidesSSIDInEveryLogForm(t *testing.T) {
	names := []string{"MyHomeNet", "My Home Net", `Say"Hi"Net`, `Back\slash`}
	pseudonym := regexp.MustCompile(`ssid_[0-9a-f]{4}`)
	for _, name := range names {
		for _, json := range []bool{false, true} {
			forms := map[string]func(*slog.Logger){
				"network attr":     func(l *slog.Logger) { l.Info("m", "network", SafeSSID(name)) },
				"ssid_safe":        func(l *slog.Logger) { l.Info("m", "ssid_safe", SafeSSID(name)) },
				"previous_network": func(l *slog.Logger) { l.Info("m", "previous_network", SafeSSID(name)) },
				"plain ssid":       func(l *slog.Logger) { l.Info("m", "ssid", name) },
				"connect err":      func(l *slog.Logger) { l.Warn("m", "err", fmt.Errorf("connect to %q: timed out", name)) },
				"nmcli err": func(l *slog.Logger) {
					l.Warn("m", "err", errors.New("Error: No network with SSID 'MyHomeNet' found."))
				},
			}
			for form, emit := range forms {
				for _, level := range []string{LevelStandard, LevelStrict} {
					var buf bytes.Buffer
					var h slog.Handler = slog.NewTextHandler(&buf, nil)
					if json {
						h = slog.NewJSONHandler(&buf, nil)
					}
					emit(slog.New(h))
					got := NewRedactor(level, []byte("salt")).Line(buf.String())
					for _, part := range []string{"Home", "Hi", "Say", "Back", "slash"} {
						if strings.Contains(got, part) {
							t.Errorf("%s json=%v %s %q leaked %q: %s", form, json, level, name, part, got)
						}
					}
					if level == LevelStandard && !pseudonym.MatchString(got) {
						t.Errorf("%s json=%v %q: no pseudonym in %s", form, json, name, got)
					}
				}
			}
		}
	}
}

func TestRedactorKeepsOnePseudonymPerNetwork(t *testing.T) {
	var buf bytes.Buffer
	l := slog.New(slog.NewTextHandler(&buf, nil))
	l.Info("m", "network", SafeSSID("MyHomeNet"))
	l.Warn("m", "err", fmt.Errorf("connect to %q: boom", "MyHomeNet"))
	l.Info("m", "ssid", "MyHomeNet")
	got := regexp.MustCompile(`ssid_[0-9a-f]{4}`).FindAllString(NewRedactor(LevelStandard, []byte("s")).Line(buf.String()), -1)
	if len(got) != 3 || got[0] != got[1] || got[1] != got[2] {
		t.Fatalf("pseudonyms = %v, want three equal ones", got)
	}
}

func TestExportHidesHomeInFileList(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	logPath := filepath.Join(home, "wifisentinel.log")
	if err := os.WriteFile(logPath, []byte("level=INFO msg=ok\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "bundle.log")
	if _, err := Export(ExportOptions{LogPath: logPath, OutputPath: out, Yes: true, Out: &bytes.Buffer{}}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), home) {
		t.Fatalf("bundle contains the home path: %s", data)
	}
}
