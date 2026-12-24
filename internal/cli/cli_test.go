package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"unicode/utf8"
)

func run(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := Main(context.Background(), args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestVersion(t *testing.T) {
	code, _, errOut := run("version")
	if code != ExitOK {
		t.Fatalf("code=%d", code)
	}
	if !strings.Contains(errOut, "wifisentinel version") {
		t.Fatalf("err=%q", errOut)
	}
}

func TestVersionJSON(t *testing.T) {
	code, out, _ := run("version", "--json")
	if code != ExitOK {
		t.Fatalf("code=%d", code)
	}
	if !strings.Contains(out, `"version"`) {
		t.Fatalf("out=%q", out)
	}
}

func TestHelpListsCommands(t *testing.T) {
	code, _, errOut := run("help")
	if code != ExitOK {
		t.Fatalf("code=%d", code)
	}
	for _, want := range []string{"run", "once", "status", "paths", "probe", "settings", "logs", "doctor", "priority", "reconnect", "version", "help"} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("help missing %q", want)
		}
	}
	for _, line := range strings.Split(errOut, "\n") {
		// "On this machine" lines print real paths whose length depends on
		// the user's home directory, not on the help layout.
		if strings.Contains(line, testRoot) {
			continue
		}
		if n := utf8.RuneCountInString(line); n > 80 {
			t.Fatalf("line too long (%d runes): %s", n, line)
		}
	}
}

func TestHelpPerCommandExamples(t *testing.T) {
	code, _, errOut := run("help", "run")
	if code != ExitOK {
		t.Fatalf("code=%d", code)
	}
	if !strings.Contains(errOut, "example") {
		t.Fatalf("no example in %q", errOut)
	}
	code, _, errOut = run("help", "settings")
	if code != ExitOK {
		t.Fatalf("settings help code=%d", code)
	}
	if !strings.Contains(errOut, "wifisentinel settings") {
		t.Fatalf("settings help %q", errOut)
	}
}

func TestUnknownCommand(t *testing.T) {
	code, _, errOut := run("unknowncmd")
	if code != ExitUsage {
		t.Fatalf("code=%d want %d", code, ExitUsage)
	}
	if !strings.Contains(errOut, "unknown command") || !strings.Contains(errOut, "wifisentinel help") {
		t.Fatalf("err=%q", errOut)
	}
}

func TestHiddenAliases(t *testing.T) {
	if code, _, _ := run("--version"); code != ExitOK {
		t.Fatalf("--version code=%d", code)
	}
	if code, _, _ := run("-v"); code != ExitOK {
		t.Fatalf("-v code=%d", code)
	}
	if code, _, _ := run("--help"); code != ExitOK {
		t.Fatalf("--help code=%d", code)
	}
	if code, _, _ := run("-h"); code != ExitOK {
		t.Fatalf("-h code=%d", code)
	}
}

func TestPathsJSON(t *testing.T) {
	code, out, _ := run("paths", "--json")
	if code != ExitOK {
		t.Fatalf("code=%d", code)
	}
	for _, field := range []string{`"schema_version": 1`, `"config_file"`, `"log_dir"`, `"state_dir"`, `"lock_file"`, `"app"`, `"version"`, `"os"`, `"arch"`} {
		if !strings.Contains(out, field) {
			t.Fatalf("paths missing %s in %q", field, out)
		}
	}
}

func TestStatusJSONContract(t *testing.T) {
	code, out, _ := run("status", "--json")
	if code != ExitOK {
		t.Fatalf("code=%d err=%s", code, out)
	}
	for _, field := range []string{`"schema_version": 1`, `"running": false`, `"state": "init"`, `"last_check_at"`, `"last_error"`, `"details"`} {
		if !strings.Contains(out, field) {
			t.Fatalf("status missing %s in %q", field, out)
		}
	}
	if strings.Contains(out, `"state": "INIT"`) {
		t.Fatalf("state not lowercase")
	}
}

func TestKVArgumentHint(t *testing.T) {
	code, _, errOut := run("WIFISENTINEL_SSID=Foo")
	if code != ExitUsage {
		t.Fatalf("code=%d", code)
	}
	if !strings.Contains(errOut, "environment variable") {
		t.Fatalf("hint missing: %q", errOut)
	}
}
