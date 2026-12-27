package cli

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/contract"
)

type commandHelp struct {
	name       string
	aliases    []string
	summaryKey string
	usage      string
	example    []string
	groupKey   string
}

var commands = []commandHelp{
	// Everyday
	{name: "run", aliases: []string{"daemon", "--daemon"}, summaryKey: "cli.cmd.run", usage: "wifisentinel run [--replace]", example: []string{"wifisentinel run", "wifisentinel run --replace"}, groupKey: "cli.help.group.everyday"},
	{name: "once", aliases: []string{"--once"}, summaryKey: "cli.cmd.once", usage: "wifisentinel once", example: []string{"wifisentinel once"}, groupKey: "cli.help.group.everyday"},
	{name: "stop", summaryKey: "cli.cmd.stop", usage: "wifisentinel stop", example: []string{"wifisentinel stop"}, groupKey: "cli.help.group.everyday"},
	{name: "status", summaryKey: "cli.cmd.status", usage: "wifisentinel status [--json]", example: []string{"wifisentinel status", "wifisentinel status --json"}, groupKey: "cli.help.group.everyday"},
	{name: "current", summaryKey: "cli.cmd.current", usage: "wifisentinel current [--json]", example: []string{"wifisentinel current"}, groupKey: "cli.help.group.everyday"},
	{name: "doctor", summaryKey: "cli.cmd.doctor", usage: "wifisentinel doctor", example: []string{"wifisentinel doctor"}, groupKey: "cli.help.group.diag"},
	{name: "self-test", summaryKey: "cli.cmd.self_test", usage: "wifisentinel self-test [--json]", example: []string{"wifisentinel self-test", "wifisentinel self-test --json"}, groupKey: "cli.help.group.diag"},
	{name: "probe", aliases: []string{"--probe"}, summaryKey: "cli.cmd.probe", usage: "wifisentinel probe [--json]", example: []string{"wifisentinel probe --json"}, groupKey: "cli.help.group.diag"},
	{name: "reconnect", summaryKey: "cli.cmd.reconnect", usage: "wifisentinel reconnect", example: []string{"wifisentinel reconnect"}, groupKey: "cli.help.group.everyday"},
	{name: "priority", summaryKey: "cli.cmd.priority", usage: "wifisentinel priority list [--json] | priority set <ssid> <position> | priority remove <ssid> | priority system <ssid> <value> | priority autoconnect <ssid> on|off", example: []string{"wifisentinel priority list", `wifisentinel priority set "MyWiFi" 1`, `wifisentinel priority remove "MyWiFi"`}, groupKey: "cli.help.group.settings"},
	{name: "settings", summaryKey: "cli.cmd.settings", usage: "wifisentinel settings show [--json] [--defaults] | settings set <key> <value> | settings set key=value | settings preset [name] | settings init [--force] | settings keys [--json]", example: []string{"wifisentinel settings show", "wifisentinel settings set interval_sec 30", "wifisentinel settings preset travel"}, groupKey: "cli.help.group.settings"},
	{name: "logs", summaryKey: "cli.cmd.logs", usage: "wifisentinel logs [--tail N] [--detail] [--json] | logs export [--level standard|strict] [--yes] [--out path]", example: []string{"wifisentinel logs", "wifisentinel logs --detail", "wifisentinel logs export --level strict --yes"}, groupKey: "cli.help.group.diag"},
	{name: "open", summaryKey: "cli.cmd.open", usage: "wifisentinel open [config|logs|state|export]", example: []string{"wifisentinel open logs"}, groupKey: "cli.help.group.everyday"},
	// Integration JSON
	{name: "paths", summaryKey: "cli.cmd.paths", usage: "wifisentinel paths [--json]", example: []string{"wifisentinel paths --json"}, groupKey: "cli.help.group.json"},
	{name: "version", summaryKey: "cli.cmd.version", usage: "wifisentinel version [--json] [--check]", example: []string{"wifisentinel version"}, groupKey: "cli.help.group.json"},
	{name: "update", summaryKey: "cli.cmd.update", usage: "wifisentinel update [--json] [--apply]", example: []string{"wifisentinel update", "wifisentinel update --apply"}, groupKey: "cli.help.group.json"},
	{name: "help", summaryKey: "cli.cmd.help", usage: "wifisentinel help [command]", example: []string{"wifisentinel help run", "wifisentinel help settings"}, groupKey: "cli.help.group.everyday"},
}

// cmdHelp renders help; `help <command>` shows per-command details + examples.
func (a *App) cmdHelp(topic string) int {
	if topic != "" {
		topic = strings.TrimLeft(topic, "-")
		for _, c := range commands {
			if c.name == topic || slices.Contains(c.aliases, topic) {
				a.printf("%s - %s\n", c.name, a.t(c.summaryKey))
				if len(c.aliases) > 0 {
					a.printf("%s", a.t("cli.help.aliases", strings.Join(c.aliases, ", ")))
				}
				a.printf("%s", a.t("cli.help.usage", c.usage))
				if len(c.example) > 0 {
					a.printf("%s", a.t("cli.help.examples"))
					for _, ex := range c.example {
						a.printf("  %s", ex)
					}
				}
				return ExitOK
			}
		}
		return a.failf(ExitUsage, "%s", a.t("cli.err.unknown_cmd", topic))
	}

	cfgPath, _ := config.DefaultPath()
	logDir := ""
	stateDir := ""
	if paths, err := contract.Resolve(version()); err == nil {
		logDir = paths.LogDir
		stateDir = paths.StateDir
		if p := configPathOrEmpty(); p != "" {
			cfgPath = p
		}
	}

	w := tabwriter.NewWriter(a.ErrOut, 0, 2, 2, ' ', 0)
	fmt.Fprintln(w, a.t("cli.help.tagline"))
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, a.t("cli.help.quickstart"))
	fmt.Fprintf(w, "  wifisentinel doctor\t%s\n", a.t("cli.help.qs_doctor"))
	fmt.Fprintf(w, "  wifisentinel run\t%s\n", a.t("cli.help.qs_run"))
	fmt.Fprintf(w, "  wifisentinel status\t%s\n", a.t("cli.help.qs_status"))
	fmt.Fprintln(w, "")

	groups := []string{
		"cli.help.group.everyday",
		"cli.help.group.settings",
		"cli.help.group.diag",
		"cli.help.group.json",
	}
	for _, groupKey := range groups {
		fmt.Fprintf(w, "%s:\n", a.t(groupKey))
		for _, c := range commands {
			if c.groupKey != groupKey {
				continue
			}
			fmt.Fprintf(w, "  %s\t%s\n", c.name, a.t(c.summaryKey))
		}
		fmt.Fprintln(w, "")
	}

	fmt.Fprintln(w, a.t("cli.help.on_this_machine"))
	fmt.Fprint(w, a.t("cli.help.path_config", cfgPath))
	fmt.Fprint(w, a.t("cli.help.path_logs", logDir))
	fmt.Fprint(w, a.t("cli.help.path_state", stateDir))
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, a.t("cli.help.exit_codes"))
	fmt.Fprintf(w, "  0\t%s\n", a.t("cli.help.exit_0"))
	fmt.Fprintf(w, "  1\t%s\n", a.t("cli.help.exit_1"))
	fmt.Fprintf(w, "  2\t%s\n", a.t("cli.help.exit_2"))
	fmt.Fprintf(w, "  3\t%s\n", a.t("cli.help.exit_3"))
	fmt.Fprintf(w, "  4\t%s\n", a.t("cli.help.exit_4"))
	fmt.Fprintf(w, "  5\t%s\n", a.t("cli.help.exit_5"))
	fmt.Fprintf(w, "  6\t%s\n", a.t("cli.help.exit_6"))
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, a.t("cli.help.footer_config"))
	fmt.Fprintln(w, a.t("cli.help.footer_env"))
	_ = runtime.GOOS
	w.Flush()
	return ExitOK
}

func configPathOrEmpty() string {
	p, err := config.DefaultPath()
	if err != nil {
		return ""
	}
	return p
}

// cmdShortSummary prints read-only status + hint; it never touches the network.
func (a *App) cmdShortSummary(ctx context.Context) int {
	a.printf("%s", a.t("cli.summary.title"))
	a.printf("%s", a.t("cli.summary.version", version()))

	if cfg, cfgPath, err := loadConfigTolerant(); err != nil {
		a.printf("%s", a.t("cli.summary.config_err", configProblemCat(a.cat(), cfgPath, err)))
	} else {
		a.setLang(cfg.Language)
		if cfg.SSID != "" {
			a.printf("%s", a.t("cli.summary.target_cfg"))
		} else {
			a.printf("%s", a.t("cli.summary.target_cur"))
		}
	}

	if p, err := contract.Resolve(version()); err == nil {
		a.printf("%s", a.t("cli.summary.config_file", p.ConfigFile))
		a.printf("%s", a.t("cli.summary.log_dir", p.LogDir))
	}

	a.printf("")
	a.printf("%s", a.t("cli.summary.safe_checks"))
	a.printf("%s", a.t("cli.summary.check_doctor"))
	a.printf("%s", a.t("cli.summary.check_status"))
	a.printf("%s", a.t("cli.summary.check_probe"))
	a.printf("")
	a.printf("%s", a.t("cli.summary.start_hint"))
	a.printf("%s", a.t("cli.summary.help_hint"))
	return ExitOK
}
