package cli

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/contract"
)

func (a *App) cmdSettings(ctx context.Context, args []string) int {
	sub := "show"
	if len(args) > 0 {
		sub = args[0]
	}
	var rest []string
	if len(args) > 0 {
		rest = args[1:]
	}
	if len(args) > 0 && strings.HasPrefix(args[0], "--") {
		// hidden back-compat aliases
		switch args[0] {
		case "--show":
			sub = "show"
			rest = args[1:]
		case "--edit":
			if len(args) < 2 {
				return a.usageError("%s", a.t("cli.settings.edit_requires"))
			}
			sub = "set"
			if k, v, ok := strings.Cut(args[1], "="); ok {
				rest = []string{k, v}
			} else {
				rest = []string{args[1]}
			}
		case "--preset":
			sub = "preset"
			rest = args[1:]
		case "--reset":
			sub = "init"
			rest = []string{"--force"}
		}
	}

	switch sub {
	case "show", "list", "view":
		return a.cmdSettingsShow(rest)
	case "set", "edit":
		return a.cmdSettingsSet(rest)
	case "preset":
		return a.cmdSettingsPreset(rest)
	case "init":
		return a.cmdSettingsInit(rest)
	case "keys":
		return a.cmdSettingsKeys(hasFlag(rest, "--json"))
	default:
		return a.usageError("%s", a.t("cli.settings.unknown_sub", sub))
	}
}

func (a *App) cmdSettingsShow(args []string) int {
	jsonOut := hasFlag(args, "--json")
	defaults := hasFlag(args, "--defaults")
	keysOnly := hasFlag(args, "keys")

	if keysOnly {
		return a.cmdSettingsKeys(jsonOut)
	}

	var cfg config.Config
	var path string
	if defaults {
		cfg = config.Default()
	} else {
		var err error
		cfg, path, err = config.Load()
		if err != nil {
			printConfigError(a, path, err)
			return ExitUsage
		}
		a.setLang(cfg.Language)
	}
	if path == "" {
		if p, err := config.DefaultPath(); err == nil {
			path = p
		}
	}

	if jsonOut {
		return a.emitJSON(cfg)
	}
	if defaults {
		fmt.Fprint(a.Out, config.Render(cfg))
		return ExitOK
	}

	// Human-readable summary.
	a.printf("%s", a.t("cli.settings.config_file", path))
	if warn := config.PermissionWarning(path); warn != "" {
		a.printf("%s", a.t("cli.settings.warning", translateConfigErr(a.cat(), warn)))
	}
	// Every key from config.Keys(), so the list cannot drift from
	// `settings keys` / `settings set` (reported in #3).
	placeholders := map[string]string{
		"ssid":     a.t("cli.settings.placeholder.ssid"),
		"device":   a.t("cli.settings.placeholder.device"),
		"log_path": a.t("cli.settings.placeholder.log_path"),
	}
	for _, key := range config.Keys() {
		value := currentValue(cfg, key)
		if value == "" {
			value = placeholders[key]
		}
		a.printf("  %-32s %s", key+":", value)
	}
	return ExitOK
}

func orDefault(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func (a *App) cmdSettingsKeys(jsonOut bool) int {
	if jsonOut {
		return a.emitJSON(config.Describe())
	}
	keys := config.Keys()
	sort.Strings(keys)
	for _, k := range keys {
		a.emitf("%s", k)
	}
	return ExitOK
}

func (a *App) cmdSettingsSet(args []string) int {
	var key, value string
	switch len(args) {
	case 1:
		k, v, ok := strings.Cut(args[0], "=")
		if !ok {
			return a.usageError("%s", a.t("cli.settings.set_got", args[0]))
		}
		key, value = k, v
	case 2:
		key, value = args[0], args[1]
	default:
		return a.usageError("%s", a.t("cli.settings.set_usage"))
	}
	key = strings.TrimSpace(key)
	key = strings.TrimPrefix(key, "WIFISENTINEL_")
	key = strings.ToLower(key)

	var cfg config.Config
	var path string
	var err error

	cfg, path, err = config.LoadStored()
	if err != nil {
		printConfigError(a, path, err)
		return ExitUsage
	}
	a.setLang(cfg.Language)
	if path == "" {
		if p, pErr := config.DefaultPath(); pErr == nil {
			path = p
		}
	}

	unset := a.t("common.unset")
	prev := currentValue(cfg, key)
	if prev == "" {
		prev = unset
	}

	if err := config.Set(&cfg, key, value); err != nil {
		return a.usageError("%s", translateConfigErr(a.cat(), err.Error()))
	}
	if err := cfg.Validate(); err != nil {
		return a.usageError("%s", translateConfigErr(a.cat(), err.Error()))
	}

	if err := config.Save(path, cfg); err != nil {
		return a.failf(ExitError, "%s", a.t("cli.settings.save_err", path, translateConfigErr(a.cat(), err.Error())))
	}

	after := currentValue(cfg, key)
	if after == "" {
		after = unset
	}
	a.printf("%s", a.t("cli.settings.saved_change", key, prev, after, path))
	return ExitOK
}

func currentValue(cfg config.Config, key string) string {
	switch key {
	case "ssid":
		return cfg.SSID
	case "device":
		return cfg.Device
	case "interval_sec":
		return fmt.Sprint(cfg.IntervalSec)
	case "connect_timeout_sec":
		return fmt.Sprint(cfg.ConnectTimeoutSec)
	case "dns_timeout_sec":
		return fmt.Sprint(cfg.DNSTimeoutSec)
	case "http_timeout_sec":
		return fmt.Sprint(cfg.HTTPTimeoutSec)
	case "keepalive_sec":
		return fmt.Sprint(cfg.KeepAliveSec)
	case "offline_limit":
		return fmt.Sprint(cfg.OfflineLimit)
	case "max_recovery_attempts", "max_retries":
		return fmt.Sprint(cfg.MaxRetries)
	case "radio_after":
		return fmt.Sprint(cfg.RadioAfter)
	case "max_backoff_sec":
		return fmt.Sprint(cfg.MaxBackoffSec)
	case "slow_retry_sec":
		return fmt.Sprint(cfg.SlowRetrySec)
	case "rssi_warn_dbm":
		return fmt.Sprint(cfg.RSSIWarnDBM)
	case "log_max_bytes":
		return fmt.Sprint(cfg.LogMaxBytes)
	case "log_max_total_bytes":
		return fmt.Sprint(cfg.LogMaxTotalBytes)
	case "log_max_files":
		return fmt.Sprint(cfg.LogMaxFiles)
	case "log_path":
		return cfg.LogPath
	case "log_level":
		return cfg.LogLevel
	case "log_json":
		return fmt.Sprint(cfg.LogJSON)
	case "portal_grace_sec":
		return fmt.Sprint(cfg.PortalGraceSec)
	case "portal_helper_status_cmd":
		return strings.Join(cfg.PortalHelperStatusCmd, " ")
	case "portal_ssids":
		return strings.Join(cfg.PortalSSIDs, ", ")
	case "failover_enabled":
		return fmt.Sprint(cfg.FailoverEnabled)
	case "portal_failover_enabled":
		return fmt.Sprint(cfg.PortalFailoverEnabled)
	case "failback_enabled":
		return fmt.Sprint(cfg.FailbackEnabled)
	case "failback_stable_polls":
		return fmt.Sprint(cfg.FailbackStablePolls)
	case "failback_min_sec":
		return fmt.Sprint(cfg.FailbackMinSec)
	case "cooldown_sec":
		return fmt.Sprint(cfg.CooldownSec)
	case "exclude_ssids":
		return strings.Join(cfg.ExcludeSSIDs, ", ")
	case "metered_ssids":
		return strings.Join(cfg.MeteredSSIDs, ", ")
	case "priority":
		return strings.Join(cfg.Priority, ", ")
	case "probes":
		return strings.Join(cfg.Probes, ", ")
	case "max_actions_per_hour":
		return fmt.Sprint(cfg.MaxActionsPerHour)
	case "max_radio_cycles_per_hour":
		return fmt.Sprint(cfg.MaxRadioCyclesPerHour)
	case "update_check_enabled":
		return fmt.Sprint(cfg.UpdateCheckEnabled)
	case "disable_power_save":
		return fmt.Sprint(cfg.DisablePowerSave)
	case "auto_update_enabled":
		return fmt.Sprint(cfg.AutoUpdateEnabled)
	case "language":
		return cfg.Language
	}
	return ""
}

func (a *App) cmdSettingsPreset(args []string) int {
	if len(args) == 0 {
		for _, name := range config.PresetNames() {
			descKey := "preset." + name
			desc := a.t(descKey)
			if desc == descKey {
				desc = config.PresetDescription(name)
			}
			a.printf("%-12s %s", name, desc)
		}
		return ExitOK
	}
	if args[0] == "list" {
		return a.cmdSettingsPreset(nil)
	}
	name := args[0]

	var cfg config.Config
	var path string
	var err error

	cfg, path, err = config.LoadStored()
	if err != nil {
		// Saving now would replace the user's file with defaults.
		printConfigError(a, path, err)
		return ExitUsage
	}
	a.setLang(cfg.Language)
	if path == "" {
		if p, pErr := config.DefaultPath(); pErr == nil {
			path = p
		}
	}

	before := cfg
	if err := config.ApplyPreset(&cfg, name); err != nil {
		return a.usageError("%s", translateConfigErr(a.cat(), err.Error()))
	}
	if err := cfg.Validate(); err != nil {
		return a.usageError("%s", translateConfigErr(a.cat(), err.Error()))
	}
	if err := config.Save(path, cfg); err != nil {
		return a.failf(ExitError, "%s", a.t("cli.settings.save_err", path, translateConfigErr(a.cat(), err.Error())))
	}

	a.printf("%s", a.t("cli.settings.preset_applied", name))
	changed := changedFields(before, cfg)
	if len(changed) == 0 {
		a.printf("%s", a.t("cli.settings.preset_no_changes"))
	}
	for _, k := range changed {
		a.printf("  %s: %s -> %s", k, currentValue(before, k), currentValue(cfg, k))
	}
	a.printf("%s", a.t("cli.settings.saved_to", path))
	return ExitOK
}

func changedFields(before, after config.Config) []string {
	var changed []string
	for _, k := range config.Keys() {
		if currentValue(before, k) != currentValue(after, k) {
			changed = append(changed, k)
		}
	}
	sort.Strings(changed)
	return changed
}

func (a *App) cmdSettingsInit(args []string) int {
	force := hasFlag(args, "--force") || hasFlag(args, "-f")

	var path string
	if p, err := config.DefaultPath(); err == nil {
		path = p
	}
	if v := os.Getenv("WIFISENTINEL_CONFIG"); v != "" {
		path = v
	}

	cfg := config.Default()
	if err := config.WriteTemplate(path, cfg, force); err != nil {
		return a.failf(ExitError, "%s", translateConfigErr(a.cat(), err.Error()))
	}
	a.printf("%s", a.t("cli.settings.init_created", path))
	a.printf("%s", a.t("cli.settings.init_next"))
	a.printf("%s", a.t("cli.settings.init_step_show"))
	a.printf("%s", a.t("cli.settings.init_step_set"))
	a.printf("%s", a.t("cli.settings.init_step_preset"))
	a.printf("%s", a.t("cli.settings.init_step_run"))
	return ExitOK
}

var _ = contract.App
