// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// column reads a table whose first line is a heading: it returns, for every
// later line, the first word and the word under the wanted heading.
func column(out, heading string) map[string]string {
	found, _ := readColumn(out, heading)
	return found
}

// readColumn is column, with a count of the lines it could not read: a row
// with too few words to reach the heading, and every line of a table whose
// first line has no such heading. What snap says when it has no table to
// print, "All snaps up to date.", is known and not counted.
func readColumn(out, heading string) (found map[string]string, odd unread) {
	found = map[string]string{}
	at := -1
	for i, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || strings.TrimSpace(line) == "All snaps up to date." {
			continue
		}
		if i == 0 {
			for n, h := range f {
				if h == heading {
					at = n
				}
			}
			if at < 0 {
				odd.add(line)
			}
			continue
		}
		if at > 0 && len(f) > at {
			found[f[0]] = f[at]
		} else {
			odd.add(line)
		}
	}
	return found, odd
}

// snapProvider covers applications installed as snaps.
type snapProvider struct{ x hostos.Executor }

func (snapProvider) Name() string { return "snap" }

func (p snapProvider) Present(ctx context.Context) bool {
	_, err := p.x.Run(ctx, "snap", "version")
	return err == nil
}

// Scan asks the store what has a newer revision. The store is asked each
// time, so there is no separate list to refresh.
func (p snapProvider) Scan(ctx context.Context) ([]model.Update, error) {
	out, err := p.x.Run(ctx, "snap", "refresh", "--list")
	if err != nil {
		return nil, err
	}
	pending, odd := readColumn(out, "Version")
	odd.Say("snap", len(pending))
	if len(pending) == 0 {
		return nil, nil
	}
	list, _ := p.x.Run(ctx, "snap", "list")
	current := column(list, "Version")
	var found []model.Update
	for name, target := range pending {
		found = append(found, model.Update{Provider: "snap", Name: name, Current: current[name], Target: target})
	}
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found, nil
}

func (p snapProvider) Apply(ctx context.Context, updates []model.Update) error {
	args := []string{"refresh"}
	for _, u := range updates {
		args = append(args, u.Name)
	}
	_, err := p.x.Run(Joined(ctx), "snap", args...)
	return err
}

// flatpakProvider covers applications and runtimes installed as flatpaks.
type flatpakProvider struct{ x hostos.Executor }

func (flatpakProvider) Name() string { return "flatpak" }

func (p flatpakProvider) Present(ctx context.Context) bool {
	_, err := p.x.Run(ctx, "flatpak", "--version")
	return err == nil
}

// flatpakRef is one installed flatpak. An ID alone does not say which:
// two branches of one runtime are commonly installed side by side, each
// with its own extensions, and so are builds of one extension for two
// processors (using-flatpak.html, "Identifier triples").
type flatpakRef struct{ id, arch, branch string }

// exact is the form that means this flatpak and no other to flatpak
// update, which matches every part given against what is installed and
// updates every match, so an ID alone is every branch of it
// (flatpak-update.xml). Whether it is an application or a runtime is left
// out because no column says so: an application and a runtime of one ID,
// architecture and branch would be updated together.
func (r flatpakRef) exact() string { return r.id + "/" + r.arch + "/" + r.branch }

// The columns asked of flatpak. The ID, the architecture and the branch
// are asked for one by one and not as the single ref column, because that
// column is not one thing: in flatpak 1.12 the list of what is installed
// prints it without its leading kind and the list of a remote prints it
// with (flatpak-builtins-list.c and flatpak-builtins-remote-ls.c). All of
// these columns are in the 1.12 manual pages (flatpak-list.xml,
// flatpak-remote-ls.xml). The last column is the build: flatpak list
// calls it active and remote-ls calls it commit.
const flatpakColumns = "--columns=application,arch,branch,version,"

// flatpakRows reads lines of tab-separated columns: an ID, an
// architecture, a branch, a version and a build. It gives each flatpak its
// version, or its build when it has no version, which is common: many
// flatpaks publish none.
func flatpakRows(out string) (refs []flatpakRef, label map[flatpakRef]string) {
	refs, label, _ = readFlatpakRows(out)
	return refs, label
}

// readFlatpakRows is flatpakRows, with a count of the lines that are not
// rows. What flatpak says while it works, "Looking for updates", is known
// and not counted.
func readFlatpakRows(out string) (refs []flatpakRef, label map[flatpakRef]string, odd unread) {
	label = map[flatpakRef]string{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimRight(line, " \r"), "\t")
		if len(f) < 3 || !strings.Contains(f[0], ".") {
			if s := strings.TrimSpace(line); s != "" && !strings.HasPrefix(s, "Looking for ") {
				odd.add(line)
			}
			continue
		}
		r := flatpakRef{strings.TrimSpace(f[0]), strings.TrimSpace(f[1]), strings.TrimSpace(f[2])}
		if _, seen := label[r]; seen {
			continue
		}
		called := ""
		for _, column := range f[3:] {
			if called = strings.TrimSpace(column); called != "" {
				break
			}
		}
		refs, label[r] = append(refs, r), called
	}
	return refs, label, odd
}

// flatpakNames gives each installed flatpak the name its updates go by.
// A flatpak that is the only one installed under its ID, which is nearly
// all of them, goes by the ID alone: that is what people call it and what
// the list of installed software calls it. Only where an ID is installed
// more than once does the name say which, by the branch after two slashes
// as flatpak itself writes it, or in full when the architectures differ
// too. Whatever follows the first slash is cut off again to find the
// installed package an update is for (InstalledAs).
func flatpakNames(refs []flatpakRef) map[flatpakRef]string {
	count, arches := map[string]int{}, map[string]map[string]bool{}
	for _, r := range refs {
		count[r.id]++
		if arches[r.id] == nil {
			arches[r.id] = map[string]bool{}
		}
		arches[r.id][r.arch] = true
	}
	names := map[flatpakRef]string{}
	for _, r := range refs {
		switch {
		case count[r.id] == 1:
			names[r] = r.id
		case len(arches[r.id]) == 1:
			names[r] = r.id + "//" + r.branch
		default:
			names[r] = r.exact()
		}
	}
	return names
}

// installed lists every flatpak of the system-wide installation, with
// what each is called. The system-wide installation is named in every
// command: left to itself flatpak lists and updates the per-user
// installation of whoever runs it as well (flatpak-list.xml), and a
// flatpak installed in both would be two rows that nothing here could
// tell apart. The agent runs as root, whose own per-user installation is
// not what a machine's users run.
func (p flatpakProvider) installed(ctx context.Context) ([]flatpakRef, map[flatpakRef]string, error) {
	list, err := p.x.Run(ctx, "flatpak", "list", "--system", "--all", flatpakColumns+"active")
	if err != nil {
		return nil, nil, err
	}
	refs, current := flatpakRows(list)
	return refs, current, nil
}

// Scan asks the configured remotes what has a newer build, of everything
// installed: flatpak leaves the extensions of a runtime out of its lists
// unless it is asked for all, and updates them all the same. Each
// installed flatpak with a newer build is one update, with the versions
// of its own row. An update always carries something to call the new
// build by, because an update with nothing to move to is one that cannot
// be applied.
func (p flatpakProvider) Scan(ctx context.Context) ([]model.Update, error) {
	out, err := p.x.Run(ctx, "flatpak", "remote-ls", "--system", "--updates", "--all", flatpakColumns+"commit")
	if err != nil {
		return nil, err
	}
	pending, target, odd := readFlatpakRows(out)
	odd.Say("flatpak", len(pending))
	if len(pending) == 0 {
		return nil, nil
	}
	// The names depend on what else is installed, so a scan that cannot
	// list it has no names to give.
	installed, current, err := p.installed(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range pending {
		if _, listed := current[r]; !listed {
			installed = append(installed, r)
		}
	}
	names := flatpakNames(installed)
	var found []model.Update
	of := map[flatpakRef]model.Update{}
	for _, r := range pending {
		to := target[r]
		if to == "" {
			to = "newer build"
		}
		of[r] = model.Update{Provider: "flatpak", Name: names[r], Current: current[r], Target: to}
		found = append(found, of[r])
	}
	p.fixed(found, of)
	sort.Slice(found, func(a, b int) bool { return found[a].Name < found[b].Name })
	return found, nil
}

// Apply updates exactly the flatpaks chosen. It lists what is installed
// again to turn each name back into its architecture and branch, and
// leaves alone a name that no longer means one installed flatpak rather
// than hand flatpak something looser.
func (p flatpakProvider) Apply(ctx context.Context, updates []model.Update) error {
	installed, _, err := p.installed(ctx)
	if err != nil {
		return err
	}
	named := map[string]flatpakRef{}
	for r, name := range flatpakNames(installed) {
		named[name] = r
	}
	args := []string{"update", "--system", "-y", "--noninteractive"}
	var lost []string
	for _, u := range updates {
		if r, ok := named[u.Name]; ok {
			args = append(args, r.exact())
		} else {
			lost = append(lost, u.Name)
		}
	}
	if len(args) > 4 {
		if _, err = p.x.Run(Joined(ctx), "flatpak", args...); err != nil {
			return err
		}
	}
	if len(lost) > 0 {
		return fmt.Errorf("no longer one installed flatpak by that name: %s", strings.Join(lost, ", "))
	}
	return nil
}
