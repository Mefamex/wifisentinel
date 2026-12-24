package cli

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// testRoot is an isolated home for the whole package. CLI tests must not read
// or write the developer's real config, runtime state or logs: a previous
// `wifisentinel run` on the same machine would otherwise change what
// `status --json` reports.
var testRoot string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "ws")
	if err != nil {
		fmt.Fprintln(os.Stderr, "create test root:", err)
		os.Exit(1)
	}
	testRoot = dir

	// Drop developer overrides such as WIFISENTINEL_SSID or WIFISENTINEL_CONFIG.
	for _, kv := range os.Environ() {
		if name, _, ok := strings.Cut(kv, "="); ok && strings.HasPrefix(name, "WIFISENTINEL_") {
			os.Unsetenv(name)
		}
	}
	// Pin default test language to English so existing English-asserting tests
	// remain deterministic on non-English developer hosts (e.g. LANG=tr_TR.UTF-8).
	os.Setenv("WIFISENTINEL_LANGUAGE", "en")
	for _, name := range []string{"HOME", "USERPROFILE", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR"} {
		os.Setenv(name, dir)
	}

	// Commands such as `logs export` write to the current folder by default.
	work := dir + "/work"
	if err = os.Mkdir(work, 0o700); err == nil {
		err = os.Chdir(work)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "enter test folder:", err)
		os.Exit(1)
	}

	code := m.Run()
	_ = os.Chdir(os.TempDir()) // Windows cannot delete the current folder
	os.RemoveAll(dir)
	os.Exit(code)
}
