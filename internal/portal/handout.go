// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/signed"
	"github.com/SkYn3t-Lab/patchbreech/internal/updates"
	"github.com/SkYn3t-Lab/patchbreech/internal/version"
)

// The portal hands out its own program.
//
// A machine that is to get an agent needs the program first, and until now
// somebody had to carry it there. A portal started with a folder of the
// program built for each system (--programs) hands them out, with a sum to
// check each against, and serves a script that does the whole of it on the
// machine: finds which system and processor it is on, fetches that
// program from this portal, checks it, and runs "patchbreech install
// agent" against this portal. One line then installs an agent:
//
//	curl -fsS https://portal.example/install.sh | sudo sh -s -- --enroll-file /path/to/token
//
// These are served to anybody who can reach the portal, signed in or not:
// a machine that has no agent has nobody to sign in. What is served is the
// program, which is no secret; no token is in any of it.

// programName is what a program in the folder is called: the system and
// the processor it was built for, as Go names them.
var programName = regexp.MustCompile(`^patchbreech-(linux|freebsd|windows|darwin|openbsd|netbsd|dragonfly|illumos|solaris)-(amd64|arm64|arm|386|riscv64)(\.exe)?$`)

// hostName is a name, or an address, with or without a port.
var hostName = regexp.MustCompile(`^[A-Za-z0-9.\-]+(:[0-9]+)?$|^\[[0-9A-Fa-f:]+\](:[0-9]+)?$`)

// handout is the programs a portal hands out, by name.
type handout struct {
	dir   string
	names []string
	// version is what the programs say they are, asked of the one that runs
	// on the portal's own machine; the portal's own when there is none.
	version string
	sums    map[string]string
	// signed is the list the makers signed, as it lay in the folder. The
	// portal passes it on; it is the agents who hold it to the keys.
	signed []byte
}

// loadHandout reads a folder of programs and works out the sum of each. A
// file that is not named as a program is passed over.
func loadHandout(dir string) (*handout, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	h := &handout{dir: dir, sums: map[string]string{}}
	for _, e := range entries {
		if e.IsDir() || !programName.MatchString(e.Name()) {
			continue
		}
		f, err := os.Open(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		sum := sha256.New()
		_, err = io.Copy(sum, f)
		f.Close()
		if err != nil {
			return nil, err
		}
		h.names = append(h.names, e.Name())
		h.sums[e.Name()] = hex.EncodeToString(sum.Sum(nil))
	}
	sort.Strings(h.names)
	if len(h.names) == 0 {
		return nil, fmt.Errorf("the folder %s holds no program named patchbreech-<system>-<processor>", dir)
	}
	if h.signed, err = os.ReadFile(filepath.Join(dir, signed.File)); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	h.version = version.Version
	own := filepath.Join(dir, "patchbreech-"+runtime.GOOS+"-"+runtime.GOARCH)
	if out, err := exec.Command(own, "version").Output(); err == nil {
		if m := aVersion.FindString(string(out)); m != "" {
			h.version = m
		}
	}
	return h, nil
}

// aVersion finds a version in what a program says of itself.
var aVersion = regexp.MustCompile(`\d+(\.\d+){1,3}`)

// sumsText is the sums as the sha256sum program writes and reads them.
func (h *handout) sumsText() string {
	var b strings.Builder
	for _, name := range h.names {
		fmt.Fprintf(&b, "%s  %s\n", h.sums[name], name)
	}
	return b.String()
}

// address is how the portal is reached by whoever asked: the scheme it is
// served under and the name it was asked by.
func (p *Portal) address(r *http.Request) string {
	scheme := "http"
	if p.secure {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// installScript is the script for everything but Windows. Nothing of the
// request but the portal's own address goes into it, and that is written
// as a word of the shell.
func installScript(portal string) string {
	return `#!/bin/sh
# Installs the patchbreech agent on this machine from ` + portal + `
#
#   curl -fsS ` + portal + `/install.sh | sudo sh -s -- --enroll-file /path/to/token
#
# What follows "--" is what the agent is started with, as after
# "patchbreech install agent". The token is given in a file: this script is
# read from standard input when it is piped, so the token cannot be.
# PATCHBREECH_CA names a certificate authority to trust for the portal.
set -eu
PORTAL=` + hostos.ShellWord(portal) + `
fail() { echo "patchbreech: $*" >&2; exit 1; }
[ "$(id -u)" = 0 ] || fail "run this as root: it installs a service"
os=$(uname -s | tr '[:upper:]' '[:lower:]')
arch=$(uname -m)
case $os in
linux | freebsd | darwin | openbsd | netbsd | dragonfly) ;;
sunos)
	# illumos and Solaris both call themselves SunOS, and the machine an i86pc.
	os=solaris
	[ "$(uname -o 2>/dev/null)" != illumos ] || os=illumos
	arch=$(isainfo -n)
	;;
*) fail "there is no install script for $os; see docs/INSTALL.md" ;;
esac
case $arch in
x86_64 | amd64) arch=amd64 ;;
aarch64 | arm64) arch=arm64 ;;
armv6l | armv7l) arch=arm ;;
i386 | i486 | i586 | i686) arch=386 ;;
riscv64) arch=riscv64 ;;
*) fail "this processor ($arch) is not one the portal has a program for" ;;
esac
name=patchbreech-$os-$arch
dir=$(mktemp -d "${TMPDIR:-/tmp}/patchbreech.XXXXXXXX")
trap 'rm -rf "$dir"' EXIT
CA=${PATCHBREECH_CA:-}
get() {
	if command -v curl >/dev/null 2>&1; then
		curl -fsS ${CA:+--cacert "$CA"} -o "$2" "$1"
	elif command -v wget >/dev/null 2>&1; then
		wget -q ${CA:+--ca-certificate="$CA"} -O "$2" "$1"
	elif command -v fetch >/dev/null 2>&1; then
		fetch -q ${CA:+--ca-cert="$CA"} -o "$2" "$1"
	elif [ "$os" = openbsd ]; then
		ftp -V ${CA:+-S cafile="$CA"} -o "$2" "$1"
	elif [ "$os" = netbsd ] && [ -z "$CA" ]; then
		ftp -V -o "$2" "$1"
	elif [ "$os" = netbsd ]; then
		fail "NetBSD's ftp cannot be told which certificate authority to trust: install curl (pkgin install curl) and run this again"
	else
		fail "this machine has none of curl, wget and fetch to download with"
	fi
}
get "$PORTAL/download/$name" "$dir/patchbreech" || fail "the portal has no program for this machine ($name)"
get "$PORTAL/download/sha256sums" "$dir/sums" || fail "the sums could not be fetched"
want=$(grep "  $name\$" "$dir/sums" | cut -d' ' -f1)
if command -v sha256sum >/dev/null 2>&1; then
	have=$(sha256sum "$dir/patchbreech" | cut -d' ' -f1)
elif command -v sha256 >/dev/null 2>&1; then
	have=$(sha256 -q "$dir/patchbreech")
elif command -v shasum >/dev/null 2>&1; then
	have=$(shasum -a 256 "$dir/patchbreech" | cut -d' ' -f1)
else
	have=$(openssl dgst -sha256 "$dir/patchbreech" | sed 's/.* //')
fi
[ -n "$want" ] && [ "$want" = "$have" ] || fail "what was downloaded is not what the portal says it hands out; nothing was installed"
chmod 755 "$dir/patchbreech"
"$dir/patchbreech" install agent --portal "$PORTAL" ${CA:+--ca "$CA"} "$@"
`
}

// installPowerShell is the script for Windows.
func installPowerShell(portal string) string {
	quoted := "'" + strings.ReplaceAll(portal, "'", "''") + "'"
	return `# Installs the patchbreech agent on this machine from ` + portal + `
#
# In PowerShell opened as administrator:
#   Invoke-WebRequest -UseBasicParsing ` + portal + `/install.ps1 -OutFile install.ps1
#   powershell -ExecutionPolicy Bypass -File .\install.ps1 --enroll-file C:\path\token.txt
#
# The script is saved to a file and the file is run. Running what was
# downloaded without saving it is what an attack does, and antivirus
# products refuse it.
#
# What follows is what the agent is started with, as after
# "patchbreech install agent". The token is given in a file.
$ErrorActionPreference = 'Stop'
$portal = ` + quoted + `
$name = 'patchbreech-windows-amd64.exe'
if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { $name = 'patchbreech-windows-arm64.exe' }
$dir = Join-Path $env:TEMP ('patchbreech-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $dir | Out-Null
try {
    $exe = Join-Path $dir 'patchbreech.exe'
    Invoke-WebRequest -UseBasicParsing -Uri "$portal/download/$name" -OutFile $exe
    $sums = (Invoke-WebRequest -UseBasicParsing -Uri "$portal/download/sha256sums").Content -split "` + "`n" + `"
    $want = ($sums | Where-Object { $_ -match ('  ' + [regex]::Escape($name) + '\s*$') }) -replace '\s.*$', ''
    $have = (Get-FileHash -Algorithm SHA256 $exe).Hash.ToLower()
    if (-not $want -or $want -ne $have) { throw 'What was downloaded is not what the portal says it hands out; nothing was installed.' }
    & $exe install agent --portal $portal @args
    if ($LASTEXITCODE -ne 0) { throw "patchbreech install ended with $LASTEXITCODE" }
} finally {
    Remove-Item -Recurse -Force $dir -ErrorAction SilentlyContinue
}
`
}

// webHandout serves the programs, their sums and the two scripts.
func (p *Portal) webHandout(mux *http.ServeMux) {
	none := func(w http.ResponseWriter) {
		http.Error(w, "This portal hands out no programs: it was started without --programs.", http.StatusNotFound)
	}
	mux.HandleFunc("GET /download/{name}", func(w http.ResponseWriter, r *http.Request) {
		h := p.programs
		if h == nil {
			none(w)
			return
		}
		name := r.PathValue("name")
		if name == signed.File && h.signed != nil {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Write(h.signed)
			return
		}
		if name == "sha256sums" {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set(updates.SelfVersionHeader, h.version)
			io.WriteString(w, h.sumsText())
			return
		}
		// Only a name the folder was found to hold is ever opened.
		if _, ok := h.sums[name]; !ok {
			http.Error(w, "The portal has no program of that name. It has: "+strings.Join(h.names, ", ")+".", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
		http.ServeFile(w, r, filepath.Join(h.dir, name))
	})
	script := func(make func(string) string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if p.programs == nil {
				none(w)
				return
			}
			// The name the portal was asked by is written into the
			// script, so one that is not plainly a name and a port is
			// refused rather than written.
			if !hostName.MatchString(r.Host) {
				http.Error(w, "The portal was asked by a name it will not write into a script.", http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			io.WriteString(w, make(p.address(r)))
		}
	}
	mux.HandleFunc("GET /install.sh", script(installScript))
	mux.HandleFunc("GET /install.ps1", script(installPowerShell))
}
