package wifi

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Every command line of every platform is checked here, because a name that is
// not wrapped would reach the log unmasked. Fixed text, numbers and the
// wrappers are allowed; a variable is not.
func TestCommandLinesHideNames(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	allowedCall := map[string]bool{"ofSSID": true, "ofProfile": true, "ofDevice": true, "ofScript": true, "strconv.Itoa": true}
	calls := 0
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") || file == "cmd.go" {
			continue
		}
		fset := token.NewFileSet()
		tree, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		check := func(args []ast.Expr) {
			for _, a := range args {
				switch a := a.(type) {
				case *ast.BasicLit:
					continue
				case *ast.CallExpr:
					if allowedCall[callName(a)] {
						continue
					}
				case *ast.Ident:
					// wait is a number made with strconv.Itoa; args is a list
					// that is checked where it is built.
					if a.Name == "wait" || a.Name == "args" {
						continue
					}
				}
				t.Errorf("%s: argument is not wrapped with ofSSID, ofProfile or ofDevice", fset.Position(a.Pos()))
			}
		}
		ast.Inspect(tree, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				switch callName(n) {
				case "runCmd":
					calls++
					check(n.Args[1:])
				case "runCmdTimeout":
					calls++
					check(n.Args[2:])
				case "append":
					if first, ok := n.Args[0].(*ast.Ident); ok && first.Name == "args" {
						check(n.Args[1:])
					}
				}
			case *ast.CompositeLit:
				if list, ok := n.Type.(*ast.ArrayType); ok {
					if elem, ok := list.Elt.(*ast.Ident); ok && elem.Name == "any" {
						check(n.Elts)
					}
				}
			}
			return true
		})
	}
	if calls < 50 {
		t.Fatalf("only %d command lines found; does the test still see all adapters?", calls)
	}
}

func callName(c *ast.CallExpr) string {
	switch f := c.Fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		if x, ok := f.X.(*ast.Ident); ok {
			return x.Name + "." + f.Sel.Name
		}
	}
	return ""
}

func TestDescribeHidesNamesAndSecrets(t *testing.T) {
	for _, c := range []struct {
		args []any
		want string
	}{
		{[]any{"--wait", "45", "device", "wifi", "connect", ofSSID("", "My Net"), "ifname", ofDevice("", "wlan0")},
			"--wait 45 device wifi connect <ssid> ifname <device>"},
		{[]any{"wlan", "connect", ofProfile("name=", "Work"), ofSSID("ssid=", "My Net")}, "wlan connect name=<profile> ssid=<ssid>"},
		{[]any{"device", "wifi", "connect", ofSSID("", "My Net"), "password", "hunter22"}, "device wifi connect <ssid> password ***"},
		{[]any{"connection", "modify", ofProfile("", "Work"), "802-11-wireless-security.psk", "hunter22"},
			"connection modify <profile> 802-11-wireless-security.psk ***"},
		{[]any{"wlan", "set", "keyMaterial=hunter22"}, "wlan set keyMaterial=***"},
		{[]any{"-g", "802-11-wireless.ssid", "connection", "show"}, "-g 802-11-wireless.ssid connection show"},
	} {
		shown, names, secrets := describe(c.args)
		if shown != c.want {
			t.Errorf("shown = %q, want %q", shown, c.want)
		}
		text := commandError(exitError(t), "progress: My Net\nError: hunter22 is wrong for My Net on wlan0 (Work)", names, secrets)
		for _, private := range []string{"hunter22", "My Net", "wlan0", "Work"} {
			used := strings.Contains(strings.Join(commandValues(c.args), " "), private)
			if used && (strings.Contains(shown, private) || strings.Contains(text, private)) {
				t.Errorf("%q left in %q / %q", private, shown, text)
			}
		}
	}
}

// exitError returns the error of a program that ended with a failure.
func exitError(t *testing.T) error {
	t.Helper()
	name, args := "false", []string(nil)
	if runtime.GOOS == "windows" {
		name, args = "cmd", []string{"/c", "exit 1"}
	}
	err := exec.Command(name, args...).Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Skipf("no failing command here: %v", err)
	}
	return err
}

func TestCommandErrorIsBoundedAndSafe(t *testing.T) {
	names := []Name{{"ssid", "Home 5G"}, {"profile", "Home"}}
	if got := commandError(exitError(t), "Error: \x1b[31mno 'Home 5G'\u202e"+strings.Repeat("x", 900), names, nil); len(got) > maxCommandError+10 ||
		strings.ContainsAny(got, "\x1b\u202e") || !strings.Contains(got, "no '<ssid>'") {
		t.Errorf("got %q", got)
	}
	// A killed command can leave half a list of network names.
	if got := commandError(context.DeadlineExceeded, "Cafe\nNeighbour", nil, nil); got != "timeout" {
		t.Errorf("timeout = %q", got)
	}
	if got := commandError(nil, "Neighbour", nil, nil); got != "" {
		t.Errorf("success = %q", got)
	}
}

func TestCommandsAreReported(t *testing.T) {
	var got []Command
	ctx := WithCommandLog(context.Background(), func(c Command) { got = append(got, c) })
	if _, err := runCmd(ctx, "wifisentinel-no-such-program", "scan", ofDevice("", "wlan0")); err == nil {
		t.Fatal("expected an error")
	}
	if _, err := runCmd(context.Background(), "wifisentinel-no-such-program"); err == nil {
		t.Fatal("expected an error")
	}
	if len(got) != 1 || got[0].Args != "scan <device>" || got[0].Exit != -1 || got[0].Error == "" || got[0].Start.IsZero() || got[0].Took < 0 {
		t.Fatalf("commands = %+v", got)
	}
	frame, _ := runtime.CallersFrames([]uintptr{got[0].Caller}).Next()
	if !strings.HasSuffix(frame.Function, "TestCommandsAreReported") {
		t.Fatalf("caller = %s", frame.Function)
	}
	if time.Since(got[0].Start) > time.Minute {
		t.Fatalf("start = %s", got[0].Start)
	}
}

func TestParseNetworkDNS(t *testing.T) {
	for _, c := range []struct {
		name   string
		parse  func(string) (NetworkDNS, error)
		out    string
		want   string
		source string
	}{
		{"nm dhcp", parseNMDNS, "IP4.DNS[1]:192.0.2.53\nDHCP4.OPTION[5]:domain_name_servers = 192.0.2.1 192.0.2.2\nDHCP4.OPTION[12]:requested_domain_name_servers = 1\n", "192.0.2.1,192.0.2.2", "dhcp"},
		{"nm by hand", parseNMDNS, "IP4.DNS[1]:192.0.2.53\n", "192.0.2.53", "settings"},
		{"nm none", parseNMDNS, "\n", "", ""},
		{"netsh english", parseNetshDNS, "Configuration for interface \"Wi-Fi\"\n    DNS servers configured through DHCP:  192.0.2.1\r\n                                          192.0.2.2\r\n    Register with which suffix:           Primary only\r\n", "192.0.2.1,192.0.2.2", "dhcp"},
		{"netsh turkish", parseNetshDNS, "    DHCP üzerinden yapılandırılan DNS Sunucuları:  192.0.2.1\r\n", "192.0.2.1", "dhcp"},
		{"netsh static", parseNetshDNS, "    Statically Configured DNS Servers:    192.0.2.8\r\n", "192.0.2.8", "settings"},
		{"mac", parsePacketDNS, "op = BOOTREPLY\nrouter (ip_mult): {192.0.2.9}\ndomain_name_server (ip_mult): {192.0.2.1, 192.0.2.2}\nend (none):\n", "192.0.2.1,192.0.2.2", "dhcp"},
		{"mac none", parsePacketDNS, "router (ip_mult): {192.0.2.9}\n", "", ""},
	} {
		got, err := c.parse(c.out)
		if strings.Join(got.Servers, ",") != c.want || got.Source != c.source || (err == nil) != (c.want != "") {
			t.Errorf("%s: %+v, %v", c.name, got, err)
		}
	}
}
