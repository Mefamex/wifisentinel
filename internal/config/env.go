package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/Mefamex/wifisentinel/internal/i18n"
)

// ApplyEnv overlays WIFISENTINEL_* environment variables on cfg.
// Variables that are present but empty intentionally clear the value.
func ApplyEnv(cfg *Config) error {
	for key, dst := range map[string]*string{
		"WIFISENTINEL_SSID":      &cfg.SSID,
		"WIFISENTINEL_DEVICE":    &cfg.Device,
		"WIFISENTINEL_LOG_PATH":  &cfg.LogPath,
		"WIFISENTINEL_LOG_LEVEL": &cfg.LogLevel,
	} {
		if v, ok := os.LookupEnv(key); ok {
			*dst = v
		}
	}

	if v, ok := os.LookupEnv("WIFISENTINEL_LANGUAGE"); ok {
		cfg.Language = i18n.NormalizeSetting(v)
	}

	if v, ok := os.LookupEnv("WIFISENTINEL_PORTAL_HELPER_STATUS_CMD"); ok {
		if strings.TrimSpace(v) == "" {
			cfg.PortalHelperStatusCmd = nil
		} else {
			cfg.PortalHelperStatusCmd = Cmd(strings.Fields(v))
		}
	}

	ints := map[string]*int{
		"WIFISENTINEL_INTERVAL_SEC":              &cfg.IntervalSec,
		"WIFISENTINEL_CONNECT_TIMEOUT_SEC":       &cfg.ConnectTimeoutSec,
		"WIFISENTINEL_DNS_TIMEOUT_SEC":           &cfg.DNSTimeoutSec,
		"WIFISENTINEL_HTTP_TIMEOUT_SEC":          &cfg.HTTPTimeoutSec,
		"WIFISENTINEL_KEEPALIVE_SEC":             &cfg.KeepAliveSec,
		"WIFISENTINEL_OFFLINE_LIMIT":             &cfg.OfflineLimit,
		"WIFISENTINEL_RADIO_AFTER":               &cfg.RadioAfter,
		"WIFISENTINEL_MAX_BACKOFF_SEC":           &cfg.MaxBackoffSec,
		"WIFISENTINEL_SLOW_RETRY_SEC":            &cfg.SlowRetrySec,
		"WIFISENTINEL_RSSI_WARN_DBM":             &cfg.RSSIWarnDBM,
		"WIFISENTINEL_PORTAL_GRACE_SEC":          &cfg.PortalGraceSec,
		"WIFISENTINEL_COOLDOWN_SEC":              &cfg.CooldownSec,
		"WIFISENTINEL_FAILBACK_STABLE_POLLS":     &cfg.FailbackStablePolls,
		"WIFISENTINEL_FAILBACK_MIN_SEC":          &cfg.FailbackMinSec,
		"WIFISENTINEL_LOG_MAX_FILES":             &cfg.LogMaxFiles,
		"WIFISENTINEL_MAX_ACTIONS_PER_HOUR":      &cfg.MaxActionsPerHour,
		"WIFISENTINEL_MAX_RADIO_CYCLES_PER_HOUR": &cfg.MaxRadioCyclesPerHour,
	}
	for key, dst := range ints {
		v, ok := os.LookupEnv(key)
		if !ok {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return fmt.Errorf("environment %s: expected integer, got %q", key, v)
		}
		*dst = n
	}

	// Process legacy WIFISENTINEL_MAX_RETRIES before canonical
	// WIFISENTINEL_MAX_RECOVERY_ATTEMPTS so the canonical name always wins.
	for _, entry := range []struct {
		key string
		dst *int
	}{
		{"WIFISENTINEL_MAX_RETRIES", &cfg.MaxRetries},
		{"WIFISENTINEL_MAX_RECOVERY_ATTEMPTS", &cfg.MaxRetries},
	} {
		v, ok := os.LookupEnv(entry.key)
		if !ok {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return fmt.Errorf("environment %s: expected integer, got %q", entry.key, v)
		}
		*entry.dst = n
	}

	for key, dst := range map[string]*int64{
		"WIFISENTINEL_LOG_MAX_BYTES":       &cfg.LogMaxBytes,
		"WIFISENTINEL_LOG_MAX_TOTAL_BYTES": &cfg.LogMaxTotalBytes,
	} {
		v, ok := os.LookupEnv(key)
		if !ok {
			continue
		}
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err != nil {
			return fmt.Errorf("environment %s: expected integer, got %q", key, v)
		}
		*dst = n
	}

	for key, dst := range map[string]*bool{
		"WIFISENTINEL_LOG_JSON":                &cfg.LogJSON,
		"WIFISENTINEL_DISABLE_POWER_SAVE":      &cfg.DisablePowerSave,
		"WIFISENTINEL_FAILOVER_ENABLED":        &cfg.FailoverEnabled,
		"WIFISENTINEL_PORTAL_FAILOVER_ENABLED": &cfg.PortalFailoverEnabled,
		"WIFISENTINEL_FAILBACK_ENABLED":        &cfg.FailbackEnabled,
		"WIFISENTINEL_UPDATE_CHECK_ENABLED":    &cfg.UpdateCheckEnabled,
		"WIFISENTINEL_AUTO_UPDATE_ENABLED":     &cfg.AutoUpdateEnabled,
	} {
		v, ok := os.LookupEnv(key)
		if !ok {
			continue
		}
		b, err := parseBool(v)
		if err != nil {
			return fmt.Errorf("environment %s: %w", key, err)
		}
		*dst = b
	}

	for key, dst := range map[string]*[]string{
		"WIFISENTINEL_PROBES":        &cfg.Probes,
		"WIFISENTINEL_EXCLUDE_SSIDS": &cfg.ExcludeSSIDs,
		"WIFISENTINEL_METERED_SSIDS": &cfg.MeteredSSIDs,
		"WIFISENTINEL_PRIORITY":      &cfg.Priority,
		"WIFISENTINEL_PORTAL_SSIDS":  &cfg.PortalSSIDs,
	} {
		v, ok := os.LookupEnv(key)
		if !ok {
			continue
		}
		*dst = splitList(v)
	}

	return nil
}

func parseBool(v string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on", "enabled":
		return true, nil
	case "0", "false", "no", "off", "disabled", "":
		return false, nil
	default:
		return false, fmt.Errorf("expected boolean, got %q", v)
	}
}

func splitList(v string) []string {
	if strings.TrimSpace(v) == "" {
		return []string{}
	}
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
