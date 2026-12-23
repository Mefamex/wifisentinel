//go:build windows

package wifi

import "context"

// NetworkDNS implements DNSReader.
func (a *windowsAdapter) NetworkDNS(ctx context.Context, device string) (NetworkDNS, error) {
	out, err := runCmd(ctx, "netsh", "interface", "ipv4", "show", "dnsservers", ofDevice("name=", device))
	if err != nil {
		return NetworkDNS{}, err
	}
	return parseNetshDNS(out)
}
