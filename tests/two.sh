#!/bin/sh
# End-to-end test of what needs two devices, or something other than a
# package manager: a limit by another device's version, the order of tags in
# a job, a check tied to a package with its repair, a program from its
# maker's release page and a Git checkout.
#
#   sh tests/two.sh /path/to/patchbreech
#
# The two devices are throwaway containers of Debian on this machine's
# container engine, each with a real agent run as its root, against a portal
# on a loopback port with a database of its own. Their one package source is a
# repository this test makes. The program from a release page is the real
# gitleaks, from GitHub. Nothing on the machine itself is installed or
# changed. Takes about two minutes.
set -u
PB=$(readlink -f "${1:?usage: two.sh /path/to/patchbreech}")
PORT=${TWO_TEST_PORT:-18518}
URL=http://127.0.0.1:$PORT
PRE=pbtwo-$$
BASE=debian:bookworm-slim
OLDLEAKS=8.18.0
fails=0
PID=
check() { if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi; }
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 10 "$@"; }

for tool in curl dpkg-deb apt-ftparchive docker; do
	command -v "$tool" >/dev/null || { echo "CANNOT RUN: $tool is not installed"; exit 3; }
done
docker info >/dev/null 2>&1 || { echo "CANNOT RUN: no container engine answers this account on this machine"; exit 3; }
[ "$(code "$URL/")" = 000 ] || { echo "CANNOT RUN: something already answers on port $PORT"; exit 3; }
. "$(dirname "$0")/database.sh"
pb_database
DIR=$(mktemp -d)
chmod 755 "$DIR"
mkdir "$DIR/repository" "$DIR/build"
JAR=$DIR/cookies
finish() {
	if [ "$fails" != 0 ]; then
		for c in server agent; do docker exec "$PRE-$c" tail -25 /agent.log 2>/dev/null | cut -c1-300 | sed "s/^/        $c: /"; done
	fi
	docker rm -f "$PRE-server" "$PRE-agent" "$PRE-base" >/dev/null 2>&1
	docker image rm "$PRE" >/dev/null 2>&1
	[ -z "$PID" ] || { kill "$PID"; wait "$PID"; } 2>/dev/null
	pb_databases_drop
	rm -rf "$DIR"
	[ "$fails" = 0 ] && echo "all passed" || echo "$fails failed"
	exit "$fails"
}
trap finish EXIT

page() { curl -s --max-time 15 -b "$JAR" "$URL$1"; }
post() {
	path=$1
	shift
	curl -s --max-time 15 -b "$JAR" -o /dev/null -D - -d "csrf=$CSRF" "$@" "$URL$path" | tr -d '\r' | sed -n 's/^Location: //p'
}
on() { c=$1; shift; docker exec "$PRE-$c" "$@"; }
# runs: how each run of a job stands, in a line.
runs() { page "$1" | sed -n 's/.*<summary><strong>[^<]*<\/strong> <span class="label [a-z ]*">\([a-z]*\)<\/span>.*/\1/p' | tr '\n' ' '; }
settle() {
	n=0
	while [ $n -lt 150 ]; do
		case " $(runs "$1")" in " " | *" queued "* | *" running "* | *" held "* | *" waiting "*) ;; *) return ;; esac
		sleep 1
		n=$((n + 1))
	done
	echo "        still not done: $(runs "$1")"
}
job() { JOB=$(post /jobs -d when=now -d reboot=never "$@"); settle "$JOB"; }
scan() { JOB=$(post "/devices/$1/act" -d do=check); settle "$JOB"; }
# until <seconds> <what it should print> <command...>
until_is() { n=0 most=$1 want=$2; shift 2; while [ $n -lt "$most" ] && [ "$("$@")" != "$want" ]; do sleep 1; n=$((n + 1)); done; "$@"; }
has() { on "$1" dpkg-query -W -f '${Version}' "$2" 2>/dev/null; }
device() { page / | grep -o "href=\"/devices/[0-9a-f]*\"[^>]*>$1<" | head -1 | sed 's/.*devices\/\([0-9a-f]*\)".*/\1/'; }

deb() { # name, version
	d=$DIR/build/$1-$2
	mkdir -p "$d/DEBIAN" "$d/usr/share/$1"
	echo "$2" >"$d/usr/share/$1/version"
	printf 'Package: %s\nVersion: %s\nArchitecture: all\nMaintainer: Nobody <nobody@packages.example>\nDescription: made by a test of patchbreech\n' "$1" "$2" >"$d/DEBIAN/control"
	dpkg-deb --root-owner-group --build "$d" "$DIR/repository/$1_$2_all.deb" >/dev/null
}
publish() { (cd "$DIR/repository" && apt-ftparchive packages . >Packages); }

echo "1. two devices"
"$PB" portal --listen "127.0.0.1:$PORT" --data "$DIR/data" >"$DIR/portal.log" 2>&1 &
PID=$!
deb pbt-server 1.0
deb pbt-agent 1.0
publish
docker run --name "$PRE-base" "$BASE" sh -c 'apt-get update -qq && apt-get install -y -qq git ca-certificates curl && rm -rf /var/lib/apt/lists/* /etc/apt/sources.list.d/* && useradd -m app' >"$DIR/base.log" 2>&1 || { tail -3 "$DIR/base.log"; echo "CANNOT RUN: the image of the two devices could not be made"; exit 3; }
docker commit "$PRE-base" "$PRE" >/dev/null
for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
	[ "$(code "$URL/login")" = 200 ] && break
	sleep 0.5
done
code -c "$JAR" --data-urlencode "token@$DIR/data/admin-token" "$URL/login" >/dev/null
CSRF=$(page /add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
for c in server agent; do
	docker run -d --name "$PRE-$c" --hostname "pbt-$c-host" --network host --memory 512m -v "$DIR/repository:/repository:ro" -v "$PB:/usr/local/bin/patchbreech:ro" "$PRE" sleep 3000 >/dev/null
	on $c sh -c "echo 'deb [trusted=yes] file:/repository ./' >/etc/apt/sources.list && apt-get update -qq && apt-get install -y -qq pbt-$c" >/dev/null 2>&1
	curl -s -b "$JAR" -d "csrf=$CSRF" "$URL/add" | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1 | docker exec -i "$PRE-$c" sh -c 'cat >/enroll'
	docker exec -d "$PRE-$c" sh -c "exec patchbreech agent --portal $URL --enroll-file /enroll --state /var/lib/patchbreech/agent.json --poll 2 --allow-scripts --no-inside >/agent.log 2>&1"
done
check "each has its package at 1.0" "$(has server pbt-server) $(has agent pbt-agent)" "1.0 1.0"
SERVER=$(until_is 60 x device pbt-server-host >/dev/null; device pbt-server-host)
AGENT=$(until_is 1 x device pbt-agent-host)
check "both agents enrolled" "$([ -n "$SERVER" ] && [ -n "$AGENT" ] && echo yes)" yes

echo "2. a check tied to a package, with a repair"
post /scripts -d name=pbt-holds -d shell=sh --data-urlencode 'body=test -e /etc/pbt-ok && echo "it holds"' >/dev/null
post /scripts -d name=pbt-mend -d shell=sh --data-urlencode 'body=touch /etc/pbt-ok; echo "mended"' >/dev/null
script() { page /package-checks | grep -o "<option value=\"[0-9a-f]*\">$1<" | head -1 | cut -d'"' -f2; }
post /package-checks -d "name=The mark is there" -d 'package=pbt-agent*' -d "script=$(script pbt-holds)" -d "repair=$(script pbt-mend)" -d "device=$AGENT" >/dev/null
stands() { page "/devices/$AGENT" | sed -n '/id="package-checks"/,/<\/div>/p' | sed -n 's/.*<span class="label [a-z ]*">\([a-z ]*\)<\/span>.*/\1/p' | head -1; }
check "it did not hold, and was repaired" "$(until_is 40 repaired stands)" repaired
check "by its script" "$(on agent ls /etc/pbt-ok 2>&1)" /etc/pbt-ok
on agent rm /etc/pbt-ok

echo "3. never newer than something on another device"
deb pbt-server 2.0
deb pbt-agent 2.0
publish
post /settings/held -d pattern=pbt-agent -d "device=$AGENT" -d limit_name=pbt-server -d "limit_device=$SERVER" >/dev/null
scan "$AGENT" &
scan "$SERVER"
wait %2 2>/dev/null || sleep 2
job -d "title=The agent alone" -d "device=$AGENT" -d mode=match --data-urlencode 'match=pbt-*'
check "the agent stays at the version of its server" "$(has agent pbt-agent)" 1.0
check "and the job says why" "$(page "$JOB" | grep -c 'pbt-server')" 1

echo "4. a job over both, the server first"
for t in pbt-first pbt-second; do post /tags -d name=$t >/dev/null; done
post "/devices/$SERVER/tags" -d tag=pbt-first >/dev/null
post "/devices/$AGENT/tags" -d tag=pbt-second >/dev/null
job -d "title=Both in order" -d "device=$AGENT" -d "device=$SERVER" -d mode=match --data-urlencode 'match=pbt-*' --data-urlencode 'order=pbt-first, pbt-second'
check "both are at 2.0" "$(has server pbt-server) $(has agent pbt-agent)" "2.0 2.0"
put() { on "$1" stat -c %Y "/var/lib/dpkg/info/$2.list"; }
check "the server before the agent" "$([ "$(put server pbt-server)" -lt "$(put agent pbt-agent)" ] && echo yes)" yes
check "the package changed, so its check ran again and mended it" "$(until_is 40 /etc/pbt-ok on agent sh -c 'ls /etc/pbt-ok 2>/dev/null')" /etc/pbt-ok

echo "5. a program from its maker's release page"
on server sh -c "curl -fsSL --max-time 60 https://github.com/gitleaks/gitleaks/releases/download/v$OLDLEAKS/gitleaks_${OLDLEAKS}_linux_x64.tar.gz | tar -xz -C /usr/local/bin gitleaks"
check "an old one is there" "$(on server gitleaks version)" "$OLDLEAKS"
post /vendor-releases -d name=gitleaks -d path=/usr/local/bin/gitleaks -d version_args=version -d repo=gitleaks/gitleaks \
	--data-urlencode 'file=gitleaks_{version}_linux_x64.tar.gz' -d member=gitleaks --data-urlencode 'sum=gitleaks_{version}_checksums.txt' \
	--data-urlencode 'proof=gitleaks version' -d "device=$SERVER" >/dev/null
sleep 5
scan "$SERVER"
check "a newer one is pending" "$(page "/devices/$SERVER" | grep -c 'name="item" value="vendor-release|gitleaks"')" 1
job -d "title=gitleaks" -d "device=$SERVER" -d mode=all -d provider=vendor-release
NOW=$(on server gitleaks version)
check "it is installed" "$(printf '%s\n%s\n' "$OLDLEAKS" "$NOW" | sort -V | tail -1) $([ "$NOW" != "$OLDLEAKS" ] && echo newer)" "$NOW newer"
check "with the owner and rights it had" "$(on server stat -c '%a' /usr/local/bin/gitleaks)" 755

echo "6. a Git checkout of another account"
on agent su app -c 'cd && git config --global user.email a@example.com && git config --global user.name A && git init -q --bare -b main origin.git && git clone -q origin.git work 2>/dev/null && cd work && echo one >app && git add app && git commit -q -m one && git push -q origin HEAD:main && git clone -q ../origin.git ../live'
on agent git config --system patchbreech./home/app/live.follow main
on agent git config --system patchbreech./home/app/live.after 'cat app >/after'
on agent su app -c 'cd /home/app/work && echo two >app && git commit -q -a -m two && git push -q origin HEAD:main'
scan "$AGENT"
check "the new commit is pending" "$(page "/devices/$AGENT" | grep -c 'name="item" value="git|/home/app/live"')" 1
job -d "title=The checkout" -d "device=$AGENT" -d mode=all -d provider=git
check "it is there" "$(on agent cat /home/app/live/app)" two
check "what runs afterward has run" "$(on agent cat /after)" two
check "every file is still its owner's" "$(on agent find /home/app/live ! -user app | wc -l)" 0
