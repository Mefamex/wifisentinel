package config

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Mefamex/wifisentinel/internal/i18n"
)

// Set assigns a configuration field from its string form. It is used by the
// `settings --set key=value` flow and keeps one source of truth for parsing.
func Set(cfg *Config, key, value string) error {
	key = strings.ToLower(strings.TrimSpace(key))
	value = strings.TrimSpace(value)

	parseInt := func(dst *int) error {
		n, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("%s: expected integer, got %q", key, value)
		}
		*dst = n
		return nil
	}
	parseInt64 := func(dst *int64) error {
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return fmt.Errorf("%s: expected integer, got %q", key, value)
		}
		*dst = n
		return nil
	}
	parseBool := func(dst *bool) error {
		b, err := parseBoolValue(value)
		if err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
		*dst = b
		return nil
	}

	switch key {
	case "ssid":
		cfg.SSID = value
	case "device":
		cfg.Device = value
	case "interval_sec":
		return parseInt(&cfg.IntervalSec)
	case "connect_timeout_sec":
		return parseInt(&cfg.ConnectTimeoutSec)
	case "dns_timeout_sec":
		return parseInt(&cfg.DNSTimeoutSec)
	case "http_timeout_sec":
		return parseInt(&cfg.HTTPTimeoutSec)
	case "keepalive_sec":
		return parseInt(&cfg.KeepAliveSec)
	case "offline_limit":
		return parseInt(&cfg.OfflineLimit)
	case "max_recovery_attempts", "max_retries":
		return parseInt(&cfg.MaxRetries)
	case "radio_after":
		return parseInt(&cfg.RadioAfter)
	case "max_backoff_sec":
		return parseInt(&cfg.MaxBackoffSec)
	case "slow_retry_sec":
		return parseInt(&cfg.SlowRetrySec)
	case "rssi_warn_dbm":
		return parseInt(&cfg.RSSIWarnDBM)
	case "log_max_bytes":
		return parseInt64(&cfg.LogMaxBytes)
	case "log_max_total_bytes":
		return parseInt64(&cfg.LogMaxTotalBytes)
	case "log_max_files":
		return parseInt(&cfg.LogMaxFiles)
	case "log_path":
		cfg.LogPath = value
	case "log_level":
		cfg.LogLevel = strings.ToLower(value)
	case "log_json":
		return parseBool(&cfg.LogJSON)
	case "portal_grace_sec":
		return parseInt(&cfg.PortalGraceSec)
	case "portal_helper_status_cmd":
		cfg.PortalHelperStatusCmd = Cmd(strings.Fields(value))
	case "update_check_enabled":
		return parseBool(&cfg.UpdateCheckEnabled)
	case "disable_power_save":
		return parseBool(&cfg.DisablePowerSave)
	case "auto_update_enabled":
		return parseBool(&cfg.AutoUpdateEnabled)
	case "language":
		cfg.Language = i18n.NormalizeSetting(value)
	case "failover_enabled":
		return parseBool(&cfg.FailoverEnabled)
	case "portal_failover_enabled":
		return parseBool(&cfg.PortalFailoverEnabled)
	case "failback_enabled":
		return parseBool(&cfg.FailbackEnabled)
	case "failback_stable_polls":
		return parseInt(&cfg.FailbackStablePolls)
	case "failback_min_sec":
		return parseInt(&cfg.FailbackMinSec)
	case "cooldown_sec":
		return parseInt(&cfg.CooldownSec)
	case "exclude_ssids":
		cfg.ExcludeSSIDs = splitList(value)
	case "metered_ssids":
		cfg.MeteredSSIDs = splitList(value)
	case "priority":
		cfg.Priority = splitList(value)
	case "probes":
		cfg.Probes = splitList(value)
	case "portal_ssids":
		cfg.PortalSSIDs = splitList(value)
	case "max_actions_per_hour":
		return parseInt(&cfg.MaxActionsPerHour)
	case "max_radio_cycles_per_hour":
		return parseInt(&cfg.MaxRadioCyclesPerHour)
	default:
		return fmt.Errorf("unknown setting %q", key)
	}
	return nil
}

// Keys returns every supported setting key.
func Keys() []string {
	return []string{
		"ssid", "device", "interval_sec", "connect_timeout_sec",
		"dns_timeout_sec", "http_timeout_sec", "keepalive_sec",
		"offline_limit", "max_recovery_attempts", "radio_after", "max_backoff_sec",
		"slow_retry_sec", "rssi_warn_dbm", "disable_power_save", "log_max_bytes", "log_max_total_bytes", "log_max_files", "log_path",
		"log_level", "log_json", "portal_grace_sec",
		"portal_helper_status_cmd", "portal_ssids", "failover_enabled", "portal_failover_enabled",
		"failback_enabled", "failback_stable_polls", "failback_min_sec",
		"cooldown_sec", "exclude_ssids", "metered_ssids", "priority",
		"probes", "max_actions_per_hour", "max_radio_cycles_per_hour", "update_check_enabled", "auto_update_enabled", "language",
	}
}

func parseBoolValue(v string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on", "enabled":
		return true, nil
	case "0", "false", "no", "off", "disabled", "":
		return false, nil
	default:
		return false, fmt.Errorf("expected boolean, got %q", v)
	}
}
