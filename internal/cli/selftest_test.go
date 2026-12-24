package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Mefamex/wifisentinel/internal/selftest"
)

func TestSelfTestCLIHumanAndJSON(t *testing.T) {
	isolateEnv(t)

	// English human output
	t.Setenv("WIFISENTINEL_LANGUAGE", "en")
	code, _, errOut := run("self-test")
	if code != ExitOK || !strings.Contains(errOut, "self-test passed (6/6 checks)") {
		t.Fatalf("self-test EN failed: code=%d err=%q", code, errOut)
	}

	// Turkish human output
	t.Setenv("WIFISENTINEL_LANGUAGE", "tr")
	code, _, errOut = run("self-test")
	if code != ExitOK || !strings.Contains(errOut, "öz-sınama başarılı (6/6 kontrol)") {
		t.Fatalf("self-test TR failed: code=%d err=%q", code, errOut)
	}

	// JSON output stays English even when language is tr
	code, out, _ := run("self-test", "--json")
	if code != ExitOK {
		t.Fatalf("self-test --json code=%d out=%q", code, out)
	}
	var rep selftest.Report
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("unmarshal self-test --json: %v\n%s", err, out)
	}
	if !rep.OK || len(rep.Checks) != 6 {
		t.Fatalf("unexpected self-test report: %+v", rep)
	}
}
