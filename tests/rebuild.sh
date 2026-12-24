#!/bin/sh
# End-to-end test of building an image again when the image it is built on
# has moved, on a real image from Docker Hub.
#
#   sh tests/rebuild.sh /path/to/patchbreech
#
# Needs Docker Compose. Gives the tag alpine:3.19 on this machine to the
# first Alpine 3.19, as it was the day such an image was built, and has
# Compose build three images on it. Then the program updates the throwaway
# containers of those and no other: one that must be built again and
# replaced; one whose program runs only on the old base, which must be put
# back with its image's name; one whose build fails, which must be left as
# it is. A fourth, built by hand, must be left alone with the reason. The tag
# alpine:3.19 is on the newest at the end. Takes about two minutes.
set -u
PB=${1:?usage: rebuild.sh /path/to/patchbreech}
DIR=$(mktemp -d)
PRE=pbbuild-$$
OLD=alpine:3.19.0
BASE=alpine:3.19
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
like() { # description, actual, pattern of grep -E
	if printf '%s\n' "$2" | grep -Eq "$3"; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want it like '$3'"; fails=$((fails + 1)); fi
}
finish() {
	for c in web falls broken hand; do
		docker rm -f "$PRE-$c" "$PRE-$c-patchbreech-old" >/dev/null 2>&1
		docker image rm -f "$PRE-$c" >/dev/null 2>&1
	done
	docker network rm "${PRE}_default" >/dev/null 2>&1
	docker pull -q "$BASE" >/dev/null 2>&1
	rm -rf "$DIR"
}

if ! docker info >/dev/null 2>&1; then
	echo "CANNOT RUN: this test starts containers, and no container engine answers this account on this machine"
	exit 3
fi
if ! docker compose version >/dev/null 2>&1; then
	echo "CANNOT RUN: this test needs Docker Compose, which is not on this machine"
	exit 3
fi
trap finish EXIT
if ! docker pull -q "$OLD" >/dev/null 2>&1 || ! docker tag "$OLD" "$BASE"; then
	echo "CANNOT RUN: the image $OLD could not be pulled"
	exit 3
fi
image() { docker inspect -f '{{.Image}}' "$PRE-$1" 2>/dev/null; }
state() { docker inspect -f '{{.State.Status}}' "$PRE-$1" 2>/dev/null; }
tagged() { docker image inspect -f '{{.Id}}' "$PRE-$1" 2>/dev/null; }
alpine() { docker exec "$PRE-$1" cat /etc/alpine-release 2>/dev/null; }
run() { "$PB" --run-once --settle 5 --cleanup=false "$@" "$PRE-web" "$PRE-falls" "$PRE-broken" "$PRE-hand" 2>&1; }

mkdir "$DIR/web" "$DIR/falls" "$DIR/broken"
cat >"$DIR/compose.yml" <<EOF
name: $PRE
services:
  web:
    container_name: $PRE-web
    image: $PRE-web
    mem_limit: 32m
    build:
      context: ./web
      args: {LINE: "3.19"}
  falls:
    container_name: $PRE-falls
    image: $PRE-falls
    mem_limit: 32m
    build: ./falls
  broken:
    container_name: $PRE-broken
    image: $PRE-broken
    mem_limit: 32m
    build: ./broken
EOF
# Two stages, and the version of the last in a variable.
cat >"$DIR/web/Dockerfile" <<EOF
ARG LINE=0
FROM $OLD AS made
RUN echo made > /made
FROM alpine:\${LINE}
COPY --from=made /made /made
CMD ["sleep", "600"]
EOF
cat >"$DIR/falls/Dockerfile" <<EOF
FROM $BASE
CMD ["sh", "-c", "grep -qx 3.19.0 /etc/alpine-release && exec sleep 600"]
EOF
cat >"$DIR/broken/Dockerfile" <<EOF
FROM $BASE
RUN grep -qx 3.19.0 /etc/alpine-release
CMD ["sleep", "600"]
EOF
if ! docker compose -f "$DIR/compose.yml" up -d --build >"$DIR/up.out" 2>&1; then
	tail -5 "$DIR/up.out"
	echo "CANNOT RUN: Docker Compose could not build and start the three"
	exit 3
fi
docker build -q -t "$PRE-hand" "$DIR/falls" >/dev/null 2>&1
docker run -d --name "$PRE-hand" --memory 32m --network none "$PRE-hand" >/dev/null
webWas=$(image web) fallsWas=$(image falls) brokenWas=$(image broken) handWas=$(image hand)
check "the three stand on the old base" "$(alpine web) $(alpine falls) $(alpine broken)" "3.19.0 3.19.0 3.19.0"

echo "1. a look changes nothing"
out=$(run --monitor-only)
for c in web falls broken; do
	like "$c: the base has moved" "$out" "Update available for $PRE-$c .*: $BASE, which it is built on, has moved"
done
like "why the one built by hand is left alone" "$out" "Skipping $PRE-hand .*not by Compose, so nothing says how"
check "nothing was built" "$(tagged web) $(tagged falls) $(tagged broken)" "$webWas $fallsWas $brokenWas"

echo "2. the updates"
before=$(docker ps -aq | wc -l)
out=$(run)
like "the container stands on the newer base" "$(alpine web)" '^3\.19\.[1-9][0-9]*$'
check "and runs" "$(state web)" running
check "on the image its name says" "$(image web)" "$(tagged web)"
check "with what the first stage made" "$(docker exec "$PRE-web" cat /made)" made
check "and the limit it had" "$(docker inspect -f '{{.HostConfig.Memory}}' "$PRE-web")" 33554432
like "one that does not stay up is said" "$out" "Unable to update container ..?/$PRE-falls.*the old container was put back"
check "and the old one runs again" "$(image falls) $(state falls)" "$fallsWas running"
check "and its image has its name back" "$(tagged falls)" "$fallsWas"
like "a build that fails is said" "$out" "Unable to update container ..?/$PRE-broken.*could not be built again"
check "and nothing of it changed" "$(image broken) $(tagged broken) $(state broken)" "$brokenWas $brokenWas running"
check "and the build left no container behind" "$(docker ps -aq | wc -l)" "$before"
check "nor of the one built by hand" "$(image hand) $(state hand)" "$handWas running"

echo "3. afterward"
out=$(run --monitor-only)
check "nothing more for the first" "$(printf '%s\n' "$out" | grep -c "Update available for $PRE-web ")" 0
was=$(image web)
docker compose -f "$DIR/compose.yml" up -d web >/dev/null 2>&1
check "Compose keeps it on that image" "$(image web) $(state web)" "$was running"

echo
if [ "$fails" -gt 0 ]; then echo "$fails FAILED"; exit 1; fi
echo "all passed"
