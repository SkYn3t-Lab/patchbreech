#!/bin/sh
# End-to-end test of dnf on OpenMandriva. Run ON a throwaway machine, as root.
# NAME is a package of which an older version OLD can still be installed.
#
#   sh tests/system-openmandriva.sh /path/to/patchbreech NAME OLD
#
set -u
PB=${1:?usage: system-openmandriva.sh /path/to/patchbreech NAME OLD}
NAME=${2:?name a package}
OLD=${3:?give an older version of it}
KIND=dnf
. "$(dirname "$0")/system-common.sh"
pb_need_root
grep -q '^ID="\{0,1\}openmandriva' /etc/os-release || cannot "this is not OpenMandriva"
have_version() { rpm -q --qf '%{VERSION}-%{RELEASE}' "$NAME" 2>/dev/null; }
dnf install -y "$NAME-$OLD" || dnf downgrade -y "$NAME-$OLD" || cannot "$NAME $OLD could not be installed"
NAME="$NAME.$(rpm -q --qf '%{ARCH}' "$NAME")"
have_version() { rpm -q --qf '%{VERSION}-%{RELEASE}' "${NAME%.*}" 2>/dev/null; }
pb_system_test "$(have_version)"
