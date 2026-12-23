package open

import (
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func expectedBinary() string {
	switch runtime.GOOS {
	case "windows":
		return "explorer.exe"
	case "darwin":
		return "open"
	default:
		return "xdg-open"
	}
}

func TestOpenValidPathUsesPlatformCommand(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "my config.yaml")

	var gotName string
	var gotArgs []string
	orig := startCommand
	startCommand = func(name string, args ...string) error {
		gotName = name
		gotArgs = append([]string(nil), args...)
		return nil
	}
	t.Cleanup(func() { startCommand = orig })

	if err := Open(target); err != nil {
		t.Fatalf("Open(%q) = %v, want nil", target, err)
	}
	if gotName != expectedBinary() {
		t.Fatalf("binary = %q, want %q", gotName, expectedBinary())
	}
	if len(gotArgs) != 1 || gotArgs[0] != target {
		t.Fatalf("args = %q, want [%q]", gotArgs, target)
	}
}

func TestOpenPropagatesLauncherError(t *testing.T) {
	wantErr := errors.New("launcher failed")
	orig := startCommand
	startCommand = func(name string, args ...string) error {
		return wantErr
	}
	t.Cleanup(func() { startCommand = orig })

	if err := Open(t.TempDir()); !errors.Is(err, wantErr) {
		t.Fatalf("Open err = %v, want %v", err, wantErr)
	}
}

func TestOpenRejectsInvalidPathsWithoutSpawning(t *testing.T) {
	called := false
	orig := startCommand
	startCommand = func(name string, args ...string) error {
		called = true
		return nil
	}
	t.Cleanup(func() { startCommand = orig })

	cases := []struct {
		name string
		path string
	}{
		{"empty", ""},
		{"spaces only", "   \t  "},
		{"nul byte", "foo\x00bar"},
		{"newline", "foo\nbar"},
		{"carriage return", "foo\rbar"},
		{"del char", "foo\x7fbar"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			called = false
			err := Open(tc.path)
			if !errors.Is(err, ErrInvalidPath) {
				t.Fatalf("Open(%q) err = %v, want ErrInvalidPath", tc.path, err)
			}
			if called {
				t.Fatalf("startCommand was called for invalid path %q", tc.path)
			}
		})
	}
}

func TestCommandForPathNeutralizesFlagLikeTargets(t *testing.T) {
	if runtime.GOOS == "windows" {
		name, args, err := commandForPath("/select,test")
		if err != nil {
			t.Fatalf("commandForPath err = %v", err)
		}
		if name != "explorer.exe" || len(args) != 1 || strings.HasPrefix(args[0], "/") {
			t.Fatalf("unexpected command (%q, %q)", name, args)
		}
		return
	}

	name, args, err := commandForPath("-a")
	if err != nil {
		t.Fatalf("commandForPath err = %v", err)
	}
	if name != expectedBinary() || len(args) != 1 || args[0] != "./-a" {
		t.Fatalf("unexpected command (%q, %q)", name, args)
	}
}
