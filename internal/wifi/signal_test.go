package wifi

import (
	"slices"
	"testing"
)

var _ VisibleSignalScanner = (*MockAdapter)(nil)

func TestParseNMCLIVisibleNetworks(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []VisibleNetwork
	}{
		{
			name:  "empty output returns non-nil empty slice",
			input: "",
			want:  []VisibleNetwork{},
		},
		{
			name:  "whitespace only returns non-nil empty slice",
			input: "   \n\r\n",
			want:  []VisibleNetwork{},
		},
		{
			name: "escaped colons in SSID",
			input: "Cafe\\:Guest:80\n" +
				"Home\\:5G\\:Main:50\n",
			want: []VisibleNetwork{
				{SSID: "Cafe:Guest", RSSIDBM: ApproxDBMFromPercent(80)},
				{SSID: "Home:5G:Main", RSSIDBM: ApproxDBMFromPercent(50)},
			},
		},
		{
			name: "multi-BSSID same SSID picks strongest case-insensitively",
			input: "Office:40\n" +
				"OFFICE:86\n" +
				"office:62\n" +
				"Guest:70\n",
			want: []VisibleNetwork{
				{SSID: "Office", RSSIDBM: ApproxDBMFromPercent(86)},
				{SSID: "Guest", RSSIDBM: ApproxDBMFromPercent(70)},
			},
		},
		{
			name: "unknown signal stays 0 and known signal overrides 0",
			input: "NoSig:\n" +
				"BadSig:--\n" +
				"Mixed:\n" +
				"Mixed:64\n" +
				"Mixed:--\n" +
				":95\n",
			want: []VisibleNetwork{
				{SSID: "NoSig", RSSIDBM: 0},
				{SSID: "BadSig", RSSIDBM: 0},
				{SSID: "Mixed", RSSIDBM: ApproxDBMFromPercent(64)},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := parseNMCLIVisibleNetworks(tc.input)
			if got == nil {
				t.Fatalf("parseNMCLIVisibleNetworks() = nil, want non-nil slice")
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("parseNMCLIVisibleNetworks() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestParseNetshVisibleNetworks(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []VisibleNetwork
	}{
		{
			name:  "empty output returns non-nil empty slice",
			input: "",
			want:  []VisibleNetwork{},
		},
		{
			name: "english multi-BSSID picks strongest and handles missing signal",
			input: "Interface name : Wi-Fi\r\n" +
				"There are 3 networks currently visible.\r\n\r\n" +
				"SSID 1 : OfficeNet\r\n" +
				"    Network type            : Infrastructure\r\n" +
				"    BSSID 1                 : aa:bb:cc:dd:ee:01\r\n" +
				"         Signal             : 52%\r\n" +
				"    BSSID 2                 : aa:bb:cc:dd:ee:02\r\n" +
				"         Signal             : 88%\r\n" +
				"    BSSID 3                 : aa:bb:cc:dd:ee:03\r\n" +
				"         Signal             : 70%\r\n\r\n" +
				"SSID 2 : \r\n" +
				"    BSSID 1                 : 11:22:33:44:55:01\r\n" +
				"         Signal             : 99%\r\n\r\n" +
				"SSID 3 : NoSignalNet\r\n" +
				"    Network type            : Infrastructure\r\n",
			want: []VisibleNetwork{
				{SSID: "OfficeNet", RSSIDBM: ApproxDBMFromPercent(88)},
				{SSID: "NoSignalNet", RSSIDBM: 0},
			},
		},
		{
			name: "turkish percent prefix and duplicate SSID",
			input: "Arabirim adı : Wi-Fi\r\n" +
				"Şu anda görünür durumda 2 ağ var.\r\n\r\n" +
				"SSID 1 : Kafe\r\n" +
				"    BSSID 1                 : aa:bb:cc:dd:ee:10\r\n" +
				"         Sinyal             : %60\r\n" +
				"    BSSID 2                 : aa:bb:cc:dd:ee:11\r\n" +
				"         Sinyal             : %87\r\n\r\n" +
				"SSID 2 : kafe\r\n" +
				"    BSSID 1                 : aa:bb:cc:dd:ee:12\r\n" +
				"         Sinyal             : %92\r\n",
			want: []VisibleNetwork{
				{SSID: "Kafe", RSSIDBM: ApproxDBMFromPercent(92)},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := parseNetshVisibleNetworks(tc.input)
			if got == nil {
				t.Fatalf("parseNetshVisibleNetworks() = nil, want non-nil slice")
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("parseNetshVisibleNetworks() = %+v, want %+v", got, tc.want)
			}
		})
	}
}
