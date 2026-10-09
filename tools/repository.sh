#!/bin/sh
# Make a repository of the Linux packages of the agent, for an organization
# to put on a web server of its own and point apt and dnf at:
#
#   sh tools/repository.sh <folder of packages> <folder to make the repository in> [signing key]
#
# The folder of packages is what tools/packages.sh fills. The repository is
# made again from it each time, so the folder holds every version that
# machines should be offered: add the newer packages to it and run this
# again. In the folder it is made in:
#
#   apt/   for Debian and Ubuntu: the packages in pool/, and their index
#          and its checksums in dists/stable/
#   rpm/   for dnf and yum: the packages, and their index in repodata/
#
# The signing key is the ID of a GnuPG key whose secret part this account
# holds. With it the index of each repository is signed and the public key
# is put beside it as patchbreech.asc. When every .rpm also carries a
# signature made with that key, which tools/packages.sh gives them, the
# lines for dnf tell it to check each package too. Without it nothing is signed, and
# the lines printed at the end say so in the words apt and dnf need to
# accept that. No key is ever made here. The key is looked for where GnuPG
# keeps this account's keys, or in the folder GNUPGHOME names when it is
# set, which is GnuPG's own way of being pointed at another.
#
# REPOSITORY_URL is the address the folder will be served at, which the
# lines printed at the end name; https://packages.example unless it is set.
#
# Needs apt-ftparchive (on Debian and Ubuntu: apt install apt-utils) for
# the one kind and createrepo_c (apt or dnf install createrepo-c) for the
# other, and gpg when a key is named; rpmkeys, which comes with rpm, is
# what checks the signatures of the packages. With only one of the two, or with
# packages of only one kind, that repository is made and the other is said
# to be left out.
set -eu
PKGS=${1:?usage: repository.sh <folder of packages> <folder to make the repository in> [signing key]}
OUT=${2:?usage: repository.sh <folder of packages> <folder to make the repository in> [signing key]}
KEY=${3:-}
URL=${REPOSITORY_URL:-https://packages.example}
URL=${URL%/}
[ -d "$PKGS" ] || { echo "there is no folder $PKGS"; exit 1; }
PKGS=$(cd "$PKGS" && pwd)
any() { for f in "$PKGS"/*."$1"; do [ -e "$f" ] && return 0; done; return 1; }
deb=yes rpm=yes
any deb || deb=none
any rpm || rpm=none
[ "$deb$rpm" != nonenone ] || { echo "$PKGS holds no .deb and no .rpm"; exit 1; }
[ $deb != yes ] || command -v apt-ftparchive >/dev/null || deb=no
[ $rpm != yes ] || command -v createrepo_c >/dev/null || rpm=no
case $deb$rpm in *yes*) ;; *) echo "CANNOT RUN: neither apt-ftparchive nor createrepo_c is installed"; exit 3 ;; esac
if [ -n "$KEY" ]; then
	command -v gpg >/dev/null || { echo "CANNOT RUN: gpg is not installed, and a signing key was named"; exit 3; }
	gpg --batch --list-secret-keys "$KEY" >/dev/null 2>&1 || { echo "this account holds no secret GnuPG key named $KEY"; exit 1; }
fi
mkdir -p "$OUT"
OUT=$(cd "$OUT" && pwd)
WORK=$(mktemp -d)
mkdir "$WORK/rpmdb"
# Why dnf is not told to check each package, when it is not.
unchecked=
trap 'rm -rf "$WORK" "$OUT/apt.new" "$OUT/rpm.new"' EXIT

# sign <file> <signature>: a signature kept beside the file, as text.
sign() { gpg --batch --yes --local-user "$KEY" --armor --detach-sign --output "$2" "$1"; }
# The key is exported the way apt-secure.8.html says a key for apt has to
# be, and as text, which is what dnf reads too. The name ends in .asc
# because apt takes a key in text only from a file named so.
public() { gpg --batch --armor --export-options export-minimal --export "$KEY" >"$1/patchbreech.asc"; }
# put <folder>: the repository built beside the one that is being served
# takes its place only when it is whole.
put() { rm -rf "$OUT/$1"; mv "$OUT/$1.new" "$OUT/$1"; }

if [ $deb = yes ]; then
	A=$OUT/apt.new
	S=$A/dists/stable
	rm -rf "$A"
	for f in "$PKGS"/*.deb; do
		name=$(basename "$f")
		name=${name%%_*}
		d=$A/pool/main/$(printf %.1s "$name")/$name
		mkdir -p "$d"
		cp "$f" "$d/"
	done
	# An architecture with no package still gets its index, empty, so
	# that a machine of that kind is told there is nothing and not that
	# the repository is broken.
	for arch in amd64 arm64; do
		mkdir -p "$S/main/binary-$arch"
		(cd "$A" && apt-ftparchive --arch "$arch" packages pool) >"$S/main/binary-$arch/Packages"
		gzip -9n <"$S/main/binary-$arch/Packages" >"$S/main/binary-$arch/Packages.gz"
	done
	# The Release file carries the checksums of the index both packed and
	# not, which DebianRepository-Format.html requires, and SHA256 among
	# them, without which apt takes nothing. It is written outside the
	# folder it describes so that it does not list itself.
	apt-ftparchive \
		-o APT::FTPArchive::Release::Origin=patchbreech \
		-o APT::FTPArchive::Release::Label=patchbreech \
		-o APT::FTPArchive::Release::Suite=stable \
		-o APT::FTPArchive::Release::Codename=stable \
		-o APT::FTPArchive::Release::Architectures="amd64 arm64" \
		-o APT::FTPArchive::Release::Components=main \
		release "$S" >"$WORK/Release"
	mv "$WORK/Release" "$S/Release"
	if [ -n "$KEY" ]; then
		# Both forms the format page names: InRelease with the signature
		# inside it, and Release.gpg beside Release for older clients.
		sign "$S/Release" "$S/Release.gpg"
		gpg --batch --yes --local-user "$KEY" --clearsign --output "$S/InRelease" "$S/Release"
		public "$A"
	fi
	put apt
fi

if [ $rpm = yes ]; then
	R=$OUT/rpm.new
	rm -rf "$R"
	mkdir "$R"
	cp "$PKGS"/*.rpm "$R/"
	createrepo_c --quiet "$R"
	if [ -n "$KEY" ]; then
		# repodata/repomd.xml.asc is where dnf looks for the signature of
		# the index (librepo-yum.c).
		sign "$R/repodata/repomd.xml" "$R/repodata/repomd.xml.asc"
		public "$R"
		# dnf is told to check each package only when rpm itself finds
		# every one of them signed with this key. It is asked with a
		# list of trusted keys made here that holds this key and no
		# other, so that a signature by any other key does not pass, and
		# the keys this machine trusts are neither read nor added to.
		# A package rpm passes is one line that ends "signatures OK"
		# (rpmkeys.8-master.scd).
		if ! command -v rpmkeys >/dev/null; then
			unchecked="rpmkeys is not installed to check the signatures of the packages"
		elif ! rpmkeys --dbpath "$WORK/rpmdb" --import "$R/patchbreech.asc" >/dev/null 2>&1; then
			unchecked="rpmkeys could not take the key to check the signatures of the packages with"
		else
			for f in "$R"/*.rpm; do
				LC_ALL=C rpmkeys --dbpath "$WORK/rpmdb" --checksig "$f" 2>/dev/null | grep -q ' signatures OK$' || unchecked="the .rpm packages do not all carry a signature made with this key"
			done
		fi
	fi
	put rpm
fi

echo "$OUT"
[ $deb != no ] || echo "left out: the apt repository, because apt-ftparchive is not installed"
[ $deb != none ] || echo "left out: the apt repository, because $PKGS holds no .deb"
[ $rpm != no ] || echo "left out: the dnf repository, because createrepo_c is not installed"
[ $rpm != none ] || echo "left out: the dnf repository, because $PKGS holds no .rpm"
if [ -z "$KEY" ]; then
	echo
	echo "This repository is not signed. A machine takes packages from it only when it is told to trust it without a signature, which the lines below do with \"Trusted: yes\" for apt and \"gpgcheck=0\" and \"repo_gpgcheck=0\" for dnf: use them only where the path to the web server is one you trust, or name a GnuPG key as the third argument to sign it."
fi
if [ $deb = yes ]; then
	echo
	if [ -n "$KEY" ]; then
		echo "For apt, the key first:"
		echo
		echo "  curl -fsS -o /etc/apt/keyrings/patchbreech.asc $URL/apt/patchbreech.asc"
		echo
		echo "and then /etc/apt/sources.list.d/patchbreech.sources:"
		trust="Signed-By: /etc/apt/keyrings/patchbreech.asc"
	else
		echo "For apt, /etc/apt/sources.list.d/patchbreech.sources:"
		trust="Trusted: yes"
	fi
	cat <<EOF

Types: deb
URIs: $URL/apt
Suites: stable
Components: main
$trust
EOF
fi
if [ $rpm = yes ]; then
	# With a key the index is signed and checked, and the index holds the
	# checksum of every package. gpgcheck, which has dnf check a signature
	# on each package as well, is on only when every package was found to
	# have one.
	check=0
	if [ -n "$KEY" ]; then
		trust="repo_gpgcheck=1
gpgkey=$URL/rpm/patchbreech.asc"
		if [ -z "$unchecked" ]; then
			check=1
		else
			echo
			echo "The lines for dnf keep gpgcheck=0, because $unchecked: dnf checks the signed index, which holds the checksum of every package, and no signature on each package. A system set to refuse every package without a signature of its own will refuse these."
		fi
	else
		trust="repo_gpgcheck=0"
	fi
	cat <<EOF

For dnf, /etc/yum.repos.d/patchbreech.repo:

[patchbreech]
name=patchbreech
baseurl=$URL/rpm
enabled=1
gpgcheck=$check
$trust
EOF
fi
