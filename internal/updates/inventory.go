// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"net"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/hostos"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

// Inventory: what a machine is, and what is installed on it.
//
// With each scan an agent also reports the machine as an asset (who made
// it, its model and serial number, processor, memory, disks, network
// addresses, system and firmware) and every package installed on it with
// its version. It reads these the same way on the machine it runs on and on
// a device it reaches over SSH: one script that prints a line for each
// fact. Nothing here changes anything, and none of it is a setting or a
// secret: names, versions, sizes and addresses.

// KindFile is the kind of a thing that stands where programs are put by
// hand, in /usr/local/bin, /usr/local/sbin or /opt, and belongs to no
// package of the machine: its name is its path and its version the day it
// was last changed, as "changed 2026-03-02". No package manager knows of
// it, so nothing can say whether it is up to date. Of one folder the
// first 300 entries are looked at, and a line says so when there are more.
const KindFile = "file"

// KindApp is an application of macOS: a bundle in /Applications that did not
// come through Homebrew, whose casks leave a link to theirs in the Caskroom.
const KindApp = "macos-app"

// inventoryScript prints one fact to a line, as a key, a tab and a value,
// and one line for each installed package, as "pkg", its kind, its name and
// its version. It is plain sh and runs under busybox as well.
const inventoryScript = `p() { printf '%s\t%s\n' "$1" "$2"; }
r() { [ -r "$1" ] && head -c 200 "$1" 2>/dev/null | tr -d '\n'; }
d=/sys/class/dmi/id
split_name() { awk -v k="$1" '{ if (match($1, /-[0-9][^-]*/)) { n = substr($1, 1, RSTART - 1); v = substr($1, RSTART + 1, RLENGTH - 1); f = substr($1, RSTART + RLENGTH + 1); if (f != "") n = n "--" f; print "pkg\t" k "\t" n "\t" v } }'; }
last_name() { awk -v k="$1" '{ if (match($1, /-[^-]*$/)) print "pkg\t" k "\t" substr($1, 1, RSTART - 1) "\t" substr($1, RSTART + 1) }'; }
if [ "$(uname -s)" = FreeBSD ] || [ "$(uname -s)" = DragonFly ]; then
  p maker "$(kenv -q smbios.system.maker 2>/dev/null)"
  p model "$(kenv -q smbios.system.product 2>/dev/null)"
  p serial "$(kenv -q smbios.system.serial 2>/dev/null)"
  p firmware "$(kenv -q smbios.bios.version 2>/dev/null) $(kenv -q smbios.bios.reldate 2>/dev/null)"
  if [ "$(uname -s)" = DragonFly ]; then
    p system "DragonFly BSD $(uname -r)"
    p systemid dragonfly
    p version "$(uname -r | cut -d- -f1)"
  else
    p system "FreeBSD $(freebsd-version 2>/dev/null)"
    p systemid freebsd
    p version "$(freebsd-version 2>/dev/null | cut -d- -f1)"
  fi
  p cpu "$(sysctl -n hw.model 2>/dev/null)"
  p cores "$(sysctl -n hw.ncpu 2>/dev/null)"
  p membytes "$(sysctl -n hw.physmem 2>/dev/null)"
  p booted "$(sysctl -n kern.boottime 2>/dev/null | sed -n 's/.* sec = \([0-9]*\).*/\1/p')"
  for n in $(sysctl -n kern.disks 2>/dev/null); do
    case $n in cd*) continue ;; esac
    p diskbytes "$n $(diskinfo "$n" 2>/dev/null | awk '{print $3}')"
  done
  p virtual "$(sysctl -n kern.vm_guest 2>/dev/null)"
elif [ "$(uname -s)" = OpenBSD ]; then
  p maker "$(sysctl -n hw.vendor 2>/dev/null)"
  p model "$(sysctl -n hw.product 2>/dev/null)"
  p serial "$(sysctl -n hw.serialno 2>/dev/null)"
  p system "OpenBSD $(uname -r)"
  p systemid openbsd
  p version "$(uname -r)"
  p cpu "$(sysctl -n hw.model 2>/dev/null)"
  p cores "$(sysctl -n hw.ncpu 2>/dev/null)"
  p membytes "$(sysctl -n hw.physmem 2>/dev/null)"
  p booted "$(sysctl -n kern.boottime 2>/dev/null)"
elif [ "$(uname -s)" = NetBSD ]; then
  p system "NetBSD $(uname -r)"
  p systemid netbsd
  p version "$(uname -r)"
  p cpu "$(sysctl -n hw.model 2>/dev/null)"
  p cores "$(sysctl -n hw.ncpu 2>/dev/null)"
  p membytes "$(sysctl -n hw.physmem64 2>/dev/null)"
elif [ "$(uname -s)" = SunOS ]; then
  rel=$(sed -n '1s/^ *//p' /etc/release 2>/dev/null)
  p system "$rel"
  case $rel in
    *OmniOS*) p systemid omnios; p version "$(echo "$rel" | sed -n 's/.* r\([0-9]*\).*/\1/p')" ;;
    *OpenIndiana*) p systemid openindiana; p version "$(echo "$rel" | sed -n 's/.*Hipster \([0-9.]*\).*/\1/p')" ;;
    *Solaris*) p systemid solaris; p version "$(uname -v)" ;;
    *) p systemid illumos ;;
  esac
  p cores "$(psrinfo 2>/dev/null | wc -l)"
  m=$(prtconf 2>/dev/null | sed -n 's/^Memory size: \([0-9]*\) Megabytes.*/\1/p')
  [ -n "$m" ] && p memkb "$((m * 1024))"
  p booted "$(kstat -p unix:0:system_misc:boot_time 2>/dev/null | awk '{print $2}')"
elif [ "$(uname -s)" = Darwin ]; then
  p maker Apple
  p model "$(sysctl -n hw.model 2>/dev/null)"
  p serial "$(ioreg -rd1 -c IOPlatformExpertDevice 2>/dev/null | sed -n 's/.*"IOPlatformSerialNumber" = "\(.*\)".*/\1/p')"
  p firmware "$(system_profiler SPHardwareDataType 2>/dev/null | sed -n -e 's/^ *System Firmware Version: *//p' -e 's/^ *Boot ROM Version: *//p' | head -1)"
  p system "$(sw_vers -productName 2>/dev/null) $(sw_vers -productVersion 2>/dev/null)"
  p systemid macos
  p version "$(sw_vers -productVersion 2>/dev/null)"
  p cpu "$(sysctl -n machdep.cpu.brand_string 2>/dev/null)"
  p cores "$(sysctl -n hw.ncpu 2>/dev/null)"
  p membytes "$(sysctl -n hw.memsize 2>/dev/null)"
  p booted "$(sysctl -n kern.boottime 2>/dev/null | sed -n 's/.* sec = \([0-9]*\).*/\1/p')"
  for n in $(diskutil list physical 2>/dev/null | sed -n 's|^/dev/\(disk[0-9]*\) .*|\1|p'); do
    p diskbytes "$n $(diskutil info "$n" 2>/dev/null | sed -n 's/.*Disk Size:.*(\([0-9]*\) Bytes).*/\1/p')"
  done
  [ "$(sysctl -n kern.hv_vmm_present 2>/dev/null)" = 1 ] && p virtual "virtual machine"
else
  p maker "$(r $d/sys_vendor)"
  p model "$(r $d/product_name)"
  p serial "$(r $d/product_serial)"
  p firmware "$(r $d/bios_version) $(r $d/bios_date)"
  if [ -r /etc/os-release ]; then
    . /etc/os-release
    p system "${PRETTY_NAME:-${NAME:-}}"
    p systemid "${ID:-}"
    p version "${VERSION_ID:-}"
  fi
  p cpu "$(sed -n 's/^model name[^:]*: *//p; s/^cpu model[^:]*: *//p; s/^system type[^:]*: *//p' /proc/cpuinfo 2>/dev/null | head -1)"
  p cores "$(grep -c '^processor' /proc/cpuinfo 2>/dev/null)"
  p memkb "$(sed -n 's/^MemTotal: *\([0-9]*\).*/\1/p' /proc/meminfo 2>/dev/null)"
  p booted "$(sed -n 's/^btime //p' /proc/stat 2>/dev/null)"
  for b in /sys/block/*; do
    n=${b##*/}
    case $n in loop*|ram*|zram*|dm-*|sr*|md*|nbd*|mtdblock*|fd*) continue ;; esac
    [ -r "$b/size" ] && p disksectors "$n $(cat "$b/size")"
  done
  p virtual "$(systemd-detect-virt 2>/dev/null)"
  for i in /sys/class/net/*; do
    n=${i##*/}
    [ "$n" = lo ] && continue
    p net "$n $(cat "$i/address" 2>/dev/null) $(ip -o addr show dev "$n" 2>/dev/null | awk '{print $4}' | tr '\n' ' ')"
  done
fi
# The appliances and XCP-ng name themselves over what is underneath. These
# lines come after the general ones, and the last of a name counts.
if command -v opnsense-version >/dev/null 2>&1; then
  p system "OPNsense $(opnsense-version -v)"; p systemid opnsense; p version "$(opnsense-version -v)"
elif command -v pfSense-upgrade >/dev/null 2>&1; then
  p system "pfSense $(cat /etc/version)"; p systemid pfsense; p version "$(cat /etc/version)"
elif command -v midclt >/dev/null 2>&1; then
  v=$(midclt call system.version 2>/dev/null)
  p system "$v"; p systemid truenas; p version "$(echo "$v" | sed 's/^[^0-9]*//')"
elif [ -r /etc/xensource-inventory ]; then
  v=$(sed -n "s/^PRODUCT_VERSION='\(.*\)'/\1/p" /etc/xensource-inventory)
  b=$(sed -n "s/^PRODUCT_BRAND='\(.*\)'/\1/p" /etc/xensource-inventory)
  [ "$b" = XCP-ng ] && { p system "XCP-ng $v"; p systemid xcp-ng; p version "$v"; }
fi
p kernel "$(uname -sr)"
command -v dpkg-query >/dev/null 2>&1 && dpkg-query -W -f='${db:Status-Abbrev}\tpkg\tapt\t${Package}\t${Version}\t${source:Package}\n' 2>/dev/null | sed -n 's/^ii[^\t]*\t//p'
command -v rpm >/dev/null 2>&1 && rpm -qa --qf 'pkg\trpm\t%{NAME}\t%|EPOCH?{%{EPOCH}:}:{}|%{VERSION}-%{RELEASE}\n' 2>/dev/null
command -v apk >/dev/null 2>&1 && apk info -v 2>/dev/null | sed -n 's/^\(.*\)-\([0-9][^-]*\(-r[0-9]*\)\{0,1\}\)$/pkg\tapk\t\1\t\2/p'
command -v pacman >/dev/null 2>&1 && pacman -Q 2>/dev/null | awk '{print "pkg\tpacman\t" $1 "\t" $2}'
command -v opkg >/dev/null 2>&1 && opkg list-installed 2>/dev/null | awk -F' - ' '{print "pkg\topkg\t" $1 "\t" $2}'
case $(uname -s) in FreeBSD|DragonFly) pkg query 'pkg\tpkg\t%n\t%v' 2>/dev/null ;; esac
# IPS prints "name (publisher) version flags", the publisher only when it is
# not the first.
[ "$(uname -s)" = SunOS ] && pkg list -H 2>/dev/null | awk '{v=$2; if (v ~ /^\(/) v=$3; print "pkg\tips\t" $1 "\t" v}'
# The packages of the running NixOS and Guix System. A store path is
# /nix/store/<hash>-<name>-<version>.
[ -e /etc/NIXOS ] && nix-store -q --references /run/current-system/sw 2>/dev/null | sed -n 's|^/nix/store/[^-]*-\(.*\)-\([0-9][^-]*\(-[^0-9][^-]*\)*\)$|pkg\tnixos\t\1\t\2|p' | tr '\\' '/'
grep -q '^ID="\{0,1\}guix' /etc/os-release 2>/dev/null && guix package -p /run/current-system/profile -I 2>/dev/null | awk -F'\t' '{print "pkg\tguix-system\t" $1 "\t" $2}'
[ "$(uname -s)" = OpenBSD ] && pkg_info -qa 2>/dev/null | split_name openbsd-pkg
[ "$(uname -s)" = NetBSD ] && /usr/sbin/pkg_info 2>/dev/null | awk '{print $1}' | last_name pkgin
command -v xbps-query >/dev/null 2>&1 && xbps-query -l 2>/dev/null | awk '$1 == "ii" {print $2}' | last_name xbps
if command -v emerge >/dev/null 2>&1; then
  for f in /var/db/pkg/*/*; do
    [ -d "$f" ] || continue
    printf '%s\n' "${f#/var/db/pkg/}"
  done | sed -n 's/^\([^ ]*\)-\([0-9][0-9a-z._]*\(-r[0-9][0-9]*\)\{0,1\}\)$/pkg\tportage\t\1\t\2/p'
fi
if command -v slackpkg >/dev/null 2>&1; then
  for f in /var/log/packages/*; do
    [ -f "$f" ] || continue
    printf '%s\n' "${f##*/}"
  done | awk -F- 'NF > 3 { n = $1; for (i = 2; i <= NF - 3; i++) n = n "-" $i; print "pkg\tslackpkg\t" n "\t" $(NF - 2) "-" $NF }'
fi
command -v snap >/dev/null 2>&1 && snap list 2>/dev/null | awk 'NR>1 {print "pkg\tsnap\t" $1 "\t" $2}'
command -v flatpak >/dev/null 2>&1 && flatpak list --columns=application,version 2>/dev/null | awk -F'\t' '{print "pkg\tflatpak\t" $1 "\t" $2}'
# Homebrew keeps each version of a formula in Cellar/<name>/<version> and of a
# cask in Caskroom/<name>/<version>, where a cask leaves links to its applications.
casked=
for c in /opt/homebrew /usr/local /home/linuxbrew/.linuxbrew; do
  for f in "$c"/Cellar/*/*; do
    [ -d "$f" ] || continue
    n=${f%/*}
    printf 'pkg\tbrew\t%s\t%s\n' "${n##*/}" "${f##*/}"
  done
  for f in "$c"/Caskroom/*/*; do
    [ -d "$f" ] || continue
    n=${f%/*}
    printf 'pkg\tbrew\tcask/%s\t%s\n' "${n##*/}" "${f##*/}"
    for l in "$f"/*.app; do [ -L "$l" ] && casked="$casked|$(readlink "$l")|"; done
  done
done
if [ "$(uname -s)" = Darwin ]; then
  for f in /Applications/*.app /Applications/Utilities/*.app; do
    [ -d "$f" ] || continue
    case $casked in *"|$f|"*) continue ;; esac
    n=${f##*/}
    printf 'pkg\tmacos-app\t%s\t%s\n' "${n%.app}" "$(defaults read "$f/Contents/Info" CFBundleShortVersionString 2>/dev/null)"
  done
fi
# What was put on the machine by hand: whatever stands in /usr/local/bin,
# /usr/local/sbin or /opt and belongs to no package. Asked only where a
# package manager is there to ask, or everything would be said to be so.
asks=
for m in dpkg-query rpm apk pacman opkg; do command -v $m >/dev/null 2>&1 && asks="$asks $m"; done
case $(uname -s) in
  FreeBSD|DragonFly) asks="$asks pkg" ;;
  OpenBSD) asks="$asks openbsd" ;;
  NetBSD) asks="$asks netbsd" ;;
esac
command -v xbps-query >/dev/null 2>&1 && asks="$asks xbps"
command -v emerge >/dev/null 2>&1 && asks="$asks portage"
command -v slackpkg >/dev/null 2>&1 && asks="$asks slackpkg"
# Not inside a container (insidePrelude says when this is one).
[ -n "${inside_container:-}" ] && asks=
owned() {
  for m in $asks; do
    case $m in
      dpkg-query) dpkg-query -S "$1" >/dev/null 2>&1 && return 0 ;;
      rpm) rpm -qf "$1" >/dev/null 2>&1 && return 0 ;;
      apk) apk info -W "$1" >/dev/null 2>&1 && return 0 ;;
      pacman) pacman -Qo "$1" >/dev/null 2>&1 && return 0 ;;
      opkg) [ -n "$(opkg search "$1" 2>/dev/null)" ] && return 0 ;;
      pkg) pkg which -q "$1" >/dev/null 2>&1 && return 0 ;;
      openbsd) pkg_info -E "$1" >/dev/null 2>&1 && return 0 ;;
      netbsd) /usr/sbin/pkg_info -Fe "$1" >/dev/null 2>&1 && return 0 ;;
      xbps) [ -n "$(xbps-query -o "$1" 2>/dev/null)" ] && return 0 ;;
      portage) grep -qF -e "obj $1 " -e "sym $1 " /var/db/pkg/*/*/CONTENTS 2>/dev/null && return 0 ;;
      slackpkg) grep -qxF "${1#/}" /var/log/packages/* 2>/dev/null && return 0 ;;
    esac
  done
  return 1
}
changed() { date -r "$1" +%Y-%m-%d 2>/dev/null || stat -f %Sm -t %Y-%m-%d "$1" 2>/dev/null; }
loose() {
  n=0
  # FreeBSD's packages put hundreds of programs here: they are asked for at once.
  known=
  case "$asks " in *" pkg "*) known="$(pkg query -a %Fp 2>/dev/null | sed -n "s|^$1/||p")" ;; esac
  for f in "$1"/*; do
    [ -e "$f" ] || [ -L "$f" ] || continue
    case "
$known
" in *"
${f##*/}
"*) continue ;; esac
    n=$((n + 1))
    if [ "$n" -gt 300 ]; then printf 'pkg\tfile\t%s\t%s\n' "$1/*" "only the first 300 entries of this folder were looked at"; break; fi
    owned "$f" && continue
    if [ -L "$f" ]; then
      # A link to what a package owns is that package's, and one into /opt
      # is listed there. A path is known under /bin or under /usr/bin, and
      # never under both.
      t=$(readlink -f "$f" 2>/dev/null)
      case $t in /opt/*) continue ;; esac
      if [ -n "$t" ]; then owned "$t" && continue; owned "/usr$t" && continue; owned "${t#/usr}" && continue; fi
    elif [ -d "$f" ]; then
      # In a folder of programs a folder is none; in /opt it is one, and a
      # package's when a file in it is: not every manager owns folders.
      [ "$1" = /opt ] || continue
      mine=$(find "$f" -type f 2>/dev/null | head -5 | while IFS= read -r g; do owned "$g" && echo yes && break; done)
      [ -n "$mine" ] && continue
    fi
    printf 'pkg\tfile\t%s\tchanged %s\n' "$f" "$(changed "$f")"
  done
}
if [ -n "$asks" ]; then
  # Where one of the three is a link to another, as /usr/local/sbin is to
  # /usr/local/bin on some systems, what is in it is named once.
  looked=
  for d in /usr/local/bin /usr/local/sbin /opt; do
    [ -d "$d" ] || continue
    r=$(readlink -f "$d" 2>/dev/null)
    case " $looked " in *" ${r:-$d} "*) continue ;; esac
    looked="$looked ${r:-$d}"
    loose "$d"
  done
fi
true
`

// inventoryPowerShell prints the same lines on Windows.
const inventoryPowerShell = `$ErrorActionPreference = 'SilentlyContinue'
function p($k, $v) { "$k` + "`t" + `$v" }
$cs = Get-CimInstance Win32_ComputerSystem; $bios = Get-CimInstance Win32_BIOS
$os = Get-CimInstance Win32_OperatingSystem; $cpu = Get-CimInstance Win32_Processor | Select-Object -First 1
p maker $cs.Manufacturer; p model $cs.Model; p serial $bios.SerialNumber
p firmware ("{0} {1:yyyy-MM-dd}" -f $bios.SMBIOSBIOSVersion, $bios.ReleaseDate)
p system $os.Caption; p systemid windows; p version $os.Version; p kernel ("Windows NT " + $os.Version)
p cpu $cpu.Name; p cores $cs.NumberOfLogicalProcessors; p membytes $cs.TotalPhysicalMemory
p booted ([DateTimeOffset]$os.LastBootUpTime).ToUnixTimeSeconds()
if ($cs.HypervisorPresent -and $cs.Model -match 'Virtual|VMware|KVM|QEMU') { p virtual $cs.Model }
Get-CimInstance Win32_DiskDrive | ForEach-Object { p diskbytes ("{0} {1}" -f ($_.Model -replace '\s+', '_'), $_.Size) }
$seen = @{}
foreach ($key in 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\*', 'HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\*') {
  Get-ItemProperty $key | Where-Object { $_.DisplayName -and -not $_.SystemComponent } | ForEach-Object {
    $n = ($_.DisplayName -replace "[` + "`t`r`n" + `]", ' ').Trim()
    if (-not $seen.ContainsKey($n)) { $seen[$n] = 1; "pkg` + "`t" + `windows` + "`t" + `$n` + "`t" + `$($_.DisplayVersion)" }
  }
}
`

// parseInventory reads the lines either script prints.
func parseInventory(out string) (*model.Asset, []model.Package) {
	a := &model.Asset{}
	var software []model.Package
	seen := map[model.Package]bool{}
	num := func(s string) int64 {
		n, _ := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
		return n
	}
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		key, value, ok := strings.Cut(line, "\t")
		value = strings.TrimSpace(value)
		if !ok || value == "" {
			continue
		}
		switch key {
		case "pkg":
			f := strings.SplitN(value, "\t", 3)
			if len(f) < 2 || strings.TrimSpace(f[1]) == "" || len(software) >= 20000 {
				continue
			}
			pkg := model.Package{Kind: text.Clip(f[0], 32), Name: text.Clip(strings.TrimSpace(f[1]), 255)}
			if len(f) == 3 {
				version := f[2]
				// dpkg's line also names the source package.
				if f[0] == "apt" {
					var source string
					version, source, _ = strings.Cut(version, "\t")
					if source = TrackerSource(strings.TrimSpace(source)); source != pkg.Name {
						pkg.Source = text.Clip(source, 255)
					}
				}
				pkg.Version = text.Clip(strings.TrimSpace(version), 255)
			}
			if !seen[pkg] {
				seen[pkg] = true
				software = append(software, pkg)
			}
		case "maker":
			a.Maker = clean(value)
		case "model":
			a.Model = clean(value)
		case "serial":
			a.Serial = clean(value)
		case "firmware":
			a.Firmware = clean(value)
		case "virtual":
			if v := strings.ToLower(value); v != "none" && v != "" {
				a.Virtual = text.Clip(value, 64)
			}
		case "system":
			a.System = text.Clip(value, 120)
		case "systemid":
			a.SystemID = text.Clip(strings.ToLower(value), 32)
		case "version":
			a.Version = text.Clip(value, 64)
		case "kernel":
			a.Kernel = text.Clip(value, 120)
		case "cpu":
			a.CPU = text.Clip(strings.Join(strings.Fields(value), " "), 120)
		case "cores":
			a.Cores = int(num(value))
		case "memkb":
			a.MemoryMB = int(num(value) / 1024)
		case "membytes":
			a.MemoryMB = int(num(value) >> 20)
		case "booted":
			if n := num(value); n > 0 {
				a.Booted = time.Unix(n, 0).UTC()
			}
		case "disksectors", "diskbytes":
			name, size, _ := strings.Cut(value, " ")
			bytes := num(size)
			if key == "disksectors" {
				bytes *= 512
			}
			if bytes > 0 && len(a.Disks) < 64 {
				a.Disks = append(a.Disks, model.Disk{Name: text.Clip(name, 64), GB: int((bytes + (1 << 29)) >> 30)})
			}
		case "net":
			f := strings.Fields(value)
			if len(f) >= 1 && len(a.Nets) < 64 {
				n := model.Net{Name: text.Clip(f[0], 64)}
				for _, w := range f[1:] {
					if _, err := net.ParseMAC(w); err == nil && n.MAC == "" && len(n.Addrs) == 0 {
						n.MAC = w
					} else if _, _, err := net.ParseCIDR(w); err == nil {
						n.Addrs = append(n.Addrs, w)
					}
				}
				a.Nets = append(a.Nets, n)
			}
		}
	}
	// A machine whose maker is a hypervisor is a guest, whatever else says so.
	if a.Virtual == "" {
		for _, word := range []string{"VMware", "QEMU", "KVM", "Xen", "innotek", "VirtualBox", "Microsoft Corporation Virtual", "Parallels", "bhyve"} {
			if strings.Contains(a.Maker+" "+a.Model, word) && (word != "Microsoft Corporation Virtual" || strings.Contains(a.Model, "Virtual")) {
				a.Virtual = strings.Fields(word)[0]
			}
		}
	}
	sort.Slice(software, func(i, j int) bool {
		if software[i].Kind != software[j].Kind {
			return software[i].Kind < software[j].Kind
		}
		return software[i].Name < software[j].Name
	})
	return a, software
}

// clean drops the placeholders that firmware puts where it has nothing to say.
func clean(s string) string {
	s = strings.TrimSpace(s)
	switch strings.ToLower(s) {
	case "to be filled by o.e.m.", "default string", "system manufacturer", "system product name", "system serial number", "not specified", "none", "unknown", "0", "n/a", "not applicable":
		return ""
	}
	return text.Clip(s, 120)
}

// Inventory reads what a machine is and what is installed on it, through
// an Executor: this machine or a device reached some other way. The
// interfaces of this machine are read by Go itself, the same on every
// system.
func Inventory(ctx context.Context, x hostos.Executor, local bool) (*model.Asset, []model.Package) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var out string
	if local && runtime.GOOS == "windows" {
		out, _ = hostos.Powershell(ctx, x, inventoryPowerShell)
	} else {
		out, _ = x.Run(ctx, "sh", "-c", inventoryScript)
	}
	a, software := parseInventory(out)
	if local {
		a.Nets = localNets()
	}
	return a, software
}

// localNets lists this machine's interfaces that are up and have an address.
func localNets() []model.Net {
	var out []model.Net
	ifaces, _ := net.Interfaces()
	for _, i := range ifaces {
		if i.Flags&net.FlagLoopback != 0 || i.Flags&net.FlagUp == 0 {
			continue
		}
		n := model.Net{Name: i.Name, MAC: i.HardwareAddr.String()}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if ip, _, err := net.ParseCIDR(a.String()); err == nil && !ip.IsLinkLocalUnicast() {
				n.Addrs = append(n.Addrs, a.String())
			}
		}
		if len(n.Addrs) > 0 && len(out) < 64 {
			out = append(out, n)
		}
	}
	return out
}
