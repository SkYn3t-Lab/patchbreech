#!/bin/sh
# End-to-end test of the update of TrueNAS (CORE or SCALE). Run ON a throwaway machine that is
# behind (an earlier release or an earlier snapshot), as root. The machine is
# updated for real.
#
#   sh tests/system-truenas.sh /path/to/patchbreech
#
set -u
PB=${1:?usage: system-truenas.sh /path/to/patchbreech}
. "$(dirname "$0")/system-common.sh"
pb_need_root
command -v midclt >/dev/null || cannot "this is not TrueNAS"
pb_whole_system_test truenas
