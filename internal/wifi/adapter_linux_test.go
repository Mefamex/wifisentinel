//go:build linux

package wifi

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseIWLink(t *testing.T) {
	connectedInput := `Connected to aa:bb:cc:dd:ee:ff (on wlan0)
SSID: TestNet
freq: 5180
RX: 123 bytes (4 packets)
signal: -61 dBm
rx bitrate: 433.3 MBit/s`

	badSignalInput := `Connected to aa:bb:cc:dd:ee:ff (on wlan0)
SSID: TestNet
freq: 5180
RX: 123 bytes (4 packets)
signal: n/a dBm
rx bitrate: 433.3 MBit/s`

	ssidSpacesInput := `Connected to aa:bb:cc:dd:ee:ff (on wlan0)
SSID: My Home Wifi`

	tests := []struct {
		name  string
		input string
		want  LinkStatus
	}{
		{
			name:  "connected",
			input: connectedInput,
			want: LinkStatus{
				Connected: true,
				SSID:      "TestNet",
				RSSIDBM:   -61,
				BSSID:     "aa:bb:cc:dd:ee:ff",
			},
		},
		{
			name:  "not connected",
			input: "Not connected.\n",
			want:  LinkStatus{},
		},
		{
			name:  "bad signal",
			input: badSignalInput,
			want: LinkStatus{
				Connected: true,
				SSID:      "TestNet",
				BSSID:     "aa:bb:cc:dd:ee:ff",
			},
		},
		{
			name:  "ssid with spaces",
			input: ssidSpacesInput,
			want: LinkStatus{
				Connected: true,
				SSID:      "My Home Wifi",
				BSSID:     "aa:bb:cc:dd:ee:ff",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var st LinkStatus
			parseIWLink(tc.input, &st)
			if st != tc.want {
				t.Fatalf("parseIWLink() = %+v, want %+v", st, tc.want)
			}
		})
	}
}

// fakeTools puts scripted nmcli and iw first in PATH and returns the file that
// records the nmcli calls.
func fakeTools(t *testing.T, state, iw string) string {
	t.Helper()
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	nmcli := `#!/bin/sh
echo "$*" >> "` + calls + `"
case "$*" in
*GENERAL.STATE,GENERAL.CONNECTION*) printf '%s\n' "GENERAL.STATE:` + state + `" 'GENERAL.CONNECTION:Home\: profile';;
*802-11-wireless.ssid*) [ "$5" = "Home: profile" ] && printf '%s\n' 'Home\:Net';;
*"radio wifi"*) echo enabled;;
esac
`
	for name, body := range map[string]string{"nmcli": nmcli, "iw": "#!/bin/sh\n" + iw + "\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return calls
}

func TestStatusWithoutIWLink(t *testing.T) {
	for _, c := range []struct{ name, state, iw, want string }{
		{"still connecting", "50 (connecting (configuring))", "echo Not connected.", ""},
		{"disconnected", "30 (disconnected)", "echo Not connected.", ""},
		{"failed", "120 (connection failed)", "exit 1", ""},
		{"waiting for an address, no iw", "70 (connecting (getting IP configuration))", "exit 127", "Home:Net"},
		{"connected, no iw", "100 (connected)", "exit 127", "Home:Net"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fakeTools(t, c.state, c.iw)
			st, err := (&linuxAdapter{}).Status(context.Background(), "wifitest0")
			if err != nil {
				t.Fatal(err)
			}
			if st.SSID != c.want || st.Connected != (c.want != "") {
				t.Fatalf("ssid=%q connected=%v, want ssid=%q", st.SSID, st.Connected, c.want)
			}
		})
	}
}

func TestRenewDHCPChangesTheTimeoutEveryTime(t *testing.T) {
	calls := fakeTools(t, "100 (connected)", "exit 1")
	a := &linuxAdapter{}
	for i := 0; i < 12; i++ {
		if err := a.RenewDHCP(context.Background(), "wifitest0"); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	last, n := "", 0
	for _, line := range strings.Split(string(data), "\n") {
		value, ok := strings.CutPrefix(line, "device modify wifitest0 ipv4.dhcp-timeout ")
		if !ok {
			continue
		}
		if n++; value == last {
			t.Fatalf("same timeout %s twice: NetworkManager would not renew", value)
		}
		last = value
	}
	if n != 12 {
		t.Fatalf("%d renewals, want 12", n)
	}
}

func TestRenewDHCPLeavesARunningConnectAlone(t *testing.T) {
	calls := fakeTools(t, "70 (connecting (getting IP configuration))", "exit 1")
	if err := (&linuxAdapter{}).RenewDHCP(context.Background(), "wifitest0"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(calls)
	if s := string(data); strings.Contains(s, "modify") || strings.Contains(s, "up id") {
		t.Fatalf("interfered with NetworkManager: %s", s)
	}
}

// iw prints every byte outside printable ASCII as \xNN.
func TestParseIWLinkDecodesEscapedNames(t *testing.T) {
	for printed, want := range map[string]string{
		`Kafe\xc3\xa7i`:      "Kafeçi",
		`\xc4\xb0stanbul Ev`: "İstanbul Ev",
		`\x20padded\x20`:     " padded ",
		`C:\x5cxc3`:          `C:\xc3`,
		`half \xc`:           `half \xc`,
		`not hex \xzz`:       `not hex \xzz`,
		`old iw: Kafeçi`:     "old iw: Kafeçi",
	} {
		var st LinkStatus
		parseIWLink("Connected to aa:bb:cc:dd:ee:ff (on wlan0)\n\tSSID: "+printed+"\n", &st)
		if st.SSID != want {
			t.Errorf("SSID %s = %q, want %q", printed, st.SSID, want)
		}
	}
}

// An empty scan means "nothing in range"; nil would mean "unknown".
func TestEmptyScanIsNotUnknown(t *testing.T) {
	fakeTools(t, "30 (disconnected)", "exit 1")
	got, err := (&linuxAdapter{}).VisibleSSIDs(context.Background(), "wifitest0")
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("got %#v, %v; want an empty, non-nil list", got, err)
	}
}
