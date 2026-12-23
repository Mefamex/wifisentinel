//go:build !windows

package logx

import "os"

// enableANSI reports whether the terminal understands ANSI codes.
func enableANSI(*os.File) bool { return true }
