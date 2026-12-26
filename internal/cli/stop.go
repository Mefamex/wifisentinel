package cli

import (
	"context"
	"errors"
	"time"

	"github.com/Mefamex/wifisentinel/internal/contract"
	"github.com/Mefamex/wifisentinel/internal/lockfile"
)

// stopTimeout matches the default wait of `run --replace`.
const stopTimeout = 15 * time.Second

// cmdStop asks the running instance to stop. It works with a broken config too:
// a running program must always be stoppable.
func (a *App) cmdStop(ctx context.Context) int {
	paths, err := contract.Resolve(version())
	if err != nil {
		return a.failf(ExitError, "%s", a.t("cli.paths.resolve_err", err))
	}
	err = lockfile.StopHolder(ctx, paths.LockFile, stopTimeout)
	switch {
	case err == nil:
		a.printf("%s", a.t("cli.stop.done"))
		return ExitOK
	case errors.Is(err, lockfile.ErrNotRunning):
		a.printf("%s", a.t("cli.stop.not_running"))
		return ExitNotRunning
	case errors.Is(err, lockfile.ErrUnverifiedInstance):
		return a.failf(ExitError, "%s", a.t("cli.run.unverified_instance"))
	case errors.Is(err, lockfile.ErrStopTimeout):
		return a.failf(ExitError, "%s", a.t("cli.stop.timeout"))
	default:
		return a.failf(ExitError, "%v", err)
	}
}
