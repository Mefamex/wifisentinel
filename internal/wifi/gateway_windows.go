//go:build windows

package wifi

import "context"

func defaultGateway(ctx context.Context) string {
	out, err := runCmd(context.WithoutCancel(ctx), "route", "print", "-4")
	if err != nil {
		return ""
	}
	return parseWindowsDefaultGateway(out)
}
