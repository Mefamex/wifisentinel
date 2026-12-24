//go:build !windows

package cli

import (
	"bufio"
	"fmt"
	"os"

	"github.com/Mefamex/wifisentinel/internal/i18n"
)

// shouldPause reports whether to wait for Enter before closing. On non-Windows
// platforms the bundled launchers keep the terminal open; terminal users
// (shells) must not be blocked.
func shouldPause(processCount int, _ bool) bool { return processCount == 1 }

func pauseBeforeClose(cat *i18n.Catalog) {
	if !shouldPause(consoleProcessCount(), os.Stdin != nil) {
		return
	}
	fmt.Print(cat.T("cli.console.press_enter"))
	bufio.NewReader(os.Stdin).ReadString('\n')
}

func consoleProcessCount() int {
	// On non-Windows we cannot inspect the console process list cheaply;
	// 2 means "running inside a shell" which never pauses.
	return 2
}
