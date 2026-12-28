// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

const portageKind = "portage"

// portageProvider covers Gentoo Linux. Installing compiles, which can take
// hours, so a job or a policy has to name this kind (model.OnlyWhenNamed).
type portageProvider struct{ x hostos.Executor }

func (portageProvider) Name() string { return portageKind }

func (p portageProvider) Present(ctx context.Context) bool {
	_, err := p.x.Run(ctx, "sh", "-c", "command -v emerge")
	return err == nil
}

// An atom is a category and name, then the version the Package Manager
// Specification allows: numbers, a letter, suffixes and a revision.
var portageAtom = regexp.MustCompile(`^([A-Za-z0-9+_.-]+/[A-Za-z0-9+_.-]+?)-(\d+(?:\.\d+)*[a-z]?(?:_(?:alpha|beta|pre|rc|p)\d*)*(?:-r\d+)?)$`)

// portageLine is a line of "emerge --pretend" (output.py of portage):
//
//	[ebuild     U  ] dev-lang/python-3.11.5 [3.11.4]
//
// "U" is an update and "D" beside it a downgrade. With more words asked for
// by the administrator a ":slot" and a "::repository" follow.
var portageLine = regexp.MustCompile(`^\[(?:ebuild|binary)\s+([^\]]*)\]\s+([^\s:]+)(?::\S*)?\s+\[([^\]]+)\]`)

// Scan asks emerge what an update of everything installed for its own sake,
// and all it depends on, would do. It changes nothing.
func (p portageProvider) Scan(ctx context.Context) ([]model.Update, error) {
	out, err := p.x.Run(ctx, "emerge", "--pretend", "--update", "--deep", "--newuse", "--color=n", "--nospinner", "--verbose=n", "--ask=n", "@world")
	if err != nil {
		return nil, fmt.Errorf("emerge could not say what there is to update; run it on the machine to see why: %w", err)
	}
	found, odd := readEmerge(out)
	odd.Say(portageKind, len(found))
	if len(found) > 0 {
		// glsa-check comes with portage. Without it the updates stand, and
		// none is marked as fixing a security problem.
		if advisories, err := p.x.Run(ctx, "glsa-check", "-n", "-q", "-v", "-c", "-l", "affected"); err == nil {
			markGlsa(found, advisories)
		}
	}
	return found, nil
}

func readEmerge(out string) (found []model.Update, odd unread) {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, " \t\r")
		if !strings.HasPrefix(line, "[ebuild") && !strings.HasPrefix(line, "[binary") {
			continue
		}
		m := portageLine.FindStringSubmatch(line)
		if m == nil {
			// A line with no earlier version is a new package.
			continue
		}
		if !strings.Contains(m[1], "U") || strings.Contains(m[1], "D") {
			continue
		}
		atom := portageAtom.FindStringSubmatch(m[2])
		before := strings.Fields(strings.ReplaceAll(m[3], ",", " "))
		if atom == nil || len(before) == 0 {
			odd.add(line)
			continue
		}
		current, _, _ := strings.Cut(before[0], ":")
		found = append(found, model.Update{Provider: portageKind, Name: atom[1], Current: current, Target: atom[2]})
	}
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found, odd
}

// A line of "glsa-check -l affected", verbose and with CVE IDs:
//
//	202401-01 [N] [remote  ] Title ( cat/pkg-1.0  ) CVE-2024-1,CVE-2024-2
var glsaLine = regexp.MustCompile(`^\d{6}-\d+\s+\[N\].*\(([^()]*)\)\s*(\S*)\s*$`)

// markGlsa marks the updates of the packages an advisory that applies to the
// machine names.
func markGlsa(found []model.Update, out string) {
	cves := map[string][]string{}
	named := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		m := glsaLine.FindStringSubmatch(strings.TrimRight(line, "\r"))
		if m == nil {
			continue
		}
		for _, cpv := range strings.Fields(m[1]) {
			if a := portageAtom.FindStringSubmatch(cpv); a != nil {
				cpv = a[1]
			}
			named[cpv] = true
			for _, id := range strings.Split(m[2], ",") {
				if strings.HasPrefix(id, "CVE-") && !model.Has(cves[cpv], id) {
					cves[cpv] = append(cves[cpv], id)
				}
			}
		}
	}
	for i := range found {
		if named[found[i].Name] {
			found[i].Security, found[i].CVEs = true, cves[found[i].Name]
		}
	}
}

// Refresh syncs the package repositories, once a day at most: Gentoo asks
// that its mirrors are not asked more often.
func (p portageProvider) Refresh(ctx context.Context) error {
	_, err := p.x.Run(ctx, "sh", "-c", "[ -n \"$(find /var/db/repos/gentoo/metadata/timestamp.chk -mtime -1 2>/dev/null)\" ] || emerge --sync --quiet")
	return err
}

// emerge runs emerge without its questions.
func (p portageProvider) emerge(ctx context.Context, args ...string) (string, error) {
	return p.x.Run(Joined(ctx), "emerge", append([]string{"--ask=n", "--color=n", "--nospinner"}, args...)...)
}

// Apply builds and installs the named versions, without adding them to what
// the machine keeps for its own sake ("--oneshot").
func (p portageProvider) Apply(ctx context.Context, updates []model.Update) error {
	args := []string{"--oneshot"}
	for _, u := range updates {
		args = append(args, "="+u.Name+"-"+u.Target)
	}
	_, err := p.emerge(ctx, args...)
	return err
}

// Removes reports that the packages of portage are this one's.
func (portageProvider) Removes(kind string) bool { return kind == portageKind }

// Remove takes the package off with "--depclean", which leaves it while
// another needs it; "--unmerge" would not look.
func (p portageProvider) Remove(ctx context.Context, r Removal) (string, error) {
	name, err := named(r, slashedName)
	if err != nil {
		return "", err
	}
	return p.emerge(ctx, "--depclean", name)
}

func (p portageProvider) atom(r Removal) (string, error) {
	name, err := named(r, slashedName)
	if err != nil || r.Version == "" {
		return name, err
	}
	if !versionForm.MatchString(r.Version) {
		return "", fmt.Errorf("%q is not a version of a package", r.Version)
	}
	return "=" + name + "-" + r.Version, nil
}

// PutBack installs the package.
func (p portageProvider) PutBack(ctx context.Context, r Removal) (string, error) {
	atom, err := p.atom(r)
	if err != nil {
		return "", err
	}
	return p.emerge(ctx, atom)
}

// Downgrade builds an earlier version that the repository still has, which
// "=category/name-version" asks for (emerge(1)).
func (p portageProvider) Downgrade(ctx context.Context, r Removal) (string, error) {
	if r.Version == "" {
		return "", fmt.Errorf("name the version of %s to go back to", r.Name)
	}
	atom, err := p.atom(r)
	if err != nil {
		return "", err
	}
	return p.emerge(ctx, "--oneshot", atom)
}
