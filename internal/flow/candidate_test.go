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

func TestSelectCandidateWithSignalsRSSITieBreak(t *testing.T) {
	cfg := config.Default()
	at := time.Unix(0, 0)
	profiles := []wifi.SavedProfile{
		{SSID: "Alpha", Autoconnect: true},
		{SSID: "Zeta", Autoconnect: true},
	}

	t.Run("stronger RSSI beats alphabetically earlier SSID", func(t *testing.T) {
		signals := map[string]int{"alpha": -80, "zeta": -50}
		got := SelectCandidateWithSignals(profiles, cfg, nil, "", at, []string{"Alpha", "Zeta"}, signals)
		if got == nil || got.SSID != "Zeta" {
			t.Fatalf("want Zeta (stronger RSSI), got %+v", got)
		}
	})

	t.Run("known RSSI beats unknown 0", func(t *testing.T) {
		signals := map[string]int{"alpha": 0, "zeta": -90}
		got := SelectCandidateWithSignals(profiles, cfg, nil, "", at, []string{"Alpha", "Zeta"}, signals)
		if got == nil || got.SSID != "Zeta" {
			t.Fatalf("want Zeta (known RSSI), got %+v", got)
		}
	})

	t.Run("case-insensitive signal lookup", func(t *testing.T) {
		signals := map[string]int{"ALPHA": -75, "zEtA": -55}
		got := SelectCandidateWithSignals(profiles, cfg, nil, "", at, []string{"Alpha", "Zeta"}, signals)
		if got == nil || got.SSID != "Zeta" {
			t.Fatalf("want Zeta via case-insensitive signal key, got %+v", got)
		}
	})

	t.Run("equal RSSI falls back to alphabetical order", func(t *testing.T) {
		signals := map[string]int{"alpha": -65, "zeta": -65}
		got := SelectCandidateWithSignals(profiles, cfg, nil, "", at, []string{"Alpha", "Zeta"}, signals)
		if got == nil || got.SSID != "Alpha" {
			t.Fatalf("want Alpha on RSSI tie, got %+v", got)
		}
	})

	t.Run("configured priority outranks RSSI", func(t *testing.T) {
		pCfg := config.Default()
		pCfg.Priority = []string{"Alpha", "Zeta"}
		signals := map[string]int{"alpha": -85, "zeta": -40}
		got := SelectCandidateWithSignals(profiles, pCfg, nil, "", at, []string{"Alpha", "Zeta"}, signals)
		if got == nil || got.SSID != "Alpha" {
			t.Fatalf("configured priority must outrank RSSI; got %+v", got)
		}
	})

	t.Run("OS priority outranks RSSI", func(t *testing.T) {
		osProfiles := []wifi.SavedProfile{
			{SSID: "Alpha", Autoconnect: true, Priority: 5},
			{SSID: "Zeta", Autoconnect: true, Priority: 1},
		}
		signals := map[string]int{"alpha": -85, "zeta": -40}
		got := SelectCandidateWithSignals(osProfiles, cfg, nil, "", at, []string{"Alpha", "Zeta"}, signals)
		if got == nil || got.SSID != "Alpha" {
			t.Fatalf("OS priority must outrank RSSI; got %+v", got)
		}
	})

	t.Run("autoconnect outranks RSSI", func(t *testing.T) {
		candidates := []wifi.SavedProfile{
			{SSID: "ManualStrong", Autoconnect: false},
			{SSID: "AutoWeak", Autoconnect: true},
		}
		signals := normalizeSignals(map[string]int{"ManualStrong": -40, "AutoWeak": -85})
		sortCandidates(candidates, map[string]int{}, signals)
		if candidates[0].SSID != "AutoWeak" {
			t.Fatalf("autoconnect must outrank RSSI; got %+v", candidates)
		}
	})
}
