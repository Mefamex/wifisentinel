//go:build darwin

package wifi

import (
	"context"
	"strings"
)

func defaultGateway(ctx context.Context) string {
	out, err := runCmd(context.WithoutCancel(ctx), "route", "-n", "get", "default")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "gateway:") {
			return strings.TrimSpace(strings.TrimPrefix(line, "gateway:"))
		}
	}
	return ""
}
