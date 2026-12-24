package cli

import "github.com/Mefamex/wifisentinel/internal/selftest"

func (a *App) cmdSelfTest(args []string) int {
	jsonOut := hasFlag(args, "--json")
	rep := selftest.Run()

	if jsonOut {
		code := a.emitJSON(rep)
		if code == ExitOK && !rep.OK {
			return ExitError
		}
		return code
	}

	passed := 0
	for _, c := range rep.Checks {
		if c.OK {
			passed++
			a.printf("%s %s", a.t("cli.selftest.pass"), c.Name)
		} else {
			a.printf("%s %s: %s", a.t("cli.selftest.fail"), c.Name, c.Detail)
		}
	}
	if rep.OK {
		a.printf("%s", a.t("cli.selftest.summary_ok", passed, len(rep.Checks)))
		return ExitOK
	}
	a.printf("%s", a.t("cli.selftest.summary_fail", passed, len(rep.Checks)))
	return ExitError
}
