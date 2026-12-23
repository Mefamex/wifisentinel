//go:build linux

package wifi

import "context"

// NetworkDNS implements DNSReader.
func (a *linuxAdapter) NetworkDNS(ctx context.Context, device string) (NetworkDNS, error) {
	out, err := runCmd(ctx, "nmcli", "-t", "-f", "IP4.DNS,DHCP4", "device", "show", ofDevice("", device))
	if err != nil {
		return NetworkDNS{}, err
	}
	return parseNMDNS(out)
}
