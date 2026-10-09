#!/bin/sh
# Run ON a throwaway machine whose packages are .deb or .rpm, as a user who
# may use sudo. Proves the repository of the Linux packages, which
# tools/repository.sh makes: built from one package it has the layout and
# the checksums a package manager wants; served on a port of this machine
# and named to the package manager in the lines the builder printed, the
# package is installed from it by name; with a newer package published, the
# usual upgrade moves to it; and at the end nothing of it is left.
#
#   sh tests/repository.sh deb|rpm <package> <newer package>
#
# Both packages are for this machine's processor, as tools/packages.sh
# builds them. The repository is not signed: signing needs a key, and the
# test makes none. On Debian and Ubuntu the test also shows that apt
# refuses the repository until it is told to trust it.
#
# Needs python3 and curl, and apt-ftparchive (apt install apt-utils) for
# deb or createrepo_c (dnf install createrepo_c) for rpm. The machine must
# have no patchbreech agent: the test installs the package and takes it off
# again, settings and all.
set -u
KIND=${1:?deb or rpm}
PKG=${2:?the package}
NEWER=${3:?a newer package}
HERE=$(cd "$(dirname "$0")/.." && pwd)
PORT=${REPOSITORY_TEST_PORT:-18488}
URL=http://127.0.0.1:$PORT
fails=0
PID=
check() { if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi; }
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 10 "$@"; }
case $KIND in
deb)
	TOOL=apt-ftparchive
	SOURCE=/etc/apt/sources.list.d/patchbreech.sources
	apt() { sudo env LC_ALL=C DEBIAN_FRONTEND=noninteractive apt-get "$@" 2>&1; }
	refresh() { apt update; }
	add() { apt install -y patchbreech; }
	upgrade() { apt update && apt install -y --only-upgrade patchbreech; }
	gone() { apt purge -y patchbreech; }
	have() { dpkg-query -W -f '${db:Status-Status} ${Version}\n' patchbreech 2>/dev/null | sed -n 's/^installed //p'; }
	of() { dpkg-deb -f "$1" Version; }
	offered() { LC_ALL=C apt-cache policy patchbreech | grep -c "$URL/apt"; }
	;;
rpm)
	TOOL=createrepo_c
	SOURCE=/etc/yum.repos.d/patchbreech.repo
	refresh() { sudo dnf clean expire-cache 2>&1; }
	add() { sudo dnf install -y patchbreech 2>&1; }
	upgrade() { sudo dnf upgrade -y --refresh patchbreech 2>&1; }
	gone() { sudo dnf remove -y patchbreech 2>&1; }
	have() { rpm -q --qf '%{VERSION}' patchbreech 2>/dev/null | grep -v 'not installed'; }
	of() { rpm -qp --qf '%{VERSION}' "$1" 2>/dev/null; }
	offered() { dnf -q repoquery --repo patchbreech patchbreech 2>/dev/null | grep -c .; }
	;;
*) echo "say deb or rpm"; exit 1 ;;
esac
[ -f "$PKG" ] && [ -f "$NEWER" ] || { echo "CANNOT RUN: the two packages have to be files that are there"; exit 3; }
for tool in "$TOOL" python3 curl sudo; do
	command -v "$tool" >/dev/null || { echo "CANNOT RUN: $tool is not installed"; exit 3; }
done
[ -z "$(have)" ] || { echo "CANNOT RUN: the package is already installed on this machine"; exit 3; }
[ ! -e /etc/patchbreech ] && [ ! -e /var/lib/patchbreech ] && [ ! -e /etc/systemd/system/patchbreech-agent.service ] || { echo "CANNOT RUN: this machine has a patchbreech agent, whose settings the test would remove"; exit 3; }
[ ! -e "$SOURCE" ] || { echo "CANNOT RUN: $SOURCE is already there"; exit 3; }
[ "$(code "$URL/")" = 000 ] || { echo "CANNOT RUN: something already answers on port $PORT"; exit 3; }
DIR=$(mktemp -d)
chmod 755 "$DIR"
mkdir "$DIR/packages" "$DIR/repository"
build() { REPOSITORY_URL=$URL sh "$HERE/tools/repository.sh" "$DIR/packages" "$DIR/repository" 2>&1; }
# The lines for this package manager, as the builder printed them: from
# the first line of the kind to the empty line after it.
lines() { echo "$1" | case $KIND in deb) sed -n '/^Types: /,/^$/p' ;; rpm) sed -n '/^\[patchbreech\]/,/^$/p' ;; esac; }
finish() {
	[ -z "$(have)" ] || gone >/dev/null
	sudo rm -rf "$SOURCE" /etc/patchbreech /var/lib/patchbreech
	if [ -n "$PID" ]; then
		kill "$PID" 2>/dev/null
		wait "$PID" 2>/dev/null
	fi
	rm -rf "$DIR"
	[ "$fails" = 0 ] && echo "all passed" || echo "$fails failed"
	exit "$fails"
}
trap finish EXIT

echo "1. built from one package, the repository has what a package manager wants"
cp "$PKG" "$DIR/packages/"
out=$(build)
check "it is built, and says once that it is not signed" "$? $(echo "$out" | grep -c 'is not signed')" "0 1"
if [ "$KIND" = deb ]; then
	S=$DIR/repository/apt/dists/stable
	arch=$(dpkg --print-architecture)
	check "the package is in the pool" "$(find "$DIR/repository/apt/pool" -name "$(basename "$PKG")" | wc -l)" 1
	check "each architecture has its index, packed and not" "$(ls "$S/main/binary-amd64/Packages" "$S/main/binary-amd64/Packages.gz" "$S/main/binary-arm64/Packages" "$S/main/binary-arm64/Packages.gz" 2>/dev/null | wc -l)" 4
	check "the index of this machine's architecture names the package at its version" "$(sed -n 's/^Version: //p' "$S/main/binary-$arch/Packages")" "$(of "$PKG")"
	check "the Release file has the SHA256 of that index, packed and not" "$(sed -n '/^SHA256:/,/^[^ ]/p' "$S/Release" | grep -c -e "$(sha256sum <"$S/main/binary-$arch/Packages" | cut -d' ' -f1) .* main/binary-$arch/Packages\$" -e "$(sha256sum <"$S/main/binary-$arch/Packages.gz" | cut -d' ' -f1) .* main/binary-$arch/Packages.gz\$")" 2
	check "the packed index is the index" "$(gzip -dc "$S/main/binary-$arch/Packages.gz" | cmp -s - "$S/main/binary-$arch/Packages" && echo same)" same
	check "nothing claims a signature: no InRelease, no Release.gpg, no key" "$(ls "$S/InRelease" "$S/Release.gpg" "$DIR/repository/apt/patchbreech.asc" 2>/dev/null | wc -l)" 0
	check "the lines for apt name the address, and say to trust it unsigned" "$(lines "$out" | grep -c -x -e "URIs: $URL/apt" -e 'Trusted: yes')" 2
else
	check "the package is in the repository" "$(ls "$DIR/repository/rpm/$(basename "$PKG")" 2>/dev/null | wc -l)" 1
	check "the index is there" "$(ls "$DIR/repository/rpm/repodata/repomd.xml" 2>/dev/null | wc -l)" 1
	check "nothing claims a signature: no signature of the index, no key" "$(ls "$DIR/repository/rpm/repodata/repomd.xml.asc" "$DIR/repository/rpm/patchbreech.asc" 2>/dev/null | wc -l)" 0
	check "the lines for dnf name the address, and ask for no signature" "$(lines "$out" | grep -c -x -e "baseurl=$URL/rpm" -e 'gpgcheck=0' -e 'repo_gpgcheck=0')" 3
fi

echo "2. served, and named in the lines the builder printed, the package is installed by name"
(cd "$DIR/repository" && exec python3 -m http.server "$PORT" --bind 127.0.0.1) >"$DIR/server.log" 2>&1 &
PID=$!
for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
	[ "$(code "$URL/")" = 200 ] && break
	sleep 0.5
done
check "the repository is served" "$(code "$URL/")" 200
if [ "$KIND" = deb ]; then
	lines "$out" | grep -v '^Trusted: ' | sudo tee "$SOURCE" >/dev/null
	check "not told to trust it, apt refuses a repository that is not signed" "$(refresh | grep -q "$URL/apt.*is not signed" && echo refused)" refused
	check "and offers nothing from it" "$(offered)" 0
fi
lines "$out" | sudo tee "$SOURCE" >/dev/null
refresh >/dev/null
check "the package manager offers the package from the repository" "$(offered)" 1
add >"$DIR/add.log"
check "the package is installed, at its version" "$(have)" "$(of "$PKG")"
check "it was fetched from the repository" "$(grep -q "GET .*/$(basename "$PKG") .* 200 " "$DIR/server.log" && echo fetched)" fetched
[ -n "$(have)" ] || sed 's/^/        /' "$DIR/add.log" | tail -15

echo "3. with a newer package published, the usual upgrade moves to it"
cp "$NEWER" "$DIR/packages/"
out=$(build)
check "the repository is built again, with both versions" "$? $(find "$DIR/repository" -name "$(basename "$PKG")" -o -name "$(basename "$NEWER")" | wc -l)" "0 2"
upgrade >"$DIR/upgrade.log"
check "the package is at the newer version" "$(have)" "$(of "$NEWER")"
check "it was fetched from the repository" "$(grep -q "GET .*/$(basename "$NEWER") .* 200 " "$DIR/server.log" && echo fetched)" fetched
[ "$(have)" = "$(of "$NEWER")" ] || sed 's/^/        /' "$DIR/upgrade.log" | tail -15

echo "4. taken off the machine, nothing of it is left"
gone >/dev/null
sudo rm -f "$SOURCE"
refresh >/dev/null
check "the package is gone" "$(have | grep -c .)" 0
check "the package manager no longer offers it" "$(offered)" 0
check "no file of the package is left" "$(ls /usr/bin/patchbreech /usr/lib/systemd/system/patchbreech-agent.service /usr/share/patchbreech 2>/dev/null | wc -l)" 0
