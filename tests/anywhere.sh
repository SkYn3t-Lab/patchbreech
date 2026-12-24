#!/bin/sh
# Run ON a throwaway Linux machine whose account may use the container
# engine. End-to-end test of the two kinds of update that any Linux system
# can have beside its own packages: flatpaks, and containers on a Docker
# engine. On each family a real agent finds one of each and installs both
# from the portal.
#
#   sh tests/anywhere.sh /path/to/patchbreech [system...]
#
# Each "machine" is a container of that system with flatpak from its own
# packages, one small runtime from Flathub put back to an earlier build, and
# the engine's socket, through which its agent updates a container of the
# test's own. The program must be statically linked. Three systems are made
# ready at a time, each with at most 900 MB of memory. Everything is removed
# at the end. Takes about eight minutes for all of them.
# Systems: debian fedora alma leap tumbleweed arch alpine.
set -u
PB=$(readlink -f "${1:?usage: anywhere.sh /path/to/patchbreech [system...]}")
shift
[ $# -gt 0 ] || set -- debian fedora alma leap tumbleweed arch alpine
PORT=${ANYWHERE_TEST_PORT:-18520}
URL=http://127.0.0.1:$PORT
PRE=pbany-$$
APP=org.freedesktop.Platform.ffmpeg-full
BRANCH=24.08
OLD=alpine:3.20.0 LINE=alpine:3.20
fails=0
PID=
DIR=
check() { if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi; }
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 10 "$@"; }
docker info >/dev/null 2>&1 || { echo "CANNOT RUN: no container engine answers this account on this machine"; exit 3; }
[ "$(code "$URL/")" = 000 ] || { echo "CANNOT RUN: something already answers on port $PORT"; exit 3; }
. "$(dirname "$0")/database.sh"
pb_database
DIR=$(mktemp -d)
JAR=$DIR/cookies
finish() {
	docker ps -aq --filter "name=^$PRE-" | xargs -r docker rm -f >/dev/null 2>&1
	docker image rm "$PRE-app:1" >/dev/null 2>&1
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
state() { page "$1" | sed -n 's/.*<summary><strong>[^<]*<\/strong> <span class="label [a-z ]*">\([a-z]*\)<\/span>.*/\1/p' | head -1; }
settle() {
	n=0
	while [ $n -lt 300 ]; do
		case $(state "$1") in "" | queued | running | held) ;; *) return ;; esac
		sleep 2
		n=$((n + 2))
	done
}
offered() { page "/devices/$DEV" | grep -c "name=\"item\" value=\"$1|$2\""; }
inside() { docker exec "$PRE-$1" sh -c "$2" 2>/dev/null; }

# ready SYSTEM: the machine, with a flatpak and a container that are old.
ready() {
	case $1 in
	debian) image=debian:12 get="apt-get update && apt-get install -y --no-install-recommends flatpak ca-certificates" ;;
	fedora) image=fedora:42 get="dnf install -y --setopt=install_weak_deps=False flatpak" ;;
	alma) image=almalinux:9 get="dnf install -y --setopt=install_weak_deps=False flatpak" ;;
	leap) image=opensuse/leap:15.6 get="zypper -n install --no-recommends flatpak ca-certificates-mozilla" ;;
	tumbleweed) image=opensuse/tumbleweed get="zypper -n install --no-recommends flatpak ca-certificates-mozilla" ;;
	arch) image=archlinux:latest get="pacman -Syu --noconfirm flatpak" ;;
	alpine) image=alpine:3.21 get="apk add flatpak ca-certificates" ;;
	*) echo "no such system: $1"; return 1 ;;
	esac
	docker pull -q "$image" >/dev/null || return 1
	docker run -d --name "$PRE-$1" --hostname "any-$1" --network host --memory 900m --memory-swap 900m -e LC_ALL=C \
		-v "$PB":/patchbreech:ro -v /var/run/docker.sock:/var/run/docker.sock "$image" sleep 7200 >/dev/null || return 1
	docker exec "$PRE-$1" sh -c "$get" || return 1
	docker exec "$PRE-$1" sh -ec "
		flatpak remote-add --system --if-not-exists flathub https://dl.flathub.org/repo/flathub.flatpakrepo
		flatpak install --system -y --noninteractive flathub runtime/$APP/x86_64/$BRANCH
		was=\$(flatpak remote-info --system --log flathub runtime/$APP/x86_64/$BRANCH | sed -n 's/^ *Commit: *//p' | sed -n 2p)
		flatpak update --system -y --noninteractive --commit=\"\$was\" runtime/$APP/x86_64/$BRANCH
		flatpak list --system --all --columns=active | tail -1 >/was" || return 1
	docker run -d --name "$PRE-$1-app" --network none --memory 32m "$LINE" sleep 7200 >/dev/null
}

"$PB" portal --listen "127.0.0.1:$PORT" --data "$DIR/data" >"$DIR/portal.log" 2>&1 &
PID=$!
for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
	[ "$(code "$URL/login")" = 200 ] && break
	sleep 0.5
done
code -c "$JAR" --data-urlencode "token@$DIR/data/admin-token" "$URL/login" >/dev/null
CSRF=$(page /add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)

# The name of the line stands for its first release here, as on a machine
# that pulled it long ago. It is put back at the end.
docker pull -q "$OLD" >/dev/null && docker tag "$OLD" "$LINE" || { echo "CANNOT RUN: $OLD is not available"; exit 3; }

while [ $# -gt 0 ]; do
	some= pids=
	for _ in 1 2 3; do
		[ $# -gt 0 ] || break
		(ready "$1" >"$DIR/$1.out" 2>&1; echo $? >"$DIR/$1.ready") &
		some="$some $1" pids="$pids $!"
		shift
	done
	# shellcheck disable=SC2086 # one process for each
	wait $pids
	for one in $some; do
		echo "$one"
		if [ "$(cat "$DIR/$one.ready")" != 0 ]; then
			check "it could be made ready" no yes
			tail -5 "$DIR/$one.out" | cut -c1-240 | sed 's/^/        /'
			docker rm -f "$PRE-$one" "$PRE-$one-app" >/dev/null 2>&1
			continue
		fi
		curl -s -b "$JAR" -d "csrf=$CSRF" "$URL/add" | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1 >"$DIR/enroll"
		docker cp -q "$DIR/enroll" "$PRE-$one:/enroll" >/dev/null
		docker exec -d "$PRE-$one" sh -c "exec /patchbreech agent --portal $URL --enroll-file /enroll --state /agent.json --poll 2 --no-inside >/agent.log 2>&1"
		DEV=
		n=0
		while [ -z "$DEV" ] && [ $n -lt 300 ]; do
			DEV=$(page / | grep -o "href=\"/devices/[0-9a-f]*\"[^>]*>any-$one<" | head -1 | sed 's/.*devices\/\([0-9a-f]*\)".*/\1/')
			sleep 1
			n=$((n + 1))
		done
		JOB=$(post "/devices/$DEV/act" -d do=check)
		settle "$JOB"
		check "both are listed" "$(offered flatpak "$APP") $(offered container "$PRE-$one-app")" "1 1"
		JOB=$(post "/devices/$DEV/act" -d do=selected -d "item=flatpak|$APP" -d "item=container|$PRE-$one-app")
		settle "$JOB"
		check "the job is done" "$(state "$JOB")" "done"
		check "the flatpak is another build" "$(inside "$one" "flatpak list --system --all --columns=active | tail -1 | cmp -s - /was || echo yes")" yes
		check "the container runs the newer image" "$(docker exec "$PRE-$one-app" sh -c 'grep -qx 3.20.0 /etc/alpine-release || echo yes')" yes
		check "nothing is left of either" "$(offered flatpak "$APP") $(offered container "$PRE-$one-app")" "0 0"
		if [ "$(state "$JOB")" != "done" ]; then
			page "$JOB" | sed 's/<[^>]*>/ /g' | grep -iE 'could not|cannot|unable|failed|error|refus' | cut -c1-300 | head -8 | sed 's/^/        the job says: /'
			inside "$one" 'tail -12 /agent.log' | cut -c1-300 | sed 's/^/        the agent says: /'
		fi
		docker rm -f "$PRE-$one" "$PRE-$one-app" >/dev/null 2>&1
		docker tag "$OLD" "$LINE" # the update pulled the newer one
	done
done
docker pull -q "$LINE" >/dev/null
