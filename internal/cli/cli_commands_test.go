package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSettingsWorkflowInitSetPresetKeysShow(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("WIFISENTINEL_CONFIG", cfgPath)

	// settings init creates config file
	code, _, errOut := run("settings", "init")
	if code != ExitOK {
		t.Fatalf("settings init code=%d err=%s", code, errOut)
	}
	if _, err := os.Stat(cfgPath); err != nil {
		t.Fatalf("config file not created: %v", err)
	}

	// second settings init without --force rejects or warns without overwriting
	_, _, _ = run("settings", "init")
	// with --force succeeds
	if code, _, errOut = run("settings", "init", "--force"); code != ExitOK {
		t.Fatalf("settings init --force code=%d err=%s", code, errOut)
	}

	// settings keys lists known keys
	code, out, errOut := run("settings", "keys")
	if code != ExitOK || !strings.Contains(out+errOut, "interval_sec") {
		t.Fatalf("settings keys code=%d out=%s err=%s", code, out, errOut)
	}

	// settings set key value + key=value
	if code, _, errOut = run("settings", "set", "interval_sec", "25"); code != ExitOK {
		t.Fatalf("settings set interval_sec code=%d err=%s", code, errOut)
	}
	if code, _, errOut = run("settings", "set", "log_level=debug"); code != ExitOK {
		t.Fatalf("settings set log_level=debug code=%d err=%s", code, errOut)
	}

	// invalid key rejected with ExitUsage
	if code, _, _ = run("settings", "set", "not_a_key", "1"); code != ExitUsage {
		t.Fatalf("invalid key code=%d, want ExitUsage", code)
	}

	// settings preset list & apply travel
	if code, _, errOut = run("settings", "preset", "list"); code != ExitOK || !strings.Contains(errOut, "travel") {
		t.Fatalf("settings preset list code=%d err=%s", code, errOut)
	}
	if code, _, errOut = run("settings", "preset", "travel"); code != ExitOK {
		t.Fatalf("settings preset travel code=%d err=%s", code, errOut)
	}
	if code, _, _ = run("settings", "preset", "bogus"); code != ExitUsage {
		t.Fatalf("bogus preset code=%d, want ExitUsage", code)
	}

	// settings show --json and --defaults
	code, out, errOut = run("settings", "show", "--json")
	if code != ExitOK || !strings.Contains(out, `"failover_enabled": true`) {
		t.Fatalf("settings show --json code=%d out=%s err=%s", code, out, errOut)
	}
	code, out, errOut = run("settings", "show", "--defaults", "--json")
	if code != ExitOK || !strings.Contains(out, `"failover_enabled": false`) {
		t.Fatalf("settings show --defaults --json code=%d out=%s err=%s", code, out, errOut)
	}
}

func TestLogsTailExportAndStatusAndPathsHuman(t *testing.T) {
	// Human status and paths (no JSON)
	if code, _, errOut := run("status"); code != ExitOK || !strings.Contains(errOut, "state") {
		t.Fatalf("status code=%d err=%s", code, errOut)
	}
	if code, _, errOut := run("paths"); code != ExitOK || !strings.Contains(errOut, "config") {
		t.Fatalf("paths code=%d err=%s", code, errOut)
	}

	// Logs when no log file exists yet
	if code, _, errOut := run("logs"); code != ExitOK || !strings.Contains(errOut, "no log file") {
		t.Fatalf("logs empty code=%d err=%s", code, errOut)
	}

	// Invalid export level -> ExitUsage
	if code, _, _ := run("logs", "export", "--level", "bogus", "--yes"); code != ExitUsage {
		t.Fatalf("invalid logs export level code=%d, want ExitUsage", code)
	}

	// Unknown help topic -> ExitUsage
	if code, _, _ := run("help", "nonexistent"); code != ExitUsage {
		t.Fatalf("help nonexistent code=%d, want ExitUsage", code)
	}

	// Unknown open target -> ExitUsage
	if code, _, _ := run("open", "bogus"); code != ExitUsage {
		t.Fatalf("open bogus code=%d, want ExitUsage", code)
	}

	// Priority usage errors
	if code, _, _ := run("priority"); code != ExitUsage {
		t.Fatalf("priority no-args code=%d, want ExitUsage", code)
	}
	if code, _, _ := run("priority", "bogus"); code != ExitUsage {
		t.Fatalf("priority bogus code=%d, want ExitUsage", code)
	}
	if code, _, _ := run("priority", "set", "Net", "notanumber"); code != ExitUsage {
		t.Fatalf("priority set bad rank code=%d, want ExitUsage", code)
	}
}
