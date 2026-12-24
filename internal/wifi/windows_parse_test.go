package wifi

import (
	"slices"
	"testing"
)

func TestParseNetshInterfacesCrossPlatform(t *testing.T) {
	tests := []struct {
		name          string
		input         string
		build         int
		wantBlocks    int
		wantConnected bool
		wantL2Link    string
		wantPermDeny  bool
		wantRadioOn   bool
		wantRFKill    bool
		wantRSSI      int
		wantKeys      map[string]string
	}{
		{
			// Realistic Windows 11 24H2 (build 26300) English output:
			// uses "AP BSSID" + "Rssi" and omits "Radio status".
			name: "win11 24h2 build 26300 english with AP BSSID RSSI and omitted radio status",
			input: "There is 1 interface on the system:\r\n\r\n" +
				"    Name                   : Wi-Fi\r\n" +
				"    Description            : Intel(R) Wi-Fi 6 AX201 160MHz\r\n" +
				"    GUID                   : 11111111-2222-3333-4444-555555555555\r\n" +
				"    Physical address       : 00:11:22:33:44:55\r\n" +
				"    Interface type         : Primary\r\n" +
				"    State                  : connected\r\n" +
				"    SSID                   : Office-5G\r\n" +
				"    AP BSSID               : 02:00:00:00:00:02\r\n" +
				"    Band                   : 5 GHz\r\n" +
				"    Channel                : 36\r\n" +
				"    Signal                 : 90%\r\n" +
				"    Rssi                   : -46\r\n" +
				"    Profile                : Office-5G\r\n",
			build:         26300,
			wantBlocks:    1,
			wantConnected: true,
			wantRadioOn:   true,
			wantRFKill:    false,
			wantRSSI:      -46,
			wantKeys: map[string]string{
				"name":    "Wi-Fi",
				"state":   "connected",
				"ssid":    "Office-5G",
				"bssid":   "02:00:00:00:00:02",
				"signal":  "90%",
				"rssi":    "-46",
				"profile": "Office-5G",
			},
		},
		{
			name: "turkish connected with percent prefix and multi-line radio on",
			input: "Sistemde 1 arabirim var:\r\n\r\n" +
				"    Ad                     : Wi-Fi\r\n" +
				"    Açıklama               : Intel(R) Wi-Fi 6 AX201 160MHz\r\n" +
				"    Durum                  : bağlı\r\n" +
				"    SSID                   : EvAgi\r\n" +
				"    AP BSSID               : 02:00:00:00:00:10\r\n" +
				"    Sinyal                 : %78\r\n" +
				"    Radyo durumu           : Donanım Açık\r\n" +
				"                             Yazılım Açık\r\n" +
				"    Profil                 : EvAgi\r\n",
			build:         26300,
			wantBlocks:    1,
			wantConnected: true,
			wantRadioOn:   true,
			wantRFKill:    false,
			wantRSSI:      ApproxDBMFromPercent(78),
			wantKeys: map[string]string{
				"name":    "Wi-Fi",
				"state":   "bağlı",
				"ssid":    "EvAgi",
				"bssid":   "02:00:00:00:00:10",
				"signal":  "%78",
				"profile": "EvAgi",
			},
		},
		{
			name: "english disconnected with multi-line software radio off",
			input: "There is 1 interface on the system:\r\n\r\n" +
				"    Name                   : Wi-Fi\r\n" +
				"    State                  : disconnected\r\n" +
				"    Radio status           : Hardware On\r\n" +
				"                             Software Off\r\n" +
				"    Hosted network status  : Not available\r\n",
			build:         26300,
			wantBlocks:    1,
			wantConnected: false,
			wantRadioOn:   false,
			wantRFKill:    false,
			wantKeys: map[string]string{
				"name":  "Wi-Fi",
				"state": "disconnected",
				"radio": "Hardware On Software Off",
			},
		},
		{
			name: "turkish disconnected with multi-line hardware radio off",
			input: "Sistemde 1 arabirim var:\r\n\r\n" +
				"    Ad                     : Wi-Fi\r\n" +
				"    Durum                  : bağlantı kesildi\r\n" +
				"    Radyo durumu           : Donanım Kapalı\r\n" +
				"                             Yazılım Açık\r\n",
			build:         26300,
			wantBlocks:    1,
			wantConnected: false,
			wantRadioOn:   false,
			wantRFKill:    true,
			wantKeys: map[string]string{
				"name":  "Wi-Fi",
				"state": "bağlantı kesildi",
				"radio": "Donanım Kapalı Yazılım Açık",
			},
		},
		{
			name: "win11 24h2 connected with redacted empty SSID sets PermissionDenied",
			input: "There is 1 interface on the system:\r\n\r\n" +
				"    Name                   : Wi-Fi\r\n" +
				"    State                  : connected\r\n",
			build:         26300,
			wantBlocks:    1,
			wantConnected: false,
			wantPermDeny:  true,
			wantRadioOn:   true,
			wantKeys: map[string]string{
				"name":  "Wi-Fi",
				"state": "connected",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			blocks := parseNetshInterfaces(tc.input)
			if len(blocks) != tc.wantBlocks {
				t.Fatalf("parseNetshInterfaces() len = %d, want %d: %#v", len(blocks), tc.wantBlocks, blocks)
			}
			b := blocks[0]
			for k, want := range tc.wantKeys {
				if got := b[k]; got != want {
					t.Errorf("block[%q] = %q, want %q", k, got, want)
				}
			}
			st := parseNetshInterfaceStatus(tc.input, "", tc.build)
			if st.Connected != tc.wantConnected || st.L2Link != tc.wantL2Link || st.PermissionDenied != tc.wantPermDeny {
				t.Errorf("status = {Connected:%v L2Link:%q PermDeny:%v}, want {%v %q %v}",
					st.Connected, st.L2Link, st.PermissionDenied, tc.wantConnected, tc.wantL2Link, tc.wantPermDeny)
			}
			if st.RadioOn != tc.wantRadioOn || st.RFKillBlocked != tc.wantRFKill {
				t.Errorf("radio = (%v, %v), want (%v, %v)", st.RadioOn, st.RFKillBlocked, tc.wantRadioOn, tc.wantRFKill)
			}
			if st.RSSIDBM != tc.wantRSSI {
				t.Errorf("RSSIDBM = %d, want %d", st.RSSIDBM, tc.wantRSSI)
			}
		})
	}
}

func TestUnknownLocaleFailSafeInventedLanguage(t *testing.T) {
	// Invented language with universal SSID present: must fail-safe to Connected=true,
	// RadioOn=true, and must not mark L2Link=unknown_locale or PermissionDenied.
	withSSID := "Invented header:\r\n\r\n" +
		"    Schnittx               : Wi-Fi\r\n" +
		"    Zustandx               : foo\r\n" +
		"    SSID                   : MyNet\r\n" +
		"    BSSID                  : 02:00:00:00:00:99\r\n" +
		"    Rssi                   : -58\r\n" +
		"    Funkx                  : bar\r\n" +
		"                             baz\r\n"

	stWithSSID := parseNetshInterfaceStatus(withSSID, "", 26300)
	if !stWithSSID.Connected {
		t.Fatalf("invented locale with SSID: Connected = false, want true (status=%+v)", stWithSSID)
	}
	if stWithSSID.SSID != "MyNet" || stWithSSID.BSSID != "02:00:00:00:00:99" || stWithSSID.RSSIDBM != -58 {
		t.Fatalf("invented locale with SSID parsed unexpected fields: %+v", stWithSSID)
	}
	if !stWithSSID.RadioOn || stWithSSID.RFKillBlocked {
		t.Fatalf("invented locale radio = (%v, %v), want fail-safe (true, false)", stWithSSID.RadioOn, stWithSSID.RFKillBlocked)
	}
	if stWithSSID.L2Link != "" || stWithSSID.PermissionDenied {
		t.Fatalf("invented locale with SSID: L2Link=%q PermDeny=%v, want empty/false", stWithSSID.L2Link, stWithSSID.PermissionDenied)
	}

	// Invented language without recognized SSID: must NOT claim disconnected
	// for recovery; must set L2Link=unknown_locale, RadioOn=true, RFKillBlocked=false.
	withoutSSID := "Invented header:\r\n\r\n" +
		"    Schnittx               : Wi-Fi\r\n" +
		"    Zustandx               : foo\r\n" +
		"    Netzx                  : MyNet\r\n" +
		"    Funkx                  : bar\r\n"

	stWithoutSSID := parseNetshInterfaceStatus(withoutSSID, "", 26300)
	if stWithoutSSID.Connected {
		t.Fatalf("invented locale without SSID: Connected = true, want false")
	}
	if stWithoutSSID.L2Link != L2LinkUnknownLocale {
		t.Fatalf("invented locale without SSID: L2Link = %q, want %q", stWithoutSSID.L2Link, L2LinkUnknownLocale)
	}
	if !stWithoutSSID.RadioOn || stWithoutSSID.RFKillBlocked {
		t.Fatalf("invented locale without SSID radio = (%v, %v), want fail-safe (true, false)", stWithoutSSID.RadioOn, stWithoutSSID.RFKillBlocked)
	}
	if stWithoutSSID.PermissionDenied {
		t.Fatalf("invented locale without SSID must not set PermissionDenied")
	}

	// Known English State label with an unlisted state value and no SSID means
	// the locale IS recognized, so treat it as disconnected (not unknown_locale).
	knownKeyUnknownVal := "There is 1 interface on the system:\r\n\r\n" +
		"    Name                   : Wi-Fi\r\n" +
		"    State                  : not ready\r\n"
	stKnownKey := parseNetshInterfaceStatus(knownKeyUnknownVal, "", 26300)
	if stKnownKey.Connected || stKnownKey.L2Link != "" || !stKnownKey.RadioOn {
		t.Fatalf("known key with unlisted state = %+v, want Connected=false L2Link=\"\" RadioOn=true", stKnownKey)
	}

	// Empty output or "no wireless interface" message must NOT be tagged unknown_locale.
	for _, benign := range []string{"", "There is no wireless interface on the system.\r\n"} {
		st := parseNetshInterfaceStatus(benign, "", 26300)
		if st.L2Link != "" {
			t.Errorf("parseNetshInterfaceStatus(%q).L2Link = %q, want empty", benign, st.L2Link)
		}
	}
}

func TestClassifyNetshStateThreeWay(t *testing.T) {
	tests := []struct {
		state string
		want  netshConnState
	}{
		{"connected", connStateConnected},
		{" Connected ", connStateConnected},
		{"bağlı", connStateConnected},
		{"Bağlandı", connStateConnected},

		{"disconnected", connStateDisconnected},
		{"disconnecting", connStateDisconnected},
		{"associating", connStateDisconnected},
		{"authenticating", connStateDisconnected},
		{"bağlı değil", connStateDisconnected},
		{"bağlantı kesildi", connStateDisconnected},
		{"bağlantı kesiliyor", connStateDisconnected},
		{"ilişkilendiriliyor", connStateDisconnected},
		{"kimlik doğrulanıyor", connStateDisconnected},

		{"", connStateUnknown},
		{"foo", connStateUnknown},
		{"Zustandx", connStateUnknown},
	}

	for _, tc := range tests {
		if got := classifyNetshState(tc.state); got != tc.want {
			t.Errorf("classifyNetshState(%q) = %v, want %v", tc.state, got, tc.want)
		}
		wantBool := tc.want == connStateConnected
		if got := isConnectedState(tc.state); got != wantBool {
			t.Errorf("isConnectedState(%q) = %v, want %v", tc.state, got, wantBool)
		}
	}
}

func TestSelectInterfaceBlockMultiAdapterCrossPlatform(t *testing.T) {
	multiEN := "There are 2 interfaces on the system:\r\n\r\n" +
		"    Name                   : Wi-Fi\r\n" +
		"    State                  : disconnected\r\n" +
		"    Radio status           : Hardware On\r\n" +
		"                             Software Off\r\n\r\n" +
		"    Name                   : Wi-Fi 2\r\n" +
		"    State                  : connected\r\n" +
		"    SSID                   : ExampleNet\r\n" +
		"    AP BSSID               : 02:00:00:00:00:22\r\n" +
		"    Signal                 : 88%\r\n"

	if got := selectInterfaceBlock(multiEN, ""); got["name"] != "Wi-Fi 2" || got["ssid"] != "ExampleNet" {
		t.Fatalf("empty device picked %#v, want Wi-Fi 2 / ExampleNet", got)
	}
	if got := selectInterfaceBlock(multiEN, "wi-fi"); got["name"] != "Wi-Fi" || got["ssid"] != "" {
		t.Fatalf("explicit device 'wi-fi' picked %#v, want disconnected Wi-Fi", got)
	}
	if on, rfkill := parseRadioStatus(selectInterfaceBlock(multiEN, "Wi-Fi")["radio"]); on || rfkill {
		t.Fatalf("Wi-Fi radio status = (%v, %v), want (false, false)", on, rfkill)
	}
	// Unknown explicit device on a recognized-locale multi-adapter output must not trigger unknown_locale.
	stMissing := parseNetshInterfaceStatus(multiEN, "Unknown", 26300)
	if stMissing.Connected || stMissing.L2Link != "" {
		t.Fatalf("unknown explicit device status = %+v, want Connected=false L2Link=\"\"", stMissing)
	}
}

func TestParseNetshProfilesCrossPlatform(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []string
	}{
		{
			name: "english with duplicates and none",
			input: "Profiles on interface Wi-Fi:\r\n\r\n" +
				"Group policy profiles (read only)\r\n" +
				"---------------------------------\r\n" +
				"    <None>\r\n\r\n" +
				"User profiles\r\n" +
				"-------------\r\n" +
				"    All User Profile     : HomeWiFi\r\n" +
				"    All User Profile     : Office-5G\r\n" +
				"    All User Profile     : HomeWiFi\r\n" +
				"    Current User Profile : CafeNet\r\n" +
				"    All User Profile     : <None>\r\n" +
				"    Unrelated Header     : Ignored\r\n",
			want: []string{"HomeWiFi", "Office-5G", "CafeNet"},
		},
		{
			name: "turkish with yok",
			input: "Wi-Fi arabirimindeki profiller:\r\n\r\n" +
				"Grup ilkesi profilleri (salt okunur)\r\n" +
				"    <Yok>\r\n\r\n" +
				"Kullanıcı profilleri\r\n" +
				"    Tüm Kullanıcı Profili     : EvAgi\r\n" +
				"    Geçerli Kullanıcı Profili : Okul-WiFi\r\n" +
				"    Tüm Kullanıcı Profili     : <Yok>\r\n",
			want: []string{"EvAgi", "Okul-WiFi"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := parseNetshProfiles(tc.input)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("parseNetshProfiles() = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestParseProfileSSIDAndWindowsBuildCrossPlatform(t *testing.T) {
	en := "Profile CorpProfile on interface Wi-Fi:\r\n    SSID name              : \"Corp-WiFi\"\r\n"
	tr := "Wi-Fi arabirimindeki EvProfil profili:\r\n    SSID adı               : \"Ev-5G\"\r\n"
	if got := parseProfileSSID(en); got != "Corp-WiFi" {
		t.Errorf("parseProfileSSID(en) = %q, want Corp-WiFi", got)
	}
	if got := parseProfileSSID(tr); got != "Ev-5G" {
		t.Errorf("parseProfileSSID(tr) = %q, want Ev-5G", got)
	}
	if got := parseProfileSSID(""); got != "" {
		t.Errorf("parseProfileSSID(\"\") = %q, want empty", got)
	}

	builds := map[string]int{
		"\r\nMicrosoft Windows [Version 10.0.26100.1742]\r\n": 26100,
		"Microsoft Windows [Version 10.0.26300.10251]":        26300,
		"Microsoft Windows [Sürüm 10.0.26100.2605]":           26100,
		"Microsoft Windows [Version 10.0.22631.4602]":         22631,
		"garbage": 0,
	}
	for in, want := range builds {
		if got := parseWindowsBuild(in); got != want {
			t.Errorf("parseWindowsBuild(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestParseNetshVisibleSSIDsCrossPlatform(t *testing.T) {
	out := "Interface name : Wi-Fi\r\n" +
		"There are 4 networks currently visible.\r\n\r\n" +
		"SSID 1 : HomeNet\r\n" +
		"    Network type            : Infrastructure\r\n\r\n" +
		"SSID 2 : \r\n" +
		"    Network type            : Infrastructure\r\n\r\n" +
		"SSID 3 : homenet\r\n" +
		"    Network type            : Infrastructure\r\n\r\n" +
		"SSID 4 : Cafe:Guest\r\n"
	got := parseNetshVisibleSSIDs(out)
	want := []string{"HomeNet", "Cafe:Guest"}
	if !slices.Equal(got, want) {
		t.Fatalf("parseNetshVisibleSSIDs() = %#v, want %#v", got, want)
	}
	if empty := parseNetshVisibleSSIDs(""); empty == nil || len(empty) != 0 {
		t.Fatalf("parseNetshVisibleSSIDs(\"\") = %#v, want non-nil empty slice", empty)
	}
}

func TestParseNetshKnownStateLabelUnlistedValueNotUnknownLocale(t *testing.T) {
	cases := []struct {
		name  string
		input string
	}{
		{
			name: "english known State label with unlisted value",
			input: "There is 1 interface on the system:\r\n\r\n" +
				"    Name                   : Wi-Fi\r\n" +
				"    State                  : not ready\r\n" +
				"    Radio status           : Hardware On\r\n" +
				"                             Software On\r\n",
		},
		{
			name: "turkish known Durum label with unlisted value",
			input: "Sistemde 1 arabirim var:\r\n\r\n" +
				"    Ad                     : Wi-Fi\r\n" +
				"    Durum                  : hazırlanıyor\r\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := parseNetshInterfaceStatus(tc.input, "Wi-Fi", 26300)
			if st.Connected {
				t.Errorf("Connected = true, want false")
			}
			if st.L2Link == L2LinkUnknownLocale {
				t.Errorf("L2Link = %q, must not be unknown_locale when State/Durum label is recognized", st.L2Link)
			}
		})
	}
}
