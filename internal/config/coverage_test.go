package config

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestCmdUnmarshalYAMLAndEmpty(t *testing.T) {
	var c Cmd
	if !c.Empty() {
		t.Fatal("zero Cmd should be empty")
	}

	// Sequence form.
	if err := yaml.Unmarshal([]byte(`["helper", "--json"]`), &c); err != nil {
		t.Fatalf("sequence unmarshal: %v", err)
	}
	if c.Empty() || len(c) != 2 || c[0] != "helper" || c[1] != "--json" {
		t.Fatalf("sequence got %q", c)
	}

	// Scalar form.
	if err := yaml.Unmarshal([]byte(`"helper --status"`), &c); err != nil {
		t.Fatalf("scalar unmarshal: %v", err)
	}
	if len(c) != 2 || c[0] != "helper" || c[1] != "--status" {
		t.Fatalf("scalar got %q", c)
	}

	// Blank scalar clears command.
	if err := yaml.Unmarshal([]byte(`"   "`), &c); err != nil {
		t.Fatalf("blank scalar unmarshal: %v", err)
	}
	if !c.Empty() {
		t.Fatalf("blank scalar got %q, want empty", c)
	}

	// Mapping node is rejected.
	if err := yaml.Unmarshal([]byte(`{a: b}`), &c); err == nil {
		t.Fatal("mapping node should fail unmarshal")
	}
}

func TestApplyEnvAllTypesAndErrors(t *testing.T) {
	t.Setenv("WIFISENTINEL_SSID", "TestNet")
	t.Setenv("WIFISENTINEL_DEVICE", "wlan0")
	t.Setenv("WIFISENTINEL_LOG_LEVEL", "debug")
	t.Setenv("WIFISENTINEL_PORTAL_HELPER_STATUS_CMD", "helper --json")
	t.Setenv("WIFISENTINEL_INTERVAL_SEC", "20")
	t.Setenv("WIFISENTINEL_LOG_MAX_BYTES", "16384")
	t.Setenv("WIFISENTINEL_LOG_MAX_TOTAL_BYTES", "65536")
	t.Setenv("WIFISENTINEL_LOG_JSON", "yes")
	t.Setenv("WIFISENTINEL_FAILOVER_ENABLED", "off")
	t.Setenv("WIFISENTINEL_PORTAL_FAILOVER_ENABLED", "1")
	t.Setenv("WIFISENTINEL_FAILBACK_ENABLED", "")
	t.Setenv("WIFISENTINEL_UPDATE_CHECK_ENABLED", "disabled")
	t.Setenv("WIFISENTINEL_PRIORITY", "NetA, NetB , ")
	t.Setenv("WIFISENTINEL_EXCLUDE_SSIDS", "")

	cfg := Default()
	if err := ApplyEnv(&cfg); err != nil {
		t.Fatalf("ApplyEnv: %v", err)
	}
	if cfg.SSID != "TestNet" || cfg.Device != "wlan0" || cfg.LogLevel != "debug" {
		t.Fatalf("string overrides failed: %+v", cfg)
	}
	if len(cfg.PortalHelperStatusCmd) != 2 || cfg.PortalHelperStatusCmd[0] != "helper" {
		t.Fatalf("cmd override failed: %q", cfg.PortalHelperStatusCmd)
	}
	if cfg.IntervalSec != 20 || cfg.LogMaxBytes != 16384 || cfg.LogMaxTotalBytes != 65536 {
		t.Fatalf("int/int64 overrides failed: %+v", cfg)
	}
	if !cfg.LogJSON || cfg.FailoverEnabled || !cfg.PortalFailoverEnabled || cfg.FailbackEnabled || cfg.UpdateCheckEnabled {
		t.Fatalf("bool overrides failed: log_json=%v failover=%v portal=%v failback=%v update=%v",
			cfg.LogJSON, cfg.FailoverEnabled, cfg.PortalFailoverEnabled, cfg.FailbackEnabled, cfg.UpdateCheckEnabled)
	}
	if len(cfg.Priority) != 2 || cfg.Priority[0] != "NetA" || cfg.Priority[1] != "NetB" {
		t.Fatalf("priority override = %q", cfg.Priority)
	}
	if len(cfg.ExcludeSSIDs) != 0 {
		t.Fatalf("empty list override = %q, want empty", cfg.ExcludeSSIDs)
	}

	// Clearing portal helper command with empty env var.
	t.Setenv("WIFISENTINEL_PORTAL_HELPER_STATUS_CMD", "   ")
	if err := ApplyEnv(&cfg); err != nil {
		t.Fatalf("ApplyEnv clear cmd: %v", err)
	}
	if !cfg.PortalHelperStatusCmd.Empty() {
		t.Fatalf("expected cleared cmd, got %q", cfg.PortalHelperStatusCmd)
	}
}

func TestApplyEnvInvalidValues(t *testing.T) {
	t.Run("invalid int", func(t *testing.T) {
		t.Setenv("WIFISENTINEL_INTERVAL_SEC", "not-an-int")
		cfg := Default()
		if err := ApplyEnv(&cfg); err == nil || !strings.Contains(err.Error(), "WIFISENTINEL_INTERVAL_SEC") {
			t.Fatalf("err = %v, want WIFISENTINEL_INTERVAL_SEC error", err)
		}
	})
	t.Run("invalid int64", func(t *testing.T) {
		t.Setenv("WIFISENTINEL_LOG_MAX_BYTES", "abc")
		cfg := Default()
		if err := ApplyEnv(&cfg); err == nil || !strings.Contains(err.Error(), "WIFISENTINEL_LOG_MAX_BYTES") {
			t.Fatalf("err = %v, want WIFISENTINEL_LOG_MAX_BYTES error", err)
		}
	})
	t.Run("invalid bool", func(t *testing.T) {
		t.Setenv("WIFISENTINEL_LOG_JSON", "maybe")
		cfg := Default()
		if err := ApplyEnv(&cfg); err == nil || !strings.Contains(err.Error(), "WIFISENTINEL_LOG_JSON") {
			t.Fatalf("err = %v, want WIFISENTINEL_LOG_JSON error", err)
		}
	})
}

func TestSetAllSupportedKeysAndErrors(t *testing.T) {
	sampleValues := map[string]string{
		"ssid":                      "OfficeNet",
		"device":                    "wlan0",
		"interval_sec":              "15",
		"connect_timeout_sec":       "25",
		"dns_timeout_sec":           "4",
		"http_timeout_sec":          "5",
		"keepalive_sec":             "30",
		"offline_limit":             "3",
		"max_recovery_attempts":     "4",
		"radio_after":               "3",
		"max_backoff_sec":           "60",
		"slow_retry_sec":            "600",
		"rssi_warn_dbm":             "-75",
		"log_max_bytes":             "1048576",
		"log_max_total_bytes":       "10485760",
		"log_max_files":             "10",
		"log_path":                  "logs",
		"log_level":                 "WARN",
		"log_json":                  "true",
		"portal_grace_sec":          "90",
		"portal_helper_status_cmd":  "helper --status",
		"portal_ssids":              "HotelWiFi, CafeWiFi",
		"failover_enabled":          "true",
		"portal_failover_enabled":   "false",
		"failback_enabled":          "yes",
		"failback_stable_polls":     "3",
		"failback_min_sec":          "120",
		"cooldown_sec":              "300",
		"exclude_ssids":             "Guest",
		"metered_ssids":             "PhoneHotspot",
		"priority":                  "OfficeNet, BackupNet",
		"probes":                    "https://example.com/generate_204",
		"max_actions_per_hour":      "8",
		"max_radio_cycles_per_hour": "3",
		"update_check_enabled":      "off",
		"auto_update_enabled":       "false",
		"disable_power_save":        "true",
		"language":                  "TR",
	}

	cfg := Default()
	for _, key := range Keys() {
		val, ok := sampleValues[key]
		if !ok {
			t.Fatalf("Keys() includes untested key %q", key)
		}
		if err := Set(&cfg, key, val); err != nil {
			t.Fatalf("Set(%q, %q) = %v", key, val, err)
		}
	}
	if cfg.LogLevel != "warn" {
		t.Fatalf("LogLevel = %q, want lowercase warn", cfg.LogLevel)
	}
	if cfg.Language != "tr" {
		t.Fatalf("Language = %q, want lowercase tr", cfg.Language)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("config after setting all keys failed validation: %v", err)
	}

	// Error cases.
	if err := Set(&cfg, "unknown_key", "1"); err == nil {
		t.Fatal("unknown key should fail")
	}
	if err := Set(&cfg, "interval_sec", "bad"); err == nil {
		t.Fatal("invalid int should fail")
	}
	if err := Set(&cfg, "log_max_bytes", "bad"); err == nil {
		t.Fatal("invalid int64 should fail")
	}
	if err := Set(&cfg, "log_json", "notabool"); err == nil {
		t.Fatal("invalid bool should fail")
	}
}

func TestValidateEdgeCasesAndErrorFormatting(t *testing.T) {
	cfg := Default()
	cfg.SSID = strings.Repeat("a", 33)
	cfg.Device = "bad\x00dev"
	cfg.LogMaxBytes = 100
	cfg.LogMaxTotalBytes = 100
	cfg.LogLevel = "verbose"
	cfg.Probes = nil
	cfg.ExcludeSSIDs = []string{"bad\nssid"}
	cfg.MeteredSSIDs = []string{strings.Repeat("m", 65)}
	cfg.Priority = []string{"bad\x7f"}
	cfg.PortalHelperStatusCmd = Cmd{"bad\tcmd"}
	cfg.PortalSSIDs = []string{"bad\rssid"}

	err := cfg.Validate()
	if err == nil {
		t.Fatal("expected ValidationError")
	}
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected *ValidationError, got %T", err)
	}
	msg := ve.Error()
	for _, want := range []string{
		"invalid configuration:",
		"ssid:",
		"device must not contain control characters",
		"log_max_bytes",
		"log_max_total_bytes",
		"log_level",
		"probes must contain at least one",
		"exclude_ssids[0]",
		"metered_ssids[0]",
		"priority[0]",
		"portal_helper_status_cmd[0]",
		"portal_ssids[0]",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("ValidationError missing %q in:\n%s", want, msg)
		}
	}

	// Invalid UTF-8 SSID and invalid probe URL.
	cfg2 := Default()
	cfg2.SSID = string([]byte{0xff, 0xfe})
	cfg2.Probes = []string{"ftp://example.com/file", "https://"}
	if err := cfg2.Validate(); err == nil || !strings.Contains(err.Error(), "valid UTF-8") || !strings.Contains(err.Error(), "probes[0]") {
		t.Fatalf("unexpected validation err: %v", err)
	}
}

func TestConfigHelpersAndAccessors(t *testing.T) {
	cfg := Default()
	if cfg.Version() == "" || cfg.OS() == "" || cfg.Arch() == "" {
		t.Fatalf("empty build/runtime metadata: %q %q %q", cfg.Version(), cfg.OS(), cfg.Arch())
	}
	if cfg.Interval() != time.Duration(cfg.IntervalSec)*time.Second ||
		cfg.ConnectTimeout() != time.Duration(cfg.ConnectTimeoutSec)*time.Second ||
		cfg.DNSTimeout() != time.Duration(cfg.DNSTimeoutSec)*time.Second ||
		cfg.HTTPTimeout() != time.Duration(cfg.HTTPTimeoutSec)*time.Second ||
		cfg.PortalGrace() != time.Duration(cfg.PortalGraceSec)*time.Second ||
		cfg.SlowRetry() != time.Duration(cfg.SlowRetrySec)*time.Second ||
		cfg.MaxBackoff() != time.Duration(cfg.MaxBackoffSec)*time.Second ||
		cfg.Cooldown() != time.Duration(cfg.CooldownSec)*time.Second ||
		cfg.FailbackMin() != time.Duration(cfg.FailbackMinSec)*time.Second {
		t.Fatal("duration accessors mismatch")
	}

	if got := cfg.Target("CurrentNet"); got != "CurrentNet" {
		t.Fatalf("Target(empty ssid) = %q, want CurrentNet", got)
	}
	cfg.SSID = "ExplicitNet"
	if got := cfg.Target("CurrentNet"); got != "ExplicitNet" {
		t.Fatalf("Target(explicit ssid) = %q, want ExplicitNet", got)
	}

	baseDir := t.TempDir()
	if got := cfg.LogFilePath(baseDir); !strings.HasSuffix(got, "wifisentinel.log") {
		t.Fatalf("LogFilePath(default) = %q", got)
	}
	cfg.LogPath = filepath.Join(baseDir, "custom.log")
	if got := cfg.LogFilePath(baseDir); got != cfg.LogPath {
		t.Fatalf("LogFilePath(.log) = %q, want %q", got, cfg.LogPath)
	}
	cfg.LogPath = filepath.Join(baseDir, "customdir")
	if got := cfg.LogFilePath(baseDir); got != filepath.Join(cfg.LogPath, "wifisentinel.log") {
		t.Fatalf("LogFilePath(dir) = %q", got)
	}

	if rendered := cfg.Render(); !strings.Contains(rendered, "ExplicitNet") {
		t.Fatal("Config.Render() missing SSID")
	}

	// Secret helpers.
	var emptySec Secret
	if emptySec.IsSet() || emptySec.Reveal() != "" {
		t.Fatal("empty Secret mismatch")
	}
	sec := Secret("top-secret-value")
	if !sec.IsSet() || sec.Reveal() != "top-secret-value" || sec.String() != "***" {
		t.Fatal("non-empty Secret mismatch")
	}
}

func TestLoadAndWriteTemplateAndPermissionWarning(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "sub", "config.yaml")
	t.Setenv("WIFISENTINEL_CONFIG", cfgPath)

	// Load on missing file returns defaults cleanly.
	cfg, gotPath, err := Load()
	if err != nil || gotPath != cfgPath {
		t.Fatalf("Load missing = (%v, %q, %v)", cfg.IntervalSec, gotPath, err)
	}

	// Empty path rejected by WriteTemplate.
	if err := WriteTemplate("", Default(), false); err == nil {
		t.Fatal("WriteTemplate empty path should fail")
	}

	// WriteTemplate creates parent dir and file; second call without force fails.
	if err := WriteTemplate(cfgPath, Default(), false); err != nil {
		t.Fatalf("WriteTemplate: %v", err)
	}
	if err := WriteTemplate(cfgPath, Default(), false); err == nil {
		t.Fatal("second WriteTemplate without force should fail")
	}
	if err := WriteTemplate(cfgPath, Default(), true); err != nil {
		t.Fatalf("WriteTemplate force: %v", err)
	}

	// Reading a directory as config file returns a read error.
	if _, _, err := LoadFile(tmp); err == nil {
		t.Fatal("LoadFile on directory should fail")
	}

	// PermissionWarning: non-existent & dir return "".
	if warn := PermissionWarning(filepath.Join(tmp, "nope.yaml")); warn != "" {
		t.Fatalf("unexpected warn for missing file: %q", warn)
	}
	if warn := PermissionWarning(tmp); warn != "" {
		t.Fatalf("unexpected warn for dir: %q", warn)
	}
	if runtime.GOOS == "windows" {
		if warn := PermissionWarning(cfgPath); warn != "" {
			t.Fatalf("unexpected permission warning on Windows: %q", warn)
		}
	} else {
		_ = os.Chmod(cfgPath, 0o644)
		if warn := PermissionWarning(cfgPath); warn == "" {
			t.Fatal("expected permission warning for 0644 on Unix")
		}
		_ = os.Chmod(cfgPath, 0o600)
		if warn := PermissionWarning(cfgPath); warn != "" {
			t.Fatalf("unexpected permission warning for 0600: %q", warn)
		}
	}

	// Age helper.
	if got := Age(time.Time{}); got != "never" {
		t.Fatalf("Age(zero) = %q, want never", got)
	}
	if got := Age(time.Now().Add(-5 * time.Second)); !strings.HasSuffix(got, " ago") {
		t.Fatalf("Age(5s) = %q, want ' ago' suffix", got)
	}
	if got := Age(time.Now().Add(-2 * time.Minute)); !strings.HasSuffix(got, " ago") {
		t.Fatalf("Age(2m) = %q, want ' ago' suffix", got)
	}
}

func TestSetListKeyBlockYAMLAndMovePriorityAndFormatValue(t *testing.T) {
	// Regression test: SetListKey on a block-style YAML list must replace the
	// entire block cleanly without leaving orphaned "- item" lines.
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.yaml")
	initial := "interval_sec: 15\npriority:\n  - OldA\n  - OldB\nfailover_enabled: true\n"
	if err := os.WriteFile(cfgPath, []byte(initial), 0o600); err != nil {
		t.Fatalf("write initial: %v", err)
	}

	if err := SetListKey(cfgPath, "priority", []string{"NewA", "NewB"}); err != nil {
		t.Fatalf("SetListKey block list: %v", err)
	}
	cfg, _, err := LoadFile(cfgPath)
	if err != nil {
		t.Fatalf("LoadFile after SetListKey on block list failed: %v", err)
	}
	if len(cfg.Priority) != 2 || cfg.Priority[0] != "NewA" || cfg.Priority[1] != "NewB" {
		t.Fatalf("Priority = %q, want [NewA NewB]", cfg.Priority)
	}

	// MovePriority clamping (<1 and >len+1) and case-insensitive dedup.
	if _, err := MovePriority(cfgPath, "newb", 1); err != nil {
		t.Fatalf("MovePriority(0): %v", err)
	}
	if _, err := MovePriority(cfgPath, "Third", 99); err != nil {
		t.Fatalf("MovePriority(99): %v", err)
	}
	cfg, _, err = LoadFile(cfgPath)
	if err != nil {
		t.Fatalf("LoadFile after MovePriority: %v", err)
	}
	if len(cfg.Priority) != 3 || cfg.Priority[0] != "newb" || cfg.Priority[2] != "Third" {
		t.Fatalf("Priority after moves = %q", cfg.Priority)
	}

	// SetListKey missing file returns error.
	if err := SetListKey(filepath.Join(tmp, "missing.yaml"), "priority", nil); err == nil {
		t.Fatal("SetListKey missing file should fail")
	}

	// FormatValue covers all branches.
	if FormatValue("hi") != `"hi"` ||
		FormatValue(true) != "true" ||
		FormatValue(42) != "42" ||
		FormatValue(int64(99)) != "99" ||
		FormatValue([]string{}) != "[]" ||
		FormatValue([]string{"a", "b"}) != "[a, b]" ||
		FormatValue(3.5) != "3.5" {
		t.Fatal("FormatValue returned unexpected output")
	}
}

func TestAllPresetsValidate(t *testing.T) {
	for _, name := range PresetNames() {
		if PresetDescription(name) == "" {
			t.Errorf("empty description for preset %q", name)
		}
		cfg := Default()
		if err := ApplyPreset(&cfg, name); err != nil {
			t.Errorf("ApplyPreset(%q) = %v", name, err)
		}
		if err := cfg.Validate(); err != nil {
			t.Errorf("preset %q failed Validate(): %v", name, err)
		}
	}
}
