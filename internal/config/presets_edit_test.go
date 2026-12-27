package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAllPresetsProduceValidConfig(t *testing.T) {
	names := PresetNames()
	if len(names) < 5 {
		t.Fatalf("PresetNames() = %v, want >= 5", names)
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			if desc := PresetDescription(name); desc == "" {
				t.Errorf("PresetDescription(%q) is empty", name)
			}
			cfg := Default()
			cfg.SSID = "KeepMe"
			if err := ApplyPreset(&cfg, name); err != nil {
				t.Fatalf("ApplyPreset(%q): %v", name, err)
			}
			if cfg.SSID != "KeepMe" {
				t.Errorf("ApplyPreset(%q) overwrote SSID to %q", name, cfg.SSID)
			}
			if err := cfg.Validate(); err != nil {
				t.Errorf("preset %q produced invalid config: %v", name, err)
			}
		})
	}
	cfg := Default()
	if err := ApplyPreset(&cfg, "unknown-preset"); err == nil {
		t.Fatal("ApplyPreset(unknown) should fail")
	}
}

func TestSaveLoadAndEditRoundtrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	cfg := Default()
	cfg.SSID = "LabWiFi"
	cfg.IntervalSec = 25
	cfg.FailoverEnabled = true
	cfg.ExcludeSSIDs = []string{"Guest"}
	cfg.MeteredSSIDs = []string{"PhoneHotspot"}
	if err := Save(path, cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	t.Setenv("WIFISENTINEL_CONFIG", path)
	loaded, loadedPath, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loadedPath != path {
		t.Fatalf("loadedPath = %q, want %q", loadedPath, path)
	}
	if loaded.SSID != "LabWiFi" || loaded.IntervalSec != 25 || !loaded.FailoverEnabled {
		t.Fatalf("loaded mismatch: %+v", loaded)
	}

	// Set valid & invalid
	if err := Set(&loaded, "interval_sec", "40"); err != nil {
		t.Fatalf("Set interval_sec: %v", err)
	}
	if loaded.IntervalSec != 40 {
		t.Fatalf("IntervalSec = %d, want 40", loaded.IntervalSec)
	}
	if err := Set(&loaded, "failover_enabled", "false"); err != nil {
		t.Fatalf("Set failover_enabled: %v", err)
	}
	if err := Set(&loaded, "exclude_ssids", "A, B"); err != nil {
		t.Fatalf("Set exclude_ssids: %v", err)
	}
	if err := Set(&loaded, "unknown_key", "1"); err == nil {
		t.Fatal("Set unknown_key should error")
	}

	// SetListKey and MovePriority
	if err := SetListKey(path, "priority", []string{"NetA", "NetB", "NetC"}); err != nil {
		t.Fatalf("SetListKey: %v", err)
	}
	if _, err := MovePriority(path, "NetC", 1); err != nil {
		t.Fatalf("MovePriority: %v", err)
	}
	reloaded, _, err := LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile after MovePriority: %v", err)
	}
	if len(reloaded.Priority) != 3 || reloaded.Priority[0] != "NetC" {
		t.Fatalf("Priority after MovePriority = %v, want NetC first", reloaded.Priority)
	}
}

func TestSetListKeyZeroIndentAndComments(t *testing.T) {
	cases := []struct {
		name    string
		initial string
		want    string
	}{
		{
			name:    "zero-indent block list",
			initial: "priority:\n- OldA\n- OldB\ninterval_sec: 20\n",
			want:    "priority: [\"NewX\", \"NewY\"]\ninterval_sec: 20\n",
		},
		{
			name:    "blank lines and comments inside block list",
			initial: "priority:\n  - OldA\n\n  # inside comment\n- OldB\n\n# next section\ninterval_sec: 20\n",
			want:    "priority: [\"NewX\", \"NewY\"]\n\n# next section\ninterval_sec: 20\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(path, []byte(tc.initial), 0o600); err != nil {
				t.Fatalf("WriteFile: %v", err)
			}
			if err := SetListKey(path, "priority", []string{"NewX", "NewY"}); err != nil {
				t.Fatalf("SetListKey: %v", err)
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("ReadFile: %v", err)
			}
			if string(got) != tc.want {
				t.Fatalf("file content:\n%q\nwant:\n%q", string(got), tc.want)
			}
			if strings.Contains(string(got), "OldA") || strings.Contains(string(got), "OldB") {
				t.Fatalf("old list items remained: %q", string(got))
			}
			cfg, _, err := LoadFile(path)
			if err != nil {
				t.Fatalf("LoadFile: %v", err)
			}
			if len(cfg.Priority) != 2 || cfg.Priority[0] != "NewX" || cfg.Priority[1] != "NewY" {
				t.Fatalf("Priority = %v, want [NewX NewY]", cfg.Priority)
			}
		})
	}
}
