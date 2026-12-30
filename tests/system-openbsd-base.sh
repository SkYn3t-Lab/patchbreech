#!/bin/sh
# End-to-end test of OpenBSD's patches for its base system (syspatch). Run ON a
# throwaway OpenBSD release that lacks some of them, as root. All of them are
# installed for real; restart the machine afterward.
#
#   sh tests/system-openbsd-base.sh /path/to/patchbreech
#
set -u
PB=${1:?usage: system-openbsd-base.sh /path/to/patchbreech}
. "$(dirname "$0")/system-common.sh"
pb_need_root
[ "$(uname -s)" = OpenBSD ] || cannot "this is not OpenBSD"
pb_whole_system_test syspatch
