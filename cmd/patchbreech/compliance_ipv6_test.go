// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"strings"
	"testing"
)

// The captures of the Rocky, openSUSE and Alpine guests were taken before
// the facts script asked about IPv6, and those guests were off when it
// began to. On them the checks that need the answer say they could not be
// made, which is what they should say. ipv6Unasked marks a test that wants
// the rest of such a capture judged as on a machine whose kernel has no
// IPv6; the line it adds is the one the Ubuntu guest's cat prints for a
// file that is not there.
func ipv6Unasked(out string) string {
	return with(out, "sys.net/ipv6/conf/all/forwarding", 1, "cat: /proc/sys/net/ipv6/conf/all/forwarding: No such file or directory")
}

// ipv6Disabled returns the Ubuntu guest's facts with IPv6 disabled on every
// interface it has.
func ipv6Disabled(t *testing.T, out string) string {
	t.Helper()
	n := 0
	for name := range parseFacts(out).m {
		if strings.HasPrefix(name, "sys.net/ipv6/conf/") && strings.HasSuffix(name, "/disable_ipv6") {
			out = with(out, name, 0, "1")
			n++
		}
	}
	if n < 3 {
		t.Fatalf("the facts hold %d disable_ipv6 settings", n)
	}
	return out
}

func TestComplianceForwarding(t *testing.T) {
	const p, f, nc = compliancePassed, complianceFailed, complianceNotChecked
	ubuntu := guestFacts(t, "ubuntu-root")
	quiet := with(ubuntu, "sys.net/ipv4/ip_forward", 0, "0")
	for _, c := range []struct {
		name, status, says string
		facts              string
	}{
		{"the guest, which runs containers", f, "net.ipv4.ip_forward is 1 and net.ipv6.conf.all.forwarding is 0.", ubuntu},
		{"neither forwarded", p, "net.ipv4.ip_forward is 0 and net.ipv6.conf.all.forwarding is 0.", quiet},
		{"IPv6 alone forwarded", f, "net.ipv6.conf.all.forwarding is 1.",
			with(quiet, "sys.net/ipv6/conf/all/forwarding", 0, "1")},
		{"a kernel without IPv6", p, "this kernel has none", ipv6Unasked(quiet)},
		{"a kernel without IPv6 that forwards", f, "net.ipv4.ip_forward is 1. IPv6 is off here", ipv6Unasked(ubuntu)},
		{"IPv6 disabled everywhere", p, "disable_ipv6 is 1 on every interface (all, default, ",
			ipv6Disabled(t, with(quiet, "sys.net/ipv6/conf/all/forwarding", 0, "1"))},
		{"IPv6 disabled on all but one", f, "net.ipv6.conf.all.forwarding is 1.",
			with(ipv6Disabled(t, with(quiet, "sys.net/ipv6/conf/all/forwarding", 0, "1")), "sys.net/ipv6/conf/default/disable_ipv6", 0, "0")},
		{"IPv6 not asked about", nc, "did not say whether it has IPv6", without(quiet, "sys.net/ipv6/conf/all/forwarding")},
		{"IPv6 that would not say", nc, "Permission denied",
			with(quiet, "sys.net/ipv6/conf/all/forwarding", 1, "cat: /proc/sys/net/ipv6/conf/all/forwarding: Permission denied")},
		{"an interface that would not say", nc, "net.ipv6.conf.lo.disable_ipv6",
			with(ipv6Disabled(t, quiet), "sys.net/ipv6/conf/lo/disable_ipv6", 1, "cat: /proc/sys/net/ipv6/conf/lo/disable_ipv6: Permission denied")},
	} {
		r := resultsOf(t, c.facts)["net-ip-forward"]
		if text := r.Found + " " + r.Reason; r.Status != c.status || !strings.Contains(text, c.says) {
			t.Errorf("%s: it is %s (%s), expected %s saying %q", c.name, r.Status, strings.TrimSpace(text), c.status, c.says)
		}
	}
}

func TestComplianceFirewallIPv6(t *testing.T) {
	const p, f, nc = compliancePassed, complianceFailed, complianceNotChecked
	ubuntu := guestFacts(t, "ubuntu-root")
	table := func(family string) string {
		return "table " + family + " filter {\n\tchain input {\n\t\ttype filter hook input priority filter; policy drop;\n\t\ttcp dport 22 accept\n\t}\n}\n"
	}
	nft := func(rules string) string { return with(ubuntu, "fw.nft.ruleset", 0, rules) }
	noNft := with(ubuntu, "fw.nft.ruleset", 127, "sh: 1: nft: not found")
	older := with(with(with(ubuntu, "fw.nftables", 0, "absent"), "fw.legacy.tables", 0, "filter"), "fw.legacy.input", 0, "-P INPUT DROP")
	for _, c := range []struct {
		name, status, says string
		facts              string
	}{
		{"the guest, where only the container engine has rules", f, "Nothing filters incoming traffic. IPv4: nftables has no chain", ubuntu},
		{"IPv4 alone filtered", f, "Nothing filters incoming IPv6 traffic: nftables has no chain on its input hook", nft(table("ip"))},
		{"IPv6 alone filtered", f, "Nothing filters incoming IPv4 traffic", nft(table("ip6"))},
		{"each filtered by a table of its own", p, "Over IPv4, nftables filters incoming traffic in table ip filter, chain input (policy drop, 1 rule(s)). Over IPv6, nftables filters incoming traffic in table ip6 filter",
			nft(table("ip") + table("ip6"))},
		{"both filtered by one table", p, "Over IPv4 and IPv6 alike, nftables filters incoming traffic in table inet filter", nft(table("inet"))},
		{"IPv4 alone filtered, IPv6 disabled", p, "IPv6 is off here: disable_ipv6 is 1 on every interface", ipv6Disabled(t, nft(table("ip")))},
		{"IPv4 alone filtered, no IPv6 in the kernel", p, "this kernel has none", ipv6Unasked(nft(table("ip")))},
		{"nothing filtered, no IPv6 in the kernel", f, "Nothing filters incoming traffic: nftables has no chain", ipv6Unasked(ubuntu)},
		{"IPv6 not asked about", nc, "did not say whether it has IPv6", without(nft(table("ip")), "sys.net/ipv6/conf/all/forwarding")},
		{"iptables with an open ip6tables", f, "Nothing filters incoming IPv6 traffic: ip6tables shows the INPUT chain (policy ACCEPT, 0 rule(s))",
			with(noNft, "fw.iptables.input", 0, "-P INPUT DROP")},
		{"iptables and no word from ip6tables", nc, "nft list ruleset",
			without(with(noNft, "fw.iptables.input", 0, "-P INPUT DROP"), "fw.ip6tables.input")},
		{"the older iptables alone", f, "Nothing filters incoming IPv6 traffic: nftables is not loaded in the kernel; the older ip6tables is not loaded in the kernel", older},
		{"the older iptables and ip6tables", p, "Over IPv6, ip6tables filters incoming traffic in the INPUT chain (policy DROP, 0 rule(s))",
			with(with(older, "fw.legacy6.tables", 0, "filter"), "fw.legacy6.input", 0, "-P INPUT DROP")},
		{"the older ip6tables with nothing in it", f, "the older ip6tables shows the INPUT chain (policy ACCEPT, 0 rule(s))",
			with(with(older, "fw.legacy6.tables", 0, "filter"), "fw.legacy6.input", 0, "-P INPUT ACCEPT")},
		{"the older ip6tables that would not say", nc, "the INPUT chain of the older ip6tables", with(older, "fw.legacy6.tables", 0, "filter")},
	} {
		r := resultsOf(t, c.facts)["fw-incoming"]
		if text := r.Found + " " + r.Reason; r.Status != c.status || !strings.Contains(text, c.says) {
			t.Errorf("%s: it is %s (%s), expected %s saying %q", c.name, r.Status, strings.TrimSpace(text), c.status, c.says)
		}
	}
}
