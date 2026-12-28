#!/bin/sh
# End-to-end test of the update of OPNsense. Run ON a throwaway machine that is
# behind (an earlier release or an earlier snapshot), as root. The machine is
# updated for real.
#
#   sh tests/system-opnsense.sh /path/to/patchbreech
#
set -u
PB=${1:?usage: system-opnsense.sh /path/to/patchbreech}
. "$(dirname "$0")/system-common.sh"
pb_need_root
[ -x /usr/local/sbin/opnsense-version ] || cannot "this is not OPNsense"
pb_whole_system_test opnsense
