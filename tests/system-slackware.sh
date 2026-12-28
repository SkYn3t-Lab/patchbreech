#!/bin/sh
# End-to-end test of slackpkg on Slackware. Run ON a throwaway machine, as
# root, with a mirror chosen and "slackpkg update" done. OLD is the .txz file
# of an older NAME than the mirror has; NAME must not be installed.
#
#   sh tests/system-slackware.sh /path/to/patchbreech NAME OLD
#
set -u
PB=${1:?usage: system-slackware.sh /path/to/patchbreech NAME OLD}
NAME=${2:?name a package}
OLD=${3:?give the file of an older package of it}
KIND=slackpkg
. "$(dirname "$0")/system-common.sh"
pb_need_root
command -v slackpkg >/dev/null || cannot "this is not Slackware"
have_version() { ls /var/log/packages/ | awk -F- -v n="$NAME" 'NF > 3 { m = $1; for (i = 2; i <= NF - 3; i++) m = m "-" $i; if (m == n) print $(NF - 2) "-" $NF }'; }
[ -z "$(have_version)" ] || cannot "$NAME is installed already"
installpkg "$OLD" || cannot "$OLD could not be installed"
pb_system_test "$(have_version)"
