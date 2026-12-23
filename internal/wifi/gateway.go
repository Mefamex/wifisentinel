package wifi

import (
	"net/netip"
	"strconv"
	"strings"
)

// parseWindowsDefaultGateway parses `route print -4` and returns the IP of the
// lowest-metric active default route (0.0.0.0 / 0.0.0.0). Non-IP gateways such
// as "On-link" (or localized equivalents) and 4-column persistent routes are
// ignored.
func parseWindowsDefaultGateway(out string) string {
	bestGW := ""
	bestMetric := 0
	found := false
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		// Active Routes rows always have 5 columns:
		// Network Destination | Netmask | Gateway | Interface | Metric.
		// Persistent Routes rows only have 4 columns (no Interface column).
		if len(fields) != 5 {
			continue
		}
		if fields[0] != "0.0.0.0" || fields[1] != "0.0.0.0" {
			continue
		}
		gw, err := netip.ParseAddr(fields[2])
		if err != nil || gw.IsUnspecified() {
			continue
		}
		if _, err := netip.ParseAddr(fields[3]); err != nil {
			continue
		}
		metric, err := strconv.Atoi(fields[4])
		if err != nil {
			continue
		}
		if !found || metric < bestMetric {
			bestGW = gw.String()
			bestMetric = metric
			found = true
		}
	}
	return bestGW
}

// parseDarwinDefaultGateway parses `route -n get default` and returns the
// gateway IP address, ignoring non-IP values such as "link#15".
func parseDarwinDefaultGateway(out string) string {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "gateway:") {
			continue
		}
		raw := strings.TrimSpace(strings.TrimPrefix(line, "gateway:"))
		if ip, err := netip.ParseAddr(raw); err == nil && !ip.IsUnspecified() {
			return ip.String()
		}
		return ""
	}
	return ""
}
