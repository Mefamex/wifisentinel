package contract

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestResolveAndEnsureDirs(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("USERPROFILE", tmp)
	t.Setenv("LOCALAPPDATA", tmp)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "state"))
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(tmp, "run"))

	p, err := Resolve("0.1.2")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if p.SchemaVersion != SchemaVersion || p.App != App || p.Version != "0.1.2" {
		t.Fatalf("unexpected header: %+v", p)
	}
	if p.OS != runtime.GOOS || p.Arch != runtime.GOARCH {
		t.Fatalf("unexpected platform: %s/%s", p.OS, p.Arch)
	}
	if p.ConfigFile == "" || p.StateDir == "" || p.LogDir == "" || p.LockFile == "" {
		t.Fatalf("empty path field: %+v", p)
	}

	if err := p.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	for _, dir := range []string{filepath.Dir(p.ConfigFile), p.StateDir, p.LogDir, filepath.Dir(p.LockFile)} {
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			t.Fatalf("expected dir %q to exist: %v", dir, err)
		}
	}
	if got := p.RuntimeFile(); got != filepath.Join(p.StateDir, "runtime.json") {
		t.Fatalf("RuntimeFile = %q", got)
	}
	if got := p.LogFile(); got != filepath.Join(p.LogDir, App+".log") {
		t.Fatalf("LogFile = %q", got)
	}
}
