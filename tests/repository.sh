#!/bin/sh
# Run ON a throwaway machine whose packages are .deb or .rpm, as a user who
# may use sudo. Proves the repository of the Linux packages, which
# tools/repository.sh makes: built from one package it has the layout and
# the checksums a package manager wants; served on a port of this machine
# and named to the package manager in the lines the builder printed, the
# package is installed from it by name; with a newer package published, the
# usual upgrade moves to it; and nothing of it is left. Then the same
# repository signed: its index changed after it was signed, the package
# manager refuses it; as it was signed, the package is installed by name
# with the machine told to trust nothing that is not signed; and at the end
# nothing of that is left either. And with dnf, the packages themselves
# signed: the builder then tells dnf to check each package; a package
# changed after it was signed is refused; as it was signed it is installed
# by name; and the key rpm took to check it with is gone at the end.
#
#   sh tests/repository.sh deb|rpm <package> <newer package>
#
# Both packages are for this machine's processor, as tools/packages.sh
# builds them. The first four parts are of a repository that is not signed,
# and on Debian and Ubuntu show that apt refuses it until it is told to
# trust it. For the rest the test makes a key of its own, with no
# passphrase, in a folder of its own that goes with the test: the keys of
# this account are neither read nor added to.
#
# Needs python3, curl and gpg, and apt-ftparchive (apt install apt-utils)
# for deb, or createrepo_c and rpmsign (dnf install createrepo_c rpm-sign)
# for rpm. The machine must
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
	KEYFILE=/etc/apt/keyrings/patchbreech.asc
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
for tool in "$TOOL" python3 curl gpg sudo; do
	command -v "$tool" >/dev/null || { echo "CANNOT RUN: $tool is not installed"; exit 3; }
done
[ "$KIND" != rpm ] || command -v rpmsign >/dev/null || { echo "CANNOT RUN: rpmsign is not installed (dnf install rpm-sign)"; exit 3; }
[ -z "$(have)" ] || { echo "CANNOT RUN: the package is already installed on this machine"; exit 3; }
[ ! -e /etc/patchbreech ] && [ ! -e /var/lib/patchbreech ] && [ ! -e /etc/systemd/system/patchbreech-agent.service ] || { echo "CANNOT RUN: this machine has a patchbreech agent, whose settings the test would remove"; exit 3; }
[ ! -e "$SOURCE" ] || { echo "CANNOT RUN: $SOURCE is already there"; exit 3; }
[ "$KIND" != deb ] || [ ! -e "$KEYFILE" ] || { echo "CANNOT RUN: $KEYFILE is already there"; exit 3; }
[ "$(code "$URL/")" = 000 ] || { echo "CANNOT RUN: something already answers on port $PORT"; exit 3; }
DIR=$(mktemp -d)
chmod 755 "$DIR"
mkdir "$DIR/packages" "$DIR/repository"
build() { REPOSITORY_URL=$URL sh "$HERE/tools/repository.sh" "$DIR/packages" "$DIR/repository" 2>&1; }
# The lines for this package manager, as the builder printed them: from
# the first line of the kind to the empty line after it.
lines() { echo "$1" | case $KIND in deb) sed -n '/^Types: /,/^$/p' ;; rpm) sed -n '/^\[patchbreech\]/,/^$/p' ;; esac; }
# The keys rpm trusts for packages, which the test must leave as they were.
trustedkeys() { rpm -q gpg-pubkey 2>/dev/null | grep '^gpg-pubkey-' | sort; }
# What dnf keeps of the repository, with the key it took for its index:
# a folder named after the repository where dnf keeps what it fetched,
# which is /var/cache/dnf, and /var/cache/libdnf5 from dnf 5.
kept() { sudo find /var/cache/dnf /var/cache/libdnf5 -maxdepth 1 -name 'patchbreech[-.]*' 2>/dev/null; }
# forget: everything the signed parts put on the machine outside the
# package and the source, taken off again.
forget() {
	if [ "$KIND" = deb ]; then
		sudo rm -f "$KEYFILE"
		[ "$madekeyrings" = no ] || sudo rmdir /etc/apt/keyrings 2>/dev/null
	else
		kept | while read -r d; do sudo rm -rf "$d"; done
		if [ -e "$DIR/rpmkeys" ]; then
			trustedkeys | comm -13 "$DIR/rpmkeys" - | while read -r k; do sudo rpm -e "$k"; done
		fi
	fi
}
madekeyrings=no
finish() {
	[ -z "$(have)" ] || gone >/dev/null
	sudo rm -rf "$SOURCE" /etc/patchbreech /var/lib/patchbreech
	forget
	[ ! -d "$DIR/gnupg" ] || GNUPGHOME=$DIR/gnupg gpgconf --kill gpg-agent 2>/dev/null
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

echo "5. built with a key, the repository is signed"
# One version is enough for what follows, and the package manager then
# offers exactly one.
rm -f "$DIR/packages/$(basename "$PKG")"
mkdir -m 700 "$DIR/gnupg"
# RSA, which every gpg, apt and rpm in use can check.
GNUPGHOME=$DIR/gnupg gpg --batch --quiet --pinentry-mode loopback --passphrase '' --quick-generate-key 'patchbreech test <test@packages.example>' rsa3072 sign 1d >"$DIR/key.log" 2>&1
KEY=$(GNUPGHOME=$DIR/gnupg gpg --batch --with-colons --list-secret-keys 2>/dev/null | awk -F: '$1 == "fpr" { print $10; exit }')
check "the test has a key of its own" "$(echo "$KEY" | grep -c '^[0-9A-F]\{40\}$')" 1
[ -n "$KEY" ] || sed 's/^/        /' "$DIR/key.log"
signed() { GNUPGHOME=$DIR/gnupg REPOSITORY_URL=$URL sh "$HERE/tools/repository.sh" "$DIR/packages" "$DIR/repository" "$KEY" 2>&1; }
good() { GNUPGHOME=$DIR/gnupg gpg --batch --status-fd 1 --verify "$@" 2>/dev/null | grep -c '^\[GNUPG:\] GOODSIG '; }
out=$(signed)
check "it is built, and does not say that it is not signed" "$? $(echo "$out" | grep -c 'is not signed')" "0 0"
if [ "$KIND" = deb ]; then
	INDEX=$S/main/binary-$arch/Packages
	check "the signature beside the Release file is the key's" "$(good "$S/Release.gpg" "$S/Release")" 1
	check "the Release file signed in one piece is the key's, and is the Release file" "$(good "$S/InRelease") $(GNUPGHOME=$DIR/gnupg gpg --batch --decrypt "$S/InRelease" 2>/dev/null | cmp -s - "$S/Release" && echo same)" "1 same"
	check "the public key is in the repository, as text" "$(grep -c 'BEGIN PGP PUBLIC KEY BLOCK' "$DIR/repository/apt/patchbreech.asc" 2>/dev/null)" 1
	check "the lines for apt name the key, and say nothing of trusting it unsigned" "$(lines "$out" | grep -c -x "Signed-By: $KEYFILE") $(lines "$out" | grep -c 'Trusted')" "1 0"
else
	INDEX=$DIR/repository/rpm/repodata/repomd.xml
	check "the signature of the index is the key's" "$(good "$INDEX.asc" "$INDEX")" 1
	check "the public key is in the repository, as text" "$(grep -c 'BEGIN PGP PUBLIC KEY BLOCK' "$DIR/repository/rpm/patchbreech.asc" 2>/dev/null)" 1
	check "the lines for dnf ask for the signature of the index, and name the key" "$(lines "$out" | grep -c -x -e 'repo_gpgcheck=1' -e "gpgkey=$URL/rpm/patchbreech.asc") $(lines "$out" | grep -c -x 'repo_gpgcheck=0')" "2 0"
fi

echo "6. its index changed after it was signed, the package manager refuses it"
# The machine is set up as the builder said, and meets the repository
# for the first time with one byte of its index changed.
if [ "$KIND" = deb ]; then
	[ -d /etc/apt/keyrings ] || { sudo mkdir -m 755 /etc/apt/keyrings; madekeyrings=yes; }
	sudo sh -c "$(echo "$out" | sed -n 's/^  \(curl .*patchbreech\.asc\)$/\1/p')"
	check "the key is fetched to where the builder said, and anyone may read it" "$(stat -c %a "$KEYFILE" 2>/dev/null) $(sudo cmp -s "$KEYFILE" "$DIR/repository/apt/patchbreech.asc" && echo same)" "644 same"
	cp "$INDEX" "$DIR/index"
	sed -i 's/^Section: a/Section: A/' "$INDEX"
	gzip -9n <"$INDEX" >"$INDEX.gz"
	refuse() { refresh; }
	refusal='Hash Sum mismatch\|unexpected size'
else
	trustedkeys >"$DIR/rpmkeys"
	# What dnf kept of the repository while it was not signed goes, so
	# that this is the first it sees of the signed one.
	kept | while read -r d; do sudo rm -rf "$d"; done
	cp "$INDEX" "$DIR/index"
	sed -i 's/<revision>./<revision>0/' "$INDEX"
	refuse() { sudo dnf -y makecache --repo patchbreech 2>&1; }
	refusal='[Ss]ignature'
	# Asked as the administrator and with yes for an answer, so that the
	# key the repository names is taken without a question.
	offered() { sudo dnf -y -q repoquery --repo patchbreech patchbreech 2>/dev/null | grep -c '^patchbreech'; }
fi
check "one byte of the index is changed, and it is as long as it was" "$(cmp -s "$INDEX" "$DIR/index" || echo changed) $(wc -c <"$INDEX")" "changed $(wc -c <"$DIR/index")"
lines "$out" | sudo tee "$SOURCE" >/dev/null
refuse >"$DIR/refuse.log"
check "the package manager refuses the repository" "$(grep -q "$refusal" "$DIR/refuse.log" && echo refused)" refused
check "and offers nothing from it" "$(offered)" 0
[ "$(offered)" = 0 ] && grep -q "$refusal" "$DIR/refuse.log" || sed 's/^/        /' "$DIR/refuse.log" | tail -15

echo "7. as it was signed, the package is installed by name, with nothing trusted unsigned"
out=$(signed)
built=$?
if [ "$KIND" = deb ]; then
	check "the repository is built again, signed" "$built $(good "$S/InRelease")" "0 1"
	check "the machine is told to trust nothing unsigned" "$(grep -c -i -e 'Trusted' -e 'allow-insecure' "$SOURCE") $(grep -c -x "Signed-By: $KEYFILE" "$SOURCE")" "0 1"
	refresh >"$DIR/refresh.log"
	check "apt read the signed Release file, and has no complaint about the repository" "$(grep -q 'GET /apt/dists/stable/InRelease .* 200 ' "$DIR/server.log" && echo read) $(grep -c "^[WE]:.*$URL" "$DIR/refresh.log")" "read 0"
else
	check "the repository is built again, signed" "$built $(good "$INDEX.asc" "$INDEX")" "0 1"
	check "the machine is told to check the signature of the index" "$(grep -c -x 'repo_gpgcheck=1' "$SOURCE") $(grep -c -x 'repo_gpgcheck=0' "$SOURCE")" "1 0"
	refresh >/dev/null
	refuse >"$DIR/refresh.log"
	check "dnf fetched the key and the signature of the index" "$(grep -q 'GET /rpm/patchbreech.asc .* 200 ' "$DIR/server.log" && echo key) $(grep -q 'GET /rpm/repodata/repomd.xml.asc .* 200 ' "$DIR/server.log" && echo signature)" "key signature"
fi
check "the package manager offers the package from the repository" "$(offered)" 1
[ "$(offered)" = 1 ] || sed 's/^/        /' "$DIR/refresh.log" | tail -15
add >"$DIR/add.log"
check "the package is installed, at its version" "$(have)" "$(of "$NEWER")"
[ -n "$(have)" ] || sed 's/^/        /' "$DIR/add.log" | tail -15

echo "8. taken off the machine, nothing of the signed repository is left"
gone >/dev/null
sudo rm -f "$SOURCE"
forget
refresh >/dev/null
check "the package is gone" "$(have | grep -c .)" 0
check "the package manager no longer offers it" "$(offered)" 0
check "no file of the package is left" "$(ls /usr/bin/patchbreech /usr/lib/systemd/system/patchbreech-agent.service /usr/share/patchbreech 2>/dev/null | wc -l)" 0
if [ "$KIND" = deb ]; then
	check "the key is gone from the machine, and the folder for keys is as it was" "$(ls "$KEYFILE" 2>/dev/null | wc -l) $([ "$madekeyrings" = yes ] && [ -d /etc/apt/keyrings ] && echo left)" "0 "
else
	check "dnf keeps nothing of the repository, and so not its key" "$(kept | wc -l)" 0
	check "the keys rpm trusts for packages are the ones it had" "$(trustedkeys | cmp -s - "$DIR/rpmkeys" && echo same)" same
fi

# Debian signs the index of a repository and not each package, so there
# is nothing more to prove with apt.
[ "$KIND" = rpm ] || exit 0

echo "9. with the packages signed too, dnf is told to check each package"
NAME=$(basename "$NEWER")
# added: the keys rpm trusts for packages now that it did not trust when
# the test began. dnf adds the repository's key there the first time it
# checks a package with it, which is what part 12 must take off again.
added() { trustedkeys | comm -13 "$DIR/rpmkeys" - | wc -l; }
# The end of the "Key ID" rpm shows for a signature, which is the end of
# the fingerprint in small letters.
KEYID=$(echo "$KEY" | cut -c25-40 | tr 'A-F' 'a-f')
# alter <file>: one byte of it changed, sixty-four from the end, where the
# packed files of a package are, and its length kept.
alter() {
	at=$(($(wc -c <"$1") - 64))
	cp "$1" "$DIR/before"
	printf A | dd of="$1" bs=1 seek="$at" conv=notrunc 2>/dev/null
	cmp -s "$1" "$DIR/before" && printf B | dd of="$1" bs=1 seek="$at" conv=notrunc 2>/dev/null
	echo "$(cmp -s "$1" "$DIR/before" || echo changed) $(wc -c <"$1")"
}
out=$(signed)
check "with the packages not signed, the builder keeps gpgcheck=0 and says why" "$? $(lines "$out" | grep -c -x 'gpgcheck=0') $(echo "$out" | grep -c 'keep gpgcheck=0, because the .rpm packages do not all carry a signature made with this key')" "0 1 1"
GNUPGHOME=$DIR/gnupg sh "$HERE/tools/linux/sign-rpm.sh" "$KEY" "$DIR/packages/$NAME" >"$DIR/sign.log" 2>&1
check "the package is signed with the key, by rpm's own tool" "$? $(rpm -qp --qf '%{RSAHEADER:pgpsig}\n' "$DIR/packages/$NAME" 2>/dev/null | grep -c "$KEYID")" "0 1"
[ -s "$DIR/sign.log" ] && sed 's/^/        /' "$DIR/sign.log"
pkglines=$(signed)
check "the builder then tells dnf to check each package as well as the index" "$? $(lines "$pkglines" | grep -c -x -e 'gpgcheck=1' -e 'repo_gpgcheck=1' -e "gpgkey=$URL/rpm/patchbreech.asc") $(lines "$pkglines" | grep -c -x 'gpgcheck=0') $(echo "$pkglines" | grep -c 'keep gpgcheck=0')" "0 3 0 0"
cp "$PKG" "$DIR/packages/"
out=$(signed)
check "one package among them that is not signed, and it keeps gpgcheck=0" "$? $(lines "$out" | grep -c -x 'gpgcheck=0') $(lines "$out" | grep -c -x 'gpgcheck=1')" "0 1 0"
rm -f "$DIR/packages/$(basename "$PKG")"

echo "10. a package changed after it was signed is refused"
# The repository is built again around the changed package, so that its
# signed index is true to it and the signature on the package is all
# that is wrong. The machine has the lines of the repository as it was
# when every package was good.
cp "$DIR/packages/$NAME" "$DIR/signed.rpm"
check "one byte of the package is changed, and it is as long as it was" "$(alter "$DIR/packages/$NAME")" "changed $(wc -c <"$DIR/signed.rpm")"
out=$(signed)
check "the builder sees it, and keeps gpgcheck=0" "$? $(lines "$out" | grep -c -x 'gpgcheck=0')" "0 1"
kept | while read -r d; do sudo rm -rf "$d"; done
lines "$pkglines" | sudo tee "$SOURCE" >/dev/null
check "the machine is told to check each package" "$(grep -c -x 'gpgcheck=1' "$SOURCE")" 1
refuse >"$DIR/refresh.log"
check "dnf takes the index, which is signed as it should be" "$(offered)" 1
add >"$DIR/add.log"
check "dnf refuses the package, and it is not installed" "$(grep -q -i 'GPG check FAILED\|OpenPGP check\|signature' "$DIR/add.log" && echo refused) $(have | grep -c .)" "refused 0"
[ -z "$(have)" ] || sed 's/^/        /' "$DIR/add.log" | tail -15
[ -z "$(have)" ] || gone >/dev/null

echo "11. as it was signed, the package is installed by name, checked by its own signature"
cp "$DIR/signed.rpm" "$DIR/packages/$NAME"
pkglines=$(signed)
check "the repository is built again, and dnf is told to check each package" "$? $(lines "$pkglines" | grep -c -x 'gpgcheck=1')" "0 1"
# The changed package dnf fetched goes with everything else it kept.
kept | while read -r d; do sudo rm -rf "$d"; done
lines "$pkglines" | sudo tee "$SOURCE" >/dev/null
refuse >"$DIR/refresh.log"
check "the package manager offers the package from the repository" "$(offered)" 1
[ "$(offered)" = 1 ] || sed 's/^/        /' "$DIR/refresh.log" | tail -15
add >"$DIR/add.log"
check "the package is installed, at its version" "$(have)" "$(of "$NEWER")"
[ -n "$(have)" ] || sed 's/^/        /' "$DIR/add.log" | tail -15
check "what is installed carries the signature of the key" "$(rpm -q --qf '%{RSAHEADER:pgpsig}\n' patchbreech 2>/dev/null | grep -c "$KEYID")" 1
# This is also what makes the last check of part 12 able to fail: there
# is a key on the machine now that was not there before.
check "rpm trusts one key more than it did, the one dnf took to check the package with" "$(added)" 1

echo "12. taken off the machine, nothing of the signed packages is left"
gone >/dev/null
sudo rm -f "$SOURCE"
forget
refresh >/dev/null
# Each of these reads something else when a thing is left: the version
# of the package, a line of dnf's for it, the number of its files, the
# number of folders and files dnf keeps under the repository's name, and
# the number of keys that rpm trusts and did not, which was 1 in part 11.
check "the package is gone" "$(have | grep -c .)" 0
check "the package manager no longer offers it" "$(offered)" 0
check "no file of the package is left" "$(ls /usr/bin/patchbreech /usr/lib/systemd/system/patchbreech-agent.service /usr/share/patchbreech 2>/dev/null | wc -l)" 0
check "dnf keeps nothing of the repository" "$(kept | wc -l)" 0
check "the key rpm took is gone: it trusts the keys it had, and no other" "$(added) $(trustedkeys | cmp -s - "$DIR/rpmkeys" && echo same)" "0 same"
