package config

import (
	"fmt"
	"sort"
	"strings"
)

// Preset descriptions are shown by `wifisentinel settings --preset list`.
var presetDescriptions = map[string]string{
	"home":       "Single trusted network; balanced polling, failover off.",
	"office":     "Captive portal friendly; patient grace, longer cooldown.",
	"travel":     "Multiple networks; failover (also away from login pages) and failback enabled. Metered networks are never used automatically; add phone hotspots to metered_ssids.",
	"aggressive": "Fast detection and deep recovery; more traffic and radio cycles.",
	"minimal":    "Low overhead; slow polling, few recovery attempts.",
}

// PresetNames returns the available preset names in stable order.
func PresetNames() []string {
	names := make([]string, 0, len(presetDescriptions))
	for name := range presetDescriptions {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// PresetDescription describes a preset.
func PresetDescription(name string) string {
	return presetDescriptions[strings.ToLower(name)]
}

// ApplyPreset changes the recovery-related fields of cfg. Network identity
// (ssid/device) and log settings are intentionally preserved.
func ApplyPreset(cfg *Config, name string) error {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "home":
		cfg.IntervalSec = 15
		cfg.OfflineLimit = 3
		cfg.MaxRetries = 3
		cfg.RadioAfter = 3
		cfg.PortalGraceSec = 75
		cfg.CooldownSec = 300
		cfg.MaxBackoffSec = 60
		cfg.SlowRetrySec = 900
		cfg.KeepAliveSec = 0
		cfg.FailoverEnabled = false
		cfg.PortalFailoverEnabled = false
		cfg.FailbackEnabled = true

	case "office":
		cfg.IntervalSec = 20
		cfg.OfflineLimit = 4
		cfg.MaxRetries = 4
		cfg.RadioAfter = 3
		cfg.PortalGraceSec = 90
		cfg.CooldownSec = 600
		cfg.MaxBackoffSec = 60
		cfg.SlowRetrySec = 1200
		cfg.KeepAliveSec = 0
		cfg.FailoverEnabled = true
		cfg.PortalFailoverEnabled = false
		cfg.FailbackEnabled = true

	case "travel":
		cfg.IntervalSec = 20
		cfg.OfflineLimit = 3
		cfg.MaxRetries = 3
		cfg.RadioAfter = 3
		cfg.PortalGraceSec = 90
		cfg.CooldownSec = 600
		cfg.MaxBackoffSec = 60
		cfg.SlowRetrySec = 900
		cfg.KeepAliveSec = 0
		cfg.FailoverEnabled = true
		cfg.PortalFailoverEnabled = true
		cfg.FailbackEnabled = true
		cfg.FailbackStablePolls = 4
		cfg.FailbackMinSec = 180

	case "aggressive":
		cfg.IntervalSec = 5
		cfg.OfflineLimit = 2
		cfg.MaxRetries = 5
		cfg.RadioAfter = 2
		cfg.PortalGraceSec = 60
		cfg.CooldownSec = 120
		cfg.MaxBackoffSec = 30
		cfg.SlowRetrySec = 600
		cfg.KeepAliveSec = 0
		cfg.FailoverEnabled = true
		cfg.PortalFailoverEnabled = false
		cfg.FailbackEnabled = true

	case "minimal":
		cfg.IntervalSec = 30
		cfg.OfflineLimit = 5
		cfg.MaxRetries = 2
		cfg.RadioAfter = 3
		cfg.PortalGraceSec = 75
		cfg.CooldownSec = 600
		cfg.MaxBackoffSec = 120
		cfg.SlowRetrySec = 1800
		cfg.KeepAliveSec = 0
		cfg.FailoverEnabled = true
		cfg.PortalFailoverEnabled = false
		cfg.FailbackEnabled = true

	default:
		return fmt.Errorf("unknown preset %q (available: %s)", name, strings.Join(PresetNames(), ", "))
	}
	return nil
}
