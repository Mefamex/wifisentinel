package wifi

import "testing"

// A Turkish console answers in code page 857: \x8d is ı, \xa7 is ğ.
func TestNetshCP857(t *testing.T) {
	const out = "    Ad                     : Wi-Fi\n" +
		"    Durum                  : ba\xa7l\x8d\n" +
		"    SSID                   : Ev A\xa7\x8d\n" +
		"    Radyo durumu           : Donan\x8dm A\x87\x8dk\n" +
		"                             Yaz\x8dl\x8dm Kapal\x8d\n"
	blocks := parseNetshInterfaces(out)
	if len(blocks) != 1 {
		t.Fatalf("blocks = %d", len(blocks))
	}
	b := blocks[0]
	if classifyNetshState(b["state"]) != connStateConnected {
		t.Errorf("state %q not read as connected", b["state"])
	}
	if on, hw := parseRadioStatus(b["radio"]); on || hw {
		t.Errorf("radio on=%v hardware blocked=%v, want software off", on, hw)
	}
	// A network name is kept byte for byte.
	if b["ssid"] != "Ev A\xa7\x8d" {
		t.Errorf("ssid changed: %q", b["ssid"])
	}
	if classifyNetshState("ba\xa7l\x8d de\xa7il") != connStateDisconnected {
		t.Error("\"not connected\" not read as disconnected")
	}
}
