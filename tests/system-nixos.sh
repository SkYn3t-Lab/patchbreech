#!/bin/sh
# End-to-end test of the update of NixOS built from channels. Run ON a throwaway machine that is
# behind (an earlier release or an earlier snapshot), as root. The machine is
# updated for real.
#
#   sh tests/system-nixos.sh /path/to/patchbreech
#
set -u
PB=${1:?usage: system-nixos.sh /path/to/patchbreech}
. "$(dirname "$0")/system-common.sh"
pb_need_root
[ -e /etc/NIXOS ] && [ ! -e /etc/nixos/flake.nix ] || cannot "this is not NixOS built from channels"
pb_whole_system_test nixos
