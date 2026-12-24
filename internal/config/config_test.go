package config

import (
	"os"
	"runtime"
	"testing"
)

func TestDefaultsValid(t *testing.T) {
	if err := Default().Validate(); err != nil {
		t.Fatalf("defaults invalid: %v", err)
	}
}

func TestRenderValid(t *testing.T) {
	rendered := Render(Default())
	// parse it back
	tmp := t.TempDir() + "/config.yaml"
	if err := os.WriteFile(tmp, []byte(rendered), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := LoadFile(tmp)
	if err != nil {
		t.Fatalf("rendered template does not reload: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("rendered template invalid: %v", err)
	}
}

func TestLoadFileMissingReturnsDefaults(t *testing.T) {
	cfg, _, err := LoadFile(t.TempDir() + "/nope.yaml")
	if err != nil {
		t.Fatalf("missing file should not error: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("defaults invalid: %v", err)
	}
}

func TestUnknownKeyRejected(t *testing.T) {
	tmp := t.TempDir() + "/c.yaml"
	os.WriteFile(tmp, []byte("bogus: 1\n"), 0o600)
	if _, _, err := LoadFile(tmp); err == nil {
		t.Fatalf("unknown key should error")
	}
}

func TestEnvPrecedence(t *testing.T) {
	tmp := t.TempDir() + "/c.yaml"
	os.WriteFile(tmp, []byte("interval_sec: 30\nssid: FromFile\n"), 0o600)
	t.Setenv("WIFISENTINEL_INTERVAL_SEC", "45")
	t.Setenv("WIFISENTINEL_SSID", "FromEnv")
	cfg, _, err := LoadFile(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.IntervalSec != 45 || cfg.SSID != "FromEnv" {
		t.Fatalf("env precedence failed: %+v", cfg)
	}
}

func TestValidationRanges(t *testing.T) {
	cfg := Default()
	cfg.IntervalSec = 0
	if err := cfg.Validate(); err == nil {
		t.Fatalf("interval 0 should fail")
	}
	cfg = Default()
	cfg.Probes = nil
	if err := cfg.Validate(); err == nil {
		t.Fatalf("no probes should fail")
	}
	cfg = Default()
	cfg.Probes = []string{"notaurl"}
	if err := cfg.Validate(); err == nil {
		t.Fatalf("bad probe url should fail")
	}
}

func TestSet(t *testing.T) {
	cfg := Default()
	if err := Set(&cfg, "interval_sec", "30"); err != nil {
		t.Fatal(err)
	}
	if cfg.IntervalSec != 30 {
		t.Fatalf("interval=%d", cfg.IntervalSec)
	}
	if err := Set(&cfg, "failover_enabled", "true"); err != nil {
		t.Fatal(err)
	}
	if !cfg.FailoverEnabled {
		t.Fatalf("failover not set")
	}
	if err := Set(&cfg, "exclude_ssids", "a,b,c"); err != nil {
		t.Fatal(err)
	}
	if len(cfg.ExcludeSSIDs) != 3 {
		t.Fatalf("exclude=%v", cfg.ExcludeSSIDs)
	}
	if err := Set(&cfg, "unknown_key", "x"); err == nil {
		t.Fatalf("unknown key should fail")
	}
}

func TestPresetsValid(t *testing.T) {
	for _, name := range PresetNames() {
		cfg := Default()
		if err := ApplyPreset(&cfg, name); err != nil {
			t.Fatalf("preset %s error %v", name, err)
		}
		if err := cfg.Validate(); err != nil {
			t.Fatalf("preset %s invalid %v", name, err)
		}
	}
	if err := ApplyPreset(new(Config), "nope"); err == nil {
		t.Fatalf("unknown preset should fail")
	}
}

func TestSecretRedacts(t *testing.T) {
	s := Secret("supersecret")
	if s.String() != "***" || s.GoString() != "***" {
		t.Fatalf("secret exposed")
	}
	if got := s.LogValue().String(); got != "***" {
		t.Fatalf("log value %q", got)
	}
}

func TestCmdScalarOrList(t *testing.T) {
	tmp := t.TempDir() + "/c.yaml"
	os.WriteFile(tmp, []byte("portal_helper_status_cmd: [gsbwifi-alive, status, --json]\n"), 0o600)
	cfg, _, err := LoadFile(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.PortalHelperStatusCmd) != 3 || cfg.PortalHelperStatusCmd[0] != "gsbwifi-alive" {
		t.Fatalf("list parse %+v", cfg.PortalHelperStatusCmd)
	}

	os.WriteFile(tmp, []byte("portal_helper_status_cmd: gsbwifi-alive status --json\n"), 0o600)
	cfg, _, err = LoadFile(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.PortalHelperStatusCmd) != 3 {
		t.Fatalf("scalar split %+v", cfg.PortalHelperStatusCmd)
	}
}

func TestSaveAtomic0600(t *testing.T) {
	tmp := t.TempDir() + "/c.yaml"
	cfg := Default()
	cfg.IntervalSec = 42
	if err := Save(tmp, cfg); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(tmp)
	// Windows has no POSIX permission bits; os.Stat reports 0666 there.
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("mode=%o", info.Mode().Perm())
	}
	cfg2, _, err := LoadFile(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if cfg2.IntervalSec != 42 {
		t.Fatalf("interval=%d", cfg2.IntervalSec)
	}
}

func TestMaxRecoveryAttemptsAndLegacyAlias(t *testing.T) {
	t.Run("yaml canonical", func(t *testing.T) {
		tmp := t.TempDir() + "/c.yaml"
		if err := os.WriteFile(tmp, []byte("max_recovery_attempts: 5\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, _, err := LoadFile(tmp)
		if err != nil {
			t.Fatalf("LoadFile canonical: %v", err)
		}
		if cfg.MaxRetries != 5 {
			t.Fatalf("MaxRetries = %d, want 5", cfg.MaxRetries)
		}
	})

	t.Run("yaml legacy alias", func(t *testing.T) {
		tmp := t.TempDir() + "/c.yaml"
		if err := os.WriteFile(tmp, []byte("max_retries: 4\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, _, err := LoadFile(tmp)
		if err != nil {
			t.Fatalf("LoadFile legacy: %v", err)
		}
		if cfg.MaxRetries != 4 {
			t.Fatalf("MaxRetries = %d, want 4", cfg.MaxRetries)
		}
	})

	t.Run("yaml canonical wins when both present", func(t *testing.T) {
		tmp := t.TempDir() + "/c.yaml"
		// Explicitly set canonical to the default value (3) and list legacy after it.
		if err := os.WriteFile(tmp, []byte("max_recovery_attempts: 3\nmax_retries: 7\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, _, err := LoadFile(tmp)
		if err != nil {
			t.Fatalf("LoadFile both: %v", err)
		}
		if cfg.MaxRetries != 3 {
			t.Fatalf("MaxRetries = %d, want 3 (canonical wins)", cfg.MaxRetries)
		}
	})

	t.Run("yaml canonical zero wins over legacy", func(t *testing.T) {
		tmp := t.TempDir() + "/c.yaml"
		if err := os.WriteFile(tmp, []byte("max_retries: 7\nmax_recovery_attempts: 0\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, _, err := LoadFile(tmp)
		if err != nil {
			t.Fatalf("LoadFile both zero: %v", err)
		}
		if cfg.MaxRetries != 0 {
			t.Fatalf("MaxRetries = %d, want 0 (canonical wins)", cfg.MaxRetries)
		}
	})

	t.Run("env canonical and legacy precedence", func(t *testing.T) {
		cfg := Default()
		t.Setenv("WIFISENTINEL_MAX_RETRIES", "6")
		if err := ApplyEnv(&cfg); err != nil {
			t.Fatalf("ApplyEnv legacy: %v", err)
		}
		if cfg.MaxRetries != 6 {
			t.Fatalf("MaxRetries = %d, want 6", cfg.MaxRetries)
		}

		t.Setenv("WIFISENTINEL_MAX_RECOVERY_ATTEMPTS", "9")
		if err := ApplyEnv(&cfg); err != nil {
			t.Fatalf("ApplyEnv both: %v", err)
		}
		if cfg.MaxRetries != 9 {
			t.Fatalf("MaxRetries = %d, want 9 (canonical wins)", cfg.MaxRetries)
		}
	})

	t.Run("env invalid legacy and canonical", func(t *testing.T) {
		cfg := Default()
		t.Setenv("WIFISENTINEL_MAX_RETRIES", "bad")
		if err := ApplyEnv(&cfg); err == nil {
			t.Fatal("expected error for invalid WIFISENTINEL_MAX_RETRIES")
		}
		t.Setenv("WIFISENTINEL_MAX_RETRIES", "")
		t.Setenv("WIFISENTINEL_MAX_RECOVERY_ATTEMPTS", "bad")
		if err := ApplyEnv(&cfg); err == nil {
			t.Fatal("expected error for invalid WIFISENTINEL_MAX_RECOVERY_ATTEMPTS")
		}
	})

	t.Run("set accepts both and keys lists only canonical", func(t *testing.T) {
		cfg := Default()
		if err := Set(&cfg, "max_recovery_attempts", "4"); err != nil {
			t.Fatalf("Set canonical: %v", err)
		}
		if cfg.MaxRetries != 4 {
			t.Fatalf("MaxRetries = %d, want 4", cfg.MaxRetries)
		}
		if err := Set(&cfg, "max_retries", "5"); err != nil {
			t.Fatalf("Set legacy: %v", err)
		}
		if cfg.MaxRetries != 5 {
			t.Fatalf("MaxRetries = %d, want 5", cfg.MaxRetries)
		}

		var hasCanonical, hasLegacy bool
		for _, k := range Keys() {
			if k == "max_recovery_attempts" {
				hasCanonical = true
			}
			if k == "max_retries" {
				hasLegacy = true
			}
		}
		if !hasCanonical || hasLegacy {
			t.Fatalf("Keys() canonical=%v legacy=%v, want true/false", hasCanonical, hasLegacy)
		}
	})
}

func TestLanguageConfig(t *testing.T) {
	t.Run("default is auto", func(t *testing.T) {
		cfg := Default()
		if cfg.Language != "auto" {
			t.Fatalf("Default().Language = %q, want auto", cfg.Language)
		}
		if err := cfg.Validate(); err != nil {
			t.Fatalf("Default().Validate() = %v", err)
		}
	})

	t.Run("yaml load normalizes case and empty", func(t *testing.T) {
		tmp := t.TempDir() + "/c.yaml"
		if err := os.WriteFile(tmp, []byte("language: \" TR \"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, _, err := LoadFile(tmp)
		if err != nil {
			t.Fatalf("LoadFile(TR): %v", err)
		}
		if cfg.Language != "tr" {
			t.Fatalf("Language = %q, want tr", cfg.Language)
		}

		if err := os.WriteFile(tmp, []byte("language: \"\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, _, err = LoadFile(tmp)
		if err != nil {
			t.Fatalf("LoadFile(empty): %v", err)
		}
		if cfg.Language != "auto" {
			t.Fatalf("Language = %q, want auto", cfg.Language)
		}
	})

	t.Run("env override beats yaml", func(t *testing.T) {
		tmp := t.TempDir() + "/c.yaml"
		if err := os.WriteFile(tmp, []byte("language: en\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("WIFISENTINEL_LANGUAGE", "TR")
		cfg, _, err := LoadFile(tmp)
		if err != nil {
			t.Fatalf("LoadFile with env: %v", err)
		}
		if cfg.Language != "tr" {
			t.Fatalf("Language = %q, want tr", cfg.Language)
		}
	})

	t.Run("invalid language rejected by Validate and LoadFile", func(t *testing.T) {
		cfg := Default()
		cfg.Language = "fr"
		if err := cfg.Validate(); err == nil {
			t.Fatal("Validate() should reject language=fr")
		}

		tmp := t.TempDir() + "/c.yaml"
		if err := os.WriteFile(tmp, []byte("language: de\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := LoadFile(tmp); err == nil {
			t.Fatal("LoadFile() should reject language=de")
		}

		t.Setenv("WIFISENTINEL_LANGUAGE", "es")
		if _, _, err := LoadFile(t.TempDir() + "/missing.yaml"); err == nil {
			t.Fatal("LoadFile() should reject WIFISENTINEL_LANGUAGE=es")
		}
	})

	t.Run("Set accepts auto en tr and normalizes", func(t *testing.T) {
		cfg := Default()
		for _, tc := range []struct {
			in   string
			want string
		}{
			{"tr", "tr"},
			{"EN", "en"},
			{"Auto", "auto"},
			{"", "auto"},
		} {
			if err := Set(&cfg, "language", tc.in); err != nil {
				t.Fatalf("Set(language, %q): %v", tc.in, err)
			}
			if cfg.Language != tc.want {
				t.Fatalf("Set(language, %q) -> %q, want %q", tc.in, cfg.Language, tc.want)
			}
			if err := cfg.Validate(); err != nil {
				t.Fatalf("Validate after Set(language, %q): %v", tc.in, err)
			}
		}
	})
}
