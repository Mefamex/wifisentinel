package cli

import (
	"context"

	"github.com/Mefamex/wifisentinel/internal/contract"
	"github.com/Mefamex/wifisentinel/internal/update"
)

func (a *App) cmdUpdate(ctx context.Context, args []string) int {
	return a.cmdUpdateCheck(ctx, args, true)
}

func (a *App) cmdUpdateCheck(ctx context.Context, args []string, force bool) int {
	jsonOut := hasFlag(args, "--json")
	if hasFlag(args, "check") {
		force = true
	}

	cacheDir := ""
	if p, err := contract.Resolve(version()); err == nil {
		cacheDir = p.StateDir
		_ = p.EnsureDirs()
	}

	result := update.Check(ctx, version(), cacheDir, force, version())

	if jsonOut {
		code := a.emitJSON(map[string]any{
			"current":          result.Current,
			"latest":           result.Latest,
			"update_available": result.UpdateAvailable,
			"url":              result.URL,
			"error":            result.Error,
		})
		if code == ExitOK && result.Error != "" {
			return ExitError
		}
		return code
	}

	if result.Error != "" {
		return a.failf(ExitError, "could not check for updates: %s", result.Error)
	}
	if result.UpdateAvailable {
		a.printf("A new version is available: v%s (you have v%s).", result.Latest, result.Current)
		a.printf("Download: %s", result.URL)
		return ExitOK
	}
	a.printf("wifisentinel v%s is up to date.", result.Current)
	return ExitOK
}
