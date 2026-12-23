//go:build windows

package wifi

import "testing"

func TestParseNetshInterfaces(t *testing.T) {
	englishInput := `
There is 1 interface on the system:

    Name                   : Wi-Fi
    Description            : Intel(R) Wi-Fi 6 AX201 160MHz
    GUID                   : 11111111-2222-3333-4444-555555555555
    Physical address       : 00:11:22:33:44:55
    State                  : connected
    SSID                   : TestNet
    BSSID                  : aa:bb:cc:dd:ee:ff
    Network type           : Infrastructure
    Radio type             : 802.11ax
    Signal                 : 87%
    Profile                : TestNet

    Hosted network status  : Not available
`

	turkishInput := `
There is 1 interface on the system:

    Ad                     : Wi-Fi
    Durum                  : bağlı
    SSID                   : EvAgi
    BSSID                  : aa:bb:cc:dd:ee:ff
    Sinyal                 : 70%
    Profil                 : EvAgi
`

	tests := []struct {
		name     string
		input    string
		wantLen  int
		wantKeys map[string]string
		absent   []string
	}{
		{
			name:    "english output",
			input:   englishInput,
			wantLen: 1,
			wantKeys: map[string]string{
				"name":    "Wi-Fi",
				"state":   "connected",
				"ssid":    "TestNet",
				"bssid":   "aa:bb:cc:dd:ee:ff",
				"signal":  "87%",
				"profile": "TestNet",
			},
			absent: []string{"description"},
		},
		{
			name:    "turkish output",
			input:   turkishInput,
			wantLen: 1,
			wantKeys: map[string]string{
				"name":    "Wi-Fi",
				"state":   "bağlı",
				"ssid":    "EvAgi",
				"bssid":   "aa:bb:cc:dd:ee:ff",
				"signal":  "70%",
				"profile": "EvAgi",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			blocks := parseNetshInterfaces(tc.input)
			if len(blocks) != tc.wantLen {
				t.Fatalf("parseNetshInterfaces() returned %d blocks, want %d: %#v", len(blocks), tc.wantLen, blocks)
			}
			block := blocks[0]
			for key, want := range tc.wantKeys {
				if got := block[key]; got != want {
					t.Errorf("block[%q] = %q, want %q", key, got, want)
				}
			}
			for _, key := range tc.absent {
				if _, ok := block[key]; ok {
					t.Errorf("block[%q] present, want dropped", key)
				}
			}
		})
	}
}

func TestFirstInterfaceBlock(t *testing.T) {
	twoInterfaces := `
Name : First
State : disconnected

Name : Second
State : connected
SSID : Second
`

	tests := []struct {
		name       string
		input      string
		wantBlocks int // len of parseNetshInterfaces output; -1 skips this check
		wantMapLen int // len of returned map; -1 skips this check
		wantName   string
	}{
		{name: "empty", input: "", wantBlocks: 0, wantMapLen: 0, wantName: ""},
		{name: "disconnected first connected second", input: twoInterfaces, wantBlocks: 2, wantMapLen: -1, wantName: "Second"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.wantBlocks >= 0 {
				if blocks := parseNetshInterfaces(tc.input); len(blocks) != tc.wantBlocks {
					t.Fatalf("parseNetshInterfaces() returned %d blocks, want %d: %#v", len(blocks), tc.wantBlocks, blocks)
				}
			}
			m := firstInterfaceBlock(tc.input)
			if m == nil {
				t.Fatal("firstInterfaceBlock() returned nil map, want empty non-nil map")
			}
			if tc.wantMapLen >= 0 && len(m) != tc.wantMapLen {
				t.Fatalf("len(firstInterfaceBlock(%q)) = %d, want %d", tc.input, len(m), tc.wantMapLen)
			}
			if got := m["name"]; got != tc.wantName {
				t.Fatalf("firstInterfaceBlock()[name] = %q, want %q", got, tc.wantName)
			}
		})
	}
}

func TestIsConnectedState(t *testing.T) {
	tests := []struct {
		name  string
		state string
		want  bool
	}{
		{name: "connected", state: "connected", want: true},
		{name: "padded mixed case", state: " Connected ", want: true},
		{name: "disconnected", state: "disconnected", want: false},
		{name: "turkish connected", state: "bağlı", want: true},
		{name: "turkish disconnected", state: "bağlantı kesildi", want: false},
		{name: "empty", state: "", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isConnectedState(tc.state); got != tc.want {
				t.Fatalf("isConnectedState(%q) = %v, want %v", tc.state, got, tc.want)
			}
		})
	}
}

func TestParsePercent(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  int
	}{
		{name: "percent", input: "87%", want: 87},
		{name: "space before percent suffix fails", input: " 5 % ", want: -1},
		{name: "not a number", input: "abc", want: -1},
		{name: "hundred", input: "100%", want: 100},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := parsePercent(tc.input); got != tc.want {
				t.Fatalf("parsePercent(%q) = %d, want %d", tc.input, got, tc.want)
			}
		})
	}
}

func TestNormalizeNetshKey(t *testing.T) {
	tests := []struct {
		name string
		key  string
		want string
	}{
		{name: "name", key: "name", want: "name"},
		{name: "ad", key: "ad", want: "name"},
		{name: "durum", key: "durum", want: "state"},
		{name: "sinyal", key: "sinyal", want: "signal"},
		{name: "radyo durumu", key: "radyo durumu", want: "radio"},
		{name: "description", key: "description", want: ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizeNetshKey(tc.key); got != tc.want {
				t.Fatalf("normalizeNetshKey(%q) = %q, want %q", tc.key, got, tc.want)
			}
		})
	}
}

// Captured from `netsh wlan show interfaces` on Windows 11 (build 26300),
// identifying values replaced. Newer builds print "AP BSSID" and "Rssi".
const netshInterfacesWin11 = `
There is 1 interface on the system:

    Name                   : Wi-Fi
    Description            : Intel(R) Wi-Fi 6 AX201 160MHz
    State                  : connected
    SSID                   : ExampleNet
    AP BSSID               : 02:00:00:00:00:02
    Band                   : 2.4 GHz
    Signal                 : 90%
    Rssi                   : -46
    Profile                : ExampleNet
`

func TestParseNetshInterfacesAPBSSIDAndRSSI(t *testing.T) {
	block := firstInterfaceBlock(netshInterfacesWin11)
	if got := block["bssid"]; got != "02:00:00:00:00:02" {
		t.Errorf("bssid = %q, want value from \"AP BSSID\"", got)
	}
	if dbm, ok := parseRSSI(block["rssi"]); !ok || dbm != -46 {
		t.Errorf("rssi = %d, %v; want -46, true", dbm, ok)
	}
}

func TestParseRSSI(t *testing.T) {
	cases := []struct {
		in   string
		want int
		ok   bool
	}{
		{"-46", -46, true},
		{" -90 ", -90, true},
		{"", 0, false},
		{"0", 0, false},
		{"46", 0, false},
		{"-200", 0, false},
		{"n/a", 0, false},
	}
	for _, c := range cases {
		got, ok := parseRSSI(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("parseRSSI(%q) = %d, %v; want %d, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestParseWindowsBuild(t *testing.T) {
	cases := map[string]int{
		"\r\nMicrosoft Windows [Version 10.0.26100.1742]\r\n": 26100,
		"Microsoft Windows [Version 10.0.26300.9974]":         26300,
		"Microsoft Windows [Version 10.0.22631.4602]":         22631,
		"Microsoft Windows [Sürüm 10.0.26100.2605]":           26100,
		"Microsoft Windows [Version 10.0.19045]":              19045,
		"garbage":                                             0,
		"":                                                    0,
	}
	for in, want := range cases {
		if got := parseWindowsBuild(in); got != want {
			t.Errorf("parseWindowsBuild(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestParseRadioStatus(t *testing.T) {
	cases := []struct {
		name        string
		in          string
		wantRadioOn bool
		wantRFKill  bool
	}{
		{"empty (Win11 24H2+)", "", true, false},
		{"english on", "Hardware On Software On", true, false},
		{"english hw off", "Hardware Off Software On", false, true},
		{"english sw off", "Hardware On Software Off", false, false},
		{"turkish hw off", "Donanım Kapalı Yazılım Açık", false, true},
		{"turkish sw off", "Donanım Açık Yazılım Kapalı", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			on, rfkill := parseRadioStatus(tc.in)
			if on != tc.wantRadioOn || rfkill != tc.wantRFKill {
				t.Errorf("parseRadioStatus(%q) = (%v, %v), want (%v, %v)", tc.in, on, rfkill, tc.wantRadioOn, tc.wantRFKill)
			}
		})
	}
}

func TestParseProfileSSID(t *testing.T) {
	en := `
Profile CorpProfile on interface Wi-Fi:
Connectivity settings
    Number of SSIDs        : 1
    SSID name              : "Corp-WiFi"
    Network type           : Infrastructure
`
	tr := `
Wi-Fi arabirimindeki EvProfil profili:
Bağlantı ayarları
    SSID sayısı            : 1
    SSID adı               : "Ev-5G"
`
	if got := parseProfileSSID(en); got != "Corp-WiFi" {
		t.Errorf("english parseProfileSSID = %q, want Corp-WiFi", got)
	}
	if got := parseProfileSSID(tr); got != "Ev-5G" {
		t.Errorf("turkish parseProfileSSID = %q, want Ev-5G", got)
	}
	if got := parseProfileSSID(""); got != "" {
		t.Errorf("empty parseProfileSSID = %q, want empty", got)
	}
}

func TestWindows24H2LocationPermissionDetection(t *testing.T) {
	if isLocationPermissionMissing("disconnected", "", 26300) {
		t.Error("normal disconnected interface on Win11 24H2 must not be treated as PermissionDenied")
	}
	if isLocationPermissionMissing("bağlantı kesildi", "", 26300) {
		t.Error("Turkish disconnected interface on Win11 24H2 must not be treated as PermissionDenied")
	}
	if !isLocationPermissionMissing("connected", "", 26300) {
		t.Error("connected interface with redacted/empty SSID on Win11 24H2 should be PermissionDenied")
	}
	if !isLocationPermissionMissing("bağlı", "", 26100) {
		t.Error("Turkish connected interface with empty SSID on Win11 24H2 should be PermissionDenied")
	}
	if isLocationPermissionMissing("connected", "MyWiFi", 26300) {
		t.Error("connected interface with visible SSID must not be PermissionDenied")
	}
	if isLocationPermissionMissing("connected", "", 22631) {
		t.Error("pre-24H2 build should not trigger 24H2 location check")
	}
}

func TestParseNetshInterfacesMultiLineRadioStatus(t *testing.T) {
	enSwOff := `
There is 1 interface on the system:

    Name                   : Wi-Fi
    State                  : disconnected
    Radio status           : Hardware On
                             Software Off
    Hosted network status  : Not available
`
	trSwOff := `
Sistemde 1 arabirim var:

    Ad                     : Wi-Fi
    Durum                  : bağlantı kesildi
    Radyo durumu           : Donanım Açık
                             Yazılım Kapalı
`
	enHwOff := `
There is 1 interface on the system:

    Name                   : Wi-Fi
    State                  : disconnected
    Radio status           : Hardware Off
                             Software On
`

	cases := []struct {
		name        string
		input       string
		wantRadioOn bool
		wantRFKill  bool
	}{
		{"english software off on second line", enSwOff, false, false},
		{"turkish software off on second line", trSwOff, false, false},
		{"english hardware off on first line", enHwOff, false, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			block := firstInterfaceBlock(tc.input)
			on, rfkill := parseRadioStatus(block["radio"])
			if on != tc.wantRadioOn || rfkill != tc.wantRFKill {
				t.Errorf("parseRadioStatus(%q) = (%v, %v), want (%v, %v)", block["radio"], on, rfkill, tc.wantRadioOn, tc.wantRFKill)
			}
		})
	}
}

func TestSelectInterfaceBlock(t *testing.T) {
	twoInterfaces := `
There are 2 interfaces on the system:

    Name                   : Wi-Fi
    State                  : disconnected

    Name                   : Wi-Fi 2
    State                  : connected
    SSID                   : ExampleNet
`
	if got := selectInterfaceBlock(twoInterfaces, ""); got["name"] != "Wi-Fi 2" {
		t.Errorf("empty device selected %q, want Wi-Fi 2", got["name"])
	}
	if got := selectInterfaceBlock(twoInterfaces, "wi-fi"); got["name"] != "Wi-Fi" || got["ssid"] != "" {
		t.Errorf("explicit device 'wi-fi' got %#v, want Wi-Fi with empty SSID", got)
	}
	if got := selectInterfaceBlock(twoInterfaces, "Wi-Fi 2"); got["ssid"] != "ExampleNet" {
		t.Errorf("explicit device 'Wi-Fi 2' got ssid=%q, want ExampleNet", got["ssid"])
	}
	if got := selectInterfaceBlock(twoInterfaces, "NonExistent"); len(got) != 0 {
		t.Errorf("unknown device got %#v, want empty map", got)
	}
}

func TestParseNetshProfiles(t *testing.T) {
	en := `
Profiles on interface Wi-Fi:

Group policy profiles (read only)
---------------------------------
    <None>

User profiles
-------------
    All User Profile     : HomeWiFi
    All User Profile     : Office-5G
    All User Profile     : HomeWiFi
    Current User Profile : CafeNet
    All User Profile     : <None>
    Unrelated Header     : ShouldBeIgnored
`
	tr := `
Wi-Fi arabirimindeki profiller:

Grup ilkesi profilleri (salt okunur)
------------------------------------
    <Yok>

Kullanıcı profilleri
--------------------
    Tüm Kullanıcı Profili : EvAgi
    Geçerli Kullanıcı Profili : Okul-WiFi
    Tüm Kullanıcı Profili : <Yok>
`

	gotEN := parseNetshProfiles(en)
	wantEN := []string{"HomeWiFi", "Office-5G", "CafeNet"}
	if len(gotEN) != len(wantEN) {
		t.Fatalf("english parseNetshProfiles = %#v, want %#v", gotEN, wantEN)
	}
	for i := range wantEN {
		if gotEN[i] != wantEN[i] {
			t.Errorf("english[%d] = %q, want %q", i, gotEN[i], wantEN[i])
		}
	}

	gotTR := parseNetshProfiles(tr)
	wantTR := []string{"EvAgi", "Okul-WiFi"}
	if len(gotTR) != len(wantTR) {
		t.Fatalf("turkish parseNetshProfiles = %#v, want %#v", gotTR, wantTR)
	}
	for i := range wantTR {
		if gotTR[i] != wantTR[i] {
			t.Errorf("turkish[%d] = %q, want %q", i, gotTR[i], wantTR[i])
		}
	}
}
