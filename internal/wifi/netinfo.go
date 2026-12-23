package wifi

import (
	"fmt"
	"net"
)

// InterfaceIPv4 returns the first non-loopback, non-link-local IPv4 address of iface.
func InterfaceIPv4(name string) (string, bool, error) {
	ipv4, _, up, err := InterfaceIPs(name)
	return ipv4, up, err
}

// InterfaceIPv6 returns the first global unicast IPv6 address of iface,
// preferring non-private (2000::/3) over ULA (fc00::/7). Link-local (fe80::/10)
// and loopback (::1) addresses are ignored.
func InterfaceIPv6(name string) (string, bool, error) {
	_, ipv6, up, err := InterfaceIPs(name)
	return ipv6, up, err
}

// InterfaceIPs returns the first usable IPv4 and global unicast IPv6 addresses
// of iface, along with whether the interface is up.
func InterfaceIPs(name string) (ipv4, ipv6 string, up bool, err error) {
	iface, err := net.InterfaceByName(name)
	if err != nil {
		return "", "", false, fmt.Errorf("interface %s: %w", name, err)
	}
	up = iface.Flags&net.FlagUp != 0
	addrs, err := iface.Addrs()
	if err != nil {
		return "", "", up, err
	}
	return firstIPv4(addrs), firstIPv6(addrs), up, nil
}

func firstIPv4(addrs []net.Addr) string {
	for _, addr := range addrs {
		ip := extractIP(addr)
		if ip == nil {
			continue
		}
		v4 := ip.To4()
		if v4 == nil || v4.IsLoopback() || v4.IsLinkLocalUnicast() || v4.IsUnspecified() || v4.IsMulticast() {
			continue
		}
		return v4.String()
	}
	return ""
}

func firstIPv6(addrs []net.Addr) string {
	ula := ""
	for _, addr := range addrs {
		ip := extractIP(addr)
		if ip == nil || ip.To4() != nil || ip.To16() == nil {
			continue
		}
		if !ip.IsGlobalUnicast() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || isSiteLocalIPv6(ip) {
			continue
		}
		if !ip.IsPrivate() {
			return ip.String()
		}
		if ula == "" {
			ula = ip.String()
		}
	}
	return ula
}

func isSiteLocalIPv6(ip net.IP) bool {
	ip16 := ip.To16()
	return ip16 != nil && ip16[0] == 0xfe && ip16[1]&0xc0 == 0xc0
}

func extractIP(addr net.Addr) net.IP {
	switch a := addr.(type) {
	case *net.IPNet:
		return a.IP
	case *net.IPAddr:
		return a.IP
	default:
		return nil
	}
}
