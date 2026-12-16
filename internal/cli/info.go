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
	a.printf("wifisentinel version %s", v)
	return ExitOK
}

func (a *App) cmdPaths(args []string) int {
	jsonOut := hasFlag(args, "--json")
	paths, err := contract.Resolve(version())
	if err != nil {
		return a.failf(ExitError, "resolve paths: %v", err)
	}
	if jsonOut {
		return a.emitJSON(paths)
	}
	a.printf("app        : %s", paths.App)
	a.printf("version    : %s", paths.Version)
	a.printf("os         : %s", paths.OS)
	a.printf("arch       : %s", paths.Arch)
	a.printf("config_file: %s", paths.ConfigFile)
	a.printf("log_dir    : %s", paths.LogDir)
	a.printf("state_dir  : %s", paths.StateDir)
	a.printf("lock_file  : %s", paths.LockFile)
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
