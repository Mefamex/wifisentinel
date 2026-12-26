package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Mefamex/wifisentinel/internal/config"
)

// settings show must list every key that settings keys/set accept (#3).
func TestSettingsShowListsAllKeys(t *testing.T) {
	t.Setenv("WIFISENTINEL_CONFIG", t.TempDir()+"/missing.yaml")
	var out bytes.Buffer // human output goes to stderr (App.printf)
	a := &App{Out: &bytes.Buffer{}, ErrOut: &out}
	if code := a.cmdSettingsShow(nil); code != ExitOK {
		t.Fatalf("exit %d: %s", code, out.String())
	}
	for _, key := range config.Keys() {
		if !strings.Contains(out.String(), "  "+key+":") {
			t.Errorf("settings show is missing %q", key)
		}
	}
	if !strings.Contains(out.String(), "  max_recovery_attempts:") {
		t.Errorf("settings show missing canonical key max_recovery_attempts")
	}
	if strings.Contains(out.String(), "  max_retries:") {
		t.Errorf("settings show should not list legacy alias max_retries")
	}
}

func TestSettingsMaxRecoveryAttemptsAndLegacyAlias(t *testing.T) {
	cfgPath := t.TempDir() + "/config.yaml"
	t.Setenv("WIFISENTINEL_CONFIG", cfgPath)

	// settings keys lists canonical name only.
	var stdout, stderr bytes.Buffer
	a := &App{Out: &stdout, ErrOut: &stderr}
	if code := a.cmdSettingsKeys(false); code != ExitOK {
		t.Fatalf("settings keys exit %d: %s", code, stderr.String())
	}
	keysOut := stdout.String()
	if !strings.Contains(keysOut, "max_recovery_attempts\n") {
		t.Fatalf("settings keys missing max_recovery_attempts:\n%s", keysOut)
	}
	if strings.Contains(keysOut, "max_retries\n") {
		t.Fatalf("settings keys should not include legacy max_retries:\n%s", keysOut)
	}

	// settings set canonical works.
	stdout.Reset()
	stderr.Reset()
	if code := a.cmdSettingsSet([]string{"max_recovery_attempts", "4"}); code != ExitOK {
		t.Fatalf("settings set canonical exit %d: %s", code, stderr.String())
	}
	cfg, _, err := config.LoadFile(cfgPath)
	if err != nil {
		t.Fatalf("LoadFile after canonical set: %v", err)
	}
	if cfg.MaxRetries != 4 {
		t.Fatalf("MaxRetries = %d, want 4", cfg.MaxRetries)
	}

	// settings set legacy alias works.
	stdout.Reset()
	stderr.Reset()
	if code := a.cmdSettingsSet([]string{"max_retries", "5"}); code != ExitOK {
		t.Fatalf("settings set legacy exit %d: %s", code, stderr.String())
	}
	cfg, _, err = config.LoadFile(cfgPath)
	if err != nil {
		t.Fatalf("LoadFile after legacy set: %v", err)
	}
	if cfg.MaxRetries != 5 {
		t.Fatalf("MaxRetries = %d, want 5", cfg.MaxRetries)
	}
}

func TestSettingsLanguage(t *testing.T) {
	cfgPath := t.TempDir() + "/config.yaml"
	t.Setenv("WIFISENTINEL_CONFIG", cfgPath)
	unsetEnv(t, "WIFISENTINEL_LANGUAGE")

	var stdout, stderr bytes.Buffer
	a := &App{Out: &stdout, ErrOut: &stderr}

	for _, lang := range []string{"tr", "en", "auto"} {
		stdout.Reset()
		stderr.Reset()
		if code := a.cmdSettingsSet([]string{"language", lang}); code != ExitOK {
			t.Fatalf("settings set language %s exit %d: %s", lang, code, stderr.String())
		}
		cfg, _, err := config.LoadFile(cfgPath)
		if err != nil {
			t.Fatalf("LoadFile after language=%s: %v", lang, err)
		}
		if cfg.Language != lang {
			t.Fatalf("cfg.Language = %q, want %q", cfg.Language, lang)
		}
	}

	// Invalid value must be rejected.
	stdout.Reset()
	stderr.Reset()
	if code := a.cmdSettingsSet([]string{"language", "fr"}); code != ExitUsage {
		t.Fatalf("settings set language fr exit %d, want ExitUsage (%d): %s", code, ExitUsage, stderr.String())
	}
}
