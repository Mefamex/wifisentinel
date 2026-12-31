package wifi

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestParseNetshDNS(t *testing.T) {
	tests := []struct {
		name       string
		input      string
		want       []string
		wantSource string
		wantErr    error
	}{
		{
			name: "english dhcp multiple continuation lines",
			input: "Configuration for interface \"Wi-Fi\"\r\n" +
				"    DNS servers configured through DHCP:  192.0.2.1\r\n" +
				"                                          192.0.2.2\r\n" +
				"                                          198.51.100.3\r\n" +
				"    Register with which suffix:           Primary only\r\n",
			want:       []string{"192.0.2.1", "192.0.2.2", "198.51.100.3"},
			wantSource: "dhcp",
		},
		{
			name: "turkish dhcp multiple continuation lines",
			input: "\"Wi-Fi\" arabiriminin yapılandırması\r\n" +
				"    DHCP üzerinden yapılandırılan DNS Sunucuları:  192.0.2.1\r\n" +
				"                                                   192.0.2.2\r\n" +
				"    Hangi sonekle kaydedilecek:                    Yalnızca birincil\r\n",
			want:       []string{"192.0.2.1", "192.0.2.2"},
			wantSource: "dhcp",
		},
		{
			name: "english static multiple servers",
			input: "Configuration for interface \"Wi-Fi\"\r\n" +
				"    Statically Configured DNS Servers:    192.0.2.8\r\n" +
				"                                          198.51.100.8\r\n" +
				"    Register with which suffix:           Primary only\r\n",
			want:       []string{"192.0.2.8", "198.51.100.8"},
			wantSource: "settings",
		},
		{
			name: "turkish static single server",
			input: "\"Wi-Fi\" arabiriminin yapılandırması\r\n" +
				"    Statik Olarak Yapılandırılan DNS Sunucuları:  203.0.113.53\r\n" +
				"    Hangi sonekle kaydedilecek:                   Yalnızca birincil\r\n",
			want:       []string{"203.0.113.53"},
			wantSource: "settings",
		},
		{
			name: "interface name containing DHCP and IP does not corrupt static dns",
			input: "Configuration for interface \"DHCP-Lab 192.0.2.99\"\r\n" +
				"    Statically Configured DNS Servers:    198.51.100.10\r\n" +
				"    Register with which suffix:           Primary only\r\n",
			want:       []string{"198.51.100.10"},
			wantSource: "settings",
		},
		{
			name: "dhcp configured with none",
			input: "Configuration for interface \"Wi-Fi\"\r\n" +
				"    DNS servers configured through DHCP:  None\r\n" +
				"    Register with which suffix:           Primary only\r\n",
			wantErr: ErrNoNetworkDNS,
		},
		{
			name: "turkish dhcp configured with yok",
			input: "\"Wi-Fi\" arabiriminin yapılandırması\r\n" +
				"    DHCP üzerinden yapılandırılan DNS Sunucuları:  Yok\r\n",
			wantErr: ErrNoNetworkDNS,
		},
		{
			name:    "empty output",
			input:   "",
			wantErr: ErrNoNetworkDNS,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseNetshDNS(tc.input)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("parseNetshDNS() err = %v, want %v (got %+v)", err, tc.wantErr, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseNetshDNS() unexpected err = %v", err)
			}
			if !slices.Equal(got.Servers, tc.want) || got.Source != tc.wantSource {
				t.Fatalf("parseNetshDNS() = %+v, want servers=%v source=%q", got, tc.want, tc.wantSource)
			}
		})
	}
}

func TestParsePacketDNS(t *testing.T) {
	fullPacket := `op = BOOTREPLY
htype = 1
flags = 0
hlen = 6
hops = 0
xid = 0x12345678
secs = 0
ciaddr = 0.0.0.0
yiaddr = 192.0.2.10
siaddr = 0.0.0.0
giaddr = 0.0.0.0
chaddr = aa:bb:cc:dd:ee:ff
options:
Options count is 7
dhcp_message_type (uint8): ACK 0x5
server_identifier (ip): 192.0.2.1
lease_time (uint32): 0x15180
subnet_mask (ip): 255.255.255.0
router (ip_mult): {192.0.2.1}
domain_name_server (ip_mult): {192.0.2.1, 198.51.100.2}
end (none):
`
	tests := []struct {
		name    string
		input   string
		want    []string
		wantErr error
	}{
		{
			name:  "full macos getpacket output",
			input: fullPacket,
			want:  []string{"192.0.2.1", "198.51.100.2"},
		},
		{
			name:  "single server",
			input: "domain_name_server (ip_mult): {192.0.2.53}\n",
			want:  []string{"192.0.2.53"},
		},
		{
			name:  "no space after colon",
			input: "domain_name_server (ip_mult):{192.0.2.1,192.0.2.2}\n",
			want:  []string{"192.0.2.1", "192.0.2.2"},
		},
		{
			name:    "empty braces",
			input:   "domain_name_server (ip_mult): {}\n",
			wantErr: ErrNoNetworkDNS,
		},
		{
			name:    "no dns option",
			input:   "op = BOOTREPLY\nrouter (ip_mult): {192.0.2.1}\n",
			wantErr: ErrNoNetworkDNS,
		},
		{
			name:    "empty output",
			input:   "",
			wantErr: ErrNoNetworkDNS,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parsePacketDNS(tc.input)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("parsePacketDNS() err = %v, want %v (got %+v)", err, tc.wantErr, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("parsePacketDNS() unexpected err = %v", err)
			}
			if !slices.Equal(got.Servers, tc.want) || got.Source != "dhcp" {
				t.Fatalf("parsePacketDNS() = %+v, want servers=%v source=dhcp", got, tc.want)
			}
		})
	}
}

func TestParseWindowsDefaultGateway(t *testing.T) {
	multiRouteEN := `===========================================================================
Interface List
 12...aa bb cc dd ee ff ......Intel(R) Wi-Fi 6 AX201 160MHz
  1...........................Software Loopback Interface 1
===========================================================================

IPv4 Route Table
===========================================================================
Active Routes:
Network Destination        Netmask          Gateway       Interface  Metric
          0.0.0.0          0.0.0.0      192.0.2.1     192.0.2.10     55
          0.0.0.0          0.0.0.0    198.51.100.1  198.51.100.5     25
        127.0.0.0        255.0.0.0         On-link     127.0.0.1    331
===========================================================================
Persistent Routes:
  Network Address          Netmask  Gateway Address  Metric
          0.0.0.0          0.0.0.0      203.0.113.1  Default
===========================================================================
`
	onLinkVPNAndWifiTR := `===========================================================================
IPv4 Yol Tablosu
===========================================================================
Etkin Yollar:
Ağ Hedefi        Ağ Maskesi        Ağ Geçidi       Arabirim  Ölçüm
          0.0.0.0          0.0.0.0        Bağlantıda    198.51.100.2      5
          0.0.0.0          0.0.0.0      192.0.2.1     192.0.2.20     35
        127.0.0.0        255.0.0.0        Bağlantıda     127.0.0.1    331
===========================================================================
Kalıcı Yollar:
  Yok
`
	persistentOnly := `===========================================================================
IPv4 Route Table
===========================================================================
Active Routes:
Network Destination        Netmask          Gateway       Interface  Metric
        127.0.0.0        255.0.0.0         On-link     127.0.0.1    331
===========================================================================
Persistent Routes:
  Network Address          Netmask  Gateway Address  Metric
          0.0.0.0          0.0.0.0      203.0.113.1  Default
===========================================================================
`

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "picks lowest metric active default route",
			input: multiRouteEN,
			want:  "198.51.100.1",
		},
		{
			name:  "skips localized on-link route even with lower metric",
			input: onLinkVPNAndWifiTR,
			want:  "192.0.2.1",
		},
		{
			name:  "skips english on-link route",
			input: "          0.0.0.0          0.0.0.0         On-link     198.51.100.2     5\r\n          0.0.0.0          0.0.0.0      192.0.2.1     192.0.2.20    40\r\n",
			want:  "192.0.2.1",
		},
		{
			name:  "ignores unspecified 0.0.0.0 gateway",
			input: "          0.0.0.0          0.0.0.0         0.0.0.0     198.51.100.2     5\r\n          0.0.0.0          0.0.0.0      192.0.2.1     192.0.2.20    40\r\n",
			want:  "192.0.2.1",
		},
		{
			name:  "ignores persistent routes when no active default route exists",
			input: persistentOnly,
			want:  "",
		},
		{
			name:  "empty output",
			input: "",
			want:  "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseWindowsDefaultGateway(tc.input); got != tc.want {
				t.Fatalf("parseWindowsDefaultGateway() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestParseDarwinDefaultGateway(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name: "typical ipv4 default route",
			input: `   route to: default
destination: default
       mask: default
    gateway: 192.0.2.1
  interface: en0
      flags: <UP,GATEWAY,DONE,STATIC,PRCLONING,GLOBAL>
`,
			want: "192.0.2.1",
		},
		{
			name:  "link-local ipv6 with zone",
			input: "    gateway: fe80::1%en0\n  interface: en0\n",
			want:  "fe80::1%en0",
		},
		{
			name:  "non-ip link gateway ignored",
			input: "   route to: default\n    gateway: link#15\n  interface: utun3\n",
			want:  "",
		},
		{
			name:  "unspecified ipv4 gateway ignored",
			input: "   route to: default\n    gateway: 0.0.0.0\n  interface: en0\n",
			want:  "",
		},
		{
			name:  "unspecified ipv6 gateway ignored",
			input: "   route to: default\n    gateway: ::\n  interface: en0\n",
			want:  "",
		},
		{
			name:  "missing gateway line",
			input: "route: writing to routing socket: not in table\n",
			want:  "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseDarwinDefaultGateway(tc.input); got != tc.want {
				t.Fatalf("parseDarwinDefaultGateway() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestParseDarwinAirportCrossPlatform(t *testing.T) {
	fullProfiler := `Wi-Fi:

      Interfaces:
        en0:
          Card Type: Wi-Fi
          Status: Connected
          Current Network Information:
            HomeNet:
              PHY Mode: 802.11ax
              BSSID: 11:22:33:44:55:66
              Channel: 36 (5GHz, 80MHz)
              Signal / Noise: -52 dBm / -90 dBm
          Other Local Wi-Fi Networks:
            NeighborOne:
              PHY Mode: 802.11ax
              BSSID: aa:bb:cc:dd:ee:11
              Signal / Noise: -81 dBm / -92 dBm
            NeighborTwo:
              PHY Mode: 802.11n
              BSSID: aa:bb:cc:dd:ee:22
              Signal / Noise: -89 dBm / -95 dBm
`
	redactedProfiler := `Wi-Fi:
      Interfaces:
        en0:
          Current Network Information:
            <redacted>:
              BSSID: <redacted>
              Signal / Noise: -61 dBm / -91 dBm
          Other Local Wi-Fi Networks:
            NeighborOne:
              BSSID: aa:bb:cc:dd:ee:11
              Signal / Noise: -85 dBm / -94 dBm
`
	onlyNeighbors := `Wi-Fi:
      Interfaces:
        en0:
          Status: Off
          Other Local Wi-Fi Networks:
            NeighborOne:
              BSSID: aa:bb:cc:dd:ee:11
              Signal / Noise: -85 dBm / -94 dBm
`

	tests := []struct {
		name  string
		input string
		want  LinkStatus
	}{
		{
			name:  "stops before other local wifi networks",
			input: fullProfiler,
			want:  LinkStatus{BSSID: "11:22:33:44:55:66", RSSIDBM: -52},
		},
		{
			name:  "skips redacted bssid while keeping rssi",
			input: redactedProfiler,
			want:  LinkStatus{RSSIDBM: -61},
		},
		{
			name:  "does not pick up neighbor when disconnected",
			input: onlyNeighbors,
			want:  LinkStatus{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var st LinkStatus
			parseDarwinAirport(tc.input, &st)
			if st != tc.want {
				t.Fatalf("parseDarwinAirport() = %+v, want %+v", st, tc.want)
			}
		})
	}
}

func TestParseDarwinNetworkSetup(t *testing.T) {
	ports := `Hardware Port: USB 10/100/1000 LAN
Device: en5
Ethernet Address: 00:11:22:33:44:55

Hardware Port: Wi-Fi
Device: en0
Ethernet Address: aa:bb:cc:dd:ee:ff

Hardware Port: Thunderbolt Bridge
Device: bridge0
Ethernet Address: 66:77:88:99:aa:bb
`
	if got := parseDarwinHardwarePorts(ports); got != "en0" {
		t.Fatalf("parseDarwinHardwarePorts() = %q, want en0", got)
	}
	if got := parseDarwinHardwarePorts("Hardware Port: Ethernet\nDevice: en1\n"); got != "" {
		t.Fatalf("parseDarwinHardwarePorts(no wifi) = %q, want empty", got)
	}

	if !parseDarwinAirportPower("Wi-Fi Power (en0): On\n") {
		t.Fatal("expected power On to be true")
	}
	if parseDarwinAirportPower("Wi-Fi Power (en0): Off\n") {
		t.Fatal("expected power Off to be false")
	}

	for _, tc := range []struct {
		name  string
		input string
		want  LinkStatus
	}{
		{"connected", "Current Wi-Fi Network: OfficeNet\n", LinkStatus{SSID: "OfficeNet", Connected: true}},
		{"ssid with colon", "Current Wi-Fi Network: Cafe:Guest\n", LinkStatus{SSID: "Cafe:Guest", Connected: true}},
		{"not associated", "You are not associated with an AirPort network.\n", LinkStatus{Connected: false}},
		{"error text", "en0 is not a Wi-Fi interface.\n** Error: Error obtaining wireless information.\n", LinkStatus{}},
		{"warning first", "objc[1]: warning\nCurrent Wi-Fi Network: OfficeNet\n", LinkStatus{SSID: "OfficeNet", Connected: true}},
		{"redacted", "Current Wi-Fi Network: <redacted>\n", LinkStatus{PermissionDenied: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var st LinkStatus
			parseDarwinAirportNetwork(tc.input, &st)
			if st != tc.want {
				t.Fatalf("parseDarwinAirportNetwork() = %+v, want %+v", st, tc.want)
			}
		})
	}

	preferred := "Preferred networks on en0:\n\tHomeNet\n\tOffice_5G\n\tCafe Guest (5GHz)\n\tKafeçi\n\t\n"
	got := parseDarwinPreferredNetworks(preferred)
	if !slices.Equal(got, []string{"HomeNet", "Office_5G", "Cafe Guest (5GHz)", "Kafeçi"}) {
		t.Fatalf("parseDarwinPreferredNetworks() = %v, want [HomeNet Office_5G Cafe Guest (5GHz) Kafeçi]", got)
	}
	if strings.Join(parseDarwinPreferredNetworks("Preferred networks on en0:\n"), ",") != "" {
		t.Fatal("expected empty preferred networks list")
	}
}
