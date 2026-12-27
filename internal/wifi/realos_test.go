//go:build windows || darwin

package wifi

import (
	"context"
	"net"
	"net/netip"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

// These tests run the real system commands on the CI machines. They have no
// Wi-Fi, so only the parts that work on any network interface are checked.
// Elsewhere they are left out: the output depends on the machine.
func onCI(t *testing.T) context.Context {
	t.Helper()
	if os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("runs real system commands; CI only")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	return ctx
}

// connectedInterfaces are the interfaces that have a usable IPv4 address.
func connectedInterfaces(t *testing.T) []string {
	t.Helper()
	all, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, i := range all {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		ipv4, _, _, err := InterfaceIPs(i.Name)
		if err == nil && ipv4 != "" && !strings.HasPrefix(ipv4, "169.254.") {
			names = append(names, i.Name)
		}
	}
	if len(names) == 0 {
		t.Fatal("no interface with an IPv4 address")
	}
	return names
}

func TestRealOSNetworkDNS(t *testing.T) {
	ctx := onCI(t)
	var commands []Command
	ctx = WithCommandLog(ctx, func(c Command) { commands = append(commands, c) })
	reader := New().(DNSReader)
	found := 0
	for _, name := range connectedInterfaces(t) {
		commands = nil
		dns, err := reader.NetworkDNS(ctx, name)
		t.Logf("interface %q: servers=%v source=%q err=%v", name, dns.Servers, dns.Source, err)
		if len(commands) != 1 {
			t.Fatalf("command records = %d, want 1", len(commands))
		}
		c := commands[0]
		t.Logf("record: %s %s exit=%d error=%q", c.Name, c.Args, c.Exit, c.Error)
		if !strings.Contains(c.Args, "<device>") {
			t.Errorf("record %q does not hide the interface name", c.Args)
		}
		if err != nil {
			continue
		}
		found++
		if dns.Source != "dhcp" && dns.Source != "settings" {
			t.Errorf("source = %q", dns.Source)
		}
		for _, s := range dns.Servers {
			if _, err := netip.ParseAddr(s); err != nil {
				t.Errorf("server %q is not an address", s)
			}
		}
	}
	if found == 0 {
		t.Error("no DNS server read from any connected interface")
	}
}

func TestRealOSDefaultGateway(t *testing.T) {
	ctx := onCI(t)
	gateway := defaultGateway(ctx)
	t.Logf("gateway = %q", gateway)
	if _, err := netip.ParseAddr(gateway); err != nil {
		t.Errorf("gateway %q is not an address", gateway)
	}
}

// The summary format is only known from samples; en0 of the runner is wired.
func TestRealOSInterfaceSummary(t *testing.T) {
	ctx := onCI(t)
	if runtime.GOOS != "darwin" {
		t.Skip("macOS only")
	}
	for _, name := range connectedInterfaces(t) {
		out, err := runCmd(ctx, "ipconfig", "getsummary", ofDevice("", name))
		if err != nil {
			t.Fatalf("getsummary: %v", err)
		}
		found := 0
		for _, line := range strings.Split(out, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "InterfaceType : ") || line == "LinkStatusActive : TRUE" {
				t.Logf("%s: %s", name, line)
				found++
			}
		}
		if found != 2 {
			t.Errorf("%s: InterfaceType and LinkStatusActive not found, %d lines matched", name, found)
		}
	}
}

// Why SetProfilePriority is not offered: adding a network back needs its
// security type.
func TestRealOSPreferredNetworkUsage(t *testing.T) {
	ctx := onCI(t)
	if runtime.GOOS != "darwin" {
		t.Skip("macOS only")
	}
	out, err := runCmd(ctx, "networksetup", "-printcommands")
	if err != nil {
		t.Fatalf("printcommands: %v", err)
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "-addpreferredwirelessnetworkatindex") {
			t.Log(strings.TrimSpace(line))
			if !strings.Contains(line, "security") {
				t.Error("no security type in the usage line")
			}
			return
		}
	}
	t.Error("command not listed")
}

// Without a Wi-Fi adapter the calls must fail or say "not connected".
func TestRealOSWithoutWiFi(t *testing.T) {
	ctx := onCI(t)
	ctx = WithCommandLog(ctx, func(c Command) {
		t.Logf("record: %s %s exit=%d error=%q", c.Name, c.Args, c.Exit, c.Error)
	})
	a := New()
	device, err := a.DetectDevice(ctx)
	t.Logf("device=%q err=%v", device, err)
	if (err == nil) == (device == "") {
		t.Errorf("DetectDevice: device=%q err=%v", device, err)
	}
	status, err := a.Status(ctx, device)
	t.Logf("connected=%v ssid=%q permission_denied=%v err=%v", status.Connected, status.SSID, status.PermissionDenied, err)
	if status.PermissionDenied {
		t.Error("a wired link is taken for a hidden Wi-Fi network")
	}
	if status.Connected || status.SSID != "" {
		t.Errorf("reports a Wi-Fi connection: ssid=%q", status.SSID)
	}
	// Either a clear error, or a named device that is not connected.
	if err == nil && status.Device == "" {
		t.Error("Status names no device and reports no error")
	}
}
