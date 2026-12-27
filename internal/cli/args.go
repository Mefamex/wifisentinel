package cli

import (
	"errors"
	"slices"
	"strings"

	"github.com/Mefamex/wifisentinel/internal/i18n"
)

// argSpec lists what a command accepts. Everything else is refused, so a typo
// such as `run --replce` or `logs export --levl strict` is never ignored.
type argSpec struct {
	flags  []string // without a value
	values []string // need a value: `--name value` or `--name=value`
	max    int      // arguments that are not flags
	raw    bool     // arguments are free text (a network name may start with "-")
}

var argSpecs = map[string]argSpec{
	"help":                 {max: 2},
	"version":              {flags: []string{"--json", "--check", "check"}},
	"paths":                {flags: []string{"--json"}},
	"status":               {flags: []string{"--json"}},
	"current":              {flags: []string{"--json"}},
	"run":                  {flags: []string{"--replace"}},
	"once":                 {},
	"stop":                 {},
	"probe":                {flags: []string{"--json"}},
	"reconnect":            {},
	"doctor":               {},
	"self-test":            {flags: []string{"--json"}},
	"update":               {flags: []string{"--json", "--apply", "check"}},
	"open":                 {max: 1},
	"logs":                 {flags: []string{"--detail", "--json"}, values: []string{"--tail"}, max: 1},
	"logs export":          {flags: []string{"--yes"}, values: []string{"--level", "--redact-level", "--out", "--output"}},
	"priority":             {raw: true}, // reports its own usage
	"priority list":        {flags: []string{"--json"}},
	"priority set":         {raw: true},
	"priority remove":      {raw: true},
	"priority system":      {raw: true},
	"priority autoconnect": {raw: true},
	"settings":             {raw: true}, // unknown subcommand: reports its own usage
	"settings show":        {flags: []string{"--json", "--defaults", "keys"}},
	"settings set":         {raw: true},
	"settings preset":      {max: 1},
	"settings init":        {flags: []string{"--force", "-f"}},
	"settings keys":        {flags: []string{"--json"}},
}

// subAliases maps other spellings of a subcommand to the name in argSpecs.
var subAliases = map[string]string{
	"logs --export":     "logs export",
	"settings list":     "settings show",
	"settings view":     "settings show",
	"settings --show":   "settings show",
	"settings edit":     "settings set",
	"settings --edit":   "settings set",
	"settings --preset": "settings preset",
	"settings --reset":  "settings init",
}

// specFor finds the spec of a command line and the arguments it applies to.
func specFor(name string, rest []string) (string, argSpec, []string) {
	if len(rest) > 0 {
		full := name + " " + rest[0]
		if alias, ok := subAliases[full]; ok {
			full = alias
		}
		if spec, ok := argSpecs[full]; ok {
			return full, spec, rest[1:]
		}
	}
	return name, argSpecs[name], rest
}

// wantsHelp reports whether the user asks for help instead of the command.
func wantsHelp(name string, rest []string) bool {
	_, spec, args := specFor(name, rest)
	if len(args) == 1 && args[0] == "help" && name != "help" {
		return true
	}
	if spec.raw && len(args) > 1 { // `settings set ssid -h`: a value
		return false
	}
	return slices.Contains(args, "--help") || slices.Contains(args, "-h")
}

// checkArgs returns an error for an argument the command does not know.
func checkArgs(cat *i18n.Catalog, name string, rest []string) error {
	full, spec, args := specFor(name, rest)
	if spec.raw {
		return nil
	}
	hint := cat.T("cli.args.hint", name)
	positional := 0
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if slices.Contains(spec.flags, arg) {
			continue
		}
		flag, value, joined := strings.Cut(arg, "=")
		if slices.Contains(spec.values, flag) {
			if !joined && i+1 < len(args) {
				i++
				value = args[i]
			}
			if value == "" || strings.HasPrefix(value, "--") {
				return errors.New(cat.T("cli.args.needs_value", full, flag, hint))
			}
			continue
		}
		if strings.HasPrefix(arg, "-") {
			return errors.New(cat.T("cli.args.unknown_opt", full, arg, hint))
		}
		if positional++; positional > spec.max {
			return errors.New(cat.T("cli.args.unexpected", full, arg, hint))
		}
	}
	return nil
}
