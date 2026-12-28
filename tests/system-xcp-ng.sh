#!/bin/sh
# End-to-end test of yum on XCP-ng. Run ON a throwaway machine, as root.
# NAME is a package of which an older version OLD can still be installed.
#
#   sh tests/system-xcp-ng.sh /path/to/patchbreech NAME OLD
#
set -u
PB=${1:?usage: system-xcp-ng.sh /path/to/patchbreech NAME OLD}
NAME=${2:?name a package}
OLD=${3:?give an older version of it}
KIND=yum
. "$(dirname "$0")/system-common.sh"
pb_need_root
[ -e /etc/xensource-inventory ] || cannot "this is not XCP-ng"
have_version() { rpm -q --qf '%{VERSION}-%{RELEASE}' "$NAME" 2>/dev/null; }
yum install -y "$NAME-$OLD" || yum downgrade -y "$NAME-$OLD" || cannot "$NAME $OLD could not be installed"
NAME="$NAME.$(rpm -q --qf '%{ARCH}' "$NAME")"
have_version() { rpm -q --qf '%{VERSION}-%{RELEASE}' "${NAME%.*}" 2>/dev/null; }
pb_system_test "$(have_version)"
