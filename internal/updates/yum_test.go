// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// yumMachine is a machine with yum and, if it says so, dnf as well.
type yumMachine struct {
	dnf bool
	ran []string
}

func (m *yumMachine) Run(_ context.Context, name string, args ...string) (string, error) {
	line := name + " " + strings.Join(args, " ")
	m.ran = append(m.ran, line)
	switch {
	case name == "dnf":
		if m.dnf {
			return "4.14.0", nil
		}
		return "", errors.New("not found")
	case line == "yum -q check-update":
		// yum ends with status 100 when there are updates.
		err := exec.Command("sh", "-c", "exit 100").Run()
		return "\nopenssl.x86_64            1:1.0.2k-24.amzn2.0.4      amzn2-core\ncurl.x86_64               7.88.1-1.amzn2.0.1         amzn2-core\n\nObsoleting Packages\nold.x86_64 1-1 amzn2-core\n", err
	case line == "yum -q check-update --security":
		err := exec.Command("sh", "-c", "exit 100").Run()
		return "\nopenssl.x86_64            1:1.0.2k-24.amzn2.0.4      amzn2-core\n", err
	case line == "yum -q updateinfo list cves":
		return "CVE-2023-0286 important/Sec. openssl-1:1.0.2k-24.amzn2.0.4.x86_64\nCVE-2022-4304 medium/Sec.    openssl-1:1.0.2k-24.amzn2.0.4.x86_64\nCVE-2023-27535 medium/Sec.   curl-7.88.1-1.amzn2.0.1.x86_64\n", nil
	case name == "rpm":
		return "openssl.x86_64 1:1.0.2k-19.amzn2.0.10\ncurl.x86_64 7.79.1-1.amzn2.0.1\n", nil
	}
	return "", nil
}

// What yum says its pending updates fix is read in the shape its publishers
// show: Amazon's page on Amazon Linux 2 and Red Hat's on Red Hat Enterprise
// Linux 7, whose lines are indented and follow a line about plugins. The
// last line is how yum's own code prints an advisory with no rating.
func TestYumAdvisories(t *testing.T) {
	out := "CVE-2019-15918 important/Sec. kernel-livepatch-5.10.102-99.473-1.0-3.amzn2.x86_64\n" +
		"CVE-2019-20096 important/Sec. kernel-livepatch-5.10.102-99.473-1.0-3.amzn2.x86_64\n" +
		"CVE-2020-8648  medium/Sec.    kernel-livepatch-5.10.102-99.473-1.0-4.amzn2.x86_64\n" +
		"updateinfo list done\n" +
		"Loaded plugins: product-id, search-disabled-repos, subscription-manager\n" +
		" CVE-2017-1000380 Moderate/Sec. kernel-3.10.0-693.11.1.el7.x86_64\n" +
		" CVE-2016-10002   Moderate/Sec. squid-7:3.5.20-2.el7_3.2.x86_64\n" +
		" CVE-2018-0001    security      zlib-1.2.7-18.el7.x86_64\n" +
		"ALAS2-2022-1758 important/Sec. vim-common-2:8.2.4006-1.amzn2.0.1.x86_64\n"
	// As a real Amazon Linux 2 printed them: one package at each version an
	// advisory was published for since the installed one. The pending
	// update goes past them all, so it fixes them all, and its rating is
	// the worst of theirs.
	out += " CVE-2021-38185 medium/Sec.    cpio-2.12-11.amzn2.x86_64\n" +
		" CVE-2015-1197  important/Sec. cpio-2.12-11.amzn2.0.1.x86_64\n" +
		" CVE-2024-39689 low/Sec.       ca-certificates-2023.2.68-1.amzn2.0.1.noarch\n"
	list := parseYumAdvisories(out, nil)
	if len(list) != 6 {
		t.Fatalf("%d packages: %+v", len(list), list)
	}
	if f := list["cpio.x86_64"]; f == nil || strings.Join(f.cves, " ") != "CVE-2015-1197 CVE-2021-38185" || f.severity != "important" {
		t.Errorf("one package at two versions: %+v", f)
	}
	if f := list["ca-certificates.noarch"]; f == nil || f.severity != "low" {
		t.Errorf("a package for any architecture: %+v", f)
	}
	if f := list["kernel-livepatch-5.10.102-99.473.x86_64"]; f == nil || strings.Join(f.cves, " ") != "CVE-2019-15918 CVE-2019-20096 CVE-2020-8648" || f.severity != "important" {
		t.Errorf("Amazon Linux 2: %+v", f)
	}
	if f := list["kernel.x86_64"]; f == nil || f.severity != "moderate" {
		t.Errorf("Red Hat Enterprise Linux 7: %+v", f)
	}
	if f := list["squid.x86_64"]; f == nil || strings.Join(f.cves, " ") != "CVE-2016-10002" {
		t.Errorf("a version with an epoch: %+v", f)
	}
	if f := list["zlib.x86_64"]; f == nil || len(f.cves) != 1 || f.severity != "" {
		t.Errorf("an advisory with no rating: %+v", f)
	}
}

// A pending update fixes what every version between the installed one and
// itself fixed, and nothing a version beyond it fixed. The lines are in the
// shape a real Amazon Linux 2 printed for one package at many versions,
// under made-up names; yum itself leaves out what is not newer than the
// installed version.
func TestYumAdvisoriesUpToThePendingVersion(t *testing.T) {
	out := " CVE-2022-22576 medium/Sec.    fetcher-7.79.1-2.amzn2.0.1.x86_64\n" +
		" CVE-2022-43551 medium/Sec.    fetcher-7.87.0-2.amzn2.0.1.x86_64\n" +
		" CVE-2023-38545 important/Sec. fetcher-8.3.0-1.amzn2.0.4.x86_64\n" +
		" CVE-2023-46219 low/Sec.       fetcher-8.3.0-1.amzn2.0.13.x86_64\n" +
		" CVE-2025-0001  critical/Sec.  fetcher-8.3.0-1.amzn2.0.14.x86_64\n" +
		" CVE-2025-0002  critical/Sec.  fetcher-8.5.0-1.amzn2.0.1.x86_64\n" +
		" CVE-2023-0286  important/Sec. tls-1:1.0.2k-24.amzn2.0.4.x86_64\n" +
		" CVE-2025-0003  critical/Sec.  tls-2:1.0.1-1.amzn2.x86_64\n" +
		" CVE-2025-0004  low/Sec.       other-2.0-1.amzn2.noarch\n"
	list := parseYumAdvisories(out, map[string]string{
		"fetcher.x86_64": "8.3.0-1.amzn2.0.13",
		"tls.x86_64":     "1:1.0.2k-24.amzn2.0.4",
	})
	if f := list["fetcher.x86_64"]; f == nil || strings.Join(f.cves, " ") != "CVE-2022-22576 CVE-2022-43551 CVE-2023-38545 CVE-2023-46219" || f.severity != "important" {
		t.Errorf("every version up to the pending one, and none beyond: %+v", f)
	}
	if f := list["tls.x86_64"]; f == nil || strings.Join(f.cves, " ") != "CVE-2023-0286" || f.severity != "important" {
		t.Errorf("a version with an epoch: %+v", f)
	}
	// A package with no pending version known is not judged.
	if f := list["other.noarch"]; f == nil || len(f.cves) != 1 {
		t.Errorf("a package whose pending version is not known: %+v", f)
	}
}

// On a machine with yum and no dnf, yum's updates are found with what is
// installed and which are security fixes, and installed by name. On a
// machine that has dnf, yum is dnf's other name, and this kind stands
// aside so that no update is counted twice.
func TestYum(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs sh")
	}
	ctx := context.Background()
	m := &yumMachine{}
	p := yumProvider{m}
	if !p.Present(ctx) {
		t.Fatal("a machine with yum and no dnf has no yum")
	}
	if (yumProvider{&yumMachine{dnf: true}}).Present(ctx) {
		t.Error("a machine with dnf is given yum as a kind of its own")
	}
	found, err := p.Scan(ctx)
	if err != nil || len(found) != 2 {
		t.Fatalf("%d updates, %v: %+v", len(found), err, found)
	}
	if u := found[0]; u.Name != "curl.x86_64" || u.Current != "7.79.1-1.amzn2.0.1" || u.Target != "7.88.1-1.amzn2.0.1" || u.Provider != "yum" {
		t.Errorf("the first update: %+v", u)
	}
	// yum's security option left curl out, and curl fixes a CVE all the
	// same: an update that fixes one is a security fix.
	if u := found[0]; !u.Security || strings.Join(u.CVEs, " ") != "CVE-2023-27535" || u.Severity != "moderate" {
		t.Errorf("what the first update fixes: %+v", u)
	}
	if u := found[1]; u.Name != "openssl.x86_64" || u.Current != "1:1.0.2k-19.amzn2.0.10" || !u.Security {
		t.Errorf("the second update: %+v", u)
	}
	if u := found[1]; strings.Join(u.CVEs, " ") != "CVE-2022-4304 CVE-2023-0286" || u.Severity != "important" {
		t.Errorf("what the second update fixes: %+v", u)
	}
	m.ran = nil
	if err := p.Apply(ctx, found[:1]); err != nil || len(m.ran) != 1 || m.ran[0] != "yum -y -q update curl.x86_64" {
		t.Errorf("installing ran %q, %v", m.ran, err)
	}
	if kind, got, ok := InstalledAs(model.Update{Provider: "yum", Name: "curl.x86_64"}); !ok || kind != "rpm" || got != "curl" {
		t.Errorf("an update of yum's is matched to the package %q", got)
	}
}
