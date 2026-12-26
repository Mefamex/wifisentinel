package cli

import (
	"context"
	"errors"
	"time"

	"github.com/Mefamex/wifisentinel/internal/config"
	"github.com/Mefamex/wifisentinel/internal/contract"
	"github.com/Mefamex/wifisentinel/internal/update"
)

func (a *App) cmdUpdate(ctx context.Context, args []string) int {
	if hasFlag(args, "--apply") {
		return a.cmdUpdateApply(ctx, args)
	}
	return a.cmdUpdateCheck(ctx, args, true)
}

func (a *App) cmdUpdateApply(ctx context.Context, args []string) int {
	jsonOut := hasFlag(args, "--json")
	stateDir := ""
	if p, err := contract.Resolve(version()); err == nil {
		stateDir = p.StateDir
		_ = p.EnsureDirs()
	}

	res, err := update.StageAndApply(ctx, update.ApplyOptions{
		CurrentVersion:   version(),
		StateDir:         stateDir,
		ApplyNow:         true,
		AllowNonOfficial: testAllowNonOfficial(),
		HealthWindow:     testOverrideHealthWindow(),
	})
	if err != nil {
		if errors.Is(err, update.ErrNoUpdateAvailable) {
			if jsonOut {
				return a.emitJSON(map[string]any{
					"current": version(),
					"latest":  res.ToVersion,
					"applied": false,
					"status":  "up_to_date",
				})
			}
			a.printf("%s", a.t("cli.update.uptodate", version()))
			return ExitOK
		}
		if jsonOut {
			_ = a.emitJSON(map[string]any{
				"current": version(),
				"applied": false,
				"error":   err.Error(),
			})
			return ExitError
		}
		if errors.Is(err, update.ErrNotOfficialRelease) {
			return a.failf(ExitError, "%s", a.t("cli.update.not_official"))
		}
		if errors.Is(err, update.ErrManagedInstall) {
			return a.failf(ExitError, "%s", a.t("cli.update.managed_install"))
		}
		if errors.Is(err, update.ErrDirNotWritable) {
			return a.failf(ExitError, "%s", a.t("cli.update.dir_not_writable"))
		}
		return a.failf(ExitError, "%s", a.t("cli.update.apply_err", err))
	}

	if jsonOut {
		return a.emitJSON(map[string]any{
			"current": res.FromVersion,
			"latest":  res.ToVersion,
			"applied": res.Applied,
		})
	}
	a.printf("%s", a.t("cli.update.applied", res.FromVersion, res.ToVersion))
	return ExitOK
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
		return a.failf(ExitError, "%s", a.t("cli.update.err", result.Error))
	}
	if result.UpdateAvailable {
		a.printf("%s", a.t("cli.update.available", result.Latest, result.Current))
		a.printf("%s", a.t("cli.update.download", result.URL))
		a.printInstallTime(cacheDir, result.Latest)
		return ExitOK
	}
	a.printf("%s", a.t("cli.update.uptodate", result.Current))
	return ExitOK
}

// printInstallTime says when the running program will install a release that is
// still in its waiting period. It prints nothing when that will not happen.
func (a *App) printInstallTime(stateDir, latest string) {
	cfg, _, err := config.Load()
	if err != nil || !cfg.UpdateCheckEnabled || !cfg.AutoUpdateEnabled {
		return
	}
	if _, err := update.CheckSelfUpdateEligible("", testAllowNonOfficial()); err != nil || update.IsBlacklisted(stateDir, latest) {
		return
	}
	if at, ok := update.InstallsAt(stateDir, latest); ok && time.Now().Before(at) {
		a.printf("%s", a.t("cli.update.installs_at", at.Local().Format("2006-01-02 15:04")))
	}
}
