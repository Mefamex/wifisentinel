//go:build darwin

package wifi

import "context"

// NetworkDNS implements DNSReader.
func (a *darwinAdapter) NetworkDNS(ctx context.Context, device string) (NetworkDNS, error) {
	out, err := runCmd(ctx, "ipconfig", "getpacket", ofDevice("", device))
	if err != nil {
		return NetworkDNS{}, err
	}
	return parsePacketDNS(out)
}
