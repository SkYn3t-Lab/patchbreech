// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"fmt"
	"net"
	"net/netip"
	"syscall"
	"time"
)

// A page that somebody gave on the computer itself, a program or an
// assistant among them, is asked for from public addresses alone. The
// service that fetches it runs with full rights and can reach what the one
// who gave the address cannot: this machine's own services, and the network
// behind it. The address is judged when the connection is made, so a name
// that leads inside and a page that sends the fetch on to one are refused
// as well.

// publicDialer connects to public addresses and to no other.
var publicDialer = &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second, Control: publicOnly}

func publicOnly(_, address string, _ syscall.RawConn) error {
	to, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("it cannot be told where %s is", address)
	}
	if ip := to.Addr().Unmap(); !isPublic(ip) {
		return fmt.Errorf("the page is at %s, which is this computer or a private network, and an update source is not fetched from there", ip)
	}
	return nil
}

// notPublic are the ranges that netip does not name by a word of its own:
// "this network", addresses shared behind a provider, protocol assignments,
// benchmarking, and what is reserved.
var notPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
}

func isPublic(ip netip.Addr) bool {
	if !ip.IsValid() || ip.IsUnspecified() || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsMulticast() {
		return false
	}
	for _, p := range notPublic {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}
