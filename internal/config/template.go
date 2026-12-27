package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Render produces the commented YAML template with the supplied values.
func Render(cfg Config) string {
	var b strings.Builder

	b.WriteString(`# =============================================================================
# WiFi Sentinel - configuration
#
# This file is parsed as YAML and is never executed as a shell script.
# Precedence: environment (WIFISENTINEL_*) > this file > built-in defaults.
# Keep the file mode at 0600. It holds network names, never passwords.
#
# Quick scenarios (pick one and edit the values below):
#   Home / single network : ssid: "MyHomeWiFi", failover_enabled: false
#   Office with portal    : ssid: "CorpWiFi", portal_grace_sec: 90
#   Travel / multiple     : ssid: "", failover_enabled: true, cooldown_sec: 600
#   Aggressive recovery   : interval_sec: 5, offline_limit: 2, max_recovery_attempts: 5
#
# Tip: "wifisentinel settings set <key> <value>" changes one setting without
# editing this file by hand.
# =============================================================================

# --- 1. TARGET NETWORK ---------------------------------------------------
# Leave ssid empty to stay loyal to whatever network is currently connected.
# Set it to a network name to make that network the primary target. Another
# network you join yourself is kept as long as it has internet.
# Env: WIFISENTINEL_SSID
`)
	fmt.Fprintf(&b, "ssid: %s\n\n", yamlString(cfg.SSID))

	b.WriteString(`# Wireless interface. Empty = auto-detect the first Wi-Fi device.
# Env: WIFISENTINEL_DEVICE
`)
	fmt.Fprintf(&b, "device: %s\n\n", yamlString(cfg.Device))

	b.WriteString(`# --- 2. TIMING -----------------------------------------------------------
# Poll interval in seconds. Lower = faster detection, more CPU/network use.
# Env: WIFISENTINEL_INTERVAL_SEC
`)
	fmt.Fprintf(&b, "interval_sec: %d\n\n", cfg.IntervalSec)

	b.WriteString(`# Maximum time to wait for association + DHCP during recovery.
# Env: WIFISENTINEL_CONNECT_TIMEOUT_SEC
`)
	fmt.Fprintf(&b, "connect_timeout_sec: %d\n\n", cfg.ConnectTimeoutSec)

	b.WriteString(`# DNS and per-URL HTTP probe timeouts.
# Env: WIFISENTINEL_DNS_TIMEOUT_SEC / WIFISENTINEL_HTTP_TIMEOUT_SEC
`)
	fmt.Fprintf(&b, "dns_timeout_sec: %d\nhttp_timeout_sec: %d\n\n", cfg.DNSTimeoutSec, cfg.HTTPTimeoutSec)

	b.WriteString(`# Turn Wi-Fi power saving off (can help with delays and drops). This changes a
# setting of this computer (Linux: card or network profile; Windows, as
# administrator: adapter driver) that stays after the program stops.
# Env: WIFISENTINEL_DISABLE_POWER_SAVE
`)
	fmt.Fprintf(&b, "disable_power_save: %t\n\n", cfg.DisablePowerSave)

	b.WriteString(`# Optional session keep-alive request interval in seconds (0 = disabled).
# Useful on networks that drop idle sessions. Portals can dislike this; keep 0
# unless you know the network needs it.
# Env: WIFISENTINEL_KEEPALIVE_SEC
`)
	fmt.Fprintf(&b, "keepalive_sec: %d\n\n", cfg.KeepAliveSec)

	b.WriteString(`# --- 3. RECOVERY THRESHOLDS ---------------------------------------------
# Consecutive L7 failures tolerated before recovery starts.
# Env: WIFISENTINEL_OFFLINE_LIMIT
`)
	fmt.Fprintf(&b, "offline_limit: %d\n\n", cfg.OfflineLimit)

	b.WriteString(`# Full reconnect attempts for the same network before giving up.
# The L7 counter resets only after a real L7 success.
# Legacy alias: max_retries (Env: WIFISENTINEL_MAX_RETRIES) still works.
# Env: WIFISENTINEL_MAX_RECOVERY_ATTEMPTS
`)
	fmt.Fprintf(&b, "max_recovery_attempts: %d\n\n", cfg.MaxRetries)

	b.WriteString(`# After this many connect failures the radio is cycled (off/on).
# Env: WIFISENTINEL_RADIO_AFTER
`)
	fmt.Fprintf(&b, "radio_after: %d\n\n", cfg.RadioAfter)

	b.WriteString(`# Exponential backoff ceiling for repeated failures.
# Env: WIFISENTINEL_MAX_BACKOFF_SEC
`)
	fmt.Fprintf(&b, "max_backoff_sec: %d\n\n", cfg.MaxBackoffSec)

	b.WriteString(`# Slow periodic retry for exhausted networks (10-30 minutes).
# Env: WIFISENTINEL_SLOW_RETRY_SEC
`)
	fmt.Fprintf(&b, "slow_retry_sec: %d\n\n", cfg.SlowRetrySec)

	b.WriteString(`# Warn (log only) when RSSI is weaker than this. No automatic roaming.
# Env: WIFISENTINEL_RSSI_WARN_DBM
`)
	fmt.Fprintf(&b, "rssi_warn_dbm: %d\n\n", cfg.RSSIWarnDBM)

	b.WriteString(`# --- 4. L7 PROBES -------------------------------------------------------
# Tried in order. The first success wins. Redirects are not followed so that
# captive portals are detected. HTTP entries are intentionally first because
# TLS interception on portal networks is common.
# Env: WIFISENTINEL_PROBES (comma separated)
`)
	fmt.Fprintf(&b, "probes:\n%s\n", yamlListBlock(cfg.Probes, "  "))

	b.WriteString(`# --- 5. LOGGING ----------------------------------------------------------
# Every day gets two files: wifisentinel-YYYY-MM-DD.log (short) and
# wifisentinel-debug-YYYY-MM-DD.log (every check). A file above this size
# continues in a new part. Env: WIFISENTINEL_LOG_MAX_BYTES
`)
	fmt.Fprintf(&b, "log_max_bytes: %d\n\n", cfg.LogMaxBytes)

	b.WriteString(`# When all log files together exceed this size or count, the oldest are deleted.
# Env: WIFISENTINEL_LOG_MAX_TOTAL_BYTES / WIFISENTINEL_LOG_MAX_FILES
`)
	fmt.Fprintf(&b, "log_max_total_bytes: %d\nlog_max_files: %d\n\n", cfg.LogMaxTotalBytes, cfg.LogMaxFiles)

	b.WriteString(`# Override log location. A path ending in .log is a file; anything else is
# treated as a directory. Empty = platform standard directory.
# Env: WIFISENTINEL_LOG_PATH
`)
	fmt.Fprintf(&b, "log_path: %s\n\n", yamlString(cfg.LogPath))

	b.WriteString(`# debug, info, warn or error.
# Env: WIFISENTINEL_LOG_LEVEL
`)
	fmt.Fprintf(&b, "log_level: %s\n\n", yamlString(cfg.LogLevel))

	b.WriteString(`# true = JSON lines (useful for log collectors), false = text.
# Env: WIFISENTINEL_LOG_JSON
`)
	fmt.Fprintf(&b, "log_json: %t\n\n", cfg.LogJSON)

	b.WriteString(`# --- 6. CAPTIVE PORTAL ---------------------------------------------------
# Grace period after joining a new network or detecting a portal. During this
# window WiFi Sentinel never disconnects, renews DHCP or cycles the radio, so
# you or a portal helper can finish the login.
# Env: WIFISENTINEL_PORTAL_GRACE_SEC
`)
	fmt.Fprintf(&b, "portal_grace_sec: %d\n\n", cfg.PortalGraceSec)

	b.WriteString(`# Optional command (argv list, no shell) whose output is queried during
# portal grace. Example: ["gsbwifi-alive", "status", "--json"]
# Recognized JSON state field values: login_in_progress, portal_login_needed
# (extend grace), captcha_required, login_failed (stop waiting), connected
# (re-probe now), disconnected (unknown).
# Env: WIFISENTINEL_PORTAL_HELPER_STATUS_CMD
`)
	fmt.Fprintf(&b, "portal_helper_status_cmd:%s\n\n", yamlListInline(cfg.PortalHelperStatusCmd))

	b.WriteString(`# Networks known to require a portal login; while connected to one, WiFi
# Sentinel never disconnects, reconnects or cycles the radio - at most one
# renew_dhcp per cooldown (a lost link is reconnected as usual). Env: WIFISENTINEL_PORTAL_SSIDS (comma separated)
`)
	fmt.Fprintf(&b, "portal_ssids:%s\n\n", yamlListInline(cfg.PortalSSIDs))

	b.WriteString(`# --- 7. FAILOVER AND PRIORITY -------------------------------------------
# Switch to another saved network when the current one is lost or its internet
# does not recover. Metered networks and networks with auto-connect turned off
# are skipped (list one in priority to allow it anyway).
# Env: WIFISENTINEL_FAILOVER_ENABLED
`)
	fmt.Fprintf(&b, "failover_enabled: %t\n\n", cfg.FailoverEnabled)

	b.WriteString(`# Also leave a network that is waiting for a portal login. Off by default, so
# you are not moved away while you log in.
# Env: WIFISENTINEL_PORTAL_FAILOVER_ENABLED
`)
	fmt.Fprintf(&b, "portal_failover_enabled: %t\n\n", cfg.PortalFailoverEnabled)

	b.WriteString(`# Return to the primary network after it becomes stable again.
# Env: WIFISENTINEL_FAILBACK_ENABLED
`)
	fmt.Fprintf(&b, "failback_enabled: %t\n\n", cfg.FailbackEnabled)

	b.WriteString(`# Healthy polls required before failing back, and minimum wait.
# Env: WIFISENTINEL_FAILBACK_STABLE_POLLS / WIFISENTINEL_FAILBACK_MIN_SEC
`)
	fmt.Fprintf(&b, "failback_stable_polls: %d\nfailback_min_sec: %d\n\n", cfg.FailbackStablePolls, cfg.FailbackMinSec)

	b.WriteString(`# Per-network cooldown after a portal block or exhausted recovery.
# Env: WIFISENTINEL_COOLDOWN_SEC
`)
	fmt.Fprintf(&b, "cooldown_sec: %d\n\n", cfg.CooldownSec)

	b.WriteString(`# Networks never used for automatic failover or recovery.
# Env: WIFISENTINEL_EXCLUDE_SSIDS (comma separated)
`)
	fmt.Fprintf(&b, "exclude_ssids:%s\n\n", yamlListInline(cfg.ExcludeSSIDs))

	b.WriteString(`# Metered networks skipped by automatic failover (e.g. phone hotspot).
# Env: WIFISENTINEL_METERED_SSIDS (comma separated)
`)
	fmt.Fprintf(&b, "metered_ssids:%s\n\n", yamlListInline(cfg.MeteredSSIDs))

	b.WriteString(`# WiFi Sentinel's own network order, best first (priority set/remove). The
# computer's network settings are not changed.
# Env: WIFISENTINEL_PRIORITY (comma separated)
`)
	fmt.Fprintf(&b, "priority:%s\n\n", yamlListInline(cfg.Priority))

	b.WriteString(`# --- 8. SAFETY LIMITS ---------------------------------------------------
# Hard rate limits for disruptive actions (reconnects, DHCP, radio cycles).
# Env: WIFISENTINEL_MAX_ACTIONS_PER_HOUR / WIFISENTINEL_MAX_RADIO_CYCLES_PER_HOUR
`)
	fmt.Fprintf(&b, "max_actions_per_hour: %d\nmax_radio_cycles_per_hour: %d\n\n", cfg.MaxActionsPerHour, cfg.MaxRadioCyclesPerHour)

	b.WriteString(`# Check GitHub Releases for a newer version, at most once per day,
# only while healthy. Env: WIFISENTINEL_UPDATE_CHECK_ENABLED
`)
	fmt.Fprintf(&b, "update_check_enabled: %t\n\n", cfg.UpdateCheckEnabled)

	b.WriteString(`# Automatically download, verify (SHA-256 + built-in self-test), and apply
# official GitHub Releases after a 72-hour soak window while healthy.
# Only active on official release binaries; ignored if update_check_enabled is false.
# Env: WIFISENTINEL_AUTO_UPDATE_ENABLED
`)
	fmt.Fprintf(&b, "auto_update_enabled: %t\n\n", cfg.AutoUpdateEnabled)

	b.WriteString(`# Interface language: auto (detect from system), en, or tr.
# Disk logs and JSON outputs always remain English.
# Env: WIFISENTINEL_LANGUAGE
`)
	fmt.Fprintf(&b, "language: %s\n", yamlString(cfg.Language))

	return b.String()
}

// WriteTemplate writes cfg as a commented YAML file with mode 0600.
func WriteTemplate(path string, cfg Config, force bool) error {
	if path == "" {
		return fmt.Errorf("empty config path")
	}
	if !force {
		if _, err := os.Stat(path); err == nil {
			return fmt.Errorf("config already exists: %s (use --force to overwrite)", path)
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	return writeAtomic(path, []byte(Render(cfg)), 0o600)
}

// Save writes cfg without comments (machine form) with mode 0600.
func Save(path string, cfg Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	// The commented template remains readable and editable.
	return writeAtomic(path, []byte(Render(cfg)), 0o600)
}

func writeAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".wifisentinel-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	return nil
}

func yamlString(s string) string {
	if s == "" {
		return `""`
	}
	return strconv.Quote(s)
}

func yamlListInline(items []string) string {
	if len(items) == 0 {
		return " []"
	}
	quoted := make([]string, 0, len(items))
	for _, item := range items {
		quoted = append(quoted, strconv.Quote(item))
	}
	return " [" + strings.Join(quoted, ", ") + "]"
}

func yamlListBlock(items []string, indent string) string {
	if len(items) == 0 {
		return indent + "[]"
	}
	var b strings.Builder
	for i, item := range items {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(indent + "- " + strconv.Quote(item))
	}
	return b.String()
}

// Age returns a human friendly age for log/status display.
func Age(t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	d := time.Since(t)
	if d < time.Minute {
		return d.Round(time.Second).String() + " ago"
	}
	return d.Round(time.Second).String() + " ago"
}
