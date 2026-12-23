package diag

import (
	"net/netip"
	"strings"

	"github.com/Mefamex/wifisentinel/internal/probe"
)

// Cause is a short, stable code for what is probably broken.
type Cause string

const (
	CauseUnknown     Cause = "unknown"
	CauseNoDevice    Cause = "no_device"
	CauseNoLink      Cause = "no_link"
	CauseNoAddress   Cause = "no_ip"
	CauseLoginPage   Cause = "login_page"
	CauseNetworkDNS  Cause = "network_dns"
	CauseSystemDNS   Cause = "system_dns"
	CauseDNS         Cause = "dns"
	CauseNoInternet  Cause = "no_internet"
	CauseNoRoute     Cause = "no_route"
	CauseGateway     Cause = "gateway_unreachable"
	CauseNothing     Cause = "nothing_answers"
	CauseOnlyTheTest Cause = "check_only"
)

var causeText = map[Cause]string{
	CauseUnknown:     "the tests do not show the cause",
	CauseNoDevice:    "no Wi-Fi device",
	CauseNoLink:      "not connected to a Wi-Fi network",
	CauseNoAddress:   "connected, but the network gave no IPv4 address",
	CauseLoginPage:   "the network shows a login page",
	CauseNetworkDNS:  "the internet works without names; the DNS server of this network does not give answers",
	CauseSystemDNS:   "the DNS server of this network works, but the system DNS (VPN or own setting) does not",
	CauseDNS:         "the internet works without names, but names cannot be resolved",
	CauseNoInternet:  "the gateway side answers, but nothing behind it does",
	CauseNoRoute:     "the system has no route to the internet",
	CauseGateway:     "the gateway cannot be reached, although the Wi-Fi is connected",
	CauseNothing:     "nothing answers: not the gateway, its DNS server or the internet",
	CauseOnlyTheTest: "the extra tests all worked: a short failure, or only the check addresses are affected",
}

// Text explains the cause in one sentence.
func (c Cause) Text() string { return causeText[c] }

// Guess names the probable cause of a failed check. It prefers unknown over a
// guess that the evidence does not carry.
func Guess(res probe.Result, ev Evidence) Cause {
	switch {
	case res.Layers.L2Link == "no_device":
		return CauseNoDevice
	case res.Layers.L2Link == "disconnected":
		return CauseNoLink
	case res.Layers.L2Link != "ok":
		return CauseUnknown // the link could not be read
	case res.Layers.L3IP != "ok":
		return CauseNoAddress
	}

	// What the failed check itself has shown.
	connected, dnsFailed, brokenPage := false, res.L7.Kind == probe.KindDNSDead || res.L7.Kind == probe.KindDNSOnly, false
	for _, a := range res.L7.Attempts {
		connected = connected || a.Connected
		dnsFailed = dnsFailed || a.Failed == probe.StageDNS
		brokenPage = a.BodyError != "" // the last attempt decides
	}
	if res.L7.Kind == probe.KindPortal {
		if brokenPage {
			return CauseUnknown // a cut-off page looks like a login page
		}
		return CauseLoginPage
	}

	netFails := noAnswer(ev.NetworkDNS) || ev.NetworkDNS.Answer == Failed
	sysFails := noAnswer(ev.SystemDNS) || ev.SystemDNS.Answer == Failed
	if ev.DirectIP.Answer == OK {
		switch {
		case netFails && (sysFails || dnsFailed):
			return CauseNetworkDNS
		case sysFails && ev.NetworkDNS.Answer == OK:
			return CauseSystemDNS
		case sysFails:
			return CauseDNS
		case ev.SystemDNS.Answer == OK && !netFails:
			return CauseOnlyTheTest
		}
		return CauseUnknown
	}
	if ev.DirectIP.Answer == Unknown || connected {
		return CauseUnknown // not tested, or the check got further than the test
	}
	if ev.DirectIP.Detail == "network_unreachable" {
		return CauseNoRoute
	}

	// A silent gateway proves nothing: many routers ignore such packets.
	dnsAnswered := ev.NetworkDNS.Answer == OK || ev.NetworkDNS.Answer == Failed || ev.NetworkDNS.Answer == Refused
	switch {
	case dnsAnswered && !privateServer(ev.NetworkDNS.Server):
		return CauseUnknown // something outside answered
	case dnsAnswered, ev.Gateway.Answer == OK, ev.Gateway.Answer == Refused:
		return CauseNoInternet
	case ev.Gateway.Answer == Unreachable:
		return CauseGateway
	case ev.Gateway.Answer == Timeout && noAnswer(ev.NetworkDNS):
		return CauseNothing
	}
	return CauseUnknown
}

// noAnswer reports whether a test failed without a DNS answer. An untested
// server is not a failed one.
func noAnswer(t Test) bool {
	return t.Answer == Timeout || t.Answer == Refused || t.Answer == Unreachable
}

// privateServer reports whether the first server is inside the local network.
func privateServer(servers string) bool {
	first, _, _ := strings.Cut(servers, ",")
	ip, err := netip.ParseAddr(first)
	return err == nil && (ip.IsPrivate() || ip.IsLinkLocalUnicast())
}
