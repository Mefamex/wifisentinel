package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestMovePrioritySetsAndRemoves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml") // does not exist yet
	for _, step := range []struct {
		ssid     string
		position int
		want     []string
	}{
		{"Home", 5, []string{"Home"}},
		{"Phone", 1, []string{"Phone", "Home"}},
		{"home", 1, []string{"home", "Phone"}},
		{"PHONE", 0, []string{"home"}},
		{"NotThere", 0, []string{"home"}},
		{"home", 0, nil},
	} {
		if _, err := MovePriority(path, step.ssid, step.position); err != nil {
			t.Fatal(err)
		}
		cfg, _, err := LoadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(cfg.Priority, step.want) {
			t.Fatalf("after %s@%d: %q, want %q", step.ssid, step.position, cfg.Priority, step.want)
		}
	}
}

// Editing the list must not copy environment overrides into the file, and must
// keep a list written over several lines readable.
func TestMovePriorityKeepsTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("priority: [\n  \"a\",\n  \"b\"\n]\ncooldown_sec: 120\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WIFISENTINEL_PRIORITY", "fromEnv")
	list, err := MovePriority(path, "c", 1)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, err := loadFile(path, func(*Config) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"c", "a", "b"}
	if !slices.Equal(list, want) || !slices.Equal(cfg.Priority, want) || cfg.CooldownSec != 120 {
		t.Fatalf("list=%q file=%q cooldown=%d", list, cfg.Priority, cfg.CooldownSec)
	}
}
