#!/bin/sh
# End-to-end test of the packages of OpenBSD (pkg_add). Run ON a throwaway
# OpenBSD release, as root. NAME is a package that packages-stable holds a
# newer version of than the release does; it must not be installed.
#
#   sh tests/system-openbsd.sh /path/to/patchbreech NAME
#
set -u
PB=${1:?usage: system-openbsd.sh /path/to/patchbreech NAME}
NAME=${2:?name a package that packages-stable has a newer version of}
KIND=openbsd-pkg
. "$(dirname "$0")/system-common.sh"
pb_need_root
[ "$(uname -s)" = OpenBSD ] || cannot "this is not OpenBSD"
have_version() { pkg_info -qa | sed -n "s/^$NAME-\([0-9][^-]*\).*/\1/p"; }
[ -z "$(have_version)" ] || cannot "$NAME is installed already"
PKG_PATH=https://cdn.openbsd.org/pub/OpenBSD/$(uname -r)/packages/$(machine)/ pkg_add -I "$NAME" || cannot "the release's $NAME could not be installed"
# The kinds that only look are read too.
echo "syspatch lists: $(syspatch -c 2>&1 | tr '\n' ' ')"
pb_system_test "$(have_version)"
