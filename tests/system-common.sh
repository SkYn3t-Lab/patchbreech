# The part the tests tests/system-*.sh share. It is read by them, not run.
#
# Each runs ON a throwaway machine of its system, as root. It puts one older
# package on the machine with the system's own tool, installs patchbreech
# Personal (no portal and no database is needed), has it find the update and
# install it, holds what it said against what the system's own tool says, and
# takes patchbreech off again.
#
# A test sets KIND, NAME and have_version (which prints the installed version
# of NAME as the system's tool names it) before calling pb_system_test.

fails=0
check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
cannot() { echo "CANNOT RUN: $1"; exit 3; }

ask() { "$PB" home "$@" --state "$DIR" --port "$port"; }

pb_log() { cat "$DIR/home.log" "$DIR"/logs/home-*.log 2>/dev/null | tail -40; }

# pb_up installs patchbreech Personal as a service of this machine. Where
# patchbreech says that the system takes its services from elsewhere (NixOS,
# Guix System, the appliances), the program is started by hand.
pb_up() {
	DIR=$(mktemp -d /var/tmp/pb-system.XXXXXX) || cannot "no folder under /var/tmp"
	port=${PORTAL_TEST_PORT:-18493}
	PID=
	if "$PB" install home --state "$DIR" --port "$port" >"$DIR/home.log" 2>&1; then
		trap '"$PB" uninstall home >/dev/null 2>&1; rm -rf "$DIR"' EXIT
		check "it is installed as a service" "$(grep -c 'is installed as a service of this machine' "$DIR/home.log")" 1
	else
		echo "  no service here: $(head -1 "$DIR/home.log")"
		grep -Eq 'cannot add one here|does not add a service' "$DIR/home.log" || { cat "$DIR/home.log"; fails=$((fails + 1)); }
		# With what a service has around it, which is a PATH and little else.
		env -i PATH="$PATH" "$PB" home --state "$DIR" --port "$port" >"$DIR/home.log" 2>&1 &
		PID=$!
		trap 'kill $PID 2>/dev/null; rm -rf "$DIR"' EXIT
	fi
	n=0
	while ! ask status >/dev/null 2>&1; do
		n=$((n + 1))
		[ $n -lt 60 ] || { pb_log; cannot "patchbreech home did not start"; }
		sleep 1
	done
}

pb_down() {
	[ $fails = 0 ] || pb_log
	if [ -z "$PID" ]; then
		check "the service is gone again" "$("$PB" uninstall home 2>&1 | grep -c 'is no longer a service of this machine')" 1
		sleep 2
		check "nothing answers any more" "$(ask status >/dev/null 2>&1 && echo yes)" ""
	fi
	echo
	[ $fails = 0 ] && echo "PASS" || echo "$fails FAILED"
	exit $((fails > 0))
}

pb_need_root() { [ "$(id -u)" = 0 ] || cannot "this test has to run as root"; }

pb_system_test() { # old version
	old=$1
	[ "$(have_version)" = "$old" ] || cannot "the older $NAME is not what is installed"
	pb_up
	echo "1. the update is found"
	ask check >/dev/null || { pb_log; fails=$((fails + 1)); }
	ask updates >"$DIR/updates"
	cat "$DIR/updates"
	check "the update of $NAME is listed" "$(grep -c "^$KIND|$NAME[[:space:]]" "$DIR/updates")" 1
	check "it names the version that is installed" "$(grep "^$KIND|$NAME[[:space:]]" "$DIR/updates" | grep -cF -- "$old")" 1
	echo "2. it is installed"
	ask install "$KIND|$NAME"
	check "the install ended well" "$?" 0
	new=$(have_version)
	check "the system's own tool shows another version" "$([ -n "$new" ] && [ "$new" != "$old" ] && echo yes)" yes
	check "that version is the one that was offered" "$(grep "^$KIND|$NAME[[:space:]]" "$DIR/updates" | grep -cF -- "$new")" 1
	ask check >/dev/null
	check "nothing of $NAME is left to update" "$(ask updates | grep -c "^$KIND|$NAME[[:space:]]")" 0
	pb_down
}

# For the systems that are updated as a whole (OPNsense, TrueNAS, NixOS and
# the like): the machine has to be behind already. The one update is found,
# installed, and not found again. Where installing it restarts the machine,
# run the last step again after the restart.
pb_whole_system_test() { # kind
	KIND=$1
	pb_up
	echo "1. the update is found"
	ask check >/dev/null || { pb_log; fails=$((fails + 1)); }
	ask updates >"$DIR/updates"
	cat "$DIR/updates"
	name=$(sed -n "s/^$KIND|\([^[:space:]]*\).*/\1/p" "$DIR/updates" | head -1)
	[ -n "$name" ] || cannot "there is nothing to update: use a machine that is behind"
	echo "2. it is installed"
	ask install "$KIND|$name"
	check "the install ended well" "$?" 0
	ask check >/dev/null
	check "nothing is left to update" "$(ask updates | grep -c "^$KIND|")" 0
	ask status | grep '^restart' | sed 's/^/  /'
	pb_down
}
