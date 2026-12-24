package cli

import (
	"context"
	"runtime"

	"github.com/Mefamex/wifisentinel/internal/contract"
)

func (a *App) cmdVersion(args []string) int {
	jsonOut := hasFlag(args, "--json")
	check := hasFlag(args, "--check") || hasFlag(args, "check")

	if check {
		// `version --check` behaves like `update`.
		return a.cmdUpdateCheck(ctxForVersion(), args, true)
	}

	v := version()
	if jsonOut {
		return a.emitJSON(map[string]any{
			"schema_version": contract.SchemaVersion,
			"version":        v,
			"os":             runtimeOS(),
			"arch":           runtimeArch(),
			"app":            contract.App,
		})
	}
	// Version line is part of the CLI/update contract and is never translated.
	a.printf("wifisentinel version %s", v)
	return ExitOK
}

func (a *App) cmdPaths(args []string) int {
	jsonOut := hasFlag(args, "--json")
	paths, err := contract.Resolve(version())
	if err != nil {
		return a.failf(ExitError, "%s", a.t("cli.paths.resolve_err", err))
	}
	if jsonOut {
		return a.emitJSON(paths)
	}
	a.printf("%s", a.t("cli.paths.app", paths.App))
	a.printf("%s", a.t("cli.paths.version", paths.Version))
	a.printf("%s", a.t("cli.paths.os", paths.OS))
	a.printf("%s", a.t("cli.paths.arch", paths.Arch))
	a.printf("%s", a.t("cli.paths.config_file", paths.ConfigFile))
	a.printf("%s", a.t("cli.paths.log_dir", paths.LogDir))
	a.printf("%s", a.t("cli.paths.state_dir", paths.StateDir))
	a.printf("%s", a.t("cli.paths.lock_file", paths.LockFile))
	return ExitOK
}

func hasFlag(args []string, name string) bool {
	for _, a := range args {
		if a == name {
			return true
		}
	}
	return false
}

func flagValue(args []string, name, def string) string {
	for i, a := range args {
		if a == name && i+1 < len(args) {
			return args[i+1]
		}
		if len(a) > len(name)+1 && a[:len(name)+1] == name+"=" {
			return a[len(name)+1:]
		}
	}
	return def
}

func runtimeOS() string { return runtime.GOOS }

func runtimeArch() string { return runtime.GOARCH }

func ctxForVersion() context.Context { return context.Background() }
