package cli

import (
	"os"
	"strings"
	"testing"
)

// Editing the file must not store values that only come from the environment.
func TestSettingsEditsKeepEnvironmentOutOfTheFile(t *testing.T) {
	isolateEnv(t)
	t.Setenv("WIFISENTINEL_SSID", "FromEnv")
	for _, args := range [][]string{{"settings", "set", "interval_sec", "30"}, {"settings", "preset", "office"}} {
		if code, _, errOut := run(args...); code != ExitOK {
			t.Fatalf("%v: code=%d %s", args, code, errOut)
		}
		data, err := os.ReadFile(os.Getenv("WIFISENTINEL_CONFIG"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "FromEnv") {
			t.Fatalf("%v wrote the environment value into the file", args)
		}
	}
}
