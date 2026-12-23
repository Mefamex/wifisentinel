//go:build windows

package wifi

import (
	"context"
	"strings"
)

func defaultGateway(ctx context.Context) string {
	out, err := runCmd(context.WithoutCancel(ctx), "route", "print", "-4")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		if fields[0] != "0.0.0.0" || fields[1] != "0.0.0.0" {
			continue
		}
		return fields[2]
	}
	return ""
}
