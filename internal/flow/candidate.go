package flow

import (
	"sort"
	"strings"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/wifi"
)

// SelectCandidate picks a failover backup from saved profiles. Pure function.
//
// Filters: current network, exclude_ssids, metered networks, networks with
// auto-connect off (unless listed in priority), per-network cooldown, invisible networks (when scan data is available). Ordering:
// configured `priority` list first, then OS autoconnect priority, then stable
// name order. Among visible networks an unknown scan result does not remove a
// candidate.
func SelectCandidate(profiles []wifi.SavedProfile, cfg config.Config, cooldowns map[string]time.Time, current string, at time.Time, visible []string) *wifi.SavedProfile {
	excluded := map[string]bool{}
	for _, s := range cfg.ExcludeSSIDs {
		excluded[strings.ToLower(strings.TrimSpace(s))] = true
	}
	metered := map[string]bool{}
	for _, s := range cfg.MeteredSSIDs {
		metered[strings.ToLower(strings.TrimSpace(s))] = true
	}
	priorityRank := map[string]int{}
	for i, s := range cfg.Priority {
		key := strings.ToLower(strings.TrimSpace(s))
		if key != "" {
			if _, exists := priorityRank[key]; !exists {
				priorityRank[key] = i
			}
		}
	}

	cooling := map[string]bool{}
	for ssid, until := range cooldowns {
		if at.Before(until) {
			cooling[strings.ToLower(ssid)] = true
		}
	}

	var visibleSet map[string]bool
	if visible != nil {
		visibleSet = map[string]bool{}
		for _, s := range visible {
			visibleSet[strings.ToLower(strings.TrimSpace(s))] = true
		}
	}

	var candidates []wifi.SavedProfile
	for _, p := range profiles {
		ssid := strings.TrimSpace(p.SSID)
		if ssid == "" {
			continue
		}
		key := strings.ToLower(ssid)
		if current != "" && key == strings.ToLower(current) {
			continue
		}
		if excluded[key] {
			continue
		}
		if p.Metered || metered[key] {
			continue
		}
		// Auto-connect turned off means "do not join by yourself", unless the
		// user listed the network in priority.
		if _, listed := priorityRank[key]; !p.Autoconnect && !listed {
			continue
		}
		if cooling[key] {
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

	// Rank: configured priority (lower index wins); then OS priority (higher
	// wins); then autoconnect; then stable alphabetical order.
	rank := func(p wifi.SavedProfile) (int, int, bool, string) {
		key := strings.ToLower(strings.TrimSpace(p.SSID))
		r, ok := priorityRank[key]
		if !ok {
			r = len(priorityRank) + 1
		}
		return r, p.Priority, p.Autoconnect, key
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		ri, pi, ai, ki := rank(candidates[i])
		rj, pj, aj, kj := rank(candidates[j])
		if ri != rj {
			return ri < rj
		}
		if pi != pj {
			return pi > pj
		}
		if ai != aj {
			return ai
		}
		return ki < kj
	})

	out := candidates[0]
	return &out
}
