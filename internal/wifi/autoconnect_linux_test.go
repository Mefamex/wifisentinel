//go:build linux

package wifi

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every Wi-Fi profile of the network is changed, by UUID, and nothing else.
func TestSetProfileAutoconnect(t *testing.T) {
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	script := "#!/bin/sh\necho \"$*\" >> " + calls + "\ncase \"$*\" in\n" +
		"'-t -f UUID,TYPE connection show') printf 'u1:802-11-wireless\\nu2:802-11-wireless\\nu3:802-11-wireless\\ne1:802-3-ethernet\\n';;\n" +
		"*'show uuid u1'|*'show uuid u3') echo 'Home\\:Net';;\n" +
		"*'show uuid u2') echo 'home:net';;\n" +
		"esac\n"
	if err := os.WriteFile(filepath.Join(dir, "nmcli"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	a := &linuxAdapter{}
	if err := a.SetProfileAutoconnect(context.Background(), "Home:Net", false); err != nil {
		t.Fatal(err)
	}
	if err := a.SetProfileAutoconnect(context.Background(), "Other", true); !errors.Is(err, ErrProfileNotFound) {
		t.Fatalf("unsaved network: err = %v", err)
	}
	if err := a.SetProfilePriority(context.Background(), "Home:Net", 7); err != nil {
		t.Fatal(err)
	}
	if err := a.SetProfilePriority(context.Background(), "HOME:NET", 7); !errors.Is(err, ErrProfileNotFound) {
		t.Fatalf("another network's case: err = %v", err)
	}
	data, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	var writes []string
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "connection modify") {
			writes = append(writes, line)
		}
	}
	want := "connection modify uuid u1 connection.autoconnect no\nconnection modify uuid u3 connection.autoconnect no\n" +
		"connection modify uuid u1 connection.autoconnect-priority 7\nconnection modify uuid u3 connection.autoconnect-priority 7"
	if got := strings.Join(writes, "\n"); got != want {
		t.Fatalf("writes:\n%s\nwant:\n%s", got, want)
	}
}
