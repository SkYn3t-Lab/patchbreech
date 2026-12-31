// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"bufio"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"debug/elf"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// AppImages are programs that are one file each. A type 2 AppImage can carry
// "update information" that says where its newest version is published: in
// the ELF section ".upd_info", as "zsync|URL" or
// "gh-releases-zsync|user|repository|release|file.zsync" (AppImage
// specification, draft.md, "Update information"). The .zsync file it leads to
// starts with a header that names the newest file, its length, its sum and
// where to get it (zsync's SPEC.md, "Headers"). So an update is pending when
// that sum is not the sum of the file that is there. The whole file is then
// downloaded and checked; the part-by-part download of zsync is not used.
// The file that was there stays beside the new one as "name.previous".

const (
	appImageKind = "appimage"
	appImageMost = 200 // files looked at
)

type appImageProvider struct {
	x     hostos.Executor
	proxy string
	// root is put before the system's folders; homes and asOwner are what
	// homeFolders and runAsOwner are. Tests set all three, and local.
	root    string
	homes   func() []string
	asOwner func(ctx context.Context, folder string, env []string, name string, args ...string) (string, error)
	// local lets a test fetch from this computer over plain HTTP.
	local bool
	found []model.Package
}

func newAppImages(x hostos.Executor, proxy string) *appImageProvider {
	return &appImageProvider{x: x, proxy: proxy, homes: homeFolders, asOwner: runAsOwner}
}

func (p *appImageProvider) Name() string { return appImageKind }

// files are the AppImages in the folders people and the machine keep them in.
func (p *appImageProvider) files() []string {
	dirs := []string{p.root + "/opt", p.root + "/opt/*", p.root + "/usr/local/bin"}
	for _, home := range p.homes() {
		for _, under := range []string{"Applications", "AppImages", ".local/bin", "bin"} {
			dirs = append(dirs, filepath.Join(globEscape(home), under))
		}
	}
	var all []string
	for _, dir := range dirs {
		found, _ := filepath.Glob(dir + "/*.[Aa]pp[Ii]mage")
		for _, f := range found {
			// A link is left to the file it leads to.
			if at, err := os.Lstat(f); err == nil && at.Mode().IsRegular() && !slices.Contains(all, f) && len(all) < appImageMost {
				all = append(all, f)
			}
		}
	}
	sort.Strings(all)
	return all
}

// globEscape keeps a folder's own name from being read as a pattern.
func globEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`).Replace(s)
}

func (p *appImageProvider) Present(context.Context) bool {
	return runtime.GOOS == "linux" && len(p.files()) > 0
}

// openRegular opens a file that is, and stays, an ordinary file.
func openRegular(name string) (*os.File, os.FileInfo, error) {
	before, err := os.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, nil, errors.New(name + " is not an ordinary file")
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, nil, err
	}
	now, err := f.Stat()
	if err != nil || !os.SameFile(before, now) {
		f.Close()
		return nil, nil, errors.New(name + " changed while it was being opened")
	}
	return f, now, nil
}

// updateInformation reads the update information of a type 2 AppImage. It is
// empty, without an error, when the file carries none or is not one.
func updateInformation(f io.ReaderAt) (info string, typeTwo bool) {
	magic := make([]byte, 3)
	if _, err := f.ReadAt(magic, 8); err != nil || string(magic) != "AI\x02" {
		return "", false
	}
	// The file is whatever its owner put there, and debug/elf says it can
	// stop the program on a damaged one.
	defer func() {
		if recover() != nil {
			info = ""
		}
	}()
	e, err := elf.NewFile(f)
	if err != nil {
		return "", true
	}
	s := e.Section(".upd_info")
	if s == nil || s.Size > 4096 {
		return "", true
	}
	b, err := s.Data()
	if err != nil {
		return "", true
	}
	first, _, _ := strings.Cut(string(b), "\x00")
	return strings.TrimSpace(first), true
}

// zsyncFile is the newest version as a .zsync file's header describes it.
type zsyncFile struct {
	name, address, sum string
	sha256             bool
	length             int64
}

// readZsync reads the header of a .zsync file, which ends at an empty line.
// from is where the file came from, for an address given relative to it.
func readZsync(r io.Reader, from *url.URL) (z zsyncFile, err error) {
	lines := bufio.NewScanner(io.LimitReader(r, 64<<10))
	for n := 0; lines.Scan(); n++ {
		line := strings.TrimSuffix(lines.Text(), "\r")
		if n == 0 && !strings.HasPrefix(line, "zsync: ") {
			break
		}
		if line == "" {
			if z.sum == "" || z.address == "" || z.length <= 0 {
				return z, errors.New("the .zsync file does not name the newest file, its length and its sum")
			}
			return z, nil
		}
		field, value, _ := strings.Cut(line, ": ")
		switch field {
		case "Filename":
			z.name = path.Base(value)
		case "Length":
			z.length, _ = strconv.ParseInt(value, 10, 64)
		case "URL":
			if to, err := url.Parse(value); err == nil && z.address == "" {
				z.address = from.ResolveReference(to).String()
			}
		case "SHA-1":
			if z.sum == "" && len(value) == 40 {
				z.sum = strings.ToLower(value)
			}
		case "File-Hash":
			if how, sum, _ := strings.Cut(value, ":"); how == "SHA-256" && len(sum) == 64 {
				z.sum, z.sha256 = strings.ToLower(sum), true
			} else if how == "SHA-1" && len(sum) == 40 && z.sum == "" {
				z.sum = strings.ToLower(sum)
			}
		}
	}
	return z, errors.New("what was fetched is not a .zsync file")
}

func (p *appImageProvider) web() releaseProvider {
	return releaseProvider{proxy: p.proxy, public: !p.local}
}

func (p *appImageProvider) secure(address string) error {
	if u, err := url.Parse(address); err != nil || u.Scheme != "https" && !(p.local && u.Scheme == "http") {
		return fmt.Errorf("%q is not an https address", address)
	}
	return nil
}

// newest follows the update information to the newest version.
func (p *appImageProvider) newest(ctx context.Context, info string) (zsyncFile, error) {
	var address string
	f := strings.Split(info, "|")
	switch {
	case len(f) == 2 && f[0] == "zsync":
		address = f[1]
	case len(f) == 5 && f[0] == "gh-releases-zsync":
		var err error
		if address, err = p.githubAsset(ctx, f[1], f[2], f[3], f[4]); err != nil {
			return zsyncFile{}, err
		}
	default:
		return zsyncFile{}, fmt.Errorf("its update information is of a kind that is not read here: %q", text.Clip(f[0], 40))
	}
	if err := p.secure(address); err != nil {
		return zsyncFile{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, toolQuick)
	defer cancel()
	resp, err := p.web().get(ctx, address)
	if err != nil {
		return zsyncFile{}, err
	}
	defer resp.Body.Close()
	// A file named relative to the .zsync is beside the address asked for. A
	// release file on GitHub redirects to a store address with a signature,
	// beside which nothing else is: an AppImage named there answered 618.
	asked, err := url.Parse(address)
	if err != nil {
		return zsyncFile{}, err
	}
	return readZsync(resp.Body, asked)
}

// githubAsset is the address of the .zsync file of a release on GitHub. The
// release is "latest", "latest-pre", "latest-all" or a tag, and the file's
// name may hold "*" (the specification's "GitHub Releases").
func (p *appImageProvider) githubAsset(ctx context.Context, user, repo, release, pattern string) (string, error) {
	if !toolItemName.MatchString(user) || !toolItemName.MatchString(repo) {
		return "", errors.New("its update information names no GitHub repository")
	}
	address := releaseSite.API + "/repos/" + user + "/" + repo + "/releases"
	switch release {
	case "latest":
		address += "/latest"
	case "latest-pre", "latest-all":
		address += "?per_page=30"
	default:
		address += "/tags/" + url.PathEscape(release)
	}
	body, err := p.web().text(ctx, address)
	if err != nil {
		return "", err
	}
	type published struct {
		Draft      bool `json:"draft"`
		Prerelease bool `json:"prerelease"`
		Assets     []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	var all []published
	if release == "latest-pre" || release == "latest-all" {
		err = json.Unmarshal([]byte(body), &all)
	} else {
		all = make([]published, 1)
		err = json.Unmarshal([]byte(body), &all[0])
	}
	if err != nil {
		return "", errors.New("what GitHub answered could not be read: " + err.Error())
	}
	for _, r := range all {
		if r.Draft || release == "latest-pre" && !r.Prerelease {
			continue
		}
		for _, a := range r.Assets {
			if ok, _ := path.Match(pattern, a.Name); ok {
				return a.URL, nil
			}
		}
		break
	}
	return "", fmt.Errorf("the release %s of %s/%s has no file like %s", release, user, repo, pattern)
}

func sumOf(r io.Reader, long bool) (string, error) {
	var h hash.Hash = sha1.New()
	if long {
		h = sha256.New()
	}
	_, err := io.Copy(h, io.LimitReader(r, releaseMost+1))
	return hex.EncodeToString(h.Sum(nil)), err
}

// Scan lists every AppImage and asks, for those that say where, whether what
// is published differs from the file. One that cannot be asked gets its own
// sentence and does not stop the others.
func (p *appImageProvider) Scan(ctx context.Context) ([]model.Update, error) {
	var found []model.Update
	var software []model.Package
	var failures []string
	for _, name := range p.files() {
		u, pkg, err := p.look(ctx, name)
		if pkg.Name != "" {
			software = append(software, pkg)
		}
		if u != nil {
			found = append(found, *u)
		}
		if err != nil {
			failures = append(failures, name+": "+err.Error())
		}
	}
	p.found = software
	if len(failures) > 0 {
		return found, errors.New("Some AppImages could not be checked. " + strings.Join(failures, "; "))
	}
	return found, nil
}

func (p *appImageProvider) look(ctx context.Context, name string) (*model.Update, model.Package, error) {
	f, at, err := openRegular(name)
	if err != nil {
		return nil, model.Package{}, err
	}
	defer f.Close()
	current := "file of " + at.ModTime().UTC().Format("2006-01-02")
	pkg := model.Package{Kind: appImageKind, Name: text.Clip(name, 255), Version: current}
	info, typeTwo := updateInformation(f)
	if !typeTwo || info == "" || len(name) > 255 {
		return nil, pkg, nil
	}
	newest, err := p.newest(ctx, info)
	if err != nil {
		return nil, pkg, err
	}
	if at.Size() == newest.length {
		have, err := sumOf(f, newest.sha256)
		if err != nil || have == newest.sum {
			return nil, pkg, err
		}
	}
	target := text.Clip(newest.name, 100)
	if target == "" {
		target = "newest"
	}
	return &model.Update{Provider: appImageKind, Name: name, Current: current, Target: target}, pkg, nil
}

func (p *appImageProvider) Software(context.Context) []model.Package { return p.found }

// known says that a name is one of the AppImages that are there, which is
// what keeps a job from naming any other file.
func (p *appImageProvider) known(name string) error {
	if slices.Contains(p.files(), name) || slices.ContainsFunc(p.files(), func(f string) bool { return f == name+".previous" }) {
		return nil
	}
	return fmt.Errorf("%s is no longer there", name)
}

// shell runs a few file commands as the account that owns the folder of the
// file, so that nothing is written in a person's folder with more rights than
// that person has. The names are passed as values, never as commands.
func (p *appImageProvider) shell(ctx context.Context, name, script string, more ...string) error {
	ctx, cancel := context.WithTimeout(ctx, toolSlow)
	defer cancel()
	_, err := p.asOwner(ctx, filepath.Dir(name), nil, "/bin/sh", append([]string{"-c", "set -e\n" + script, "sh", name}, more...)...)
	return err
}

// Apply downloads the newest version of each, holds it to the sum in the
// .zsync file, and puts it in the place of the old one, which is kept.
func (p *appImageProvider) Apply(ctx context.Context, updates []model.Update) error {
	var first error
	for _, u := range updates {
		if err := p.install(Joined(ctx), u.Name); err != nil && first == nil {
			first = fmt.Errorf("%s: %w", u.Name, err)
		}
	}
	return first
}

func (p *appImageProvider) install(ctx context.Context, name string) error {
	if !slices.Contains(p.files(), name) {
		return errors.New("it is no longer there")
	}
	f, was, err := openRegular(name)
	if err != nil {
		return err
	}
	info, _ := updateInformation(f)
	f.Close()
	newest, err := p.newest(ctx, info)
	if err != nil {
		return err
	}
	if err := p.secure(newest.address); err != nil {
		return err
	}
	if newest.length > releaseMost {
		return errors.New("the newest version is larger than any program this installs")
	}
	work, err := hostos.PrivateFolder()
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	// The folder's owner has to read the file; what is in it was published.
	if err := os.Chmod(work, 0o755); err != nil {
		return err
	}
	file := filepath.Join(work, "new.AppImage")
	if _, err := p.web().fetch(ctx, newest.address, file); err != nil {
		return err
	}
	if err := checkAppImage(file, newest); err != nil {
		return err
	}
	if err := os.Chmod(file, 0o644); err != nil {
		return err
	}
	return p.shell(ctx, name, `rm -f -- "$1.new"
cp -- "$2" "$1.new"
chmod "$3" "$1.new"
mv -f -- "$1" "$1.previous"
mv -- "$1.new" "$1" || { mv -- "$1.previous" "$1"; exit 1; }`, file, fmt.Sprintf("%o", was.Mode().Perm()))
}

// checkAppImage holds a downloaded file to what was published of it.
func checkAppImage(file string, newest zsyncFile) error {
	f, at, err := openRegular(file)
	if err != nil {
		return err
	}
	defer f.Close()
	if at.Size() != newest.length {
		return fmt.Errorf("the download is %d bytes long and %d were published", at.Size(), newest.length)
	}
	if _, typeTwo := updateInformation(f); !typeTwo {
		return errors.New("the download is not an AppImage")
	}
	have, err := sumOf(f, newest.sha256)
	if err != nil {
		return err
	}
	if have != newest.sum {
		return errors.New("the download does not have the published sum, so nothing was changed")
	}
	return nil
}

func (p *appImageProvider) Removes(kind string) bool { return kind == appImageKind }

// Remove keeps the file under its ".previous" name, so that it can be put
// back.
func (p *appImageProvider) Remove(ctx context.Context, r Removal) (string, error) {
	if err := p.known(r.Name); err != nil {
		return "", err
	}
	if err := p.shell(Joined(ctx), r.Name, `mv -f -- "$1" "$1.previous"`); err != nil {
		return "", err
	}
	return "The file is kept as " + r.Name + ".previous.", nil
}

func (p *appImageProvider) PutBack(ctx context.Context, r Removal) (string, error) {
	if !filepath.IsAbs(r.Name) || !exists(r.Name+".previous") || exists(r.Name) {
		return "", fmt.Errorf("there is no kept copy of %s to put back", r.Name)
	}
	if !p.inFolders(r.Name) {
		return "", fmt.Errorf("%s is not in a folder AppImages are kept in", r.Name)
	}
	return "", p.shell(Joined(ctx), r.Name, `mv -- "$1.previous" "$1"`)
}

// inFolders says that a name that has no file yet would be an AppImage's.
func (p *appImageProvider) inFolders(name string) bool {
	if filepath.Clean(name) != name || !strings.EqualFold(filepath.Ext(name), ".appimage") {
		return false
	}
	dir := filepath.Dir(name)
	if dir == p.root+"/opt" || filepath.Dir(dir) == p.root+"/opt" || dir == p.root+"/usr/local/bin" {
		return true
	}
	return slices.ContainsFunc(p.homes(), func(home string) bool {
		return slices.ContainsFunc([]string{"Applications", "AppImages", ".local/bin", "bin"}, func(u string) bool { return dir == filepath.Join(home, u) })
	})
}

// Downgrade changes places with the copy kept at the last update.
func (p *appImageProvider) Downgrade(ctx context.Context, r Removal) (string, error) {
	if err := p.known(r.Name); err != nil {
		return "", err
	}
	if !exists(r.Name + ".previous") {
		return "", errors.New("no earlier copy of " + r.Name + " was kept: one is kept when patchbreech updates it")
	}
	return "", p.shell(Joined(ctx), r.Name, `rm -f -- "$1.new"
mv -- "$1" "$1.new"
mv -- "$1.previous" "$1"
mv -- "$1.new" "$1.previous"`)
}
