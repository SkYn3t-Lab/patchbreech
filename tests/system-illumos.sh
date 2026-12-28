#!/bin/sh
# End-to-end test of the update of OmniOS, OpenIndiana or Solaris 11. Run ON a throwaway machine that is
# behind (an earlier release or an earlier snapshot), as root. The machine is
# updated for real.
#
#   sh tests/system-illumos.sh /path/to/patchbreech
#
set -u
PB=${1:?usage: system-illumos.sh /path/to/patchbreech}
. "$(dirname "$0")/system-common.sh"
pb_need_root
[ "$(uname -s)" = SunOS ] || cannot "this is not illumos or Solaris"
pb_whole_system_test ips
