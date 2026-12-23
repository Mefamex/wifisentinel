//go:build darwin

package wifi

import "context"

func defaultGateway(ctx context.Context) string {
	out, err := runCmd(context.WithoutCancel(ctx), "route", "-n", "get", "default")
	if err != nil {
		return ""
	}
	return parseDarwinDefaultGateway(out)
}
