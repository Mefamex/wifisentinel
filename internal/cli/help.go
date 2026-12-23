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
	name    string
	aliases []string
	summary string
	usage   string
	example []string
	group   string
}

var commands = []commandHelp{
	// Everyday
	{name: "run", aliases: []string{"daemon", "--daemon"}, summary: "start protection (--replace replaces an active run)", usage: "wifisentinel run [--replace]", example: []string{"wifisentinel run", "wifisentinel run --replace"}, group: "Everyday"},
	{name: "once", aliases: []string{"--once"}, summary: "check and recover one time, then exit", usage: "wifisentinel once", example: []string{"wifisentinel once"}, group: "Everyday"},
	{name: "status", summary: "show current protection state", usage: "wifisentinel status [--json]", example: []string{"wifisentinel status", "wifisentinel status --json"}, group: "Everyday"},
	{name: "current", summary: "show the currently connected network", usage: "wifisentinel current [--json]", example: []string{"wifisentinel current"}, group: "Everyday"},
	{name: "doctor", summary: "check requirements and suggest fixes", usage: "wifisentinel doctor", example: []string{"wifisentinel doctor"}, group: "Diagnostics"},
	{name: "probe", aliases: []string{"--probe"}, summary: "measure L2/L3/L7 without changing the network", usage: "wifisentinel probe [--json]", example: []string{"wifisentinel probe --json"}, group: "Diagnostics"},
	{name: "reconnect", summary: "disconnect and reconnect the target network", usage: "wifisentinel reconnect", example: []string{"wifisentinel reconnect"}, group: "Everyday"},
	{name: "priority", summary: "list or set saved-network priority", usage: "wifisentinel priority list [--json] | priority set <ssid> <rank>", example: []string{"wifisentinel priority list", `wifisentinel priority set "MyWiFi" 1`}, group: "Settings"},
	{name: "settings", summary: "show, set, create or preset configuration", usage: "wifisentinel settings show [--json] [--defaults] | settings set <key> <value> | settings set key=value | settings preset [name] | settings init [--force] | settings keys", example: []string{"wifisentinel settings show", "wifisentinel settings set interval_sec 30", "wifisentinel settings preset travel"}, group: "Settings"},
	{name: "logs", summary: "view recent logs; export a redacted support bundle", usage: "wifisentinel logs [--tail N] [--detail] | logs export [--level standard|strict] [--yes] [--out path]", example: []string{"wifisentinel logs", "wifisentinel logs --detail", "wifisentinel logs export --level strict --yes"}, group: "Diagnostics"},
	{name: "open", summary: "open config, logs or state folder", usage: "wifisentinel open [config|logs|state]", example: []string{"wifisentinel open logs"}, group: "Everyday"},
	// Integration JSON
	{name: "paths", summary: "show platform-standard paths", usage: "wifisentinel paths [--json]", example: []string{"wifisentinel paths --json"}, group: "Integration (JSON)"},
	{name: "version", summary: "show version", usage: "wifisentinel version [--json] [--check]", example: []string{"wifisentinel version"}, group: "Integration (JSON)"},
	{name: "update", summary: "check for a newer release", usage: "wifisentinel update [--json]", example: []string{"wifisentinel update"}, group: "Integration (JSON)"},
	{name: "help", summary: "show this help; `help <command>` for details", usage: "wifisentinel help [command]", example: []string{"wifisentinel help run", "wifisentinel help settings"}, group: "Everyday"},
}

// cmdHelp renders help; `help <command>` shows per-command details + examples.
func (a *App) cmdHelp(topic string) int {
	if topic != "" {
		topic = strings.TrimLeft(topic, "-")
		for _, c := range commands {
			if c.name == topic || slices.Contains(c.aliases, topic) {
				a.printf("%s - %s\n", c.name, c.summary)
				if len(c.aliases) > 0 {
					a.printf("aliases: %s\n", strings.Join(c.aliases, ", "))
				}
				a.printf("usage:   %s\n", c.usage)
				if len(c.example) > 0 {
					a.printf("examples:")
					for _, ex := range c.example {
						a.printf("  %s", ex)
					}
				}
				return ExitOK
			}
		}
		return a.failf(ExitUsage, "unknown command %q. Run \"wifisentinel help\".", topic)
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
	fmt.Fprintln(w, "WiFi Sentinel - keep Wi-Fi connected with careful, bounded recovery.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Quick start:")
	fmt.Fprintln(w, "  wifisentinel doctor\tcheck what is needed")
	fmt.Fprintln(w, "  wifisentinel run\tstart protection")
	fmt.Fprintln(w, "  wifisentinel status\tsee current state")
	fmt.Fprintln(w, "")

	groups := []string{"Everyday", "Settings", "Diagnostics", "Integration (JSON)"}
	for _, group := range groups {
		fmt.Fprintf(w, "%s:\n", group)
		for _, c := range commands {
			if c.group != group {
				continue
			}
			fmt.Fprintf(w, "  %s\t%s\n", c.name, c.summary)
		}
		fmt.Fprintln(w, "")
	}

	fmt.Fprintln(w, "On this machine:")
	fmt.Fprintf(w, "  config : %s\n", cfgPath)
	fmt.Fprintf(w, "  logs   : %s\n", logDir)
	fmt.Fprintf(w, "  state  : %s\n", stateDir)
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Exit codes:")
	fmt.Fprintln(w, "  0\tsuccess")
	fmt.Fprintln(w, "  1\truntime error")
	fmt.Fprintln(w, "  2\tusage or invalid setting")
	fmt.Fprintln(w, "  3\tno Wi-Fi connection and no target network")
	fmt.Fprintln(w, "  4\tanother wifisentinel is already running")
	fmt.Fprintln(w, "  5\tpermission required (e.g. location)")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Global: WIFISENTINEL_CONFIG selects a custom config file.")
	fmt.Fprintln(w, "Environment overrides: WIFISENTINEL_* (see settings keys).")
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
	a.printf("WiFi Sentinel - Wi-Fi connection guard, smart recovery and failover.")
	a.printf("version %s\n", version())

	if cfg, _, err := loadConfigTolerant(); err != nil {
		a.printf("config: %v", err)
	} else if cfg.SSID != "" {
		a.printf("target network: configured")
	} else {
		a.printf("target network: currently connected network")
	}

	if p, err := contract.Resolve(version()); err == nil {
		a.printf("config file : %s", p.ConfigFile)
		a.printf("log dir     : %s", p.LogDir)
	}

	a.printf("")
	a.printf("Safe read-only checks:")
	a.printf("  wifisentinel doctor    check requirements")
	a.printf("  wifisentinel status    current state")
	a.printf("  wifisentinel probe     measure without changing anything")
	a.printf("")
	a.printf("To start protection: wifisentinel run")
	a.printf("Full help:           wifisentinel help")
	return ExitOK
}
