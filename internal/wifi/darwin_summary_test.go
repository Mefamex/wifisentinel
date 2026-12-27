package wifi

import "testing"

func TestParseDarwinSummary(t *testing.T) {
	summary := func(kind, active, ssid string) string {
		out := "<dictionary> {\n  BSSID : <redacted>\n  InterfaceType : " + kind + "\n  LinkStatusActive : " + active + "\n"
		if ssid != "" {
			out += "  SSID : " + ssid + "\n"
		}
		return out + "}\n"
	}
	for _, tc := range []struct {
		name, out, ssid   string
		connected, hidden bool
	}{
		{"name hidden", summary("WiFi", "TRUE", "<redacted>"), "", false, true},
		{"active Wi-Fi without a name line", summary("WiFi", "TRUE", ""), "", false, true},
		{"name readable", summary("WiFi", "TRUE", "Home : 5G"), "Home : 5G", true, false},
		{"link down", summary("WiFi", "FALSE", ""), "", false, false},
		{"wired interface", summary("Ethernet", "TRUE", ""), "", false, false},
		{"empty", "", "", false, false},
	} {
		var st LinkStatus
		parseDarwinSummary(tc.out, &st)
		if st.SSID != tc.ssid || st.Connected != tc.connected || st.PermissionDenied != tc.hidden {
			t.Errorf("%s: %+v", tc.name, st)
		}
	}
}
