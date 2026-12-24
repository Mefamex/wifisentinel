//go:build windows

package cli

import (
	"bufio"
	"fmt"
	"os"
	"syscall"
	"unsafe"

	"github.com/Mefamex/wifisentinel/internal/i18n"
)

var (
	kernel32               = syscall.NewLazyDLL("kernel32.dll")
	procGetConsoleProcList = kernel32.NewProc("GetConsoleProcessList")
)

// consoleProcessCount returns the number of processes attached to the console.
// 1 means this process created its own console (double-clicked in Explorer).
func consoleProcessCount() int {
	var pids [16]uint32
	n, _, _ := procGetConsoleProcList.Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	return int(n)
}

// shouldPause reports whether to wait for Enter before closing.
func shouldPause(processCount int, _ bool) bool { return processCount == 1 }

func pauseBeforeClose(cat *i18n.Catalog) {
	if !shouldPause(consoleProcessCount(), os.Stdin != nil) {
		return
	}
	fmt.Print(cat.T("cli.console.press_enter"))
	bufio.NewReader(os.Stdin).ReadString('\n')
}
