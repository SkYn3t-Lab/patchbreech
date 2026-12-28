// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// The lockfiles of projects in the folders named with --lockfiles. A
// lockfile says exactly which versions of which libraries a project is built
// with; OSV is asked which of them have a published vulnerability that a
// newer version mends, as for what is compiled into the programs of
// containers. It is a report: a project's files are never changed, and
// nothing of a project is run.
//
// Read: package-lock.json (npm), requirements.txt (only lines pinned with
// "=="), Pipfile.lock, poetry.lock, uv.lock, Cargo.lock, go.mod (its
// require lines; go.sum also names versions that are not built) and
// Gemfile.lock.

const (
	lockfileKind  = "lockfile"
	lockfileMost  = 200      // lockfiles read
	lockfileSize  = 32 << 20 // the most read of one
	lockfileLooks = 200_000  // files and folders looked at
)

// lockfileFolders is what --lockfiles named.
var lockfileFolders string

func init() { ReportOnlyKinds[lockfileKind] = true }

const lockfileReason = "patchbreech never changes a project's files: update the library in the project and commit the new lockfile"

type lockfileProvider struct {
	proxy string
	found []model.Package
}

func (*lockfileProvider) Name() string { return lockfileKind }

func (*lockfileProvider) Present(context.Context) bool { return lockfileFolders != "" }

func (p *lockfileProvider) Software(context.Context) []model.Package { return p.found }

var lockfileReaders = map[string]func([]byte) ([]library, error){
	"package-lock.json": readPackageLock,
	"requirements.txt":  readRequirements,
	"Pipfile.lock":      readPipfileLock,
	"poetry.lock":       readPyTOML,
	"uv.lock":           readPyTOML,
	"Cargo.lock":        readCargoLock,
	"go.mod":            readGoMod,
	"Gemfile.lock":      readGemfileLock,
}

// lockfilesIn finds the lockfiles under the named folders. Links are not
// followed, and the folders that hold the libraries themselves are passed by.
func lockfilesIn(ctx context.Context, folders []string) (files []string, err error) {
	var problems []error
	looked := 0
	for _, folder := range folders {
		if !filepath.IsAbs(folder) {
			problems = append(problems, fmt.Errorf("--lockfiles names %q, which is not a full path", folder))
			continue
		}
		werr := filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
			if looked++; looked > lockfileLooks || len(files) >= lockfileMost || ctx.Err() != nil {
				return fs.SkipAll
			}
			if err != nil {
				if path == folder {
					return err
				}
				problems = append(problems, fmt.Errorf("%s could not be read: %w", path, err))
				return nil
			}
			if d.IsDir() && path != folder && slices.Contains([]string{"node_modules", "vendor", "target", ".git", ".venv", "venv"}, d.Name()) {
				return fs.SkipDir
			}
			if d.Type().IsRegular() && lockfileReaders[d.Name()] != nil {
				files = append(files, path)
			}
			return nil
		})
		if werr != nil {
			problems = append(problems, fmt.Errorf("the folder %s could not be read: %w", folder, werr))
		}
	}
	if looked > lockfileLooks || len(files) >= lockfileMost {
		problems = append(problems, fmt.Errorf("the folders hold more than is read: only the first %d lockfiles were", len(files)))
	}
	return files, errors.Join(problems...)
}

func (p *lockfileProvider) Scan(ctx context.Context) ([]model.Update, error) {
	files, problems := lockfilesIn(ctx, filepath.SplitList(lockfileFolders))
	of := map[string][]library{}
	var all []library
	var software []model.Package
	for _, name := range files {
		f, _, err := openRegular(name)
		if err != nil {
			problems = errors.Join(problems, err)
			continue
		}
		data, err := io.ReadAll(io.LimitReader(f, lockfileSize+1))
		f.Close()
		if err == nil && len(data) > lockfileSize {
			err = errors.New("it is larger than any lockfile that is read")
		}
		var libraries []library
		if err == nil {
			libraries, err = lockfileReaders[filepath.Base(name)](data)
		}
		if err != nil {
			problems = errors.Join(problems, fmt.Errorf("%s: %w", name, err))
			continue
		}
		of[name] = libraries
		all = append(all, libraries...)
		software = append(software, model.Package{Kind: lockfileKind, Name: text.Clip(name, 255), Version: fmt.Sprintf("%d libraries", len(libraries))})
	}
	p.found = software
	if len(all) == 0 {
		return nil, problems
	}
	slices.SortFunc(all, libraryOrder)
	all = slices.Compact(all)
	if osvAddress == "" {
		return nil, errors.Join(problems, errors.New("the lockfiles were read and no vulnerability database is asked about them, because --osv is empty"))
	}
	hc, err := releaseProvider{proxy: p.proxy}.client()
	if err != nil {
		return nil, errors.Join(problems, err)
	}
	mend, err := osvAsker{hc, osvAddress, osvSeen, ""}.fixes(ctx, all)
	if err != nil {
		return nil, errors.Join(problems, fmt.Errorf("the vulnerability database could not be asked about the lockfiles: %w", err))
	}
	return lockfileUpdates(files, of, mend), problems
}

// lockfileUpdates puts what has to be mended beside every lockfile that has
// it.
func lockfileUpdates(files []string, of map[string][]library, mend []model.Update) (found []model.Update) {
	for _, file := range files {
		for _, l := range of[file] {
			i := slices.IndexFunc(mend, func(u model.Update) bool {
				return u.Provider == strings.ToLower(l.Ecosystem) && u.Name == l.Name && u.Current == l.Version
			})
			if i < 0 {
				continue
			}
			u := mend[i]
			u.Provider, u.Blocked = lockfileKind, lockfileReason
			u.Name = text.Clip(l.Name+" "+l.Version+" ("+file+")", 255)
			if !slices.ContainsFunc(found, func(o model.Update) bool { return o.Name == u.Name }) {
				found = append(found, u)
			}
		}
	}
	return found
}

// collect keeps each library once, and only what has a name and a version.
type collect map[library]bool

func (c collect) add(ecosystem, name, version string) {
	if name != "" && len(name) <= 214 && toolVersion.MatchString(version) {
		c[library{ecosystem, name, version}] = true
	}
}

func (c collect) all() []library {
	var out []library
	for l := range c {
		out = append(out, l)
	}
	slices.SortFunc(out, libraryOrder)
	return out
}

// readPackageLock reads npm's "packages" (lockfile version 2 and 3), and the
// nested "dependencies" of version 1.
func readPackageLock(data []byte) ([]library, error) {
	type old struct {
		Version      string                     `json:"version"`
		Dependencies map[string]json.RawMessage `json:"dependencies"`
	}
	var lock struct {
		Packages map[string]struct {
			Name    string `json:"name"`
			Version string `json:"version"`
			Link    bool   `json:"link"`
		} `json:"packages"`
		Dependencies map[string]json.RawMessage `json:"dependencies"`
	}
	if err := json.Unmarshal(data, &lock); err != nil {
		return nil, errors.New("it is not the JSON npm writes: " + err.Error())
	}
	c := collect{}
	for path, p := range lock.Packages {
		i := strings.LastIndex(path, "node_modules/")
		if i < 0 || p.Link {
			continue
		}
		name := p.Name
		if name == "" {
			name = path[i+len("node_modules/"):]
		}
		c.add("npm", name, p.Version)
	}
	if len(lock.Packages) > 0 {
		return c.all(), nil
	}
	var walk func(map[string]json.RawMessage, int)
	walk = func(deps map[string]json.RawMessage, depth int) {
		for name, raw := range deps {
			var d old
			if depth < 100 && json.Unmarshal(raw, &d) == nil {
				c.add("npm", name, d.Version)
				walk(d.Dependencies, depth+1)
			}
		}
	}
	walk(lock.Dependencies, 0)
	return c.all(), nil
}

var pinnedLine = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]*)\s*(?:\[[^\]]*\])?\s*==\s*([0-9][A-Za-z0-9.+!_-]*)\s*(?:$|;|\\|--| #)`)

func readRequirements(data []byte) ([]library, error) {
	c := collect{}
	for _, line := range strings.Split(string(data), "\n") {
		if m := pinnedLine.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			c.add("PyPI", pythonName(m[1]), m[2])
		}
	}
	return c.all(), nil
}

func readPipfileLock(data []byte) ([]library, error) {
	type set map[string]struct {
		Version string `json:"version"`
	}
	var lock struct{ Default, Develop set }
	if err := json.Unmarshal(data, &lock); err != nil {
		return nil, errors.New("it is not the JSON pipenv writes: " + err.Error())
	}
	c := collect{}
	for _, s := range []set{lock.Default, lock.Develop} {
		for name, p := range s {
			if version, pinned := strings.CutPrefix(p.Version, "=="); pinned {
				c.add("PyPI", pythonName(name), version)
			}
		}
	}
	return c.all(), nil
}

// tomlPackages reads the "[[package]]" tables of a lockfile: of each, the
// "name", the "version" and the "source" as they are written.
func tomlPackages(data []byte) (packages []map[string]string) {
	var p map[string]string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimRight(line, " \r")
		if strings.HasPrefix(line, "[") {
			p = nil
			if line == "[[package]]" {
				p = map[string]string{}
				packages = append(packages, p)
			}
			continue
		}
		if key, value, ok := strings.Cut(line, " = "); ok && p != nil && (key == "name" || key == "version" || key == "source") {
			p[key] = strings.Trim(value, `"`)
		}
	}
	return packages
}

// readPyTOML reads poetry.lock and uv.lock. What uv builds from a folder of
// its own has no version anybody published.
func readPyTOML(data []byte) ([]library, error) {
	c := collect{}
	for _, p := range tomlPackages(data) {
		if !strings.Contains(p["source"], "editable") && !strings.Contains(p["source"], "virtual") {
			c.add("PyPI", pythonName(p["name"]), p["version"])
		}
	}
	return c.all(), nil
}

// readCargoLock takes the crates that come from a registry; a member of the
// workspace has no source.
func readCargoLock(data []byte) ([]library, error) {
	c := collect{}
	for _, p := range tomlPackages(data) {
		if strings.HasPrefix(p["source"], "registry+") || strings.HasPrefix(p["source"], "sparse+") {
			c.add("crates.io", p["name"], p["version"])
		}
	}
	return c.all(), nil
}

// readGoMod takes the require lines of go.mod. A module that a replace line
// points elsewhere is left out: its version is not what is built.
func readGoMod(data []byte) ([]library, error) {
	c := collect{}
	replaced := map[string]bool{}
	block := ""
	for _, line := range strings.Split(string(data), "\n") {
		line, _, _ = strings.Cut(line, "//")
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		verb := block
		switch {
		case len(f) == 2 && f[1] == "(":
			block = f[0]
			continue
		case f[0] == ")":
			block = ""
			continue
		case block == "":
			verb, f = f[0], f[1:]
		}
		switch {
		case verb == "require" && len(f) == 2:
			c.add("Go", f[0], strings.TrimPrefix(f[1], "v"))
		case verb == "replace" && len(f) > 0:
			replaced[f[0]] = true
		}
	}
	return slices.DeleteFunc(c.all(), func(l library) bool { return replaced[l.Name] }), nil
}

var gemSpecLine = regexp.MustCompile(`^    ([A-Za-z0-9][A-Za-z0-9._-]*) \(([0-9][A-Za-z0-9.]*)(?:-[^)]*)?\)$`)

// readGemfileLock reads the specs of the GEM sections, four spaces in; the
// lines further in are what each asks for.
func readGemfileLock(data []byte) ([]library, error) {
	c := collect{}
	gems := false
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimRight(line, "\r")
		if line != "" && !strings.HasPrefix(line, " ") {
			gems = line == "GEM"
			continue
		}
		if m := gemSpecLine.FindStringSubmatch(line); gems && m != nil {
			c.add("RubyGems", m[1], m[2])
		}
	}
	return c.all(), nil
}
