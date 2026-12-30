#!/bin/sh
# End-to-end test of the packages of NetBSD (pkgin). Run ON a throwaway
# NetBSD machine with pkgin set up, as root. OLD is the file or address of an
# older package of NAME than the repository holds; NAME must not be installed.
#
#   sh tests/system-netbsd.sh /path/to/patchbreech NAME OLD
#
set -u
PB=${1:?usage: system-netbsd.sh /path/to/patchbreech NAME OLD}
NAME=${2:?name a package}
OLD=${3:?give the file or address of an older package of it}
KIND=pkgin
PATH=$PATH:/sbin:/usr/sbin:/usr/pkg/sbin:/usr/pkg/bin # a command over SSH has less than a login
. "$(dirname "$0")/system-common.sh"
pb_need_root
[ "$(uname -s)" = NetBSD ] || cannot "this is not NetBSD"
have_version() { pkg_info | awk '{print $1}' | sed -n "s/^$NAME-\([0-9][^-]*\)$/\1/p"; }
[ -z "$(have_version)" ] || cannot "$NAME is installed already"
pkg_add "$OLD" || cannot "$OLD could not be installed"
pb_system_test "$(have_version)"
