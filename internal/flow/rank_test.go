package flow

import (
	"fmt"
	"testing"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

func TestRankProfiles(t *testing.T) {
	cfg := config.Default()
	cfg.Priority = []string{"Phone", "Gone", "Home"}
	cfg.ExcludeSSIDs = []string{"Banned"}
	got := ""
	for _, r := range RankProfiles([]wifi.SavedProfile{
		{SSID: "Banned", Autoconnect: true, Priority: 9},
		{SSID: "Cafe", Autoconnect: true, Priority: 1},
		{SSID: "Home", Autoconnect: true},
		{SSID: "Manual"},
		{SSID: "Phone", Metered: true, Autoconnect: true},
	}, cfg) {
		got += fmt.Sprintf("%s:%d:%t:%t ", r.SSID, r.Position, r.Usable, r.Saved)
	}
	want := "Phone:1:true:true Home:3:true:true Banned:0:false:true Cafe:0:true:true Manual:0:false:true Gone:2:false:false "
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
