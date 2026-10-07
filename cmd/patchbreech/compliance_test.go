// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pretend is an Executor that answers with what a real machine printed.
type pretend struct {
	out string
	err error
	ran []string
}

func (p *pretend) Run(_ context.Context, name string, args ...string) (string, error) {
	p.ran = append(p.ran, name+" "+strings.Join(args, " "))
	return p.out, p.err
}

// guestFacts reads what compliance_facts.sh printed on one of the test
// guests: as root, or as an ordinary account. The files under
// testdata/compliance are those captures with the guest's account name, host
// name and addresses replaced, and nothing else changed.
func guestFacts(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "compliance", name+".facts"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func resultsOf(t *testing.T, out string) map[string]ComplianceResult {
	t.Helper()
	defer func(off bool) { complianceOff = off }(complianceOff)
	complianceOff = false
	c := compliance(context.Background(), &pretend{out: out}, false)
	if c == nil {
		t.Fatal("no results at all")
	}
	m := map[string]ComplianceResult{}
	for _, r := range c.Results {
		m[r.ID] = r
	}
	return m
}

// with returns a guest's facts with one section replaced, to try a check on
// something the guests do not have.
func with(out, name string, status int, body string) string {
	head := factMark + name + " "
	i := strings.Index(out, head)
	section := head + itoa(status) + "\n" + body + "\n"
	if i < 0 {
		return strings.Replace(out, factMark+"end 0", section+factMark+"end 0", 1)
	}
	end := strings.Index(out[i+1:], factMark)
	return out[:i] + section + out[i+1+end:]
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// without returns a guest's facts with one section taken out.
func without(out, name string) string {
	head := factMark + name + " "
	i := strings.Index(out, head)
	if i < 0 {
		return out
	}
	end := strings.Index(out[i+1:], factMark)
	return out[:i] + out[i+1+end:]
}

// The table of checks itself: ids are unique and of one shape, and every
// check says what it is and why it matters.
func TestComplianceTable(t *testing.T) {
	seen := map[string]bool{}
	groups := map[string]bool{"ssh": true, "accounts": true, "files": true, "network": true, "kernel": true, "system": true}
	for _, c := range complianceChecks {
		if seen[c.id] {
			t.Errorf("%s is in the table twice", c.id)
		}
		seen[c.id] = true
		if c.id != strings.ToLower(c.id) || strings.ContainsAny(c.id, " _.") || !groups[c.group] {
			t.Errorf("%s: an id is small letters, digits and hyphens, in a known group (it has %q)", c.id, c.group)
		}
		if c.title == "" || !strings.HasSuffix(c.why, ".") || c.run == nil || len(c.refs) == 0 {
			t.Errorf("%s lacks a title, a sentence on why, a function or a reference", c.id)
		}
	}
	if len(complianceChecks) < 40 {
		t.Errorf("only %d checks", len(complianceChecks))
	}
}

// What each check decides on each of the four guests, read as root. Every
// expectation here was compared by hand with the guest itself.
func TestComplianceOnGuests(t *testing.T) {
	const p, f, na, nc = compliancePassed, complianceFailed, complianceNotApplied, complianceNotChecked
	// Most checks come out the same on all four, so that is written once
	// and each guest lists only where it differs.
	common := map[string]string{
		"ssh-root-login": p, "ssh-password-auth": p, "ssh-empty-passwords": p, "ssh-max-auth-tries": p,
		"ssh-login-grace": p, "ssh-host-based": p, "ssh-ignore-rhosts": p, "ssh-x11-forwarding": f,
		"ssh-user-environment": p, "ssh-log-level": p, "ssh-alive-interval": f, "ssh-ciphers": p,
		"ssh-macs": p, "ssh-kex": p, "ssh-host-keys": p,
		"acct-empty-password": p, "acct-extra-root": p, "acct-passwd-hashes": p, "acct-password-max-age": f,
		"acct-password-min-age": f, "acct-password-warning": p, "pam-password-quality": f, "pam-lockout": f,
		"file-passwd": p, "file-shadow": p, "file-group": p, "file-gshadow": p, "file-sshd-config": p,
		"file-sudoers": p, "file-cron": p, "file-boot-loader": p, "file-etc-world-writable": p, "file-tmp-sticky": p,
		"net-ip-forward": p, "net-send-redirects": f, "net-accept-redirects": f, "net6-accept-redirects": f,
		"net-source-route": p, "net-reverse-path": p, "net-syncookies": p, "net-broadcast-ping": p,
		"kern-aslr": p, "kern-dmesg": p, "kern-kptr": p, "kern-ptrace": p, "kern-suid-dumps": p,
		"kern-hardlinks": p, "kern-symlinks": p,
		"fw-incoming": f, "svc-cleartext-ports": p, "time-sync": p, "updates-automatic": f, "audit-daemon": f,
		"mac-enforcing": p, "mnt-tmp": f, "mnt-dev-shm": f,
	}
	guests := map[string]map[string]string{
		"ubuntu": {"net-ip-forward": f, "net-accept-redirects": p},
		"rocky":  {"pam-password-quality": p, "kern-dmesg": f, "kern-ptrace": f, "audit-daemon": p},
		"suse": {"ssh-root-login": f, "ssh-password-auth": f, "pam-password-quality": p, "file-gshadow": na, "net-accept-redirects": p,
			"net6-accept-redirects": p, "kern-ptrace": nc, "updates-automatic": nc, "audit-daemon": p},
		"alpine": {"ssh-x11-forwarding": p, "acct-password-warning": f, "file-gshadow": na, "kern-kptr": f,
			"kern-ptrace": nc, "updates-automatic": na, "mac-enforcing": f, "mnt-dev-shm": p},
	}
	// These three captures predate the question about IPv6 (see
	// compliance_ipv6_test.go), so the checks that need its answer could
	// not be made on them.
	for _, guest := range []string{"rocky", "suse", "alpine"} {
		for _, id := range []string{"net-ip-forward", "fw-incoming"} {
			guests[guest][id] = nc
		}
	}
	for _, guest := range sortedKeys(guests) {
		got := resultsOf(t, guestFacts(t, guest+"-root"))
		if len(got) != len(complianceChecks) {
			t.Errorf("%s: %d results for %d checks", guest, len(got), len(complianceChecks))
		}
		var table []string
		for _, c := range complianceChecks {
			r := got[c.id]
			want := common[c.id]
			if w, ok := guests[guest][c.id]; ok {
				want = w
			}
			if r.Status != want {
				t.Errorf("%s: %s is %s, expected %s (%s%s)", guest, c.id, r.Status, want, r.Found, r.Reason)
			}
			// A result always says something: what was found and, when it
			// failed, how to fix it; or why there is no answer.
			switch r.Status {
			case p:
				if r.Found == "" || r.Fix != "" || r.Reason != "" {
					t.Errorf("%s: %s passed but reads found %q, fix %q, reason %q", guest, c.id, r.Found, r.Fix, r.Reason)
				}
			case f:
				if r.Found == "" || r.Fix == "" {
					t.Errorf("%s: %s failed without saying what was found and how to fix it", guest, c.id)
				}
			case na, nc:
				if r.Reason == "" {
					t.Errorf("%s: %s gives no reason", guest, c.id)
				}
			default:
				t.Errorf("%s: %s has the status %q", guest, c.id, r.Status)
			}
			table = append(table, r.Status+"\t"+c.id+"\t"+r.Found+r.Reason)
		}
		if os.Getenv("PATCHBREECH_SHOW_COMPLIANCE") != "" {
			t.Logf("%s\n%s", guest, strings.Join(table, "\n"))
		}
	}
}
