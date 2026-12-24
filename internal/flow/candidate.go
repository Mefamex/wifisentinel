package flow

import (
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

// markMetered returns profiles with the networks in names marked as metered.
func markMetered(profiles []wifi.SavedProfile, names []string) []wifi.SavedProfile {
	out := slices.Clone(profiles)
	for i := range out {
		if slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, out[i].SSID) }) {
			out[i].Metered = true
		}
	}
	return out
}

// SelectCandidate picks a failover backup from saved profiles. Pure function.
//
// Filters: current network, exclude_ssids, metered_ssids, per-network cooldown,
// invisible networks (when scan data is available), and, unless listed in
// priority, metered networks and networks with auto-connect off. Ordering:
// configured `priority` list first, then OS autoconnect priority, then
// auto-connect enabled, then strongest known RSSI, then stable name order.
// Among visible networks an unknown scan result does not remove a candidate.
func SelectCandidate(profiles []wifi.SavedProfile, cfg config.Config, cooldowns map[string]time.Time, current string, at time.Time, visible []string) *wifi.SavedProfile {
	return SelectCandidateWithSignals(profiles, cfg, cooldowns, current, at, visible, nil)
}

// SelectCandidateWithSignals is like SelectCandidate, using optional RSSI
// readings (negative dBm; 0 or missing means unknown) to break ties after
// configured priority, OS priority, and auto-connect status before falling back
// to alphabetical order. Signal keys are matched case-insensitively.
func SelectCandidateWithSignals(profiles []wifi.SavedProfile, cfg config.Config, cooldowns map[string]time.Time, current string, at time.Time, visible []string, signals map[string]int) *wifi.SavedProfile {
	excluded := lowercaseSet(cfg.ExcludeSSIDs)
	metered := lowercaseSet(cfg.MeteredSSIDs)
	priorityRank := buildPriorityRank(cfg.Priority)
	cooling := activeCooldowns(cooldowns, at)
	normSignals := normalizeSignals(signals)

	var visibleSet map[string]bool
	if visible != nil {
		visibleSet = lowercaseSet(visible)
	}

	currentKey := strings.ToLower(current)
	var candidates []wifi.SavedProfile
	for _, p := range profiles {
		ssid := strings.TrimSpace(p.SSID)
		if ssid == "" {
			continue
		}
		key := strings.ToLower(ssid)
		if currentKey != "" && key == currentKey {
			continue
		}
		if excluded[key] || metered[key] || cooling[key] {
			continue
		}
		// A metered network, or one with auto-connect turned off, is used only
		// if the user listed it in priority.
		if _, listed := priorityRank[key]; (p.Metered || !p.Autoconnect) && !listed {
			continue
		}
		if visibleSet != nil && !visibleSet[key] {
			continue
		}
		candidates = append(candidates, p)
	}
	if len(candidates) == 0 {
		return nil
	}

	sortCandidates(candidates, priorityRank, normSignals)
	out := candidates[0]
	return &out
}

func lowercaseSet(items []string) map[string]bool {
	out := make(map[string]bool, len(items))
	for _, s := range items {
		out[strings.ToLower(strings.TrimSpace(s))] = true
	}
	return out
}

func buildPriorityRank(priority []string) map[string]int {
	rank := make(map[string]int, len(priority))
	for i, s := range priority {
		key := strings.ToLower(strings.TrimSpace(s))
		if key != "" {
			if _, exists := rank[key]; !exists {
				rank[key] = i
			}
		}
	}
	return rank
}

func activeCooldowns(cooldowns map[string]time.Time, at time.Time) map[string]bool {
	cooling := make(map[string]bool, len(cooldowns))
	for ssid, until := range cooldowns {
		if at.Before(until) {
			cooling[strings.ToLower(ssid)] = true
		}
	}
	return cooling
}

func normalizeSignals(signals map[string]int) map[string]int {
	if len(signals) == 0 {
		return nil
	}
	out := make(map[string]int, len(signals))
	for ssid, rssi := range signals {
		if rssi >= 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(ssid))
		if key == "" {
			continue
		}
		if cur, exists := out[key]; !exists || rssi > cur {
			out[key] = rssi
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// sortCandidates ranks by configured priority (lower index wins), then OS
// priority (higher wins), then autoconnect, then strongest known RSSI, then
// stable alphabetical order.
func sortCandidates(candidates []wifi.SavedProfile, priorityRank map[string]int, signals map[string]int) {
	rank := func(p wifi.SavedProfile) (int, int, bool, int, string) {
		key := strings.ToLower(strings.TrimSpace(p.SSID))
		r, ok := priorityRank[key]
		if !ok {
			r = len(priorityRank) + 1
		}
		rssi := 0
		if signals != nil {
			rssi = signals[key]
		}
		return r, p.Priority, p.Autoconnect, rssi, key
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		ri, pi, ai, si, ki := rank(candidates[i])
		rj, pj, aj, sj, kj := rank(candidates[j])
		if ri != rj {
			return ri < rj
		}
		if pi != pj {
			return pi > pj
		}
		if ai != aj {
			return ai
		}
		if si != sj {
			if (si < 0) != (sj < 0) {
				return si < 0
			}
			if si < 0 && sj < 0 {
				return si > sj
			}
		}
		return ki < kj
	})
}
