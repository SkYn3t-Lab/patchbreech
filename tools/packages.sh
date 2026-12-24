#!/bin/sh
# Build the Linux packages of the agent, a .deb and an .rpm for each of
# amd64 and arm64:
#
#   sh tools/packages.sh <folder to put them in> [version] [signing key]
#
# The version is the program's own unless another is given, which is for
# testing that a newer package replaces an older one; an empty one, "",
# is the program's own too, for naming a key and no version.
#
# With the ID of a GnuPG key whose secret part this account holds, each
# .rpm is signed with it by rpm's own tool, which tools/linux/sign-rpm.sh
# does and says more about; it needs rpmsign. Without a key nothing is
# signed. A .deb is not signed either way: apt trusts a package by the
# signed index of the repository it came from, which tools/repository.sh
# makes.
#
# PATCHBREECH_PROGRAMS names a folder of programs built already, named
# patchbreech-linux-amd64 and patchbreech-linux-arm64 as a portal hands
# them out; with it nothing is compiled and go is not needed.
#
# Needs go, dpkg-deb (on Debian and Ubuntu it is there already) and
# rpmbuild (apt install rpm, or dnf install rpm-build). With only one of
# the two, the packages of that kind are built and the other kind is said
# to be left out. Both tools build and are no part of what is installed:
# a package holds the program, the definition of its service, an example
# of its settings and the license.
#
# Both kinds of package do the same thing when installed and removed,
# which tools/linux/scripts.sh holds.
set -eu
OUT=${1:?usage: packages.sh <folder to put them in> [version] [signing key]}
KEY=${3:-}
HERE=$(cd "$(dirname "$0")/.." && pwd)
L=$HERE/tools/linux
deb=yes rpm=yes
command -v dpkg-deb >/dev/null || deb=no
command -v rpmbuild >/dev/null || rpm=no
[ "$deb$rpm" != nono ] || { echo "CANNOT RUN: neither dpkg-deb nor rpmbuild is installed"; exit 3; }
# Asked before anything is built, so that a key that cannot be used stops
# the work and does not leave packages that look signed and are not.
if [ -n "$KEY" ] && [ $rpm = yes ]; then
	command -v rpmsign >/dev/null || { echo "CANNOT RUN: rpmsign is not installed, and a signing key was named (dnf install rpm-sign, or on Debian and Ubuntu apt install rpm)"; exit 3; }
	command -v gpg >/dev/null || { echo "CANNOT RUN: gpg is not installed, and a signing key was named"; exit 3; }
	gpg --batch --list-secret-keys "$KEY" >/dev/null 2>&1 || { echo "this account holds no secret GnuPG key named $KEY"; exit 1; }
fi
mkdir -p "$OUT"
OUT=$(cd "$OUT" && pwd)
VERSION=${2:-$(sed -n 's/^const Version = "\(.*\)"$/\1/p' "$HERE/internal/version/version.go")}
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT
part() { awk -v want="$1" '/^#part /{on = ($2 == want); next} on' "$L/scripts.sh"; }
SUMMARY="Keeps a machine's software up to date, and tells a portal what is pending"
ABOUT="The patchbreech agent scans this machine for the updates that wait for it, reports them to a patchbreech portal, and installs what the portal sends. This package holds the program and its service; name the portal in /etc/patchbreech/agent.env."

# tree <folder> <go's name for the processor>: everything a package holds,
# laid out as on the machine.
tree() {
	mkdir -p "$1/usr/bin" "$1/usr/lib/systemd/system" "$1/usr/share/patchbreech" "$1/usr/share/doc/patchbreech"
	if [ -n "${PATCHBREECH_PROGRAMS:-}" ]; then
		cp "$PATCHBREECH_PROGRAMS/patchbreech-linux-$2" "$1/usr/bin/patchbreech"
	else
		(cd "$HERE" && CGO_ENABLED=0 GOOS=linux GOARCH=$2 go build -trimpath -ldflags="-s -w" -o "$1/usr/bin/patchbreech" ./cmd/patchbreech)
	fi
	cp "$L/patchbreech-agent.service" "$1/usr/lib/systemd/system/"
	cp "$L/agent.env" "$1/usr/share/patchbreech/"
	cp "$HERE/LICENSE" "$1/usr/share/doc/patchbreech/copyright"
	find "$1" -type d -exec chmod 755 {} +
	chmod 755 "$1/usr/bin/patchbreech"
	chmod 644 "$1/usr/lib/systemd/system/patchbreech-agent.service" "$1/usr/share/patchbreech/agent.env" "$1/usr/share/doc/patchbreech/copyright"
}

# unsigned <package>: signing it failed, and sign-rpm.sh has said why. The
# package goes, so that the folder holds no .rpm that was to be signed and
# is not, and the last lines say what the folder does and does not hold.
made=
unsigned() {
	rm -f "$1"
	echo "stopped: $1 could not be signed, for the reason above, and was taken out of the folder"
	echo "built before that, and left in $OUT:${made:- nothing}"
	case $arch in
	amd64) echo "not built: that package, and every package for arm64" ;;
	*) echo "not built: that package" ;;
	esac
	exit 1
}
for arch in amd64 arm64; do
	tree "$WORK/$arch" $arch
	if [ $deb = yes ]; then
		D=$WORK/deb-$arch
		cp -a "$WORK/$arch" "$D"
		mkdir "$D/DEBIAN"
		cat >"$D/DEBIAN/control" <<EOF
Package: patchbreech
Version: $VERSION
Architecture: $arch
Maintainer: SkYn3t Lab <SkYn3t-Lab@users.noreply.github.com>
Section: admin
Priority: optional
Homepage: https://github.com/SkYn3t-Lab/patchbreech
Description: $SUMMARY
 $ABOUT
EOF
		# A package that was removed and not purged is "configured" again
		# with the version it had, as an upgrade is; the mark its removal
		# left tells the two apart.
		{
			echo '#!/bin/sh'
			echo 'set -e'
			echo '[ "$1" = configure ] || exit 0'
			echo 'if [ -z "${2:-}" ] || [ -e /etc/patchbreech/.removed ]; then'
			echo 'rm -f /etc/patchbreech/.removed'
			part installed
			echo 'else'
			part upgraded
			echo 'fi'
		} >"$D/DEBIAN/postinst"
		{
			echo '#!/bin/sh'
			echo 'set -e'
			echo '[ "$1" = remove ] || exit 0'
			part removing
		} >"$D/DEBIAN/prerm"
		{
			echo '#!/bin/sh'
			echo 'set -e'
			echo 'case $1 in'
			echo 'remove)'
			echo '[ ! -d /etc/patchbreech ] || : >/etc/patchbreech/.removed'
			part removed
			echo ';;'
			echo 'purge)'
			part purged
			part removed
			echo ';;'
			echo 'esac'
		} >"$D/DEBIAN/postrm"
		chmod 755 "$D/DEBIAN/postinst" "$D/DEBIAN/prerm" "$D/DEBIAN/postrm"
		dpkg-deb --root-owner-group --build "$D" "$OUT/patchbreech_${VERSION}_$arch.deb" >/dev/null
		echo "$OUT/patchbreech_${VERSION}_$arch.deb"
		made="$made patchbreech_${VERSION}_$arch.deb"
	fi
	if [ $rpm = yes ]; then
		case $arch in amd64) target=x86_64 ;; arm64) target=aarch64 ;; esac
		R=$WORK/rpm-$arch
		mkdir -p "$R/SPECS"
		{
			cat <<EOF
Name: patchbreech
Version: $VERSION
Release: 1
Summary: $SUMMARY
License: MIT
URL: https://github.com/SkYn3t-Lab/patchbreech
AutoReqProv: no
%global debug_package %{nil}
%global __os_install_post %{nil}
%global _build_id_links none

%description
$ABOUT

%install
mkdir -p %{buildroot}
cp -a $WORK/$arch/. %{buildroot}/

%files
%attr(0755,root,root) /usr/bin/patchbreech
%attr(0644,root,root) /usr/lib/systemd/system/patchbreech-agent.service
%dir %attr(0755,root,root) /usr/share/patchbreech
%attr(0644,root,root) /usr/share/patchbreech/agent.env
%dir %attr(0755,root,root) /usr/share/doc/patchbreech
%attr(0644,root,root) /usr/share/doc/patchbreech/copyright

%post
if [ "\$1" = 1 ]; then
EOF
			part installed
			echo 'fi'
			echo 'exit 0'
			echo
			echo '%preun'
			echo 'if [ "$1" = 0 ]; then'
			part removing
			echo 'fi'
			echo 'exit 0'
			echo
			echo '%postun'
			echo 'if [ "$1" = 0 ]; then'
			part removed
			echo 'else'
			part upgraded
			echo 'fi'
			echo 'exit 0'
		} >"$R/SPECS/patchbreech.spec"
		rpmbuild -bb --quiet --target "$target" --define "_topdir $R" --define "_rpmdir $R/out" --define "_buildhost patchbreech" "$R/SPECS/patchbreech.spec" >"$R/log" 2>&1 || { cat "$R/log"; exit 1; }
		cp "$R/out/$target/patchbreech-$VERSION-1.$target.rpm" "$OUT/"
		[ -z "$KEY" ] || sh "$L/sign-rpm.sh" "$KEY" "$OUT/patchbreech-$VERSION-1.$target.rpm" || unsigned "$OUT/patchbreech-$VERSION-1.$target.rpm"
		echo "$OUT/patchbreech-$VERSION-1.$target.rpm"
		made="$made patchbreech-$VERSION-1.$target.rpm"
	fi
done
[ $deb = yes ] || echo "left out: the .deb packages, because dpkg-deb is not installed"
[ $rpm = yes ] || echo "left out: the .rpm packages, because rpmbuild is not installed"
[ -z "$KEY" ] || [ $rpm != yes ] || echo "signed: the .rpm packages, with the key $KEY"
[ -z "$KEY" ] || [ $deb != yes ] || echo "left as they are: the .deb packages, which apt trusts by the signed index of their repository and not by a signature of their own"
