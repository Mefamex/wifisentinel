//go:build linux

package wifi

import (
	"os"
	"strconv"
	"strings"
)

// defaultGateway returns the default gateway that uses iface.
func defaultGateway(iface string) string {
	data, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return ""
	}
	lines := strings.Split(string(data), "\n")
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) < 4 || fields[0] != iface || fields[1] != "00000000" {
			continue
		}
		raw, err := strconv.ParseUint(fields[2], 16, 32)
		if err != nil {
			continue
		}
		v := uint32(raw)
		return strconv.Itoa(int(v&0xff)) + "." +
			strconv.Itoa(int((v>>8)&0xff)) + "." +
			strconv.Itoa(int((v>>16)&0xff)) + "." +
			strconv.Itoa(int((v>>24)&0xff))
	}
	return ""
}
