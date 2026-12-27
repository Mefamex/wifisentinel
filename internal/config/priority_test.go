package config

import (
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
