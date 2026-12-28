#!/bin/sh
# End-to-end test of pkg on DragonFly BSD. Run ON a throwaway machine, as
# root. OLD is the file or address of an older package of NAME than the
# repository holds; NAME must not be installed.
#
#   sh tests/system-dragonfly.sh /path/to/patchbreech NAME OLD
#
set -u
PB=${1:?usage: system-dragonfly.sh /path/to/patchbreech NAME OLD}
NAME=${2:?name a package}
OLD=${3:?give the file or address of an older package of it}
KIND=pkg
. "$(dirname "$0")/system-common.sh"
pb_need_root
[ "$(uname -s)" = DragonFly ] || cannot "this is not DragonFly BSD"
have_version() { pkg query %v "$NAME" 2>/dev/null; }
[ -z "$(have_version)" ] || cannot "$NAME is installed already"
pkg add "$OLD" || cannot "$OLD could not be installed"
pb_system_test "$(have_version)"
