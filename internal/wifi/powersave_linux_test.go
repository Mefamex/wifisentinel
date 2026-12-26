//go:build linux

package wifi

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The saved profile is written only when power save is not already off.
func TestDisablePowerSaveLeavesADoneProfileAlone(t *testing.T) {
	for value, wantWrite := range map[string]bool{"disable": false, "default": true} {
		dir := t.TempDir()
		calls := filepath.Join(dir, "calls")
		script := map[string]string{
			"iw": "#!/bin/sh\nexit 255\n",
			"nmcli": "#!/bin/sh\necho \"$*\" >> " + calls + "\ncase \"$*\" in\n" +
				"*'device show'*) printf 'GENERAL.STATE:100 (connected)\\nGENERAL.CONNECTION:Home\\n';;\n" +
				"*'-g 802-11-wireless.powersave'*) echo " + value + ";;\nesac\n",
		}
		for name, body := range script {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		t.Setenv("PATH", dir+":/usr/bin:/bin")
		if err := (&linuxAdapter{}).DisablePowerSave(context.Background(), "wlan0", ""); err != nil {
			t.Fatalf("%s: %v", value, err)
		}
		data, err := os.ReadFile(calls)
		if err != nil {
			t.Fatal(err)
		}
		if wrote := strings.Contains(string(data), "connection modify"); wrote != wantWrite {
			t.Errorf("%s: wrote=%v, want %v\n%s", value, wrote, wantWrite, data)
		}
	}
}
