package wifi

import (
	"encoding/json"
	"net"
	"strings"
	"testing"
)

func ipNet(cidr string) *net.IPNet {
	ip, network, err := net.ParseCIDR(cidr)
	if err != nil {
		panic(err)
	}
	return &net.IPNet{IP: ip, Mask: network.Mask}
}

func TestFirstIPv4(t *testing.T) {
	tests := []struct {
		name  string
		addrs []net.Addr
		want  string
	}{
		{
			name:  "prefers first usable IPv4 and skips loopback, link-local, unspecified, and multicast",
			addrs: []net.Addr{ipNet("127.0.0.1/8"), ipNet("169.254.1.10/16"), ipNet("0.0.0.0/32"), ipNet("224.0.0.1/4"), ipNet("2001:db8::10/64"), ipNet("192.0.2.15/24")},
			want:  "192.0.2.15",
		},
		{
			name:  "accepts IPAddr",
			addrs: []net.Addr{&net.IPAddr{IP: net.ParseIP("198.51.100.7")}},
			want:  "198.51.100.7",
		},
		{
			name:  "IPv6-only returns empty",
			addrs: []net.Addr{ipNet("fe80::1/64"), ipNet("2001:db8::10/64")},
			want:  "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := firstIPv4(tc.addrs); got != tc.want {
				t.Fatalf("firstIPv4() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFirstIPv6(t *testing.T) {
	tests := []struct {
		name  string
		addrs []net.Addr
		want  string
	}{
		{
			name: "ignores loopback, link-local, site-local, multicast, unspecified, IPv4, IPv4-mapped",
			addrs: []net.Addr{
				ipNet("::1/128"),
				ipNet("fe80::1/64"),
				ipNet("fec0::1/10"),
				ipNet("ff02::1/16"),
				ipNet("::/128"),
				ipNet("192.0.2.10/24"),
				&net.IPAddr{IP: net.ParseIP("::ffff:192.0.2.10")},
			},
			want: "",
		},
		{
			name:  "returns global unicast IPv6",
			addrs: []net.Addr{ipNet("fe80::1/64"), ipNet("2001:db8::42/64")},
			want:  "2001:db8::42",
		},
		{
			name:  "prefers global unicast over ULA",
			addrs: []net.Addr{ipNet("fd00:1234::1/64"), ipNet("2001:db8::99/64")},
			want:  "2001:db8::99",
		},
		{
			name:  "falls back to ULA when no public global unicast exists",
			addrs: []net.Addr{ipNet("fe80::1/64"), ipNet("fd00:1234::1/64")},
			want:  "fd00:1234::1",
		},
		{
			name:  "accepts IPAddr",
			addrs: []net.Addr{&net.IPAddr{IP: net.ParseIP("2001:db8::7")}},
			want:  "2001:db8::7",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := firstIPv6(tc.addrs); got != tc.want {
				t.Fatalf("firstIPv6() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestInterfaceIPv6MissingInterface(t *testing.T) {
	if _, _, err := InterfaceIPv6("wifisentinel-nonexistent-iface-0"); err == nil {
		t.Fatal("expected error for nonexistent interface, got nil")
	}
}

func TestLinkStatusHasIPAndJSONContract(t *testing.T) {
	if (LinkStatus{}).HasIP() {
		t.Fatal("empty LinkStatus should not have IP")
	}
	if !(LinkStatus{IPv4: "192.0.2.1"}).HasIP() {
		t.Fatal("IPv4 LinkStatus should have IP")
	}
	if !(LinkStatus{IPv6: "2001:db8::1"}).HasIP() {
		t.Fatal("IPv6-only LinkStatus should have IP")
	}
	if !(LinkStatus{IPv4: "192.0.2.1", IPv6: "2001:db8::1"}).HasIP() {
		t.Fatal("dual-stack LinkStatus should have IP")
	}

	// Backward-compatibility: ipv6 is omitted when empty, ipv4 stays present.
	v4Only, err := json.Marshal(LinkStatus{IPv4: "192.0.2.1"})
	if err != nil {
		t.Fatalf("marshal v4Only: %v", err)
	}
	if strings.Contains(string(v4Only), `"ipv6"`) {
		t.Fatalf("expected ipv6 omitted when empty, got %s", v4Only)
	}
	if !strings.Contains(string(v4Only), `"ipv4":"192.0.2.1"`) {
		t.Fatalf("expected ipv4 field intact, got %s", v4Only)
	}

	v6Only, err := json.Marshal(LinkStatus{IPv6: "2001:db8::1"})
	if err != nil {
		t.Fatalf("marshal v6Only: %v", err)
	}
	if !strings.Contains(string(v6Only), `"ipv6":"2001:db8::1"`) {
		t.Fatalf("expected ipv6 field present, got %s", v6Only)
	}
	if !strings.Contains(string(v6Only), `"ipv4":""`) {
		t.Fatalf("expected ipv4 field preserved for schema compatibility, got %s", v6Only)
	}
}
