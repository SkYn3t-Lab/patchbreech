#!/bin/sh
# End-to-end test of the update of pfSense. Run ON a throwaway machine that is
# behind (an earlier release or an earlier snapshot), as root. The machine is
# updated for real.
#
#   sh tests/system-pfsense.sh /path/to/patchbreech
#
set -u
PB=${1:?usage: system-pfsense.sh /path/to/patchbreech}
. "$(dirname "$0")/system-common.sh"
pb_need_root
command -v pfSense-upgrade >/dev/null || cannot "this is not pfSense"
pb_whole_system_test pfsense
