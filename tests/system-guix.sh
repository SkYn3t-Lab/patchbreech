#!/bin/sh
# End-to-end test of the update of Guix System. Run ON a throwaway machine that is
# behind (an earlier release or an earlier snapshot), as root. The machine is
# updated for real.
#
#   sh tests/system-guix.sh /path/to/patchbreech
#
set -u
PB=${1:?usage: system-guix.sh /path/to/patchbreech}
. "$(dirname "$0")/system-common.sh"
pb_need_root
grep -q "^ID=.\{0,1\}guix" /etc/os-release || cannot "this is not Guix System"
pb_whole_system_test guix-system
