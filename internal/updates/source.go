// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"html"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
)

// A program that Windows lists among the installed ones and that no package
// manager knows can be followed by its maker's page: somebody gives the
// address, and what a definition needs is worked out from the page and from
// the program that is installed.

// entry is a program as Windows lists it among the installed ones.
type entry struct {
	version string
	msi     bool   // it was installed by Windows Installer
	signer  string // who signed the installed program, if anybody did
}

// listedScript reads one program from the list, and who signed the file it
// shows its icon from, or a program in its folder.
const listedScript = `param([string]$Name, [string]$Signed)
$ErrorActionPreference = 'SilentlyContinue'
foreach ($key in 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\*', 'HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\*') {
  foreach ($p in Get-ItemProperty $key) {
    if (("$($p.DisplayName)" -replace "[` + "`t`r`n" + `]", ' ').Trim() -ne $Name) { continue }
    "version $($p.DisplayVersion)"
    if ($p.WindowsInstaller -eq 1) { 'msi' }
    if ($Signed) {
      $files = @("$($p.DisplayIcon)" -replace ',-?\d+$', '' -replace '"', '')
      if ($p.InstallLocation) { $files += Get-ChildItem -LiteralPath "$($p.InstallLocation)".Trim('"') -Filter *.exe | Sort-Object Length -Descending | Select-Object -First 5 -ExpandProperty FullName }
      foreach ($f in $files) {
        if ($f -notmatch '\.(exe|dll)$' -or -not (Test-Path -LiteralPath $f)) { continue }
        $s = Get-AuthenticodeSignature -LiteralPath $f
        if ($s.Status -eq 'Valid') { "signer $($s.SignerCertificate.GetNameInfo('SimpleName', $false))"; break }
      }
    }
    exit 0
  }
}
exit 3
`

// errNotListed is a program that was uninstalled.
var errNotListed = errors.New("Windows does not list this program among the installed ones")

// listedAs asks Windows about one program, by the name it lists it under.
func (p releaseProvider) listedAs(ctx context.Context, name string, signed bool) (entry, error) {
	args := []string{"-Name", name}
	if signed {
		args = append(args, "-Signed", "yes")
	}
	out, err := hostos.Powershell(ctx, p.x, listedScript, args...)
	if err != nil {
		if exitCode(err) == 3 {
			return entry{}, errNotListed
		}
		return entry{}, err
	}
	return readListed(out)
}

func readListed(out string) (entry, error) {
	var l entry
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		word, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		switch word {
		case "version":
			l.version = versionIn.FindString(rest)
		case "msi":
			l.msi = true
		case "signer":
			l.signer = strings.TrimSpace(rest)
		}
	}
	if l.version == "" {
		return l, errors.New("Windows does not say which version is installed")
	}
	return l, nil
}

// aLink is what a page links to that is an installer for Windows.
var aLink = regexp.MustCompile(`(?i)href\s*=\s*(?:"([^"<>]+)"|'([^'<>]+)')`)

// installersOn is the installers a page links to, as whole addresses. Only
// what comes over a protected connection counts.
func installersOn(page, body string) []string {
	base, err := url.Parse(page)
	if err != nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, m := range aLink.FindAllStringSubmatch(body, -1) {
		to, err := base.Parse(strings.TrimSpace(html.UnescapeString(m[1] + m[2])))
		if err != nil || to.Scheme != "https" || to.Host == "" || to.User != nil {
			continue
		}
		to.Fragment = ""
		if ext := strings.ToLower(path.Ext(to.Path)); ext != ".exe" && ext != ".msi" {
			continue
		}
		if s := to.String(); !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

var (
	otherSystem = regexp.MustCompile(`(?i)linux|darwin|mac-?os|osx|\bmac\b|android|portable|symbols|debug|source`)
	bits64      = regexp.MustCompile(`(?i)x86[_-]64|x64|amd64|win64|64[-_]?bit`)
	bits32      = regexp.MustCompile(`(?i)x86|win32|ia32|i[36]86|32[-_]?bit`)
	bitsARM     = regexp.MustCompile(`(?i)arm64|aarch64|armv?\d|\barm\b`)
	setupWord   = regexp.MustCompile(`(?i)setup|install`)
)

// suits rates an installer's name for this computer and for the way the
// program was installed: the more the better, and less than nothing for one
// that is for another kind of computer.
func suits(name, arch string, msi bool) int {
	name = path.Base(name)
	is64 := bits64.MatchString(name)
	is32 := !is64 && bits32.MatchString(name)
	isARM := bitsARM.MatchString(name)
	if otherSystem.MatchString(name) || isARM && arch != "arm64" {
		return -1
	}
	n := 0
	switch {
	case arch == "arm64" && isARM, arch == "amd64" && is64:
		n += 8
	case is32:
		n -= 1 // it runs, and is the last choice
	}
	if strings.EqualFold(path.Ext(name), ".msi") == msi {
		n += 4
	}
	if setupWord.MatchString(name) {
		n += 2
	}
	return max(n, 0)
}

// patterned is an address or a name with its version taken out, and that
// version: the one its last part names, or else the last there is in it.
func patterned(address string) (pattern, version string) {
	all := versionIn.FindAllString(path.Base(address), -1)
	if len(all) == 0 {
		if all = versionIn.FindAllString(address, -1); len(all) == 0 {
			return "", ""
		}
	}
	for _, v := range all {
		if version == "" || len(v) > len(version) {
			version = v
		}
	}
	return strings.ReplaceAll(address, version, "{version}"), version
}

// matching is the newest version among the links that look like a pattern.
func matching(pattern string, links []string) string {
	parts := strings.Split(pattern, "{version}")
	for i := range parts {
		parts[i] = regexp.QuoteMeta(parts[i])
	}
	is, err := regexp.Compile("^" + strings.Join(parts, `(\d+(?:\.\d+)+)`) + "$")
	if err != nil {
		return ""
	}
	best := ""
next:
	for _, l := range links {
		m := is.FindStringSubmatch(l)
		if len(m) < 2 {
			continue
		}
		for _, v := range m[1:] {
			if v != m[1] {
				continue next
			}
		}
		if best == "" || releaseNewer(m[1], best) {
			best = m[1]
		}
	}
	return best
}

// choose finds, among installers, the one for this computer with the newest
// version, as a pattern that finds the next one too.
func choose(files []string, arch string, msi bool) (pattern, version string) {
	most := -1
	for _, f := range files {
		p, v := patterned(f)
		if p == "" {
			continue
		}
		n := suits(f, arch, msi)
		if n < 0 {
			continue
		}
		if version == "" || n > most || n == most && releaseNewer(v, version) {
			pattern, version, most = p, v, n
		}
	}
	return pattern, version
}

// Newer says whether one version is newer than another, by their numbers.
func Newer(a, b string) bool { return releaseNewer(a, b) }

// Source is what was found of a program on its maker's page.
type Source struct {
	Program   VendorProgram
	Version   string // the newest there
	Installed string
	Signer    string // who the download has to be signed by, if that is how it is checked
}

// FindSource works out how a program that Windows lists is kept up to date
// from its maker's page: which file there is its installer for this computer,
// what the newest version is, and by whom the file has to be signed.
func FindSource(ctx context.Context, x hostos.Executor, name, address string) (Source, error) {
	return releaseProvider{x: x, public: true}.find(ctx, name, address, runtime.GOARCH)
}

func (p releaseProvider) find(ctx context.Context, name, address, arch string) (Source, error) {
	var none Source
	page, err := url.Parse(strings.TrimSpace(address))
	if err != nil || page.Scheme != "https" || page.Host == "" || page.User != nil {
		return none, errors.New("The address has to begin with https://.")
	}
	have, err := p.listedAs(ctx, name, true)
	if err != nil {
		return none, err
	}
	v := VendorProgram{ID: "own", Name: name, Listed: name, Installer: true, Signer: have.signer, Public: p.public}
	found := newestRelease{}
	if repo := strings.Split(strings.Trim(page.Path, "/"), "/"); strings.EqualFold(strings.TrimPrefix(page.Host, "www."), "github.com") && len(repo) >= 2 {
		v.Repo, v.Sum = repo[0]+"/"+strings.TrimSuffix(repo[1], ".git"), sumOfGitHub
		if !repoName.MatchString(v.Repo) {
			return none, errors.New("That is not the address of a project on GitHub.")
		}
		if found, v.File, err = p.assetOf(ctx, v.Repo, arch, have.msi); err != nil {
			return none, err
		}
	} else {
		v.VersionURL, v.Links = page.String(), true
		body, err := p.text(ctx, v.VersionURL)
		if err != nil {
			return none, errors.New("The page could not be read: " + err.Error())
		}
		links := installersOn(v.VersionURL, body)
		if v.File, found.version = choose(links, arch, have.msi); v.File == "" {
			return none, errors.New("The page links to no installer for Windows that has its version in its name. Give the page where the publisher offers the download itself.")
		}
		found.tag = found.version
	}
	if v.Signer == "" {
		// Nothing says who the installed program is from. Who signed the
		// download is told to the person, who decides.
		signer, err := p.signerOf(ctx, v, found)
		if err != nil {
			return none, err
		}
		if signer == "" && v.Sum == "" {
			return none, errors.New("Neither the installed program nor the download is signed by its publisher, so a download could not be checked and is not installed.")
		}
		v.Signer = signer
	}
	return Source{Program: v, Version: found.version, Installed: have.version, Signer: v.Signer}, v.Check()
}

// signerOf fetches a release's installer and says who signed it, or nothing.
func (p releaseProvider) signerOf(ctx context.Context, v VendorProgram, found newestRelease) (string, error) {
	work, err := hostos.PrivateFolder()
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	from := v.address(found, v.File)
	where, err := url.Parse(from)
	if err != nil {
		return "", err
	}
	file := filepath.Join(work, path.Base(where.Path))
	if _, err := p.fetch(ctx, from, file); err != nil {
		return "", errors.New("The download could not be fetched: " + err.Error())
	}
	out, err := hostos.Powershell(ctx, p.x, signerScript, "-Path", file)
	if err != nil {
		return "", err
	}
	state, name, _ := strings.Cut(strings.TrimSpace(strings.ReplaceAll(out, "\r", "")), "\n")
	switch strings.TrimSpace(state) {
	case "Valid":
		return strings.TrimSpace(name), nil
	case "NotSigned":
		return "", nil
	}
	return "", errors.New("Windows does not find the download's signature good (" + strings.TrimSpace(state) + ").")
}

// assetOf finds the installer among the files of a project's newest release.
func (p releaseProvider) assetOf(ctx context.Context, repo, arch string, msi bool) (newestRelease, string, error) {
	body, err := p.text(ctx, releaseSite.API+"/repos/"+repo+"/releases/latest")
	if err != nil {
		return newestRelease{}, "", errors.New("GitHub gave no newest release of " + repo + ": " + err.Error())
	}
	var r struct {
		Tag    string `json:"tag_name"`
		Assets []struct {
			Name string `json:"name"`
		} `json:"assets"`
	}
	if err := json.Unmarshal([]byte(body), &r); err != nil {
		return newestRelease{}, "", err
	}
	found := newestRelease{versionIn.FindString(r.Tag), r.Tag}
	if found.version == "" {
		return newestRelease{}, "", errors.New("The newest release of " + repo + " has no version in its tag.")
	}
	best, most := "", -1
	for _, a := range r.Assets {
		if ext := strings.ToLower(path.Ext(a.Name)); ext != ".exe" && ext != ".msi" {
			continue
		}
		if n := suits(a.Name, arch, msi); n > most || n == most && n >= 0 && len(a.Name) < len(best) {
			best, most = a.Name, n
		}
	}
	if best == "" {
		return newestRelease{}, "", errors.New("The newest release of " + repo + " has no installer for Windows.")
	}
	return found, strings.ReplaceAll(best, found.version, "{version}"), nil
}

// quietly is how an installer is told to ask nothing and not to restart the
// computer, by what made it: the switches are those of its maker's manual.
func quietly(file string) ([]string, error) {
	kinds := []struct {
		mark string
		args []string
	}{
		{"JR.Inno.Setup", []string{"/SP-", "/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART", "/RESTARTEXITCODE=3010"}},
		{"Nullsoft.NSIS.exehead", []string{"/S"}},
		{".wixburn", []string{"/quiet", "/norestart"}},
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	const piece, overlap = 1 << 20, 64
	b := make([]byte, piece+overlap)
	kept := 0
	for {
		n, err := io.ReadFull(f, b[kept:])
		all := b[:kept+n]
		for _, k := range kinds {
			if bytes.Contains(all, []byte(k.mark)) {
				return k.args, nil
			}
		}
		if err != nil {
			break
		}
		kept = copy(b, all[len(all)-overlap:])
	}
	return nil, errors.New("the installer is of a kind that patchbreech cannot run without somebody at the screen, so nothing was installed")
}
