// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
	"strings"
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
	for _, iface := range sortedKeys(m) {
		switch m[iface] {
		case 1:
		case 0:
			return false, "", nil
		default:
			return fail(f.trouble("sys.net/ipv6/conf/"+iface+"/disable_ipv6", "the kernel setting net.ipv6.conf."+iface+".disable_ipv6"))
		}
	}
	return true, "IPv6 is off here: disable_ipv6 is 1 on every interface (" + strings.Join(sortedKeys(m), ", ") + ").", nil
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
