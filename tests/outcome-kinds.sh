#!/bin/sh
# Run ON a throwaway test machine, as root, against a portal that is
# somewhere else and reached at a loopback address. Proves, for one kind of
# package manager, what a job records when the install script of a package
# fails, with real packages, a real agent and a real portal: for apt, dnf,
# zypper, apk, pkg and pacman. tests/outcome.sh proves more of apt on a
# machine that has a database of its own; this is the same question asked
# of each kind the same way.
#
#   PB=/path/to/patchbreech URL=http://127.0.0.1:18490 TOKEN=/path/to/token JAR=/path/to/cookies \
#       sh tests/outcome-kinds.sh apt|dnf|zypper|apk|pkg|pacman
#
# PB is the program under test, built for this machine. URL is the portal.
# TOKEN is a file that holds a token which enrolls a machine there. JAR is
# a file of cookies that holds a signed-in session of that portal's
# administrator, as curl keeps them: with it the test asks for jobs and
# reads what they recorded, as a person at the pages would.
#
# The test makes packages of its own, patchbreech-test-good-<case> and
# patchbreech-test-broken-<case>, each one file under the system's share
# folder, in a repository of its own on this machine, and installs 1.0 of
# all of them. Then, a case at a time, it publishes 2.0 of that case's two
# packages, where the broken one's script fails, has an agent of the
# program under test report them and the portal run a job that installs
# them, and holds what the job recorded against what the package manager
# really did. The cases:
#
#   pre       the script that runs before the new files go on fails
#   post      the script that runs after they are on fails
#   conflict  (pacman only) a file of the new version is already on the
#             disk and belongs to no package
#
# pacman installs only everything that is pending, so its job is for every
# update, and the machine must have none pending of its own; for the length
# of the run its list of mirrors names a folder of the lists it already
# has, so that nothing new arrives. Both of pacman's settings files are put
# back at the end from copies kept beside the work folder.
#
# Tools the machine needs, which the test never installs: curl, and
#   apt      apt-ftparchive            apt-get install apt-utils
#   dnf      rpmbuild, createrepo_c    dnf -y install rpm-build createrepo_c
#   zypper   rpmbuild, createrepo_c    zypper --non-interactive install rpm-build createrepo_c
#   apk      abuild and its key tools  apk add abuild
#   pkg      nothing more
#   pacman   fakeroot, runuser         pacman -S --needed fakeroot util-linux
# One missing ends the test with CANNOT RUN and status 3.
#
# Everything is taken off at the end, however the test ends: the agent is
# stopped and its state removed, its device's access at the portal is
# ended (a portal has no way to remove the record at once: it goes with
# the portal, which is a throwaway), the account and key the test made
# there are removed, the packages, the repository and its settings are
# removed, and the installed packages are compared with what they were.
# The token and the cookies are read and never printed.
set -u
KIND=${1:?usage: outcome-kinds.sh apt|dnf|zypper|apk|pkg|pacman, with PB, URL, TOKEN and JAR in the environment}
P=patchbreech-test
WORK=/var/tmp/pb-outcome-$KIND
REPO=$WORK/repo
fails=0
AGENT=
DEV=
KEY=
CHANGED=
MADEDIR=
say() { printf '%s\n' "$*"; }
stop() { say "CANNOT RUN: $*"; exit 3; }
check() { if [ "$2" = "$3" ]; then say "  ok    $1"; else say "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi; }

[ -n "${PB:-}" ] && [ -x "$PB" ] || stop "PB does not name the program under test"
[ -n "${URL:-}" ] || stop "URL does not name the portal"
[ -n "${TOKEN:-}" ] && [ -s "$TOKEN" ] || stop "TOKEN does not name a file that holds a token to enroll with"
[ -n "${JAR:-}" ] && [ -s "$JAR" ] || stop "JAR does not name a file of cookies with a signed-in session of the portal"
[ "$(id -u)" = 0 ] || stop "the test installs packages and runs an agent that installs: run it as root"
command -v curl >/dev/null 2>&1 || stop "curl is not installed. Install it with this system's package manager (the package is named curl everywhere)"

need() { # the tools, then the command that installs them
	how=$1
	shift
	missing=""
	for tool in "$@"; do
		command -v "$tool" >/dev/null 2>&1 || missing="$missing $tool"
	done
	[ -z "$missing" ] || stop "missing:$missing. Install with: $how"
}

# What differs from one kind to the next: where a package's file goes, the
# cases, the name an update is reported under, how to build a package, how
# to publish what is built, how to install 1.0, and how to ask for the
# version of a package, list every package, remove some and clear up.
SHARE=/usr/share
CASES="pre post"
SUFFIX=""
rpmspec() { # name version fails
	spec=$WORK/$1-$2.spec
	{
		say "Name: $1"
		say "Version: $2"
		say "Release: 1"
		say "Summary: A made-up package for a test of failed installs"
		say "License: MIT"
		say "Vendor: patchbreech test"
		say "BuildArch: noarch"
		say ""
		say "%description"
		say "A made-up package. It holds one small file."
		say ""
		say "%install"
		say "mkdir -p %{buildroot}/usr/share/$1"
		say "echo $2 > %{buildroot}/usr/share/$1/version"
		say ""
		say "%files"
		say "/usr/share/$1"
		if [ -n "$3" ]; then
			say ""
			say "%$3"
			say "echo \"$1 $2: the $3 script wrote this to standard output\""
			say "echo \"$1 $2: the $3 script wrote this to standard error\" >&2"
			say "exit 1"
		fi
	} >"$spec"
	rpmbuild -bb --quiet --define "_topdir $WORK/rpmbuild" "$spec" >"$WORK/build.log" 2>&1 || { cat "$WORK/build.log"; say "the package $1 $2 could not be built"; exit 1; }
	mv "$WORK/rpmbuild/RPMS/noarch/$1-$2-1.noarch.rpm" "$REPO/"
}
case $KIND in
apt)
	need "apt-get install apt-utils" apt-get dpkg dpkg-deb dpkg-query apt-ftparchive
	LIST=/etc/apt/sources.list.d/$P.list
	[ ! -e "$LIST" ] || stop "$LIST is already there"
	[ -z "$(dpkg --audit 2>&1)" ] || stop "dpkg has a package on this machine whose installation did not finish (dpkg --audit says which), and the test must not be taken for its cause"
	build() {
		tree=$WORK/tree/$1-$2
		mkdir -p "$tree/DEBIAN" "$tree/usr/share/$1"
		say "$2" >"$tree/usr/share/$1/version"
		{
			say "Package: $1"
			say "Version: $2"
			say "Architecture: all"
			say "Maintainer: Patchbreech Test <test@example.invalid>"
			say "Section: misc"
			say "Priority: optional"
			say "Description: A made-up package for a test of failed installs"
			say " It holds one small file."
		} >"$tree/DEBIAN/control"
		if [ -n "${3:-}" ]; then
			{
				say "#!/bin/sh"
				say "echo \"$1 $2: the ${3}inst script wrote this to standard output\""
				say "echo \"$1 $2: the ${3}inst script wrote this to standard error\" >&2"
				say "exit 1"
			} >"$tree/DEBIAN/${3}inst"
			chmod 0755 "$tree/DEBIAN/${3}inst"
		fi
		dpkg-deb --build --root-owner-group "$tree" "$REPO/${1}_${2}_all.deb" >"$WORK/build.log" 2>&1 || { cat "$WORK/build.log"; say "the package $1 $2 could not be built"; exit 1; }
	}
	# The lists are refreshed for the test's own source alone, and what
	# the machine has of its other sources is neither fetched again nor
	# dropped.
	publish() { (cd "$REPO" && apt-ftparchive packages . >Packages) && apt-get update -o Dir::Etc::sourcelist="$LIST" -o Dir::Etc::sourceparts=- -o APT::Get::List-Cleanup=0; }
	listed() { apt-get -s -o Debug::NoLocking=true dist-upgrade 2>&1 | grep "^Inst $P"; }
	settle_repo() { say "deb [trusted=yes] file:$REPO ./" >"$LIST"; }
	first() { DEBIAN_FRONTEND=noninteractive apt-get -y install "$@"; }
	have() { dpkg-query -W -f='${Version}' "$1" 2>/dev/null; }
	all() { dpkg-query -W -f='${Package} ${Version} ${Status}\n' | sort; }
	ours() { dpkg-query -W -f='${Package}\n' "$P*" 2>/dev/null; }
	drop() { dpkg --purge --force-all "$@"; }
	clear_kind() {
		rm -f "$LIST" /var/lib/apt/lists/*pb-outcome-"$KIND"* /var/cache/apt/archives/"$P"-*
	}
	;;
dnf)
	need "dnf -y install rpm-build createrepo_c" dnf rpm rpmbuild createrepo_c
	SUFFIX=.noarch
	REPOFILE=/etc/yum.repos.d/$P.repo
	[ ! -e "$REPOFILE" ] || stop "$REPOFILE is already there"
	build() { rpmspec "$1" "$2" "${3:-}"; }
	publish() { createrepo_c --quiet "$REPO" && dnf -q makecache --refresh --repo "$P"; }
	listed() { dnf -q check-update --repo "$P" 2>&1 | grep "^$P"; }
	settle_repo() {
		{
			say "[$P]"
			say "name=patchbreech test"
			say "baseurl=file://$REPO"
			say "enabled=1"
			say "gpgcheck=0"
			say "metadata_expire=0"
		} >"$REPOFILE"
	}
	first() { dnf -y -q install --repo "$P" "$@"; }
	have() { rpm -q --qf '%{VERSION}' "$1" 2>/dev/null | grep -v 'not installed'; }
	all() { rpm -qa | sort; }
	ours() { rpm -qa "$P*"; }
	drop() { rpm -e --noscripts "$@"; }
	clear_kind() { rm -f "$REPOFILE"; rm -rf /var/cache/dnf/"$P"-* /var/cache/dnf/"$P".solv; }
	;;
zypper)
	need "zypper --non-interactive install rpm-build createrepo_c" zypper rpm rpmbuild createrepo_c
	REPOFILE=/etc/zypp/repos.d/$P.repo
	[ ! -e "$REPOFILE" ] || stop "$REPOFILE is already there"
	build() { rpmspec "$1" "$2" "${3:-}"; }
	publish() { unlocked; createrepo_c --quiet "$REPO" && zypper --non-interactive --quiet refresh "$P"; }
	listed() { unlocked; zypper --non-interactive --quiet list-updates -r "$P" 2>&1 | grep "$P"; }
	settle_repo() {
		{
			say "[$P]"
			say "name=patchbreech test"
			say "baseurl=dir://$REPO"
			say "type=rpm-md"
			say "enabled=1"
			say "autorefresh=1"
			say "gpgcheck=0"
		} >"$REPOFILE"
	}
	# Another zypper, such as the system's own refresh of its lists, holds
	# a lock that makes this one fail: it is waited for, five minutes long.
	unlocked() {
		waited=0
		while [ $waited -lt 300 ]; do
			holder=$(cat /run/zypp.pid 2>/dev/null)
			case $holder in "" | *[!0-9]*) return 0 ;; esac
			kill -0 "$holder" 2>/dev/null || return 0
			sleep 5
			waited=$((waited + 5))
		done
		stop "another program still holds zypper's lock after five minutes"
	}
	first() { unlocked; zypper --non-interactive --quiet install --from "$P" "$@"; }
	have() { rpm -q --qf '%{VERSION}' "$1" 2>/dev/null | grep -v 'not installed'; }
	all() { rpm -qa | sort; }
	ours() { rpm -qa "$P*"; }
	drop() { rpm -e --noscripts "$@"; }
	clear_kind() { rm -f "$REPOFILE"; rm -rf "/var/cache/zypp/raw/$P" "/var/cache/zypp/solv/$P" "/var/cache/zypp/packages/$P"; }
	;;
apk)
	need "apk add abuild" apk abuild abuild-keygen abuild-sign
	REPOLINE=$REPO/pbtest
	APKKEY=""
	! grep -q -x -F "$REPOLINE" /etc/apk/repositories || stop "/etc/apk/repositories already names $REPOLINE"
	build() {
		dir=$WORK/aports/pbtest/$1
		rm -rf "$dir"
		mkdir -p "$dir"
		install=""
		if [ -n "${3:-}" ]; then
			install="$1.$3-upgrade"
			{
				say "#!/bin/sh"
				say "echo \"$1 $2: the $3-upgrade script wrote this to standard output\""
				say "echo \"$1 $2: the $3-upgrade script wrote this to standard error\" >&2"
				say "exit 1"
			} >"$dir/$install"
		fi
		{
			say "# Maintainer: Patchbreech Test <test@example.invalid>"
			say "pkgname=$1"
			say "pkgver=$2"
			say "pkgrel=0"
			say "pkgdesc=\"A made-up package for a test of failed installs\""
			say "url=\"https://example.invalid/\""
			say "arch=\"noarch\""
			say "license=\"MIT\""
			say "options=\"!check\""
			say "install=\"$install\""
			say ""
			say "package() {"
			say "	mkdir -p \"\$pkgdir/usr/share/\$pkgname\""
			say "	echo \"\$pkgver\" > \"\$pkgdir/usr/share/\$pkgname/version\""
			say "}"
		} >"$dir/APKBUILD"
		(cd "$dir" && HOME=$WORK/home USER=root abuild -F -d -P "$REPO") >"$WORK/build.log" 2>&1 || { cat "$WORK/build.log"; say "the package $1 $2 could not be built"; exit 1; }
	}
	publish() { apk update -q; }
	listed() { apk list -u 2>&1 | grep "^$P"; }
	# apk takes packages only from a repository whose index is signed
	# with a key it trusts, and abuild checks the index it makes as it
	# builds: so the key is made, and trusted for the length of the run,
	# before the first package is built.
	trust_key() {
		HOME=$WORK/home USER=root abuild-keygen -a -n -q >"$WORK/keygen.log" 2>&1 || { cat "$WORK/keygen.log"; stop "abuild-keygen could not make a key to sign the packages with"; }
		for f in "$WORK"/home/.abuild/*.rsa.pub; do
			[ -e "$f" ] || stop "abuild-keygen made no public key"
			APKKEY=${f##*/}
			cp "$f" "/etc/apk/keys/$APKKEY" || stop "the key could not be put in /etc/apk/keys"
		done
	}
	settle_repo() { say "$REPOLINE" >>/etc/apk/repositories; }
	first() { apk add -q "$@"; }
	have() { apk info -v 2>/dev/null | sed -n "s/^$1-\([0-9][^-]*\)-r[0-9]*\$/\1/p"; }
	all() { apk info -v 2>/dev/null | sort; }
	ours() { apk info 2>/dev/null | grep "^$P"; }
	drop() { apk del -q "$@"; }
	clear_kind() {
		grep -v -x -F "$REPOLINE" /etc/apk/repositories >"$WORK.repositories" && cat "$WORK.repositories" >/etc/apk/repositories
		rm -f "$WORK.repositories"
		[ -z "$APKKEY" ] || rm -f "/etc/apk/keys/$APKKEY"
		for f in /var/cache/apk/*; do
			[ -e "$f" ] || continue
			grep -q -x -F "${f##*/}" "$WORK.cache" 2>/dev/null || rm -f "$f"
		done
		rm -f "$WORK.cache"
	}
	;;
pkg)
	need "(pkg is part of FreeBSD)" pkg
	pkg -N >/dev/null 2>&1 || stop "pkg is not set up on this system. Set it up with: pkg bootstrap -y"
	SHARE=/usr/local/share
	CONFDIR=/usr/local/etc/pkg/repos
	CONF=$CONFDIR/$P.conf
	[ ! -e "$CONF" ] || stop "$CONF is already there"
	build() {
		meta=$WORK/meta/$1-$2
		stage=$WORK/stage/$1-$2
		mkdir -p "$meta" "$stage/usr/local/share/$1"
		say "$2" >"$stage/usr/local/share/$1/version"
		say "share/$1/version" >"$meta/plist"
		{
			say "name: \"$1\""
			say "version: \"$2\""
			say "origin: \"misc/$1\""
			say "comment: \"A made-up package for a test of failed installs\""
			say "desc: \"A made-up package. It holds one small file.\""
			say "maintainer: \"test@example.invalid\""
			say "www: \"https://example.invalid/\""
			say "prefix: \"/usr/local\""
		} >"$meta/+MANIFEST"
		if [ -n "${3:-}" ]; then
			script=$meta/+POST_INSTALL
			[ "$3" != pre ] || script=$meta/+PRE_INSTALL
			{
				say "echo \"$1 $2: the $3-install script wrote this to standard output\""
				say "echo \"$1 $2: the $3-install script wrote this to standard error\" >&2"
				say "exit 1"
			} >"$script"
		fi
		pkg create -m "$meta" -p "$meta/plist" -r "$stage" -o "$REPO" >"$WORK/build.log" 2>&1 || { cat "$WORK/build.log"; say "the package $1 $2 could not be built"; exit 1; }
	}
	publish() { pkg repo -q "$REPO" && pkg update -q -f -r "$P"; }
	listed() { pkg rquery -r "$P" '%n-%v' 2>&1 | grep "^$P.*-2\.0"; }
	settle_repo() {
		if [ ! -d "$CONFDIR" ]; then
			mkdir -p "$CONFDIR"
			MADEDIR=yes
		fi
		{
			say "$P: {"
			say "  url: \"file://$REPO\","
			say "  enabled: yes,"
			say "  signature_type: \"none\""
			say "}"
		} >"$CONF"
	}
	first() { pkg install -y -q -r "$P" "$@"; }
	have() { pkg query '%v' "$1" 2>/dev/null; }
	all() { pkg query -a '%n-%v' | sort; }
	ours() { pkg query -g '%n' "$P*" 2>/dev/null; }
	drop() { pkg delete -y -f -q "$@"; }
	clear_kind() {
		rm -f "$CONF"
		[ -z "$MADEDIR" ] || rmdir "$CONFDIR" 2>/dev/null
		rm -rf "/var/db/pkg/repos/$P" "/var/db/pkg/repo-$P.sqlite"
	}
	;;
pacman)
	need "pacman -S --needed fakeroot util-linux" pacman makepkg repo-add repo-remove fakeroot runuser
	id nobody >/dev/null 2>&1 || stop "there is no user named nobody to build the packages as"
	CASES="pre post conflict"
	CONF=/etc/pacman.conf
	MIRRORLIST=/etc/pacman.d/mirrorlist
	SYNC=/var/lib/pacman/sync
	MIRROR=$WORK/mirror
	BUILD=$WORK/build
	! grep -q "^\[$P\]" "$CONF" || stop "$CONF already has a section [$P]"
	! grep -q '^[[:space:]]*Server[[:space:]]*=' "$CONF" || stop "$CONF names a server itself, which the list of mirrors cannot stand in for"
	! grep '^[[:space:]]*Include[[:space:]]*=' "$CONF" | grep -q -v "=[[:space:]]*$MIRRORLIST[[:space:]]*\$" || stop "$CONF includes a file other than $MIRRORLIST"
	[ -z "$(pacman -Qu 2>/dev/null | grep -v '\[ignored\]')" ] || stop "updates of this machine's own are pending, and a job for pacman installs everything. Upgrade the machine first."
	build() {
		dir=$BUILD/$1-$2
		mkdir -p "$dir" "$BUILD/home" "$BUILD/out"
		{
			say "pkgname=$1"
			say "pkgver=$2"
			say "pkgrel=1"
			say "pkgdesc=\"A made-up package for a test of failed installs\""
			say "arch=('any')"
			say "url=\"https://example.invalid/\""
			say "license=('MIT')"
			say "options=('!strip' '!debug')"
			if [ "${3:-}" = pre ] || [ "${3:-}" = post ]; then
				say "install=$1.install"
			fi
			say ""
			say "package() {"
			say "	mkdir -p \"\$pkgdir/usr/share/\$pkgname\""
			say "	echo \"\$pkgver\" > \"\$pkgdir/usr/share/\$pkgname/version\""
			if [ "${3:-}" = conflict ]; then
				say "	echo \"\$pkgver\" > \"\$pkgdir/usr/share/\$pkgname/claimed\""
			fi
			say "}"
		} >"$dir/PKGBUILD"
		if [ "${3:-}" = pre ] || [ "${3:-}" = post ]; then
			{
				say "${3}_upgrade() {"
				say "	echo \"$1 $2: the ${3}_upgrade function wrote this to standard output\""
				say "	echo \"$1 $2: the ${3}_upgrade function wrote this to standard error\" >&2"
				say "	return 1"
				say "}"
			} >"$dir/$1.install"
		fi
		# makepkg refuses to run as root.
		chown -R nobody "$BUILD"
		(cd "$dir" && runuser -u nobody -- env HOME="$BUILD/home" PKGDEST="$BUILD/out" makepkg -f --nodeps) >"$WORK/build.log" 2>&1 || { cat "$WORK/build.log"; say "the package $1 $2 could not be built"; exit 1; }
	}
	built() { # name version: the file makepkg made
		for f in "$BUILD/out/$1-$2-1-any.pkg.tar".*; do
			case $f in *.sig) ;; *) [ -e "$f" ] && say "$f" && return 0 ;; esac
		done
		return 1
	}
	# What is built at 2.0 goes into the repository a case at a time,
	# in the case's own turn (offer): a job for pacman takes everything.
	publish() { :; }
	listed() { tar -tf "$REPO/$P.db.tar.gz" 2>&1 | grep "^$P.*-2\.0-1/\$"; }
	offer() { # case
		g=$(built "$P-good-$1" 2.0)
		b=$(built "$P-broken-$1" 2.0)
		cp "$g" "$b" "$REPO/" && repo-add -q "$REPO/$P.db.tar.gz" "$REPO/${g##*/}" "$REPO/${b##*/}" >"$WORK/repo.log" 2>&1 || { cat "$WORK/repo.log"; say "the packages of the case $1 could not be published"; exit 1; }
		[ "$1" != conflict ] || say "not from a package" >"/usr/share/$P-broken-conflict/claimed"
	}
	withdraw() { # case
		repo-remove -q "$REPO/$P.db.tar.gz" "$P-good-$1" "$P-broken-$1" >/dev/null 2>&1
		rm -f "$REPO/$P-good-$1"-* "$REPO/$P-broken-$1"-*
		rm -rf "/usr/share/$P-broken-$1"
	}
	settle_repo() {
		mkdir -p "$MIRROR"
		for f in "$SYNC"/*.db; do
			[ -e "$f" ] && cp -p "$f" "$MIRROR/"
		done
		repo-add -q "$REPO/$P.db.tar.gz" >"$WORK/repo.log" 2>&1 || { cat "$WORK/repo.log"; say "the repository could not be made"; exit 1; }
		cp -p "$CONF" "$WORK.pacman.conf"
		cp -p "$MIRRORLIST" "$WORK.mirrorlist"
		CHANGED=yes
		say "Server = file://$MIRROR" >"$MIRRORLIST"
		{
			say ""
			say "[$P]"
			say "SigLevel = Optional TrustAll"
			say "Server = file://$REPO"
		} >>"$CONF"
	}
	first() {
		files=""
		for n in "$@"; do
			files="$files $(built "$n" 1.0)"
		done
		pacman -U --noconfirm $files
	}
	have() { pacman -Q "$1" 2>/dev/null | sed 's/.* \(.*\)-[0-9]*$/\1/'; }
	all() { pacman -Q | sort; }
	ours() { pacman -Qq 2>/dev/null | grep "^$P"; }
	drop() { pacman -Rns --noconfirm "$@"; }
	clear_kind() {
		rm -rf "/usr/share/$P-broken-conflict"
		if [ -n "$CHANGED" ]; then
			cp -p "$WORK.pacman.conf" "$CONF" && cp -p "$WORK.mirrorlist" "$MIRRORLIST" && rm -f "$WORK.pacman.conf" "$WORK.mirrorlist"
		fi
		rm -f "$SYNC/$P.db" "$SYNC/$P.db.sig" "$SYNC/$P.files" /var/cache/pacman/pkg/"$P"-*
		# The agent keeps lists of its own for pacman, apart from the
		# system's: the test's repository goes from those too.
		rm -f /var/lib/patchbreech-pacman/sync/"$P".*
	}
	;;
*)
	say "say apt, dnf, zypper, apk, pkg or pacman"
	exit 1
	;;
esac
[ -z "$(ours)" ] || stop "packages named $P* are already installed on this machine"
[ ! -e "$WORK" ] || stop "$WORK is already there, left by an earlier run"

# What the job is to record in each case, and what the package manager is
# then to have of the two packages: the good one's status and version, the
# broken one's, whether the step is failed, how the run ends, two pieces
# that the broken one's reason must have (how the install ended or that it
# is installed with a note, and the package manager's own line about the
# script), a piece of the good one's reason where it has one, and a piece
# of what the step itself says under its updates. From what each package
# manager really printed when these same packages were staged by hand.
expect() { # case
	b=$P-broken-$1
	NOTED="Installed. Its install script reported an error: "
	GWORDS=""
	case $KIND-$1 in
	apt-pre)
		# dpkg stops at the broken one before its files go on, and has
		# unpacked the good one by then and never sets it up.
		GOOD=failed GV=2.0 BROKEN=failed BV=1.0 STEP=failed RUN=failed
		W1="The install said: apt-get: exit status 100" W2="pre-installation script subprocess returned error exit status 1"
		GWORDS="dpkg has this package at 2.0 as unpacked: its installation did not finish. On the machine: dpkg --configure -a"
		OUT="apt: the install failed (apt-get: exit status 100). It printed, at the end:"
		;;
	apt-post)
		GOOD=installed GV=2.0 BROKEN=failed BV=2.0 STEP=failed RUN=failed
		W1="dpkg has this package at 2.0 as half-configured: its installation did not finish. On the machine: dpkg --configure -a" W2="post-installation script subprocess returned error exit status 1"
		OUT="apt: the install failed (apt-get: exit status 100). It printed, at the end:"
		;;
	dnf-pre)
		GOOD=installed GV=2.0 BROKEN=failed BV=1.0 STEP=failed RUN=failed
		W1="The install said: dnf: exit status 1" W2="Error in PREIN scriptlet in rpm package $b"
		OUT="dnf: the install failed (dnf: exit status 1). It printed, at the end:"
		;;
	dnf-post)
		GOOD=installed GV=2.0 BROKEN=installed BV=2.0 STEP=ok RUN=done
		W1=$NOTED W2="Error in POSTIN scriptlet in rpm package $b"
		OUT="dnf: $b.noarch is installed, and its install script reported an error: "
		;;
	zypper-pre)
		GOOD=failed GV=1.0 BROKEN=failed BV=1.0 STEP=failed RUN=failed
		W1="The install said: zypper: exit status 8" W2="error: %prein($b-2.0-1.noarch) scriptlet failed, exit status 1"
		GWORDS="Installation has been aborted as directed."
		OUT="zypper: the install failed (zypper: exit status 8). It printed, at the end:"
		;;
	zypper-post)
		GOOD=installed GV=2.0 BROKEN=installed BV=2.0 STEP=ok RUN=done
		W1=$NOTED W2="warning: %post($b-2.0-1.noarch) scriptlet failed, exit status 1"
		OUT="zypper: the install reported a failure, and every update it was asked for is on the machine."
		;;
	apk-pre | apk-post)
		GOOD=installed GV=2.0 BROKEN=failed BV=2.0 STEP=failed RUN=failed
		W1="apk has this package as broken: its installation did not finish. On the machine: apk fix $b, and read what it prints. The install said: apk: exit status 1"
		W2="ERROR: $b-2.0-r0.$1-upgrade: script exited with error 1"
		OUT="apk: the install failed (apk: exit status 1). It printed, at the end:"
		;;
	pkg-pre)
		GOOD=failed GV=1.0 BROKEN=failed BV=1.0 STEP=failed RUN=failed
		W1="The install said: pkg: exit status 3. Of this update it printed: " W2="pkg: PRE-INSTALL script failed"
		GWORDS="The install said: pkg: exit status 3. It printed, at the end: "
		OUT="pkg: the install failed (pkg: exit status 3). It printed, at the end:"
		;;
	pkg-post)
		GOOD=installed GV=2.0 BROKEN=installed BV=2.0 STEP=ok RUN=done
		W1=$NOTED W2="pkg: POST-INSTALL script failed"
		OUT="pkg: $b is installed, and its install script reported an error: "
		;;
	pacman-pre | pacman-post)
		GOOD=installed GV=2.0 BROKEN=installed BV=2.0 STEP=ok RUN=done
		W1=$NOTED W2="error: command failed to execute correctly"
		OUT="pacman: $b is installed, and its install script reported an error: "
		;;
	pacman-conflict)
		GOOD=failed GV=1.0 BROKEN=failed BV=1.0 STEP=failed RUN=failed
		W1="The install said: sh: exit status 1. Of this update it printed: " W2="$b: /usr/share/$b/claimed exists in filesystem"
		GWORDS="Errors occurred, no packages were upgraded."
		OUT="pacman: the install failed (sh: exit status 1). It printed, at the end:"
		;;
	esac
}

# ownlist: the command the product's scan lists updates with, run as the
# product runs it: the same words, the same four settings in the
# environment, nothing to read from, and a pipe to write to, which is no
# terminal.
ownlist() {
	case $KIND in
	apt) set -- apt-get -s -o Debug::NoLocking=true dist-upgrade ;;
	dnf) set -- dnf -q check-update ;;
	zypper) set -- zypper --non-interactive --quiet --no-refresh --xmlout list-updates ;;
	apk) set -- apk list -u ;;
	pkg) set -- pkg upgrade -n -U ;;
	pacman) set -- sh -c "if [ -d /var/lib/patchbreech-pacman/sync ]; then pacman -Qu --dbpath /var/lib/patchbreech-pacman; else pacman -Qu; fi" ;;
	esac
	say "        the scan's own command: $*"
	env LC_ALL=C LANG=C DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=a "$@" </dev/null 2>"$WORK/own.err" | cat >"$WORK/own.out"
	say "        it wrote $(wc -l <"$WORK/own.out" | tr -d ' ') lines to standard output and $(wc -l <"$WORK/own.err" | tr -d ' ') to standard error"
	head -5 "$WORK/own.err" | cut -c1-160 | sed 's/^/        standard error: /'
}
# evidence: what settles why a scan reported less than the package
# manager lists. For dnf, whose list the product reads a row of three
# fields at a time: how many lines are such rows, and every other line
# that is not empty, with its number, how many fields it has, and the
# line before and after it. For every kind: the lines that name the
# test's packages, with their numbers.
evidence() {
	ownlist
	if [ "$KIND" = dnf ]; then
		awk '{ l[NR] = $0; n[NR] = NF }
END {
	three = 0; empty = 0
	for (i = 1; i <= NR; i++) { if (n[i] == 3) three++; if (n[i] == 0) empty++ }
	print NR " lines: " three " of three fields, " empty " empty, " (NR - three - empty) " other"
	for (i = 1; i <= NR; i++) if (n[i] != 3 && n[i] > 0) {
		if (i > 1) print "  line " (i - 1) ": " substr(l[i - 1], 1, 160)
		print "  line " i " has " n[i] " fields: " substr(l[i], 1, 160)
		if (i < NR) print "  line " (i + 1) ": " substr(l[i + 1], 1, 160)
	}
}' "$WORK/own.out" | head -60 | sed 's/^/        /'
	fi
	grep -n "$P" "$WORK/own.out" | cut -c1-170 | head -12 | sed 's/^/        names the test: line /'
}

# unstaged <what went wrong> <what was printed>: the test's own staging
# failed, which is no finding about the product. It says so and ends, with
# everything removed, and nothing after it is tried.
unstaged() {
	say "NOT STAGED: $1"
	say "$2" | head -20 | cut -c1-300 | sed 's/^/        /'
	fails=$((fails + 1))
	exit 1
}

page() { curl -s --max-time 20 -b "$JAR" "$URL$1"; }
post() {
	path=$1
	shift
	set -- -d "csrf=$CSRF" "$@"
	curl -s --max-time 20 -b "$JAR" -o /dev/null -D - "$@" "$URL$path" | tr -d '\r' | sed -n 's/^Location: //p'
}
# How a run stands on its job's page, and waiting until it has ended.
state() { page "$1" | sed -n 's/.*<summary><strong>[^<]*<\/strong> <span class="label [a-z ]*">\([a-z-]*\)<\/span>.*/\1/p' | head -1; }
settle() {
	n=0
	while [ $n -lt "$2" ]; do
		case $(state "$1") in "" | queued | running | held) ;; *) return 0 ;; esac
		sleep 3
		n=$((n + 3))
	done
	return 1
}
# One update's line on a job's page, what it was recorded as, and whether
# a step of the job is failed. A name is reported with the processor it is
# for after it by some kinds, which SUFFIX holds.
row() { page "$1" | grep "<td><strong>$2$SUFFIX</strong></td>"; }
recorded() { row "$1" "$2" | sed -n 's/.*<span class="label [a-z ]*">\([a-z]*\)<\/span>.*/\1/p' | head -1; }
stepfailed() { if [ "$(page "$1" | grep -c '<p><span class="label [a-z ]*">failed</span> <strong>')" -ge 1 ]; then say failed; else say ok; fi; }
why() {
	say "        the run stands at: $(state "$1")"
	# Of the job's page only what the job recorded: each step, each update
	# under it, and what the step printed.
	page "$1" | grep -e '<p><span class="label' -e '<td><strong>' -e '<pre class="output' -A3 | grep -v -e '^--$' -e '<table' -e '<tbody' -e '</table' -e '</tbody' | sed -e 's/<[^>]*>/ /g' -e 's/^[ 	]*//' -e 's/  */ /g' | grep -v '^ *$' | head -30 | cut -c1-500 | sed 's/^/        the job says: /'
	tail -6 "$WORK/agent.log" | cut -c1-300 | sed 's/^/        the agent says: /'
}
scan() {
	JOB=$(post "/devices/$DEV/act" -d do=check)
	settle "$JOB" 300
	[ "$(state "$JOB")" = done ] || why "$JOB" >&2
	state "$JOB"
}
# A check that fails about one update prints all the job says of that
# update, and one that fails about the step prints what the step itself
# says, so that the failure can be read without the machine.
reason() { row "$1" "$2" | sed -e 's/<[^>]*>/ /g' -e 's/  */ /g' -e 's/^ *//' | cut -c1-900; }
stepsaid() { page "$1" | sed -n '/<pre class="output/,/<\/pre>/p' | sed -e 's/<[^>]*>//g' | grep -v '^ *$' | head -25 | cut -c1-400; }
icheck() { # description, got, want, the job, the update
	was=$fails
	check "$1" "$2" "$3"
	[ "$fails" = "$was" ] || reason "$4" "$5" | sed 's/^/        all the job says of it: /'
}
scheck() { # description, got, want, the job
	was=$fails
	check "$1" "$2" "$3"
	[ "$fails" = "$was" ] || stepsaid "$4" | sed 's/^/        the step says: /'
}
# reader: an account of the test's own and a key of it that reads devices,
# made once, for asking the API what a program is told.
reader() {
	[ -z "$KEY" ] || return 0
	curl -s -b "$JAR" -d "csrf=$CSRF" -d name=outcome-reader -d role=viewer -d password=reader-password-12345 -o /dev/null "$URL/accounts"
	curl -s -o /dev/null -c "$WORK/reader" -d name=outcome-reader -d token=reader-password-12345 "$URL/login"
	KEY=$(curl -s -b "$WORK/reader" -d "csrf=$(curl -s -b "$WORK/reader" "$URL/account" | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)" -d label=outcome -d ends=never -d where=all -d p_devices=read "$URL/account/keys" | sed -n 's/.*<pre class="once">\(pb_[0-9a-f_]*\)<.*/\1/p' | head -1)
}
# dnfrows <file>: the updates in what "dnf -q check-update" printed, counted
# apart from the product's own reading of it. A line that starts at the
# margin starts a row; a line that starts with a space belongs to the row
# above, which dnf has put on two lines; the rows end at the heading
# "Obsoleting Packages". Prints the number of rows and how many of them
# are on more than one line.
dnfrows() {
	awk '/^Obsoleting Packages/ { exit }
/^[^ \t]/ { rows++; open = 1; next }
/^[ \t]+[^ \t]/ { if (open) { wrapped++; open = 0 } }
END { print rows + 0, wrapped + 0 }' "$1"
}
offered() { page "/devices/$DEV?q=$P" | grep -c "name=\"item\" value=\"$KIND|$1$SUFFIX\""; }

# before: the installed packages as they are now, to compare with at the
# end. The test's own files beside the work folder go with it.
all >"$WORK.before" || stop "the installed packages could not be listed"
[ "$KIND" != apk ] || ls -1 /var/cache/apk 2>/dev/null >"$WORK.cache"
finish() {
	ended=$?
	trap - EXIT
	[ -z "$AGENT" ] || kill "$AGENT" 2>/dev/null
	[ -z "$AGENT" ] || wait "$AGENT" 2>/dev/null
	# The device's access is ended at the portal: its record there goes
	# with the portal itself, which is made for one run.
	[ -z "$DEV" ] || post "/devices/$DEV/revoke" >/dev/null
	# The account the test made to read the API with goes, and its key
	# with it. Nothing else of the portal's is touched.
	[ -z "$KEY" ] || post /accounts/outcome-reader/delete >/dev/null
	left=$(ours)
	[ -z "$left" ] || drop $left >/dev/null 2>&1
	clear_kind
	rm -rf "$WORK"
	all >"$WORK.after"
	if cmp -s "$WORK.before" "$WORK.after" && [ -z "$(ours)" ]; then
		say "AS BEFORE: the agent is stopped and its state gone, its device's access is ended, and the installed packages and the repository settings are what they were"
	else
		say "NOT AS BEFORE: the installed packages differ from what they were"
		diff "$WORK.before" "$WORK.after" | head -20
		fails=$((fails + 1))
	fi
	rm -f "$WORK.before" "$WORK.after"
	# A test that was stopped before its end has not passed, whatever it
	# had checked until then; one that lacked a tool says so by its status.
	[ "$ended" != 3 ] || exit 3
	if [ "$ended" != 0 ] && [ "$fails" = 0 ]; then
		fails=1
		say "the test ended before its end, with status $ended"
	fi
	[ "$fails" = 0 ] && say "all passed" || say "$fails failed"
	exit "$fails"
}
trap finish EXIT
trap 'exit 143' INT TERM HUP
mkdir -p "$REPO" "$WORK/home"

say "1. the packages at 1.0, in a repository of the test's own"
[ "$KIND" != apk ] || trust_key
names=""
for c in $CASES; do
	build "$P-good-$c" 1.0
	build "$P-broken-$c" 1.0
	names="$names $P-good-$c $P-broken-$c"
	if [ "$KIND" = pacman ]; then
		build "$P-good-$c" 2.0
		build "$P-broken-$c" 2.0 "$c"
	fi
done
settle_repo
publish >"$WORK/publish.log" 2>&1 || unstaged "publishing the packages at 1.0 ended with an error. It printed:" "$(cat "$WORK/publish.log")"
first $names >"$WORK/install.log" 2>&1 || { cat "$WORK/install.log"; say "version 1.0 could not be installed"; exit 1; }
got=""
for c in $CASES; do
	got="$got$(have "$P-good-$c") $(have "$P-broken-$c") "
done
check "every package is installed at 1.0" "$(say "$got" | tr ' ' '\n' | grep -c '^1\.0$') of $(say "$names" | wc -w | tr -d ' ')" "$(say "$names" | wc -w | tr -d ' ') of $(say "$names" | wc -w | tr -d ' ')"

say "2. an agent of the program under test, enrolled at the portal"
CSRF=$(page /add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
check "the portal answers the session it was given" "$(say "$CSRF" | grep -c '^[0-9a-f][0-9a-f]*$')" 1
"$PB" agent --portal "$URL" --enroll-file "$TOKEN" --state "$WORK/agent.json" --poll 2 >"$WORK/agent.log" 2>&1 &
AGENT=$!
me=$(uname -n)
n=0
while [ -z "$DEV" ] && [ $n -lt 180 ]; do
	DEV=$(page "/?q=${me%%.*}" | sed -n 's/.*href="\/devices\/\([0-9a-f]*\)".*/\1/p' | head -1)
	sleep 2
	n=$((n + 2))
done
check "the machine is listed" "${#DEV}" 12
[ -n "$DEV" ] || { tail -6 "$WORK/agent.log" | cut -c1-300 | sed 's/^/        the agent says: /'; exit 1; }

part=2
for c in $CASES; do
	part=$((part + 1))
	expect "$c"
	good=$P-good-$c
	broken=$P-broken-$c
	say "$part. the case $c: a job installs $good and $broken"
	if [ "$KIND" = pacman ]; then
		offer "$c"
	else
		build "$good" 2.0
		build "$broken" 2.0 "$c"
		publish >"$WORK/publish.log" 2>&1 || unstaged "publishing 2.0 of the case's packages ended with an error. It printed:" "$(cat "$WORK/publish.log")"
	fi
	# The package manager itself must list both at 2.0 before anything is
	# asked of the agent: a case whose packages are not there to be
	# installed proves nothing of the product.
	[ "$(listed | grep -c -e "$good" -e "$broken")" -ge 2 ] || unstaged "this machine's own package manager does not list 2.0 of both packages after they were published. It lists of them:" "$(listed)"
	check "the lists are refreshed and the machine checked" "$(scan)" done
	check "both updates are offered" "$(offered "$good") $(offered "$broken")" "1 1"
	if [ "$(offered "$good") $(offered "$broken")" != "1 1" ]; then
		# Staged, and not reported: that is the product's, and a job
		# for updates the device does not list would prove nothing.
		say "        the package manager itself lists both at this moment, and the agent's scan reported neither:"
		listed | cut -c1-200 | sed 's/^/        it lists: /'
		evidence
		tail -6 "$WORK/agent.log" | cut -c1-300 | sed 's/^/        the agent says: /'
		say "STOPPED: no job is run for the case $c, and the cases after it are not tried"
		exit 1
	fi
	if [ "$KIND" = dnf ] && [ "$part" = 3 ]; then
		# Every update dnf lists is reported, and not only the test's
		# two: dnf puts a row whose name or version is too long for its
		# column on two lines, and a scan that misread one lost every
		# update after it. The machine's own list is counted here by
		# dnfrows, and the scan's by the API's answer about the device,
		# which gives each update with its kind.
		env LC_ALL=C LANG=C DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=a dnf -q check-update </dev/null 2>/dev/null | cat >"$WORK/dnf.list"
		set -- $(dnfrows "$WORK/dnf.list")
		reader
		reported=$(curl -s --max-time 30 -H "Authorization: Bearer $KEY" "$URL/api/v2/devices/$DEV" | grep -o '"kind": *"dnf"' | wc -l | tr -d ' ')
		say "        dnf lists $1 updates, $2 of them on two lines; the scan reported $reported of the kind dnf"
		check "the scan reported every update dnf lists" "$reported" "$1"
		[ "$2" != 0 ] || say "  NOT SHOWN: no row of dnf's list is on two lines at this moment, so this count says nothing of such rows"
	fi
	if [ "$KIND" = pacman ]; then
		JOB=$(post /jobs -d "title=The case $c" -d "device=$DEV" -d mode=all -d when=now -d reboot=never)
	else
		JOB=$(post /jobs -d "title=The case $c" -d "device=$DEV" -d mode=match --data-urlencode "match=$P-*-$c*" -d when=now -d reboot=never)
	fi
	settle "$JOB" 300 || why "$JOB" >&2
	check "on the machine: the good one at $GV, the broken one at $BV" "$(have "$good") / $(have "$broken")" "$GV / $BV"
	icheck "the good one is recorded as $GOOD" "$(recorded "$JOB" "$good")" "$GOOD" "$JOB" "$good"
	icheck "the broken one is recorded as $BROKEN" "$(recorded "$JOB" "$broken")" "$BROKEN" "$JOB" "$broken"
	icheck "what the job says of the broken one has how it ended, and the package manager's own line about the script" "$(row "$JOB" "$broken" | grep -c -F "$W1") $(row "$JOB" "$broken" | grep -c -F "$W2")" "1 1" "$JOB" "$broken"
	icheck "and the script's own words" "$(row "$JOB" "$broken" | grep -c 'wrote this to standard error')" "$([ "$KIND-$c" = pacman-conflict ] && say 0 || say 1)" "$JOB" "$broken"
	if [ -n "$GWORDS" ]; then
		icheck "what it says of the good one tells why that one failed too" "$(row "$JOB" "$good" | grep -c -F "$GWORDS")" 1 "$JOB" "$good"
	else
		icheck "it says nothing more of the good one" "$(row "$JOB" "$good" | grep -c '<span class="meta"></span>')" 1 "$JOB" "$good"
	fi
	scheck "the step says it under its updates" "$([ "$(page "$JOB" | grep -c -F "$OUT")" -ge 1 ] && say said)" said "$JOB"
	scheck "the step is $STEP and the run ended $RUN" "$(stepfailed "$JOB") $(state "$JOB")" "$STEP $RUN" "$JOB"
	[ "$(state "$JOB")" = "$RUN" ] && [ "$(recorded "$JOB" "$broken")" = "$BROKEN" ] || why "$JOB"
	# Where the install leaves a package whose installation did not finish,
	# the device says so itself after a check: which package, at what
	# version, in whose word and with what to run. For apk that is the
	# broken one in both cases. For apt it is the broken one when its
	# script fails after the files are on, and the good one when the
	# broken one's script fails before: dpkg had unpacked it by then.
	left=""
	case $KIND-$c in
	apk-*) left=$broken at=2.0-r0 who=apk as=broken run="apk fix $broken" after="0 0" ;;
	apt-post) left=$broken at=2.0 who=dpkg as=half-configured run="dpkg --configure -a" after="0 0" ;;
	apt-pre) left=$good at=2.0 who=dpkg as=unpacked run="dpkg --configure -a" after="0 1" ;;
	esac
	if [ -n "$left" ]; then
		check "a check afterward finishes, and offers what is still to install and no more (the good one, the broken one)" "$(scan) $(offered "$good") $(offered "$broken")" "done $after"
		check "the top of the device's page names the package left unfinished, with the state it is in and what to run" "$(page "/devices/$DEV" | grep -c -F "The installation of <code>$left</code> $at did not finish: $who has it as $as. On the machine, run <code class=\"keep\">$run</code> and read what it prints.")" 1
		check "the page counts it by itself, and does not say that nothing is pending" "$(page "/devices/$DEV" | grep -c 'The installation of 1 package did not finish\.') $(page "/devices/$DEV" | grep -c 'Nothing is pending')" "1 0"
		check "the device is not among the ones that are up to date" "$(page "/?of=state:current" | grep -c "href=\"/devices/$DEV\"")" 0
		reader
		answer=$(curl -s --max-time 20 -H "Authorization: Bearer $KEY" "$URL/api/v2/devices/$DEV" | tr -d ' \n')
		check "the API counts one package that did not finish, and names it under unfinished_packages" "$(say "$answer" | grep -c '"unfinished":1[,}]') $(say "$answer" | grep -c "\"unfinished_packages\":\[{[^]]*\"name\":\"$left\"")" "1 1"
	fi
	# This case's packages go, so that the next starts with nothing left
	# half done.
	drop "$good" "$broken" >/dev/null 2>&1
	[ "$KIND" != pacman ] || withdraw "$c"
	check "the case's packages are off the machine again" "$(have "$good")$(have "$broken")" ""
done

part=$((part + 1))
say "$part. taken off the machine"
check "before: the agent runs, and the test's packages of no case are left" "$(kill -0 "$AGENT" 2>/dev/null && say runs) $(ours | wc -l | tr -d ' ')" "runs 0"
