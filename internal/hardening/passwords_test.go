// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package hardening

import (
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// Whether the SSH server takes a password, on the guests' own answers. The
// openSUSE guest is the case that matters: its server refuses a password
// outright and still asks for one at the keyboard through PAM, which the
// server's own list of ways to sign in shows (publickey and
// keyboard-interactive).
func TestComplianceSSHPasswords(t *testing.T) {
	const p, f, nc = model.CompliancePassed, model.ComplianceFailed, model.ComplianceNotChecked
	suse, ubuntu, alpine := guestFacts(t, "suse-root"), guestFacts(t, "ubuntu-root"), guestFacts(t, "alpine-root")
	// The first of a setting's two lines is the server's own; the second is
	// the build's default.
	first := func(out, old, new string) string {
		if !strings.Contains(out, old) {
			t.Fatalf("the facts do not hold %q", old)
		}
		return strings.Replace(out, old, new, 1)
	}
	for _, c := range []struct {
		name, status, says string
		facts              string
	}{
		{"asked at the keyboard through PAM", f, "calls pam_unix.so, which takes the account's password", suse},
		{"not asked at the keyboard", p, "`kbdinteractiveauthentication no` and `usepam yes`", ubuntu},
		{"asked at the keyboard on Ubuntu", f, "calls pam_unix.so",
			first(ubuntu, "kbdinteractiveauthentication no", "kbdinteractiveauthentication yes")},
		{"a build without PAM", p, "a build without PAM", alpine},
		{"PAM switched off", p, "`usepam no`", first(suse, "usepam yes", "usepam no")},
		{"the setting's older name", f, "calls pam_unix.so",
			first(suse, "kbdinteractiveauthentication yes", "challengeresponseauthentication yes")},
		{"a password outright", f, "`passwordauthentication yes`",
			first(ubuntu, "passwordauthentication no", "passwordauthentication yes")},
		{"the keyboard only together with a key", p, "decides which of them is enough by itself",
			first(suse, "authenticationmethods any", "authenticationmethods publickey,keyboard-interactive")},
		{"the keyboard enough by itself", f, "calls pam_unix.so",
			first(suse, "authenticationmethods any", "authenticationmethods publickey keyboard-interactive:pam")},
		{"keys only", p, "authenticationmethods publickey`",
			first(first(ubuntu, "passwordauthentication no", "passwordauthentication yes"), "authenticationmethods any", "authenticationmethods publickey")},
		{"a PAM stack with no password in it", nc, "calls pam_nologin.so, pam_google_authenticator.so",
			with(suse, "pam./etc/pam.d/sshd", 0, "auth requisite pam_nologin.so\nauth required pam_google_authenticator.so")},
		{"no PAM service of its own", nc, "the PAM service `other` asks. That calls pam_warn.so, pam_deny.so",
			without(suse, "pam./etc/pam.d/sshd")},
	} {
		r := resultsOf(t, c.facts)["ssh-password-auth"]
		if text := r.Found + " " + r.Reason; r.Status != c.status || !strings.Contains(text, c.says) {
			t.Errorf("%s: it is %s (%s), expected %s saying %q", c.name, r.Status, strings.TrimSpace(text), c.status, c.says)
		}
	}
}
