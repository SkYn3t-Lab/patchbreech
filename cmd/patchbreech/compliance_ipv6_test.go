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
