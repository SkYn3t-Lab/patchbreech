// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"archive/tar"
	"archive/zip"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// Programs that come as a file on their maker's release page, and that no
// package manager of the machine knows: a tool in /usr/local/bin, an
// installer for Windows. Nothing can guess where one comes from, so an
// administrator says it once for each, on the portal: where the program is
// and how it tells its version, where its maker publishes the newest one,
// what its file is called, how the file is checked, and how it is proved to
// work. The definitions come to the agent with its work.
//
// A file is installed only when it has the sum its maker published, or the
// signature of the maker named: with a key of theirs, or on Windows with a
// certificate. The program that was there is
// kept until the new one has said its version, and put back if it does not.

// VendorProgram is one such definition.
type VendorProgram struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Path is the program's file, and VersionArgs what makes it print its
	// version.
	Path        string   `json:"path"`
	VersionArgs []string `json:"version_args,omitempty"`
	// Listed, in the place of a path, is the name Windows lists the program
	// under among the installed ones, with its version.
	Listed string `json:"listed,omitempty"`
	// Public is set for a program whose page somebody gave on the computer
	// itself: everything of it is fetched from public addresses alone,
	// never from that machine or a private network (public.go).
	Public bool `json:"public,omitempty"`
	// Repo is a repository on GitHub, as "owner/name", whose newest release
	// is the newest version. Or VersionURL is an address whose answer has
	// the newest version in it.
	Repo       string `json:"repo,omitempty"`
	VersionURL string `json:"version_url,omitempty"`
	// Links says that the address is a page that links to the file, and that
	// the newest version is the newest of the links like it.
	Links bool `json:"links,omitempty"`
	// Tags is how the tags of this program begin, in a repository that
	// releases several, such as cli-v.
	Tags string `json:"tags,omitempty"`
	// Line keeps to the versions that begin with these numbers.
	Line string `json:"line,omitempty"`
	// File is the file of a release, or with VersionURL its whole address.
	// {version}, {tag}, {os}, {arch} and {machine} stand for what they say.
	File string `json:"file"`
	// Sum is the file, or the address, with the published sum, or
	// sumOfGitHub for the one GitHub keeps of each file. Signer is,
	// on Windows, a name the certificate that signed the file is for.
	Sum    string `json:"sum,omitempty"`
	Signer string `json:"signer,omitempty"`
	// Sig is the file, or the address, with a signature made with the maker's
	// Key: over the file, or over the published sums when it is named for
	// them.
	Key string `json:"key,omitempty"`
	Sig string `json:"sig,omitempty"`
	// Member is the program, or the installer, inside an archive.
	Member string `json:"member,omitempty"`
	// Installer says that the file is one, and is run with InstallArgs, where
	// without it the file is put in the place of the program.
	Installer   bool     `json:"installer,omitempty"`
	InstallArgs []string `json:"install_args,omitempty"`
	// RestartCode is the exit status by which it says that a restart
	// completes the installation, beside the two of Windows Installer.
	RestartCode int `json:"restart_code,omitempty"`
	// After runs once the program is in place, such as a restart of its
	// service, and Proof has to end with exit status 0 after that.
	After string `json:"after,omitempty"`
	Proof string `json:"proof,omitempty"`
}

// ReleaseKind is what this kind of update is called.
const ReleaseKind = "vendor-release"

const (
	releaseMost    = 2 << 30 // the largest file taken, in bytes
	releaseFetch   = 30 * time.Minute
	releaseSettles = 60 * time.Second // how long a proof may take to succeed
)

// releaseSite is GitHub, and another address in a test.
var releaseSite = struct{ Web, API string }{"https://github.com", "https://api.github.com"}

// VendorPrograms is the definitions the portal last gave this agent.
var VendorPrograms = &programSet{}

type programSet struct {
	mu   sync.Mutex
	all  []VendorProgram
	told bool // that definitions were given and not taken
}

// Refused reports, once, that definitions were given and are not taken.
func (s *programSet) Refused() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	was := s.told
	s.told = true
	return !was
}

func (s *programSet) List() []VendorProgram {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.all)
}

// Set keeps new definitions and reports whether they are others than before.
func (s *programSet) Set(all []VendorProgram) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	was, _ := json.Marshal(s.all)
	now, _ := json.Marshal(all)
	s.all = all
	return string(was) != string(now)
}

// releaseProvider is the programs of the definitions.
type releaseProvider struct {
	x     hostos.Executor
	proxy string
	// script runs a line of the definition in the machine's own shell.
	script func(ctx context.Context, shell, body string) (int, string)
	// public has it connect to public addresses alone.
	public bool
}

// of is this provider for one program.
func (p releaseProvider) of(v VendorProgram) releaseProvider {
	p.public = p.public || v.Public
	return p
}

func (releaseProvider) Name() string { return ReleaseKind }

// Present reports whether one of the programs is on this machine.
func (p releaseProvider) Present(context.Context) bool {
	return slices.ContainsFunc(VendorPrograms.List(), func(v VendorProgram) bool { return v.here() })
}

func (v VendorProgram) here() bool {
	if v.Listed != "" {
		return runtime.GOOS == "windows"
	}
	at, err := os.Stat(v.Path)
	return err == nil && at.Mode().IsRegular()
}

// versionIn is the first version in a text, with what its maker put behind
// a plus sign, as in 1.36.4+k3s1.
var versionIn = regexp.MustCompile(`\d+(?:\.\d+)+(?:\+[0-9A-Za-z.]+)?`)

// releaseNewer orders two versions by their numbers and then by what is
// behind the plus sign.
func releaseNewer(a, b string) bool {
	x, more, _ := strings.Cut(a, "+")
	y, less, _ := strings.Cut(b, "+")
	if c := model.CompareNumbers(strings.Split(x, "."), strings.Split(y, ".")); c != 0 {
		return c > 0
	}
	return debCompare(more, less) > 0
}

// installed is the version the program says it is.
func (p releaseProvider) installed(ctx context.Context, v VendorProgram) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if v.Listed != "" {
		l, err := p.listedAs(ctx, v.Listed, false)
		return l.version, err
	}
	out, printed, err := "", "", error(nil)
	if x, ok := p.x.(interface {
		RunPrinted(ctx context.Context, name string, args ...string) (string, string, error)
	}); ok {
		// Some programs print their version on the other output.
		out, printed, err = x.RunPrinted(ctx, v.Path, v.VersionArgs...)
	} else {
		out, err = p.x.Run(ctx, v.Path, v.VersionArgs...)
	}
	if found := versionIn.FindString(out + "\n" + printed); found != "" {
		return found, nil
	}
	if err != nil {
		return "", err
	}
	return "", errors.New(v.Path + " printed no version")
}

// newestRelease is the newest version there is of a program, as its number
// and as the tag or the text it came in.
type newestRelease struct{ version, tag string }

func (p releaseProvider) client() (*http.Client, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if p.proxy != "" {
		via, err := url.Parse(p.proxy)
		if err != nil {
			return nil, err
		}
		tr.Proxy = http.ProxyURL(via)
	}
	if p.public {
		// Directly, too: a proxy named in the environment would make the
		// connection in this program's place, where nothing here could
		// judge the address.
		if p.proxy == "" {
			tr.Proxy = nil
		}
		tr.DialContext = publicDialer.DialContext
	}
	return &http.Client{Transport: tr, Timeout: releaseFetch}, nil
}

// get asks for an address and hands back the answer, which has to be good.
func (p releaseProvider) get(ctx context.Context, address string) (*http.Response, error) {
	hc, err := p.client()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "patchbreech")
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%s answered %s", address, resp.Status)
	}
	return resp, nil
}

func (p releaseProvider) text(ctx context.Context, address string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	resp, err := p.get(ctx, address)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	return string(body), err
}

func (v VendorProgram) inLine(version string) bool {
	if v.Line == "" {
		return true
	}
	return version == v.Line || strings.HasPrefix(version, v.Line+".")
}

// newest finds the newest version a program's maker has published.
func (p releaseProvider) newest(ctx context.Context, v VendorProgram) (newestRelease, error) {
	p = p.of(v)
	switch {
	case v.Repo != "" && v.Line == "" && v.Tags == "":
		// The page of the newest release leads to the one of its tag. The
		// interface for programs says the same and answers only so many
		// times an hour for one address, which a site's machines share.
		ctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		resp, err := p.get(ctx, releaseSite.Web+"/"+v.Repo+"/releases/latest")
		if err != nil {
			return newestRelease{}, err
		}
		resp.Body.Close()
		_, tag, ok := strings.Cut(resp.Request.URL.Path, "/releases/tag/")
		if version := versionIn.FindString(tag); ok && version != "" {
			return newestRelease{version, tag}, nil
		}
		return newestRelease{}, errors.New(v.Repo + " has no release whose tag is a version")
	case v.Repo != "":
		body, err := p.text(ctx, releaseSite.API+"/repos/"+v.Repo+"/releases?per_page=100")
		if err != nil {
			return newestRelease{}, err
		}
		var all []struct {
			Tag        string `json:"tag_name"`
			Draft      bool   `json:"draft"`
			Prerelease bool   `json:"prerelease"`
		}
		if err := json.Unmarshal([]byte(body), &all); err != nil {
			return newestRelease{}, err
		}
		var best newestRelease
		for _, r := range all {
			rest, ours := strings.CutPrefix(r.Tag, v.Tags)
			if version := versionIn.FindString(rest); ours && version != "" && !r.Draft && !r.Prerelease && v.inLine(version) && (best.version == "" || releaseNewer(version, best.version)) {
				best = newestRelease{version, r.Tag}
			}
		}
		if best.version == "" {
			return best, errors.New(v.Repo + " has no release with a tag like " + v.Tags + v.Line + " among its last 100")
		}
		return best, nil
	}
	body, err := p.text(ctx, v.VersionURL)
	if err != nil {
		return newestRelease{}, err
	}
	if v.Links {
		if version := matching(v.File, installersOn(v.VersionURL, body)); version != "" {
			return newestRelease{version, version}, nil
		}
		return newestRelease{}, errors.New(v.VersionURL + " no longer links to a file like " + path.Base(v.File))
	}
	var best newestRelease
	for _, version := range versionIn.FindAllString(body, -1) {
		if v.inLine(version) && (best.version == "" || v.Line != "" && releaseNewer(version, best.version)) {
			best = newestRelease{version, version}
		}
	}
	if best.version == "" {
		return best, errors.New(v.VersionURL + " names no version")
	}
	return best, nil
}

// Scan asks each program for its version and its maker for the newest.
func (p releaseProvider) Scan(ctx context.Context) ([]model.Update, error) {
	var out []model.Update
	var failed []string
	for _, v := range VendorPrograms.List() {
		if !v.here() {
			continue
		}
		have, err := p.installed(ctx, v)
		if errors.Is(err, errNotListed) {
			continue // it was uninstalled
		}
		if err != nil {
			failed = append(failed, v.Name+": "+err.Error())
			continue
		}
		new, err := p.newest(ctx, v)
		if err != nil {
			failed = append(failed, v.Name+": "+err.Error())
			continue
		}
		if releaseNewer(new.version, have) {
			u := model.Update{Provider: ReleaseKind, Name: v.Name, Current: have, Target: new.version}
			if releaseWaits.has(v.Name, new.version) {
				u.Restart = "pending"
			}
			out = append(out, u)
		}
	}
	if len(failed) > 0 {
		return out, errors.New(strings.Join(failed, "; "))
	}
	return out, nil
}

// fill puts a release into a name or an address.
func (n newestRelease) fill(s string) string {
	machine := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH]
	if machine == "" {
		machine = runtime.GOARCH
	}
	return strings.NewReplacer("{version}", n.version, "{tag}", n.tag, "{os}", runtime.GOOS, "{arch}", runtime.GOARCH, "{machine}", machine).Replace(s)
}

// address is where a file of a release is.
func (v VendorProgram) address(n newestRelease, file string) string {
	if file = n.fill(file); strings.Contains(file, "://") {
		return file
	}
	return releaseSite.Web + "/" + v.Repo + "/releases/download/" + url.PathEscape(n.tag) + "/" + file
}

// Apply installs the newest version of each program.
func (p releaseProvider) Apply(ctx context.Context, updates []model.Update) error {
	var failed []string
	for _, u := range updates {
		all := VendorPrograms.List()
		at := slices.IndexFunc(all, func(v VendorProgram) bool { return v.Name == u.Name })
		if at < 0 {
			failed = append(failed, u.Name+": the portal no longer says where it comes from")
			continue
		}
		if err := p.install(ctx, all[at]); err != nil {
			failed = append(failed, u.Name+": "+err.Error())
		}
	}
	if len(failed) > 0 {
		return errors.New(strings.Join(failed, "; "))
	}
	return nil
}

func (p releaseProvider) install(ctx context.Context, v VendorProgram) error {
	p = p.of(v)
	new, err := p.newest(ctx, v)
	if err != nil {
		return err
	}
	// Beside the program, so that putting it in place is a change of name
	// on one file system.
	var work string
	if v.Installer {
		work, err = hostos.PrivateFolder()
	} else {
		work, err = os.MkdirTemp(filepath.Dir(v.Path), ".patchbreech-")
	}
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	from := v.address(new, v.File)
	where, err := url.Parse(from)
	if err != nil {
		return err
	}
	file := filepath.Join(work, path.Base(where.Path))
	sums, err := p.fetch(ctx, from, file)
	if err != nil {
		return err
	}
	if err := p.verify(ctx, v, new, file, sums); err != nil {
		return err
	}
	if v.Installer && v.Member != "" {
		all := filepath.Join(work, "unpacked")
		if err := unpackAll(file, all); err != nil {
			return err
		}
		file = filepath.Join(all, filepath.FromSlash(new.fill(v.Member)))
	}
	if v.Installer {
		if err := os.Chmod(file, 0o700); err != nil {
			return err
		}
		own := v.InstallArgs
		if v.Listed != "" && len(own) == 0 && !strings.EqualFold(filepath.Ext(file), ".msi") {
			if own, err = quietly(file); err != nil {
				return err
			}
		}
		program, args := installerLine(file, own)
		if _, err := p.x.Run(ctx, program, args...); restartAsked(err, v.RestartCode) {
			if have, err := p.installed(ctx, v); err != nil || releaseNewer(new.version, have) {
				// What is in use is replaced at the restart. The next scan
				// after it says whether it was.
				releaseWaits.add(v.Name, new.version)
				return nil
			}
		} else if err != nil {
			return err
		}
		return p.prove(ctx, v, new)
	}
	if v.Member != "" || packed(file) {
		if file, err = takeOut(file, new.fill(v.Member), filepath.Join(work, "program")); err != nil {
			return err
		}
	}
	return p.swap(ctx, v, new, file)
}

// installerLine is how an installer is run. Windows does not start a package
// of Windows Installer as it does a program: msiexec is told to install it,
// and with nobody there to answer it when the definition says nothing else.
func installerLine(file string, args []string) (string, []string) {
	if !strings.EqualFold(filepath.Ext(file), ".msi") {
		return file, args
	}
	if len(args) == 0 {
		args = []string{"/quiet", "/norestart"}
	}
	return "msiexec.exe", append([]string{"/i", file}, args...)
}

// restartAsked reports whether an installer ended with one of the two
// statuses by which Windows Installer, and many others after it, say that
// all is installed and a restart completes it, or with its own for that.
func restartAsked(err error, own int) bool {
	code := exitCode(err)
	return err != nil && (code == 3010 || code == 1641 || own != 0 && code == own)
}

// waiting is the versions this process has installed and a restart of the
// machine completes. The restart ends the process too.
type waiting struct {
	mu sync.Mutex
	of map[string]bool
}

var releaseWaits = &waiting{of: map[string]bool{}}

func (w *waiting) add(name, version string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.of[name+"\x00"+version] = true
}

func (w *waiting) has(name, version string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.of[name+"\x00"+version]
}

func (w *waiting) any() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.of) > 0
}

// swap puts a file in the place of the program, and the program back when
// the new one does not prove itself.
func (p releaseProvider) swap(ctx context.Context, v VendorProgram, new newestRelease, file string) error {
	was, err := os.Stat(v.Path)
	if err != nil {
		return err
	}
	if err := os.Chmod(file, was.Mode().Perm()); err != nil {
		return err
	}
	if err := hostos.SameOwner(file, was); err != nil {
		return err
	}
	// The running program's file can be renamed, on Windows as well, where
	// it cannot be written to.
	old := v.Path + ".previous"
	os.Remove(old)
	if err := os.Rename(v.Path, old); err != nil {
		return err
	}
	if err := os.Rename(file, v.Path); err != nil {
		return errors.Join(err, os.Rename(old, v.Path))
	}
	err = p.prove(ctx, v, new)
	if err == nil {
		os.Remove(old) // on Windows not while it still runs; the next update does
		return nil
	}
	os.Remove(v.Path)
	if back := os.Rename(old, v.Path); back != nil {
		return fmt.Errorf("%w; and the program that was there could not be put back: %v. It is %s", err, back, old)
	}
	if v.After != "" {
		p.script(ctx, "", v.After)
	}
	return fmt.Errorf("%w; the program that was there was put back", err)
}

// prove runs what has to run after a new version is in place, and then has
// the program say its version and the proof succeed.
func (p releaseProvider) prove(ctx context.Context, v VendorProgram, new newestRelease) error {
	if v.After != "" {
		if exit, out := p.script(ctx, "", v.After); exit != 0 {
			return fmt.Errorf("what runs after the update ended with exit status %d: %s", exit, lastLine(out))
		}
	}
	have, err := p.installed(ctx, v)
	if err != nil {
		return fmt.Errorf("the new version does not say its version: %w", err)
	}
	if releaseNewer(new.version, have) {
		return fmt.Errorf("after the update it still says it is %s and not %s", have, new.version)
	}
	if v.Proof == "" {
		return nil
	}
	// A service takes a moment to answer after its restart.
	for until := time.Now().Add(releaseSettles); ; {
		exit, out := p.script(ctx, "", v.Proof)
		if exit == 0 {
			return nil
		}
		if time.Now().After(until) || ctx.Err() != nil {
			return fmt.Errorf("the proof that it works ended with exit status %d: %s", exit, lastLine(out))
		}
		select {
		case <-ctx.Done():
		case <-time.After(releasePause):
		}
	}
}

// releasePause is between two tries of a proof.
var releasePause = 3 * time.Second

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	return s[strings.LastIndex(s, "\n")+1:]
}

// fetch takes a file and works out its sums as it comes.
func (p releaseProvider) fetch(ctx context.Context, from, to string) (sums []string, err error) {
	resp, err := p.get(ctx, from)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	short, long := sha256.New(), sha512.New()
	n, err := io.Copy(io.MultiWriter(out, short, long), io.LimitReader(resp.Body, releaseMost+1))
	if err = errors.Join(err, out.Close()); err != nil {
		return nil, err
	}
	if n > releaseMost {
		return nil, errors.New(from + " is larger than any program this installs")
	}
	for _, h := range []hash.Hash{short, long} {
		sums = append(sums, hex.EncodeToString(h.Sum(nil)))
	}
	return sums, nil
}

// aSum is a published sum in a text: SHA-256 or SHA-512.
var aSum = regexp.MustCompile(`(?i)\b([0-9a-f]{128}|[0-9a-f]{64})\b`)

// sumFor finds the sum of a file in what its maker published: on the line
// that names the file, or the only one there is.
func sumFor(published, file string) (string, error) {
	all := map[string]bool{}
	for _, line := range strings.Split(published, "\n") {
		m := aSum.FindString(line)
		if m == "" {
			continue
		}
		all[strings.ToLower(m)] = true
		for _, word := range strings.FieldsFunc(line, func(c rune) bool { return strings.ContainsRune(" \t\r()=\"',:", c) }) {
			if path.Base(strings.TrimPrefix(word, "*")) == file {
				return strings.ToLower(m), nil
			}
		}
	}
	if len(all) == 1 {
		for sum := range all {
			return sum, nil
		}
	}
	return "", errors.New("the published sums have none for " + file)
}

// sumOfGitHub, in the place of a file with the published sum, stands for
// the sum GitHub took of a file when its maker put it there, for makers who
// publish none.
const sumOfGitHub = "github"

func (p releaseProvider) digest(ctx context.Context, v VendorProgram, new newestRelease, file string) (string, error) {
	body, err := p.text(ctx, releaseSite.API+"/repos/"+v.Repo+"/releases/tags/"+url.PathEscape(new.tag))
	if err != nil {
		return "", err
	}
	var r struct {
		Assets []struct{ Name, Digest string }
	}
	if err := json.Unmarshal([]byte(body), &r); err != nil {
		return "", err
	}
	for _, a := range r.Assets {
		if sum, is := strings.CutPrefix(a.Digest, "sha256:"); is && a.Name == file {
			return strings.ToLower(sum), nil
		}
	}
	return "", errors.New("GitHub keeps no sum of " + file)
}

// verify holds a file to what its maker says of it. Nothing that is not
// checked is ever installed.
func (p releaseProvider) verify(ctx context.Context, v VendorProgram, new newestRelease, file string, sums []string) error {
	if v.Sum == "" && v.Signer == "" && v.Key == "" {
		return errors.New("nothing says how to check the file, so it is not installed")
	}
	signed := file
	if v.Sum == sumOfGitHub {
		want, err := p.digest(ctx, v, new, filepath.Base(file))
		if err != nil {
			return fmt.Errorf("the published sum could not be had, so nothing was installed: %w", err)
		}
		if !slices.Contains(sums, want) {
			return errors.New("the file does not have the sum GitHub keeps of it, so nothing was installed")
		}
	} else if v.Sum != "" {
		published, err := p.text(ctx, v.address(new, v.Sum))
		if err != nil {
			return fmt.Errorf("the published sum could not be had, so nothing was installed: %w", err)
		}
		want, err := sumFor(published, filepath.Base(file))
		if err != nil {
			return err
		}
		if !slices.Contains(sums, want) {
			return errors.New("the file does not have the sum its maker published, so nothing was installed")
		}
		if signsSums(v.Sig, v.Sum) {
			signed = file + ".published"
			if err := os.WriteFile(signed, []byte(published), 0o600); err != nil {
				return err
			}
		}
	}
	if v.Key != "" {
		sig, err := p.text(ctx, v.address(new, v.Sig))
		if err != nil {
			return fmt.Errorf("the signature could not be had, so nothing was installed: %w", err)
		}
		if err := signedByKey(ctx, p.x, v.Key, []byte(sig), signed); err != nil {
			return err
		}
	}
	if v.Signer != "" {
		return signedBy(ctx, p.x, file, v.Signer)
	}
	return nil
}

// takeOut takes one file out of an archive.
func takeOut(archive, member, to string) (string, error) {
	write := func(from io.Reader) (string, error) {
		out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return "", err
		}
		n, err := io.Copy(out, io.LimitReader(from, releaseMost+1))
		if n > releaseMost {
			err = errors.New(member + " is larger than any program this installs")
		}
		return to, errors.Join(err, out.Close())
	}
	is := func(name string) bool { return path.Clean(name) == path.Clean(member) }
	if strings.HasSuffix(strings.ToLower(archive), ".zip") {
		z, err := zip.OpenReader(archive)
		if err != nil {
			return "", err
		}
		defer z.Close()
		for _, f := range z.File {
			if is(f.Name) && f.Mode().IsRegular() {
				r, err := f.Open()
				if err != nil {
					return "", err
				}
				defer r.Close()
				return write(r)
			}
		}
		return "", errors.New("the archive has no file " + member)
	}
	in, err := os.Open(archive)
	if err != nil {
		return "", err
	}
	defer in.Close()
	plain, err := unpacker(archive, in)
	if err != nil {
		return "", err
	}
	if member == "" {
		return write(plain)
	}
	for t := tar.NewReader(plain); ; {
		h, err := t.Next()
		if err == io.EOF {
			return "", errors.New("the archive has no file " + member)
		}
		if err != nil {
			return "", err
		}
		if h.Typeflag == tar.TypeReg && is(h.Name) {
			return write(t)
		}
	}
}

// Check is what is wrong with a definition, in words for whoever typed it.
func (v VendorProgram) Check() error {
	web := func(what, address string) error {
		if u, err := url.Parse(address); err != nil || u.Scheme != "https" || u.Host == "" {
			return errors.New("The address of " + what + " has to begin with https://.")
		}
		return nil
	}
	for _, s := range append([]string{v.Name, v.Path, v.Repo, v.VersionURL, v.Tags, v.Line, v.File, v.Sum, v.Signer, v.Sig, v.Member, v.Listed}, append(slices.Clone(v.VersionArgs), v.InstallArgs...)...) {
		if len(s) > 500 || strings.ContainsAny(s, "\r\n\x00") {
			return errors.New("One of the lines is too long, or is more than one line.")
		}
	}
	switch {
	case v.Listed == "" && (!releaseName.MatchString(v.Name) || len(v.Name) > 80):
		return errors.New("Give the program a name of letters, digits, blanks, dots, dashes and plus signs.")
	case v.Listed != "" && (v.Path != "" || !v.Installer):
		return errors.New("A program that Windows lists is updated by an installer, and has no path of its own here.")
	case v.Links && (v.VersionURL == "" || !strings.Contains(v.File, "{version}")):
		return errors.New("A page with links goes with the address of a file that has {version} in it.")
	case v.Listed == "" && !path.IsAbs(v.Path) && !windowsPath.MatchString(v.Path):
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
	case v.Signer != "" && v.Listed == "" && !windowsPath.MatchString(v.Path):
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

var (
	repoName    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+$`)
	releaseName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._+-]*$`)
	lineNumbers = regexp.MustCompile(`^\d+(\.\d+)*$`)
	windowsPath = regexp.MustCompile(`^[A-Za-z]:\\`)
)
