#!/bin/sh
# End-to-end test of xbps on Void Linux. Run ON a throwaway machine, as root.
# OLD is a folder that holds an older package of NAME as a repository (made
# with xbps-rindex -a); NAME must not be installed.
#
#   sh tests/system-void.sh /path/to/patchbreech NAME OLD
#
set -u
PB=${1:?usage: system-void.sh /path/to/patchbreech NAME OLD}
NAME=${2:?name a package}
OLD=${3:?give a folder that is a repository with an older version of it}
KIND=xbps
. "$(dirname "$0")/system-common.sh"
pb_need_root
command -v xbps-install >/dev/null || cannot "this is not Void Linux"
have_version() { xbps-query -p pkgver "$NAME" 2>/dev/null | sed "s/^$NAME-//"; }
[ -z "$(have_version)" ] || cannot "$NAME is installed already"
# From that folder alone (-i): while xbps itself has a newer version it refuses every
# other install from the usual repository, which the test leaves for patchbreech to meet.
xbps-install -y -i --repository="$OLD" "$NAME" || cannot "$NAME could not be installed from $OLD"
pb_system_test "$(have_version)"
