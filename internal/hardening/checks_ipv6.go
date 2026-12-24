// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package hardening

import (
	"fmt"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// A Linux machine has two network stacks, and a setting or a filter for one
// says nothing about the other. The checks that ask what the machine does
// with traffic ask about both, and about IPv4 alone only where the machine
// says its IPv6 is off.

// ipv6Off says whether IPv6 is off on the machine, and how that is known:
// the kernel has none, or it is disabled on every interface. A machine that
// did not say gets the verdict for that, because a check that cannot tell
// whether there is a second stack cannot pass on the first.
func ipv6Off(f facts) (off bool, why string, v *verdict) {
	const name = "sys.net/ipv6/conf/all/forwarding"
	fail := func(reason string) (bool, string, *verdict) {
		x := notChecked(reason)
		return false, "", &x
	}
	x, has := f.m[name]
	switch {
	case !has:
		return fail("The machine did not say whether it has IPv6 (its setting net.ipv6.conf.all.forwarding was not asked for), so only half of this could be read.")
	case f.absent(name):
		return true, "IPv6 is off here: this kernel has none.", nil
	case x.status != 0:
		return fail(f.trouble(name, "the kernel setting net.ipv6.conf.all.forwarding"))
	}
	m := f.ifaceSettings("ipv6", "disable_ipv6")
	if _, ok := m["all"]; !ok {
		return fail("The kernel did not list its net.ipv6.conf.*.disable_ipv6 settings, so whether IPv6 is in use was not determined.")
	}
	for _, iface := range text.SortedKeys(m) {
		switch m[iface] {
		case 1:
		case 0:
			return false, "", nil
		default:
			return fail(f.trouble("sys.net/ipv6/conf/"+iface+"/disable_ipv6", "the kernel setting net.ipv6.conf."+iface+".disable_ipv6"))
		}
	}
	return true, "IPv6 is off here: disable_ipv6 is 1 on every interface (" + strings.Join(text.SortedKeys(m), ", ") + ").", nil
}

// The kernel forwards IPv4 when net.ipv4.ip_forward is on and IPv6 when
// net.ipv6.conf.all.forwarding is.
func checkForwarding(f facts) verdict {
	const note = " A router, a VPN endpoint or a container host has to forward: on one of those this finding is expected."
	four, ok, absent := f.sysctl("net/ipv4/ip_forward")
	switch {
	case absent:
		return notChecked("This kernel has no net.ipv4.ip_forward setting, and whether something else does its work was not determined.")
	case !ok:
		return notChecked(f.trouble("sys.net/ipv4/ip_forward", "the kernel setting net.ipv4.ip_forward"))
	}
	off, why, v := ipv6Off(f)
	if v != nil {
		return *v
	}
	found := fmt.Sprintf("net.ipv4.ip_forward is %d", four)
	var wrong []string
	if four != 0 {
		wrong = append(wrong, "net.ipv4.ip_forward = 0")
	}
	if off {
		found += ". " + why
	} else {
		six, ok, _ := f.sysctl("net/ipv6/conf/all/forwarding")
		if !ok {
			return notChecked(f.trouble("sys.net/ipv6/conf/all/forwarding", "the kernel setting net.ipv6.conf.all.forwarding"))
		}
		found += fmt.Sprintf(" and net.ipv6.conf.all.forwarding is %d.", six)
		if six != 0 {
			wrong = append(wrong, "net.ipv6.conf.all.forwarding = 0")
		}
	}
	if len(wrong) > 0 {
		return failed(found+note, sysctlFix(wrong...))
	}
	return passed(found)
}

// fwStack names what one of the two stacks' packet filters is asked through.
type fwStack struct {
	name, nft, tool   string // "IPv4", the nftables family, the iptables that reads it
	input             string // the fact with that iptables' INPUT chain
	tables, legacyOut string // the facts for the older iptables
}

var (
	fwIPv4 = fwStack{"IPv4", "ip", "iptables", "fw.iptables.input", "fw.legacy.tables", "fw.legacy.input"}
	fwIPv6 = fwStack{"IPv6", "ip6", "ip6tables", "fw.ip6tables.input", "fw.legacy6.tables", "fw.legacy6.input"}
)

// firewallOf reads what filters one stack's incoming traffic. It returns
// what does, or else what was read and found not to, and what could not be
// read.
func firewallOf(f facts, s fwStack) (filtering string, read, unread []string) {
	nf, _ := f.ok("fw.nftables")
	switch strings.TrimSpace(nf) {
	case "absent":
		read = append(read, "nftables is not loaded in the kernel")
	case "loaded":
		if rules, ok := f.ok("fw.nft.ruleset"); ok {
			if chains := nftInput(rules, s.nft); len(chains) > 0 {
				return "nftables filters incoming traffic in " + strings.Join(chains, "; ") + ".", nil, nil
			}
			read = append(read, "nftables has no chain on its input hook that drops by default or holds a rule")
		} else if out, ok := f.ok(s.input); ok && f.missing("fw.nft.ruleset") {
			yes, described := iptablesInput(out)
			if yes {
				return s.tool + " filters incoming traffic in " + described + ".", nil, nil
			}
			if described == "" {
				unread = append(unread, s.tool+" did not print its INPUT chain")
			} else {
				read = append(read, s.tool+" shows "+described)
			}
		} else {
			unread = append(unread, f.trouble("fw.nft.ruleset", "the nftables rule set (nft list ruleset)"))
		}
	default:
		unread = append(unread, f.trouble("fw.nftables", "whether nftables is loaded"))
	}
	if tables, ok := f.lines(s.tables); ok {
		hasFilter := false
		for _, t := range tables {
			hasFilter = hasFilter || t == "filter"
		}
		if !hasFilter {
			read = append(read, "the older "+s.tool+" has no filter table loaded")
		} else if out, ok := f.ok(s.legacyOut); ok {
			yes, described := iptablesInput(out)
			if yes {
				return s.tool + " filters incoming traffic in " + described + ".", nil, nil
			}
			if described == "" {
				unread = append(unread, s.tool+" did not print its INPUT chain")
			} else {
				read = append(read, "the older "+s.tool+" shows "+described)
			}
		} else {
			unread = append(unread, f.trouble(s.legacyOut, "the INPUT chain of the older "+s.tool))
		}
	} else if f.absent(s.tables) {
		read = append(read, "the older "+s.tool+" is not loaded in the kernel")
	} else {
		unread = append(unread, f.trouble(s.tables, "whether the older "+s.tool+" is loaded"))
	}
	return "", read, unread
}

// A firewall filters incoming traffic only when it filters both stacks: a
// rule set for IPv4 leaves every service open to whoever reaches the
// machine over IPv6.
func checkFirewall(f facts) verdict {
	const fix = "Switch on the system's firewall (ufw, firewalld or an nftables rule set) with a rule set that drops incoming traffic the machine does not serve, over IPv4 and over IPv6. Allow SSH first if that is how you reach it."
	off, why, v := ipv6Off(f)
	if v != nil {
		return *v
	}
	in4, read4, unread := firewallOf(f, fwIPv4)
	if off {
		switch {
		case in4 != "":
			return passed(in4 + " " + why)
		case len(unread) > 0:
			return notChecked(strings.Join(unread, " "))
		}
		return failed("Nothing filters incoming traffic: "+strings.Join(read4, "; ")+". "+why, fix)
	}
	in6, read6, unread6 := firewallOf(f, fwIPv6)
	for _, u := range unread6 {
		seen := false
		for _, have := range unread {
			seen = seen || have == u
		}
		if !seen {
			unread = append(unread, u)
		}
	}
	switch {
	case in4 != "" && in6 != "" && in4 == in6:
		return passed("Over IPv4 and IPv6 alike, " + in4)
	case in4 != "" && in6 != "":
		return passed("Over IPv4, " + in4 + " Over IPv6, " + in6)
	case len(unread) > 0:
		return notChecked(strings.Join(unread, " "))
	case in4 != "":
		return failed("Nothing filters incoming IPv6 traffic: "+strings.Join(read6, "; ")+". Over IPv4, "+in4, fix)
	case in6 != "":
		return failed("Nothing filters incoming IPv4 traffic: "+strings.Join(read4, "; ")+". Over IPv6, "+in6, fix)
	}
	return failed("Nothing filters incoming traffic. IPv4: "+strings.Join(read4, "; ")+". IPv6: "+strings.Join(read6, "; ")+".", fix)
}
