package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/contract"
)

func TestSettingsKeysJSON(t *testing.T) {
	isolateEnv(t)
	code, out, errOut := run("settings", "keys", "--json")
	var keys []map[string]any
	if code != ExitOK || json.Unmarshal([]byte(out), &keys) != nil || len(keys) == 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
}

func TestLogsJSONIsMasked(t *testing.T) {
	isolateEnv(t)
	code, out, errOut := run("logs", "--json")
	if code != ExitOK || strings.TrimSpace(out) != "[]" {
		t.Fatalf("no log: code=%d out=%q err=%q", code, out, errOut)
	}
	paths, err := contract.Resolve(version())
	if err != nil {
		t.Fatal(err)
	}
	if err := paths.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(paths.LogDir, "wifisentinel-"+time.Now().Format("2006-01-02")+".log")
	line := `level=INFO msg="network in use" network="\"SecretNet\"" ipv4=192.0.2.33 bssid=aa:bb:cc:dd:ee:ff` + "\n"
	if err := os.WriteFile(name, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = run("logs", "--json", "--tail", "5")
	var lines []string
	if code != ExitOK || json.Unmarshal([]byte(out), &lines) != nil || len(lines) != 1 {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
	for _, secret := range []string{"SecretNet", "192.0.2.33", "aa:bb:cc:dd:ee:ff"} {
		if strings.Contains(lines[0], secret) {
			t.Errorf("%q not masked: %s", secret, lines[0])
		}
	}
}
