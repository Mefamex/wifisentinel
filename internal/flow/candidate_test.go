package flow

import (
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

func TestSelectCandidateFiltersAndOrders(t *testing.T) {
	cfg := config.Default()
	cfg.ExcludeSSIDs = []string{"Excluded"}
	cfg.MeteredSSIDs = []string{"Metered"}
	cfg.Priority = []string{"Free"}
	at := time.Unix(0, 0)
	profiles := []wifi.SavedProfile{
		{Autoconnect: true, SSID: "Excluded", Priority: 100},
		{Autoconnect: true, SSID: "Metered", Priority: 90, Metered: true},
		{Autoconnect: true, SSID: "Cooldown", Priority: 80},
		{Autoconnect: true, SSID: "Free", Priority: 10},
		{Autoconnect: true, SSID: "Free"},
	}
	cooldowns := map[string]time.Time{"Cooldown": at.Add(time.Hour)}
	got := SelectCandidate(profiles, cfg, cooldowns, "Current", at, nil)
	if got == nil || got.SSID != "Free" {
		t.Fatalf("want Free got %+v", got)
	}
	// duplicate removal
}

func TestSelectCandidateVisibilityFilter(t *testing.T) {
	cfg := config.Default()
	at := time.Unix(0, 0)
	profiles := []wifi.SavedProfile{{Autoconnect: true, SSID: "A"}, {Autoconnect: true, SSID: "B"}}
	if got := SelectCandidate(profiles, cfg, nil, "", at, []string{"B"}); got == nil || got.SSID != "B" {
		t.Fatalf("want B got %+v", got)
	}
	if got := SelectCandidate(profiles, cfg, nil, "", at, []string{"C"}); got != nil {
		t.Fatalf("want none got %+v", got)
	}
	if got := SelectCandidate(profiles, cfg, nil, "", at, nil); got == nil {
		t.Fatalf("nil visible should not filter")
	}
}

func TestSelectCandidateMeteredFromConfigList(t *testing.T) {
	cfg := config.Default()
	cfg.MeteredSSIDs = []string{"hotspot"}
	at := time.Unix(0, 0)
	profiles := []wifi.SavedProfile{{Autoconnect: true, SSID: "hotspot"}}
	if got := SelectCandidate(profiles, cfg, nil, "", at, nil); got != nil {
		t.Fatalf("metered not skipped: %+v", got)
	}
}

func TestSelectCandidatePriorityListRanking(t *testing.T) {
	cfg := config.Default()
	cfg.Priority = []string{"Second", "First"}
	at := time.Unix(0, 0)
	profiles := []wifi.SavedProfile{{Autoconnect: true, SSID: "First"}, {Autoconnect: true, SSID: "Second"}}
	got := SelectCandidate(profiles, cfg, nil, "", at, nil)
	if got == nil || got.SSID != "Second" {
		t.Fatalf("priority list should win; got %+v", got)
	}
}

func TestSelectCandidateRespectsAutoconnectOff(t *testing.T) {
	cfg := config.Default()
	at := time.Unix(0, 0)
	profiles := []wifi.SavedProfile{{SSID: "Manual"}}
	if got := SelectCandidate(profiles, cfg, nil, "", at, nil); got != nil {
		t.Fatalf("auto-connect is off, got %+v", got)
	}
	cfg.Priority = []string{"Manual"}
	if got := SelectCandidate(profiles, cfg, nil, "", at, nil); got == nil {
		t.Fatal("a network listed in priority must be allowed")
	}
}

// Seen live: a phone hotspot listed in priority worked once, was then
// remembered as metered, and was never used again.
func TestSelectCandidatePriorityAllowsLearnedMetered(t *testing.T) {
	cfg := config.Default()
	at := time.Unix(0, 0)
	saved := []wifi.SavedProfile{{SSID: "Phone", Autoconnect: true}}
	profiles := markMetered(saved, []string{"phone"})
	if saved[0].Metered {
		t.Fatal("markMetered changed its input")
	}
	if got := SelectCandidate(profiles, cfg, nil, "", at, nil); got != nil {
		t.Fatalf("metered network used without consent: %+v", got)
	}
	cfg.Priority = []string{"Phone"}
	if got := SelectCandidate(profiles, cfg, nil, "", at, nil); got == nil {
		t.Fatal("a metered network listed in priority must be allowed")
	}
	cfg.MeteredSSIDs = []string{"Phone"}
	if got := SelectCandidate(profiles, cfg, nil, "", at, nil); got != nil {
		t.Fatalf("metered_ssids must always win: %+v", got)
	}
}
