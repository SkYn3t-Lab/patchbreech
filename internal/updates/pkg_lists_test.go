// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"strings"
	"testing"
)

// newerPkg is a machine whose pkg cannot read the package lists before "pkg
// update" has run. What it prints then is what pkg 2.9 printed on DragonFly BSD
// 6.4 after it had replaced pkg 1.21.
type newerPkg struct {
	ran     []string
	fetched bool
	never   bool // "pkg update" does not help
}

func (m *newerPkg) Run(ctx context.Context, name string, args ...string) (string, error) {
	out, _, err := m.RunPrinted(ctx, name, args...)
	return out, err
}

func (m *newerPkg) RunPrinted(_ context.Context, name string, args ...string) (string, string, error) {
	line := name + " " + strings.Join(args, " ")
	m.ran = append(m.ran, line)
	switch {
	case strings.HasPrefix(line, "pkg update"):
		m.fetched = !m.never
	case strings.HasPrefix(line, "pkg upgrade") && !m.fetched:
		out := "Checking integrity... done (0 conflicting)\nYour packages are up to date.\n"
		return out, "pkg: need to re-create repo Avalon to upgrade schema version\n" +
			"pkg: Repository Avalon cannot be opened. 'pkg update' required\n" + out, nil
	case strings.HasPrefix(line, "pkg upgrade"):
		out := "Updating database digests format: . done\nInstalled packages to be UPGRADED:\n\tdos2unix: 0.1 -> 7.5.7 [Avalon]\n"
		return out, out, nil
	}
	return "", "", nil
}

func TestPkgThatCannotReadItsListsIsNotUpToDate(t *testing.T) {
	ctx := context.Background()
	m := &newerPkg{}
	found, err := pkgProvider{m}.Scan(ctx)
	if err != nil || len(found) != 1 || found[0].Target != "7.5.7" {
		t.Fatalf("the scan gave %v, %v, want the update of dos2unix", found, err)
	}

	m = &newerPkg{}
	printed, err := pkgProvider{m}.ApplyPrinted(ctx, found)
	if err != nil || !strings.Contains(printed, "dos2unix: 0.1 -> 7.5.7") {
		t.Errorf("the install printed %q, %v", printed, err)
	}
	if n := strings.Count(strings.Join(m.ran, "\n"), "pkg upgrade -y -U dos2unix"); n != 2 {
		t.Errorf("the install ran %d times, want it once more after the lists are fetched: %q", n, m.ran)
	}

	m = &newerPkg{never: true}
	if found, err := (pkgProvider{m}).Scan(ctx); err == nil {
		t.Errorf("lists that stay unreadable gave %v and no error", found)
	}
	if _, err := (pkgProvider{m}).ApplyPrinted(ctx, found); err == nil {
		t.Error("an install without readable lists ended well")
	}

	if _, odd := readPkg("Updating database digests format: . done\nYour packages are up to date.\nWARNING: 3 package(s) have known vulnerabilities\n"); odd.n != 0 {
		t.Errorf("a line of pkg's own counts as not read: %q", odd.first)
	}
}
