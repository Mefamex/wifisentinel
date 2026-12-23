package wifi

import (
	"context"
	"errors"
	"net/netip"
	"strings"
)

// DNSReader is implemented by adapters that can read the DNS servers of the
// Wi-Fi connection itself. The system resolver can be a different one, for
// example the server of a VPN. It only reads.
type DNSReader interface {
	NetworkDNS(ctx context.Context, device string) (NetworkDNS, error)
}

// NetworkDNS lists the DNS servers of one connection.
type NetworkDNS struct {
	Servers []string
	Source  string // "dhcp", or "settings" when they were set by hand
}

// ErrNoNetworkDNS means the system names no DNS server for the connection.
var ErrNoNetworkDNS = errors.New("no DNS server known for this connection")

// parseNMDNS reads `nmcli -t -f IP4.DNS,DHCP4 device show`. The DHCP answer is
// preferred, because IP4.DNS can hold servers set by hand.
func parseNMDNS(out string) (NetworkDNS, error) {
	var dhcp, active []string
	for _, line := range strings.Split(out, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok {
			continue
		}
		value = terseValue(value)
		switch {
		case strings.HasPrefix(key, "IP4.DNS"):
			active = append(active, addresses(value)...)
		case strings.HasPrefix(key, "DHCP4.OPTION"): // "domain_name_servers = 192.0.2.1 192.0.2.2"
			if name, list, ok := strings.Cut(value, "="); ok && strings.TrimSpace(name) == "domain_name_servers" {
				dhcp = append(dhcp, addresses(list)...)
			}
		}
	}
	return pickDNS(dhcp, active)
}

// parseNetshDNS reads `netsh interface ipv4 show dnsservers`. The labels are
// translated, but the word DHCP is the same in every language.
func parseNetshDNS(out string) (NetworkDNS, error) {
	var servers []string
	source := "settings"
	for _, line := range strings.Split(out, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		// Continuation lines list additional DNS servers as bare IP addresses.
		if ip, err := netip.ParseAddr(trimmed); err == nil {
			servers = append(servers, ip.String())
			continue
		}
		// Skip header/error lines without ":" so an interface name containing
		// "DHCP" or an IP-like token cannot corrupt the source or server list.
		key, val, ok := strings.Cut(trimmed, ":")
		if !ok {
			continue
		}
		if strings.Contains(strings.ToUpper(key), "DHCP") {
			source = "dhcp"
		}
		servers = append(servers, addresses(val)...)
	}
	if source == "dhcp" {
		return pickDNS(servers, nil)
	}
	return pickDNS(nil, servers)
}

// parsePacketDNS reads `ipconfig getpacket` of macOS:
// "domain_name_server (ip_mult): {192.0.2.1, 192.0.2.2}".
func parsePacketDNS(out string) (NetworkDNS, error) {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if key == "domain_name_server" || strings.HasPrefix(key, "domain_name_server ") || strings.HasPrefix(key, "domain_name_server(") {
			return pickDNS(addresses(val), nil)
		}
	}
	return NetworkDNS{}, ErrNoNetworkDNS
}

func pickDNS(dhcp, settings []string) (NetworkDNS, error) {
	switch {
	case len(dhcp) > 0:
		return NetworkDNS{Servers: dhcp, Source: "dhcp"}, nil
	case len(settings) > 0:
		return NetworkDNS{Servers: settings, Source: "settings"}, nil
	}
	return NetworkDNS{}, ErrNoNetworkDNS
}

// addresses returns the IP addresses in a line of text.
func addresses(line string) (out []string) {
	for _, field := range strings.FieldsFunc(line, func(r rune) bool { return strings.ContainsRune(" \t\r,;{}()", r) }) {
		if ip, err := netip.ParseAddr(field); err == nil {
			out = append(out, ip.String())
		}
	}
	return out
}
