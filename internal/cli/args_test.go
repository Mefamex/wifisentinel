package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// cliRun runs one command line with its own config file.
func cliRun(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = Main(context.Background(), args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func tempConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if content != "" {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("WIFISENTINEL_CONFIG", path)
	return path
}

func TestSettingsWithoutArgumentsShowsSettings(t *testing.T) {
	tempConfig(t, "")
	code, _, errOut := cliRun(t, "settings")
	if code != ExitOK || !strings.Contains(errOut, "interval_sec:") {
		t.Fatalf("code %d, %q", code, errOut)
	}
}

// Asking for help must never start the command: `run --help` started the
// protection and `reconnect --help` cut the Wi-Fi.
func TestHelpFlagNeverRunsTheCommand(t *testing.T) {
	for _, c := range commands {
		for _, flag := range []string{"--help", "-h"} {
			// A cancelled context keeps a failing test from touching the network.
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			var out, errOut bytes.Buffer
			code := Main(ctx, []string{c.name, flag}, &out, &errOut)
			if code != ExitOK || !strings.Contains(errOut.String(), "usage:") && c.name != "help" {
				t.Errorf("%s %s: code %d, %q", c.name, flag, code, errOut.String())
			}
		}
	}
	path := tempConfig(t, "ssid: Home\n")
	for _, args := range [][]string{{"settings", "init", "--force", "--help"}, {"settings", "set", "--help"}, {"priority", "set", "--help"}, {"settings", "help"}, {"logs", "export", "--help"}} {
		if code, _, errOut := cliRun(t, args...); code != ExitOK || !strings.Contains(errOut, "usage:") {
			t.Errorf("%v: code %d, %q", args, code, errOut)
		}
	}
	if data, _ := os.ReadFile(path); string(data) != "ssid: Home\n" {
		t.Errorf("help changed the config file: %q", data)
	}
}

func TestUnknownArgumentsAreRefused(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	tempConfig(t, "")
	for _, line := range []string{
		"run --replce", "run extra", "once --bogus", "reconnect --dry-run", "status --jsn", "current x", "probe --bogus",
		"doctor --fix", "paths --bogus", "version --bogus", "update --bogus", "open logs extra", "open --bogus",
		"settings show interval_sec", "settings init --forc", "settings keys x", "settings preset home extra",
		"priority list --jsn", "logs bogus", "logs --bogus", "logs --tail", "logs --tail x", "logs --tail -3", "logs --tail 0",
		"logs export --levl strict", "logs export --level", "logs export --level --yes", "logs export --yes --out",
		"priority set A 1abc",
	} {
		var out, errOut bytes.Buffer
		code := Main(ctx, strings.Fields(line), &out, &errOut)
		if code != ExitUsage || !strings.HasPrefix(errOut.String(), "error: ") {
			t.Errorf("%s: code %d, %q", line, code, errOut.String())
		}
	}
}

func TestDocumentedArgumentsStillWork(t *testing.T) {
	tempConfig(t, "")
	for _, args := range [][]string{
		{"settings", "set", "rssi_warn_dbm", "-80"}, {"settings", "set", "ssid", "--odd name"}, {"settings", "--edit", "interval_sec=20"},
		{"settings", "--show"}, {"settings", "--preset", "home"}, {"settings", "show", "--json"}, {"settings", "show", "--defaults"},
		{"settings", "init", "--force"}, {"settings", "list"}, {"settings", "keys"}, {"settings", "preset", "list"},
		{"logs"}, {"logs", "--tail", "5"}, {"logs", "--tail=5", "--detail"}, {"logs", "5"},
		{"version", "--json"}, {"-v"}, {"paths", "--json"}, {"status", "--json"}, {"help", "daemon"}, {"help", "settings", "set"},
	} {
		if code, _, errOut := cliRun(t, args...); code != ExitOK {
			t.Errorf("%q: code %d, %s", args, code, errOut)
		}
	}
}

// A typo in the file must not cost the user every other setting.
func TestPresetKeepsABrokenConfigFile(t *testing.T) {
	const content = "ssid: Home\npriority: [A, B]\nintervall_sec: 5\n"
	path := tempConfig(t, content)
	code, _, errOut := cliRun(t, "settings", "preset", "travel")
	if data, _ := os.ReadFile(path); code != ExitUsage || string(data) != content {
		t.Fatalf("code %d, %q, file now %q", code, errOut, data)
	}
}

func TestClearingASettingSaysUnset(t *testing.T) {
	tempConfig(t, "ssid: Home\n")
	if _, _, errOut := cliRun(t, "settings", "set", "ssid", ""); !strings.Contains(errOut, "ssid: Home -> (unset)") {
		t.Fatalf("got %q", errOut)
	}
}

func TestUpdateJSONReportsAFailedCheck(t *testing.T) {
	t.Setenv("WIFISENTINEL_UPDATE_URL", "http://127.0.0.1:9/")
	code, out, _ := cliRun(t, "update", "--json")
	if code != ExitError || !strings.Contains(out, `"error": "`) {
		t.Fatalf("a failed check looks like \"no update\": code %d, %s", code, out)
	}
}

func TestOpenConfigWithoutAFileExplains(t *testing.T) {
	tempConfig(t, "")
	code, _, errOut := cliRun(t, "open", "config")
	if code != ExitError || !strings.Contains(errOut, "settings init") {
		t.Fatalf("code %d, %q", code, errOut)
	}
}

func TestTruncateKeepsWholeLetters(t *testing.T) {
	if got := truncate(strings.Repeat("ş", 40), 32); got != strings.Repeat("ş", 31)+"…" {
		t.Fatalf("got %q", got)
	}
}
