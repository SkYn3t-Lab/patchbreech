// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

const chocoKind = "chocolatey"

// chocoProvider is Chocolatey, machine-wide. Only the program in its default
// folder is run: Chocolatey's page on setup says it "only locks down the
// permissions to Admins when installed to the default location
// %PROGRAMDATA%\Chocolatey". Anybody may make a folder in ProgramData where
// there is none, so who owns it is asked before it is run with the system
// account's rights.
type chocoProvider struct {
	x     hostos.Executor
	proxy string
	// path and safe are set by tests only.
	path string
	safe func(paths ...string) error
}

func (chocoProvider) Name() string { return chocoKind }

func (p chocoProvider) program() string {
	if p.path != "" {
		return p.path
	}
	data := os.Getenv("ProgramData")
	if runtime.GOOS != "windows" || data == "" {
		return ""
	}
	return filepath.Join(data, "chocolatey", "bin", "choco.exe")
}

// elsewhere is Chocolatey installed in another folder than the default one,
// which is not run.
func (p chocoProvider) elsewhere() string {
	root := os.Getenv("ChocolateyInstall")
	if runtime.GOOS != "windows" || p.path != "" || root == "" || strings.EqualFold(filepath.Clean(root), filepath.Dir(filepath.Dir(p.program()))) {
		return ""
	}
	if _, err := os.Stat(filepath.Join(root, "bin", "choco.exe")); err != nil {
		return ""
	}
	return root
}

func (p chocoProvider) Present(context.Context) bool {
	path := p.program()
	if path == "" {
		return false
	}
	_, err := os.Stat(path)
	return err == nil || p.elsewhere() != ""
}

// run runs choco, after asking who owns what would be run. It returns the
// exit status with the output, so that the caller can say what it means.
func (p chocoProvider) run(ctx context.Context, limit time.Duration, args ...string) (string, int, error) {
	if root := p.elsewhere(); root != "" {
		return "", -1, fmt.Errorf("Chocolatey is installed in %s. It is only run from its default folder, %%ProgramData%%\\chocolatey, which Chocolatey closes to everybody but administrators", root)
	}
	path, safe := p.program(), p.safe
	if safe == nil {
		safe = ownedByAdministrators
	}
	if err := safe(filepath.Dir(filepath.Dir(path)), filepath.Dir(path), path); err != nil {
		return "", -1, fmt.Errorf("Chocolatey was not run: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	// --yes answers every question ("Confirm all prompts - Chooses
	// affirmative answer instead of prompting").
	args = append(args, "--yes", "--limit-output", "--no-progress", "--no-color")
	if p.proxy != "" {
		args = append(args, "--proxy="+p.proxy)
	}
	out, err := p.x.Run(ctx, path, args...)
	if err == nil {
		return out, 0, nil
	}
	var ended interface{ ExitCode() int }
	if ctx.Err() == nil && errors.As(err, &ended) {
		return out, ended.ExitCode(), err
	}
	return out, -1, err
}

// chocoFailed says what an exit status of choco means, from the list on the
// page of "choco upgrade". Nothing for one that says it worked: 0, 2 (there
// was nothing to do, when enhanced exit codes are on), and 1641 and 3010
// (done, and a restart is started or required).
func chocoFailed(code int, err error) error {
	switch {
	case err == nil, code == 0, code == 2, code == 1641, code == 3010:
		return nil
	case code == 350:
		return fmt.Errorf("Chocolatey found a restart waiting and did nothing (exit status 350). Restart the machine and try again: %w", err)
	case code == 1604:
		return fmt.Errorf("Chocolatey says the installation was suspended and is not complete (exit status 1604). Restart the machine and try again: %w", err)
	}
	return fmt.Errorf("Chocolatey failed: %w", err)
}

// chocoRows reads the lines of --limit-output, which are fields separated by
// "|", and keeps those that have as many fields as asked for and begin with
// a package's name.
func chocoRows(out string, fields int) (rows [][]string) {
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimSpace(line), "|")
		if len(f) == fields && len(line) < 1000 && packageName.MatchString(f[0]) && f[1] != "" {
			rows = append(rows, f)
		}
	}
	return rows
}

const chocoPinned = "pinned in Chocolatey; \"choco pin remove\" releases it"

// Scan asks "choco outdated". A line is the name, the installed version, the
// available one and whether it is pinned, as Chocolatey's source writes it
// (OutputOutdatedRow in NugetService.cs); its pages do not say the columns. A
// package no source has is printed with one version twice.
func (p chocoProvider) Scan(ctx context.Context) ([]model.Update, error) {
	out, code, err := p.run(ctx, 10*time.Minute, "outdated", "--ignore-unfound")
	if err != nil && code != 2 {
		return nil, chocoFailed(code, err)
	}
	var found []model.Update
	for _, f := range chocoRows(out, 4) {
		if f[2] == "" || f[1] == f[2] {
			continue
		}
		u := model.Update{Provider: chocoKind, Name: f[0], Current: f[1], Target: f[2]}
		if strings.EqualFold(f[3], "true") {
			u.Blocked = chocoPinned
		}
		found = append(found, u)
	}
	return found, nil
}

// Software is what "choco list" says is installed: name and version.
func (p chocoProvider) Software(ctx context.Context) []model.Package {
	out, _, err := p.run(ctx, 3*time.Minute, "list")
	if err != nil {
		return nil // the scan says what is wrong with Chocolatey
	}
	var list []model.Package
	for _, f := range chocoRows(out, 2) {
		list = append(list, model.Package{Kind: chocoKind, Name: f[0], Version: f[1]})
	}
	return list
}

// Apply upgrades one package at a time, so that each failure is its own.
func (p chocoProvider) Apply(ctx context.Context, updates []model.Update) error {
	var first error
	for _, u := range updates {
		// "all" is a word of choco's, not a package.
		if !packageName.MatchString(u.Name) || strings.EqualFold(u.Name, "all") {
			return fmt.Errorf("%q does not name a package", u.Name)
		}
		_, code, err := p.run(Joined(ctx), time.Hour, "upgrade", u.Name, "--skip-if-not-installed")
		if err := chocoFailed(code, err); err != nil && first == nil {
			first = fmt.Errorf("%s: %w", u.Name, err)
		}
	}
	return first
}

// Removes reports that the packages of Chocolatey are this one's.
func (chocoProvider) Removes(kind string) bool { return kind == chocoKind }

// Remove takes one package off. choco leaves its dependencies.
func (p chocoProvider) Remove(ctx context.Context, r Removal) (string, error) {
	return p.one(ctx, r, "uninstall")
}

// PutBack installs the package again.
func (p chocoProvider) PutBack(ctx context.Context, r Removal) (string, error) {
	return p.one(ctx, r, "install")
}

func (p chocoProvider) one(ctx context.Context, r Removal, verb string) (string, error) {
	name, err := named(r, packageName)
	if err != nil || strings.EqualFold(name, "all") {
		return "", fmt.Errorf("%q does not name a package", r.Name)
	}
	out, code, err := p.run(Joined(ctx), time.Hour, verb, name)
	// 1605 and 1614: the product was not there, or is gone.
	if verb == "uninstall" && (code == 1605 || code == 1614) {
		return out, nil
	}
	return out, chocoFailed(code, err)
}
