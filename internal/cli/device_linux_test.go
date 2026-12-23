package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// useConfig points the CLI at a config file with this content.
func useConfig(t *testing.T, content string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WIFISENTINEL_CONFIG", path)
}

// fakeNetworkTools replaces nmcli and iw, so nothing real is touched. It
// returns a function that reads the recorded calls.
func fakeNetworkTools(t *testing.T) func() string {
	t.Helper()
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	for name, body := range map[string]string{
		"nmcli": `case "$*" in *DEVICE,TYPE,STATE*) echo wifitest0:wifi:disconnected;; *"radio wifi"*) echo enabled;; esac`,
		"iw":    "exit 1",
	} {
		script := "#!/bin/sh\necho \"" + name + " $*\" >> '" + calls + "'\n" + body + "\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() string {
		data, _ := os.ReadFile(calls)
		return string(data)
	}
}

func TestConfiguredDeviceIsUsed(t *testing.T) {
	calls := fakeNetworkTools(t)
	useConfig(t, "device: wifitest9\nssid: Home\n")
	run("once")
	if got := calls(); !strings.Contains(got, "connect Home ifname wifitest9") || strings.Contains(got, "wifitest0") {
		t.Fatalf("device setting ignored; calls:\n%s", got)
	}
}

func TestDoctorReportsBrokenConfigAndMissingDevice(t *testing.T) {
	fakeNetworkTools(t)
	for _, c := range []struct{ config, want string }{
		{"intervall_sec: 5\n", `[fail] config validity: `},
		{"intervall_sec: 5\n", `unknown setting "intervall_sec"`},
		{"interval_sec: 0\n", "interval_sec must be between"},
		{"device: wifitest9\n", "[fail] wireless device: wifitest9"},
	} {
		useConfig(t, c.config)
		code, _, errOut := run("doctor")
		if code != ExitError || !strings.Contains(errOut, c.want) {
			t.Errorf("config %q: code=%d, want %q in:\n%s", c.config, code, c.want, errOut)
		}
	}
}
