// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: MIT

package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/logs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// The Vendor releases page: the programs that are updated from the file on
// their maker's release page (update_release.go), each said once by an
// administrator. A definition makes an agent run what it names, as a saved
// script does, so whoever may run scripts makes them, and an agent that was
// not started with --allow-scripts takes none.

// ReleaseProgram is a definition with where it is for.
type ReleaseProgram struct {
	VendorProgram
	Tag    string    `json:"tag,omitempty"`
	Device string    `json:"device,omitempty"` // by its ID
	By     string    `json:"by"`
	Made   time.Time `json:"made"`
}

const releaseProgramsMost = 200

// programsFor is the definitions a device is given with its work. Callers
// hold the lock.
func (p *Portal) programsFor(id string) []VendorProgram {
	d := p.devices[id]
	out := []VendorProgram{}
	if d == nil {
		return out
	}
	var tags []string
	for _, r := range p.Programs {
		if r.Tag != "" && tags == nil {
			tags = append([]string{}, p.tagsOf(d)...)
		}
		if (model.Hold{Tag: r.Tag, Device: r.Device}).Covers(d.ID, tags) {
			out = append(out, r.VendorProgram)
		}
	}
	return out
}

var (
	repoName    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+$`)
	releaseName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._+-]*$`)
	lineNumbers = regexp.MustCompile(`^\d+(\.\d+)*$`)
	windowsPath = regexp.MustCompile(`^[A-Za-z]:\\`)
)

// check is what is wrong with a definition, in words for whoever typed it.
func (v VendorProgram) check() error {
	web := func(what, address string) error {
		if u, err := url.Parse(address); err != nil || u.Scheme != "https" || u.Host == "" {
			return errors.New("The address of " + what + " has to begin with https://.")
		}
		return nil
	}
	for _, s := range append([]string{v.Name, v.Path, v.Repo, v.VersionURL, v.Tags, v.Line, v.File, v.Sum, v.Signer, v.Sig, v.Member}, append(slices.Clone(v.VersionArgs), v.InstallArgs...)...) {
		if len(s) > 500 || strings.ContainsAny(s, "\r\n\x00") {
			return errors.New("One of the lines is too long, or is more than one line.")
		}
	}
	switch {
	case !releaseName.MatchString(v.Name) || len(v.Name) > 80:
		return errors.New("Give the program a name of letters, digits, blanks, dots, dashes and plus signs.")
	case !path.IsAbs(v.Path) && !windowsPath.MatchString(v.Path):
		return errors.New("Give the whole path of the program, such as /usr/local/bin/tool.")
	case (v.Repo == "") == (v.VersionURL == ""):
		return errors.New("Give the repository on GitHub or the address that names the newest version, one of them.")
	case v.Repo != "" && !repoName.MatchString(v.Repo):
		return errors.New("Give the repository as owner/name.")
	case v.Line != "" && !lineNumbers.MatchString(v.Line):
		return errors.New("Give the line to stay on as numbers with dots between them, such as 1.36.")
	case v.File == "":
		return errors.New("Give the name of the file to install.")
	case v.Sum == "" && v.Signer == "" && v.Key == "":
		return errors.New("Give the file with the published sum, the maker's key and the signature, or on Windows who signs the program. Nothing is installed that cannot be checked.")
	case (v.Key == "") != (v.Sig == ""):
		return errors.New("Give the maker's key and the file with the signature together: neither says anything without the other.")
	case v.Key != "" && (len(v.Key) > 40000 || keyKind(v.Key) == ""):
		return errors.New("The key is of no kind that is known here. Give one of minisign (it begins with RW), one in PEM (BEGIN PUBLIC KEY) or one of GnuPG (BEGIN PGP PUBLIC KEY BLOCK), or the word sigstore and the whole address of the workflow that signs, with a star at most for its tag.")
	case v.Signer != "" && !windowsPath.MatchString(v.Path):
		return errors.New("Who signs a program with a certificate can be checked on Windows only. Give the file with the published sum, or the maker's key and the signature.")
	case v.Sum == sumOfGitHub && v.Repo == "":
		return errors.New("The sum GitHub keeps goes with a repository on GitHub.")
	case v.Tags != "" && v.Repo == "":
		return errors.New("How the tags begin goes with a repository on GitHub.")
	case v.RestartCode < 0 || v.RestartCode > 65535 || v.RestartCode != 0 && !v.Installer:
		return errors.New("The exit status that asks for a restart is a number of an installer, such as 1. Leave it empty when it has none of its own.")
	case v.Installer && v.Member != "" && !filepath.IsLocal(filepath.FromSlash(v.Member)):
		return errors.New("Give the installer inside the archive by its path in it, such as aws/install.")
	case len(v.After) > 4000 || len(v.Proof) > 4000:
		return errors.New("What runs after the update and the proof are at most 4000 characters each.")
	}
	if v.VersionURL != "" {
		if err := web("the newest version", v.VersionURL); err != nil {
			return err
		}
	}
	for what, file := range map[string]string{"the file": v.File, "the sum": v.Sum, "the signature": v.Sig} {
		if file == "" || v.Repo != "" && !strings.Contains(file, "://") {
			continue
		}
		if err := web(what, file); err != nil {
			return err
		}
	}
	return nil
}

// SaveProgram keeps a new definition, or one in the place of an old one.
func (p *Portal) SaveProgram(who string, r ReleaseProgram) error {
	if err := r.check(); err != nil {
		return err
	}
	if r.Tag != "" && r.Device != "" {
		return errors.New("Choose a tag or a device, not both.")
	}
	p.mu.Lock()
	defer p.done()
	if r.Tag != "" && p.tags[r.Tag] == nil {
		return errors.New("There is no tag called " + strconv.Quote(r.Tag) + ".")
	}
	if d := p.devices[r.Device]; r.Device != "" && (d == nil || d.Revoked) {
		return errors.New("There is no such device.")
	}
	for _, have := range p.Programs {
		if have.ID != r.ID && strings.EqualFold(have.Name, r.Name) && have.Tag == r.Tag && have.Device == r.Device {
			return errors.New("There is a program called " + r.Name + " for the same devices already.")
		}
	}
	at := slices.IndexFunc(p.Programs, func(have ReleaseProgram) bool { return have.ID == r.ID })
	switch {
	case r.ID != "" && at < 0:
		return errors.New("That program is not here any more.")
	case r.ID == "" && len(p.Programs) >= releaseProgramsMost:
		return fmt.Errorf("A portal has %d of these. Delete one first.", releaseProgramsMost)
	}
	r.By, r.Made = who, time.Now()
	all := slices.Clone(p.Programs)
	if r.ID == "" {
		r.ID = newSecret(6)
		all = append(all, r)
	} else {
		all[at] = r
	}
	p.Programs = all
	p.note(who, "Saved where the program "+strconv.Quote(r.Name)+" comes from")
	return p.save()
}

// DeleteProgram takes a definition away. The program stays where it is.
func (p *Portal) DeleteProgram(who, id string) error {
	p.mu.Lock()
	defer p.done()
	at := slices.IndexFunc(p.Programs, func(have ReleaseProgram) bool { return have.ID == id })
	if at < 0 {
		return errDenied
	}
	p.note(who, "Deleted where the program "+strconv.Quote(p.Programs[at].Name)+" comes from")
	p.Programs = slices.Concat(p.Programs[:at], p.Programs[at+1:])
	return p.save()
}

// words splits what was typed as arguments at blanks, but for what stands
// between double quotes.
func words(s string) []string {
	var out []string
	var b strings.Builder
	quoted, any := false, false
	for _, c := range s {
		switch {
		case c == '"':
			quoted, any = !quoted, true
		case (c == ' ' || c == '\t') && !quoted:
			if any {
				out = append(out, b.String())
			}
			b.Reset()
			any = false
		default:
			b.WriteRune(c)
			any = true
		}
	}
	if any {
		out = append(out, b.String())
	}
	return out
}

// unwords is words the other way round, for the form.
func unwords(all []string) string {
	out := make([]string, len(all))
	for i, w := range all {
		if out[i] = w; w == "" || strings.ContainsAny(w, " \t") {
			out[i] = `"` + w + `"`
		}
	}
	return strings.Join(out, " ")
}

// programRow is one definition as the page shows it.
type programRow struct {
	ReleaseProgram
	Where string
	// Behind is on how many devices a newer version waits.
	Behind int
}

func (r programRow) From() string {
	if r.Repo != "" {
		return "github.com/" + r.Repo
	}
	return r.VersionURL
}

func (p *Portal) webReleases(mux *http.ServeMux) {
	show := func(w http.ResponseWriter, r *http.Request, s *session, typed ReleaseProgram, problem string, status int) {
		devices := p.Devices()
		_, _, _, tags, _ := p.snapshot()
		p.mu.Lock()
		all := slices.Clone(p.Programs)
		p.done()
		names := map[string]string{}
		var picks []Device
		for _, d := range devices {
			names[d.ID] = d.Name
			if !d.Revoked {
				picks = append(picks, d)
			}
		}
		if ready := r.URL.Query().Get("ready"); problem == "" && ready != "" {
			typed.VendorProgram = readyNamed(ready)
		}
		rows := make([]programRow, len(all))
		for i, one := range all {
			rows[i] = programRow{ReleaseProgram: one, Where: "every device that has it"}
			switch {
			case one.Tag != "":
				rows[i].Where = "devices tagged " + one.Tag
			case one.Device != "" && names[one.Device] == "":
				rows[i].Where = "a device that is here no more"
			case one.Device != "":
				rows[i].Where = names[one.Device]
			}
			if problem == "" && one.ID == r.URL.Query().Get("edit") {
				typed = one
			}
		}
		if len(rows) > 0 {
			p.each(devices, func(d *Device) {
				if d.Revoked || d.Report == nil {
					return
				}
				for _, u := range d.Report.Updates {
					if u.Provider != releaseKind {
						continue
					}
					for i := range rows {
						if rows[i].Name == u.Name && (model.Hold{Tag: rows[i].Tag, Device: rows[i].Device}).Covers(d.ID, d.Tags) {
							rows[i].Behind++
						}
					}
				}
			})
		}
		if status != 0 {
			w.WriteHeader(status)
		}
		render(w, "releases.html", struct {
			view
			Rows                     []programRow
			Typed                    ReleaseProgram
			VersionArgs, InstallArgs string
			Problem                  string
			Tags                     []pick
			Devices                  []Device
			Ready                    []readyProgram
		}{p.view(r, "Vendor releases", "releases", s), rows, typed, unwords(typed.VersionArgs), unwords(typed.InstallArgs), problem, tagPicks(tags), picks, readyPrograms})
	}
	mux.HandleFunc("GET /vendor-releases", p.signedIn(areaScripts, levelRead, func(w http.ResponseWriter, r *http.Request, s *session) {
		show(w, r, s, ReleaseProgram{}, "", 0)
	}))
	mux.HandleFunc("POST /vendor-releases", p.signedIn(areaScripts, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		f := func(name string) string { return strings.TrimSpace(r.PostFormValue(name)) }
		code, err := strconv.Atoi(cmp.Or(f("restart_code"), "0"))
		if err != nil {
			code = -1 // refused with the others, by check
		}
		one := ReleaseProgram{Tag: f("tag"), Device: f("device"), VendorProgram: VendorProgram{
			ID: f("id"), Name: f("name"), Path: f("path"), VersionArgs: words(f("version_args")), Repo: strings.Trim(strings.TrimPrefix(f("repo"), "https://github.com/"), "/"), VersionURL: f("version_url"),
			Tags: f("tags"), Line: f("line"), File: f("file"), Sum: f("sum"), Signer: f("signer"), Key: strings.ReplaceAll(f("key"), "\r\n", "\n"), Sig: f("sig"), Member: f("member"), Installer: f("installer") != "", InstallArgs: words(f("install_args")), RestartCode: code,
			After: strings.ReplaceAll(f("after"), "\r\n", "\n"), Proof: strings.ReplaceAll(f("proof"), "\r\n", "\n"),
		}}
		if err := p.SaveProgram(actor(r), one); err != nil {
			show(w, r, s, one, err.Error(), http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/vendor-releases", http.StatusSeeOther)
	}))
	mux.HandleFunc("POST /vendor-releases/{id}/delete", p.signedIn(areaScripts, levelWrite, func(w http.ResponseWriter, r *http.Request, s *session) {
		if err := p.DeleteProgram(actor(r), r.PathValue("id")); err != nil {
			http.Error(w, "There is no such program.", http.StatusNotFound)
			return
		}
		http.Redirect(w, r, "/vendor-releases", http.StatusSeeOther)
	}))
}

// The agent's side: the definitions are kept beside the identity, so that
// an agent that has just started knows them before it asks for work.

func programsFile(statePath string) string { return statePath + ".programs" }

func readPrograms(statePath string) {
	var all []VendorProgram
	if text, err := os.ReadFile(filepath.Clean(programsFile(statePath))); err == nil && json.Unmarshal(text, &all) == nil {
		vendorPrograms.set(all)
	}
}

// takePrograms keeps what the portal gave and reports whether it is
// something else than before. An agent that may not run scripts takes none,
// and says so once.
func takePrograms(statePath string, given []VendorProgram, scripts bool) bool {
	if !scripts {
		if len(given) > 0 && vendorPrograms.refused() {
			logs.Logf("warn", "The portal names programs to update from their makers' release pages. This agent was not started with --allow-scripts, so it does not", "programs", len(given))
		}
		given = nil
	}
	if !vendorPrograms.set(given) {
		return false
	}
	if len(given) == 0 {
		os.Remove(programsFile(statePath))
	} else {
		hostos.WriteJSON(programsFile(statePath), given)
	}
	return true
}
