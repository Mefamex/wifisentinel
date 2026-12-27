package cli

import (
	"slices"
	"testing"

	"github.com/Mefamex/wifisentinel/internal/config"
)

// set and remove only change WiFi Sentinel's own configuration.
func TestPrioritySetAndRemoveEditOwnConfig(t *testing.T) {
	isolateEnv(t)
	for _, step := range []struct {
		args []string
		want []string
	}{
		{[]string{"priority", "set", "Test Net A", "1"}, []string{"Test Net A"}},
		{[]string{"priority", "set", "Test Net B", "1"}, []string{"Test Net B", "Test Net A"}},
		{[]string{"priority", "remove", "Test Net B"}, []string{"Test Net A"}},
	} {
		if code, _, errOut := run(step.args...); code != ExitOK {
			t.Fatalf("%v: code=%d %s", step.args, code, errOut)
		}
		cfg, _, err := config.Load()
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(cfg.Priority, step.want) {
			t.Fatalf("%v: priority = %q, want %q", step.args, cfg.Priority, step.want)
		}
	}
	if code, _, _ := run("priority", "set", "Test Net A", "0"); code != ExitUsage {
		t.Errorf("position 0: code=%d, want ExitUsage", code)
	}
}

// A wrong value must not reach the computer.
func TestPriorityAutoconnectUsage(t *testing.T) {
	isolateEnv(t)
	for _, args := range [][]string{
		{"priority", "autoconnect", "Test Net"},
		{"priority", "autoconnect", "Test Net", "yes"},
		{"priority", "autoconnect", "", "off"},
	} {
		if code, _, _ := run(args...); code != ExitUsage {
			t.Errorf("%v: code=%d, want ExitUsage", args, code)
		}
	}
}
