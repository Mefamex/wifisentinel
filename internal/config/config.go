// Package config loads and validates WiFi Sentinel settings.
//
// Precedence (12-factor): environment variables > YAML file > safe defaults.
// The YAML file is parsed (never sourced); unknown keys are rejected so typos
// cannot silently change behavior.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Mefamex/wifisentinel/internal/buildinfo"
	"github.com/Mefamex/wifisentinel/internal/contract"
	"github.com/Mefamex/wifisentinel/internal/i18n"
	"gopkg.in/yaml.v3"
)

// Config is the complete application configuration.
type Config struct {
	// Target and device.
	SSID   string `yaml:"ssid" json:"ssid"`
	Device string `yaml:"device" json:"device"`

	// Timing.
	IntervalSec       int `yaml:"interval_sec" json:"interval_sec"`
	ConnectTimeoutSec int `yaml:"connect_timeout_sec" json:"connect_timeout_sec"`
	DNSTimeoutSec     int `yaml:"dns_timeout_sec" json:"dns_timeout_sec"`
	HTTPTimeoutSec    int `yaml:"http_timeout_sec" json:"http_timeout_sec"`
	KeepAliveSec      int `yaml:"keepalive_sec" json:"keepalive_sec"`

	// Recovery thresholds.
	OfflineLimit  int `yaml:"offline_limit" json:"offline_limit"`
	MaxRetries    int `yaml:"max_recovery_attempts" json:"max_recovery_attempts"`
	RadioAfter    int `yaml:"radio_after" json:"radio_after"`
	MaxBackoffSec int `yaml:"max_backoff_sec" json:"max_backoff_sec"`
	SlowRetrySec  int `yaml:"slow_retry_sec" json:"slow_retry_sec"`

	// Signal and probes.
	RSSIWarnDBM int      `yaml:"rssi_warn_dbm" json:"rssi_warn_dbm"`
	Probes      []string `yaml:"probes" json:"probes"`

	// Logging.
	LogMaxBytes      int64  `yaml:"log_max_bytes" json:"log_max_bytes"`
	LogMaxTotalBytes int64  `yaml:"log_max_total_bytes" json:"log_max_total_bytes"`
	LogMaxFiles      int    `yaml:"log_max_files" json:"log_max_files"`
	LogPath          string `yaml:"log_path" json:"log_path"`
	LogLevel         string `yaml:"log_level" json:"log_level"`
	LogJSON          bool   `yaml:"log_json" json:"log_json"`

	// Captive portal behavior.
	PortalGraceSec        int      `yaml:"portal_grace_sec" json:"portal_grace_sec"`
	PortalHelperStatusCmd Cmd      `yaml:"portal_helper_status_cmd" json:"portal_helper_status_cmd"`
	PortalSSIDs           []string `yaml:"portal_ssids" json:"portal_ssids"`

	// Failover and priorities.
	FailoverEnabled bool `yaml:"failover_enabled" json:"failover_enabled"`
	// PortalFailoverEnabled allows leaving a network that waits for a login.
	PortalFailoverEnabled bool     `yaml:"portal_failover_enabled" json:"portal_failover_enabled"`
	FailbackEnabled       bool     `yaml:"failback_enabled" json:"failback_enabled"`
	FailbackStablePolls   int      `yaml:"failback_stable_polls" json:"failback_stable_polls"`
	FailbackMinSec        int      `yaml:"failback_min_sec" json:"failback_min_sec"`
	CooldownSec           int      `yaml:"cooldown_sec" json:"cooldown_sec"`
	ExcludeSSIDs          []string `yaml:"exclude_ssids" json:"exclude_ssids"`
	MeteredSSIDs          []string `yaml:"metered_ssids" json:"metered_ssids"`
	Priority              []string `yaml:"priority" json:"priority"`

	UpdateCheckEnabled bool `yaml:"update_check_enabled" json:"update_check_enabled"`
	AutoUpdateEnabled  bool `yaml:"auto_update_enabled" json:"auto_update_enabled"`

	// Interface language ("auto", "en", "tr").
	Language string `yaml:"language" json:"language"`

	// DisablePowerSave lets the program turn Wi-Fi power saving off on this
	// computer. Off by default: computer settings change only on request.
	DisablePowerSave bool `yaml:"disable_power_save" json:"disable_power_save"`

	// Safety limits (destructive action rate limiting).
	MaxActionsPerHour     int `yaml:"max_actions_per_hour" json:"max_actions_per_hour"`
	MaxRadioCyclesPerHour int `yaml:"max_radio_cycles_per_hour" json:"max_radio_cycles_per_hour"`
}

// Default returns a safe, fully usable configuration.
func Default() Config {
	return Config{
		SSID:              "",
		Device:            "",
		IntervalSec:       15,
		ConnectTimeoutSec: 45,
		DNSTimeoutSec:     3,
		HTTPTimeoutSec:    3,
		KeepAliveSec:      0,
		OfflineLimit:      3,
		MaxRetries:        3,
		RadioAfter:        3,
		MaxBackoffSec:     60,
		SlowRetrySec:      900,
		RSSIWarnDBM:       -75,
		Probes: []string{
			"http://connectivitycheck.gstatic.com/generate_204",
			"http://detectportal.firefox.com/success.txt",
			"http://www.msftconnecttest.com/connecttest.txt",
			"https://www.gstatic.com/generate_204",
		},
		LogMaxBytes:           2 * 1024 * 1024,
		LogMaxTotalBytes:      50 * 1024 * 1024,
		LogMaxFiles:           60,
		LogPath:               "",
		LogLevel:              "info",
		LogJSON:               false,
		PortalGraceSec:        75,
		PortalHelperStatusCmd: Cmd{},
		PortalSSIDs:           []string{},
		FailoverEnabled:       true,
		PortalFailoverEnabled: false,
		FailbackEnabled:       true,
		FailbackStablePolls:   3,
		FailbackMinSec:        120,
		CooldownSec:           300,
		ExcludeSSIDs:          []string{},
		MeteredSSIDs:          []string{},
		Priority:              []string{},
		UpdateCheckEnabled:    true,
		AutoUpdateEnabled:     true,
		Language:              i18n.LangAuto,
		MaxActionsPerHour:     6,
		MaxRadioCyclesPerHour: 2,
	}
}

// Load resolves the config path and loads the configuration.
func Load() (Config, string, error) {
	path, err := DefaultPath()
	if err != nil {
		return Default(), "", err
	}
	return LoadFile(path)
}

// DefaultPath returns WIFISENTINEL_CONFIG or the platform config path.
func DefaultPath() (string, error) {
	if p := strings.TrimSpace(os.Getenv("WIFISENTINEL_CONFIG")); p != "" {
		return p, nil
	}
	paths, err := contract.Resolve("")
	if err != nil {
		return "", err
	}
	return paths.ConfigFile, nil
}

// LoadFile loads config from path. A missing file is not an error: defaults
// are returned so a fresh install runs safely.
func LoadFile(path string) (Config, string, error) {
	return loadFile(path, ApplyEnv)
}

// LoadStored is Load without the environment overrides: what a command that
// edits the file must start from.
func LoadStored() (Config, string, error) {
	path, err := DefaultPath()
	if err != nil {
		return Default(), "", err
	}
	return loadFile(path, noEnv)
}

func noEnv(*Config) error { return nil }

// loadFile reads path over the defaults; env adds the environment overrides,
// which an edit of the file must not write back into it.
func loadFile(path string, env func(*Config) error) (Config, string, error) {
	cfg := Default()

	if path != "" {
		data, err := os.ReadFile(path)
		switch {
		case err == nil:
			var doc yaml.Node
			if err := yaml.Unmarshal(data, &doc); err != nil {
				return cfg, path, fmt.Errorf("parse config %s: %w", path, err)
			}
			if doc.Kind != 0 {
				var wrapped struct {
					Config        `yaml:",inline"`
					LegacyRetries *int `yaml:"max_retries"`
				}
				wrapped.Config = cfg
				dec := yaml.NewDecoder(bytes.NewReader(data))
				dec.KnownFields(true)
				if err := dec.Decode(&wrapped); err != nil && !errors.Is(err, io.EOF) {
					return cfg, path, fmt.Errorf("parse config %s: %w", path, err)
				}
				cfg = wrapped.Config
				// Canonical max_recovery_attempts wins when both keys are present.
				if wrapped.LegacyRetries != nil && !yamlHasKey(&doc, "max_recovery_attempts") {
					cfg.MaxRetries = *wrapped.LegacyRetries
				}
				cfg.Language = i18n.NormalizeSetting(cfg.Language)
			}
		case errors.Is(err, os.ErrNotExist):
			// Defaults are intentional for first run.
		default:
			return cfg, path, fmt.Errorf("read config %s: %w", path, err)
		}
	}

	if err := env(&cfg); err != nil {
		return cfg, path, err
	}
	if err := cfg.Validate(); err != nil {
		return cfg, path, err
	}
	return cfg, path, nil
}

// Validate performs range and consistency checks, returning every problem.
func (c Config) Validate() error {
	var problems []string
	add := func(format string, args ...any) {
		problems = append(problems, fmt.Sprintf(format, args...))
	}

	if err := validSSID(c.SSID); err != nil {
		add("ssid: %v", err)
	}
	if err := validPlain(c.Device, "device", 128); err != nil {
		add("%v", err)
	}
	rangeInt := func(name string, v int) {
		lim := intRanges[name]
		if v < lim.min || v > lim.max {
			add("%s must be between %d and %d (got %d)", name, lim.min, lim.max, v)
		}
	}

	rangeInt("interval_sec", c.IntervalSec)
	rangeInt("connect_timeout_sec", c.ConnectTimeoutSec)
	rangeInt("dns_timeout_sec", c.DNSTimeoutSec)
	rangeInt("http_timeout_sec", c.HTTPTimeoutSec)
	rangeInt("keepalive_sec", c.KeepAliveSec)
	rangeInt("offline_limit", c.OfflineLimit)
	rangeInt("max_recovery_attempts", c.MaxRetries)
	rangeInt("radio_after", c.RadioAfter)
	rangeInt("max_backoff_sec", c.MaxBackoffSec)
	rangeInt("slow_retry_sec", c.SlowRetrySec)
	rangeInt("rssi_warn_dbm", c.RSSIWarnDBM)
	rangeInt("portal_grace_sec", c.PortalGraceSec)
	rangeInt("cooldown_sec", c.CooldownSec)
	rangeInt("failback_stable_polls", c.FailbackStablePolls)
	rangeInt("failback_min_sec", c.FailbackMinSec)

	if c.LogMaxBytes < 4096 {
		add("log_max_bytes must be at least 4096 (got %d)", c.LogMaxBytes)
	}
	if c.LogMaxTotalBytes < 4096 {
		add("log_max_total_bytes must be at least 4096 (got %d)", c.LogMaxTotalBytes)
	}
	rangeInt("log_max_files", c.LogMaxFiles)
	switch strings.ToLower(c.LogLevel) {
	case "debug", "info", "warn", "error":
	default:
		add("log_level must be one of debug, info, warn, error (got %q)", c.LogLevel)
	}
	if !i18n.IsValidSetting(c.Language) {
		add("language must be one of auto, en, tr (got %q)", c.Language)
	}
	if len(c.Probes) == 0 {
		add("probes must contain at least one http(s) URL")
	}
	for i, raw := range c.Probes {
		u, err := url.Parse(strings.TrimSpace(raw))
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			add("probes[%d] is not a valid http(s) URL: %q", i, raw)
		}
	}
	validateList := func(name string, items []string, maxLen int) {
		for i, item := range items {
			if err := validPlain(item, fmt.Sprintf("%s[%d]", name, i), maxLen); err != nil {
				add("%v", err)
			}
		}
	}
	validateList("exclude_ssids", c.ExcludeSSIDs, 64)
	validateList("metered_ssids", c.MeteredSSIDs, 64)
	validateList("priority", c.Priority, 64)
	validateList("portal_helper_status_cmd", c.PortalHelperStatusCmd, 512)
	validateList("portal_ssids", c.PortalSSIDs, 64)
	rangeInt("max_actions_per_hour", c.MaxActionsPerHour)
	rangeInt("max_radio_cycles_per_hour", c.MaxRadioCyclesPerHour)

	if len(problems) > 0 {
		return &ValidationError{Problems: problems}
	}
	return nil
}

// build-time injected values.
var (
	cfgOS   = runtime.GOOS
	cfgArch = runtime.GOARCH
)

// ValidationError aggregates every configuration problem.
type ValidationError struct {
	Problems []string
}

func (e *ValidationError) Error() string {
	return "invalid configuration:\n  - " + strings.Join(e.Problems, "\n  - ")
}

func yamlHasKey(doc *yaml.Node, key string) bool {
	if doc == nil || len(doc.Content) == 0 {
		return false
	}
	m := doc.Content[0]
	if m.Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return true
		}
	}
	return false
}

func validSSID(s string) error {
	if s == "" {
		return nil
	}
	if len([]byte(s)) > 32 {
		return errors.New("must be at most 32 bytes")
	}
	if !utf8.ValidString(s) {
		return errors.New("must be valid UTF-8")
	}
	return validPlain(s, "ssid", 32)
}

func validPlain(s, name string, max int) error {
	if len([]byte(s)) > max {
		return fmt.Errorf("%s must be at most %d bytes", name, max)
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%s must not contain control characters", name)
		}
	}
	return nil
}

// Version returns the current application version. It may be overridden at
// build time with -ldflags "-X github.com/Mefamex/wifisentinel/internal/buildinfo.Version=...".
func (c Config) Version() string {
	return buildinfo.Version
}

// Interval returns the poll interval.
func (c Config) Interval() time.Duration { return time.Duration(c.IntervalSec) * time.Second }

// ConnectTimeout returns the connect and DHCP wait budget.
func (c Config) ConnectTimeout() time.Duration {
	return time.Duration(c.ConnectTimeoutSec) * time.Second
}

// DNSTimeout returns the DNS lookup timeout.
func (c Config) DNSTimeout() time.Duration { return time.Duration(c.DNSTimeoutSec) * time.Second }

// HTTPTimeout returns the per-URL HTTP probe timeout.
func (c Config) HTTPTimeout() time.Duration { return time.Duration(c.HTTPTimeoutSec) * time.Second }

// PortalGrace returns the captive portal grace window.
func (c Config) PortalGrace() time.Duration { return time.Duration(c.PortalGraceSec) * time.Second }

// SlowRetry returns the exhausted-state retry interval.
func (c Config) SlowRetry() time.Duration { return time.Duration(c.SlowRetrySec) * time.Second }

// MaxBackoff returns the exponential backoff ceiling.
func (c Config) MaxBackoff() time.Duration { return time.Duration(c.MaxBackoffSec) * time.Second }

// Cooldown returns the per-network cooldown duration.
func (c Config) Cooldown() time.Duration { return time.Duration(c.CooldownSec) * time.Second }

// FailbackMin returns the minimum wait before failing back to a preferred network.
func (c Config) FailbackMin() time.Duration { return time.Duration(c.FailbackMinSec) * time.Second }

// OS returns the target operating system. It mirrors runtime.GOOS for
// consistency with the contract paths resolution.
func (c Config) OS() string { return cfgOS }

// Arch returns the target architecture. It mirrors runtime.GOARCH.
func (c Config) Arch() string { return cfgArch }

// Target resolves the effective target SSID: an explicit config target wins,
// otherwise the currently connected network is adopted (safe default).
func (c Config) Target(currentSSID string) string {
	if c.SSID != "" {
		return c.SSID
	}
	return currentSSID
}

// LogFilePath resolves the base name of the log files; the real files carry
// the date (logx.DailyWriter).
func (c Config) LogFilePath(defaultDir string) string {
	p := strings.TrimSpace(c.LogPath)
	if p == "" {
		return filepath.Join(defaultDir, contract.App+".log")
	}
	if strings.HasSuffix(strings.ToLower(p), ".log") {
		return p
	}
	return filepath.Join(p, contract.App+".log")
}

// Render produces the commented YAML template for the current config.
func (c Config) Render() string {
	return Render(c)
}

// PermissionWarning returns a warning when the config file is group/world
// readable on Unix-like systems. Windows NTFS does not use POSIX permission
// bits (os.Stat reports 0666), so no Unix chmod warning is emitted there.
func PermissionWarning(path string) string {
	if runtime.GOOS == "windows" {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return ""
	}
	if info.Mode().Perm()&0o077 != 0 {
		return fmt.Sprintf("config %s is readable by other users (mode %04o); run: chmod 600 %s",
			path, info.Mode().Perm(), path)
	}
	return ""
}
