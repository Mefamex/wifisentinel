package selftest

import "testing"

func TestRunPassesAllChecks(t *testing.T) {
	rep := Run()
	if !rep.OK {
		t.Fatalf("selftest.Run() failed: %+v", rep)
	}
	if len(rep.Checks) != 6 {
		t.Fatalf("expected 6 checks, got %d: %+v", len(rep.Checks), rep.Checks)
	}
	for _, c := range rep.Checks {
		if !c.OK {
			t.Errorf("check %q failed: %s", c.Name, c.Detail)
		}
	}
}
