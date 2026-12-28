#!/bin/sh
# End-to-end test of portage on Gentoo. Run ON a throwaway machine, as root,
# with a synced repository. ATOM is category/name of a small package and OLD
# an older version of it that the repository still has; it must not be
# installed. It is compiled twice.
#
#   sh tests/system-gentoo.sh /path/to/patchbreech app-misc/NAME OLD
#
set -u
PB=${1:?usage: system-gentoo.sh /path/to/patchbreech category/name OLD}
NAME=${2:?name a package as category/name}
OLD=${3:?give an older version of it}
KIND=portage
. "$(dirname "$0")/system-common.sh"
pb_need_root
command -v emerge >/dev/null || cannot "this is not Gentoo"
have_version() { ls -d /var/db/pkg/"$NAME"-[0-9]* 2>/dev/null | sed "s|^/var/db/pkg/$NAME-||"; }
[ -z "$(have_version)" ] || cannot "$NAME is installed already"
# Not --oneshot: an update of everything has to include it.
emerge --ask=n "=$NAME-$OLD" || cannot "$NAME-$OLD could not be installed"
pb_system_test "$(have_version)"
