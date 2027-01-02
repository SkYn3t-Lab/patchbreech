#!/bin/sh
# End-to-end test of following version tags, on real images from Docker Hub.
#
#   sh tests/tags.sh /path/to/patchbreech
#
# Starts four throwaway containers on this machine's container engine and
# has the program update those four and no other: one on a line of versions,
# whose tag must be written into its compose file; a database that may
# follow any version and must stay on its major one, with its data; one
# whose compose file does not say what it runs, which must be left alone;
# and one whose next version does not stay up, which must be put back, file
# and all. Where Docker Compose is installed the first is made by it, and
# afterward Compose must agree with what runs; elsewhere the test writes
# Compose's labels itself. Takes about a minute after the images are there.
set -u
PB=${1:?usage: tags.sh /path/to/patchbreech}
DIR=$(mktemp -d)
PRE=pbtags-$$
NET=$PRE-net
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
like() { # description, actual, pattern of grep -E
	if printf '%s\n' "$2" | grep -Eq "$3"; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want it like '$3'"; fails=$((fails + 1)); fi
}
finish() {
	for c in web db stray falls; do
		docker rm -f "$PRE-$c" "$PRE-$c-patchbreech-old" >/dev/null 2>&1
	done
	docker volume rm "$PRE-data" >/dev/null 2>&1
	# Compose makes one of its own beside it.
	docker network rm "$NET" "${PRE}_default" >/dev/null 2>&1
	rm -rf "$DIR"
}
trap finish EXIT

if ! docker info >/dev/null 2>&1; then
	echo "CANNOT RUN: this test starts containers, and no container engine answers this account on this machine"
	exit 3
fi
WEB=nginx:1.27.0-alpine
DB=postgres:17.0-alpine
FALLS=alpine:3.20.0
for image in $WEB $DB $FALLS; do
	if ! docker image inspect "$image" >/dev/null 2>&1 && ! docker pull -q "$image" >/dev/null 2>&1; then
		echo "CANNOT RUN: the image $image is not on this machine and could not be pulled"
		exit 3
	fi
done
image() { docker inspect -f '{{.Config.Image}}' "$PRE-$1" 2>/dev/null; }
state() { docker inspect -f '{{.State.Status}}' "$PRE-$1" 2>/dev/null; }
run() { "$PB" --run-once --settle 5 --cleanup=false "$@" "$PRE-web" "$PRE-db" "$PRE-stray" "$PRE-falls" 2>&1; }
labels() { # service, file
	echo "--label com.docker.compose.project=$PRE --label com.docker.compose.service=$1 --label com.docker.compose.project.working_dir=$DIR --label com.docker.compose.project.config_files=$2"
}

cat >"$DIR/compose.yml" <<EOF
# kept as it is
name: $PRE
services:
  web:
    container_name: $PRE-web
    image: $WEB   # the line 1.27
    mem_limit: 64m
    labels:
      patchbreech.follow: "1.27"
  db:
    image: postgres:\${PG_TAG:-1}
  falls:
    image: $FALLS
EOF
chmod 640 "$DIR/compose.yml"
printf 'PG_PASSWORD=not-a-secret\nPG_TAG=17.0-alpine\n' >"$DIR/.env"
echo 'services: {stray: {image: "nginx:1.27.0-alpine"}}' >"$DIR/stray.yml"
cp "$DIR/compose.yml" "$DIR/before.yml"

COMPOSE=
docker compose version >/dev/null 2>&1 && COMPOSE=yes
docker network create "$NET" >/dev/null
if [ -n "$COMPOSE" ]; then
	docker compose -f "$DIR/compose.yml" up -d web >/dev/null 2>&1
else
	# shellcheck disable=SC2046
	docker run -d --name "$PRE-web" --memory 64m $(labels web "$DIR/compose.yml") --label patchbreech.follow=1.27 "$WEB" >/dev/null
fi
# shellcheck disable=SC2046
docker run -d --name "$PRE-db" --memory 256m --network none -v "$PRE-data:/var/lib/postgresql/data" -e POSTGRES_HOST_AUTH_METHOD=trust $(labels db "$DIR/compose.yml") --label patchbreech.follow=any "$DB" >/dev/null
# shellcheck disable=SC2046
docker run -d --name "$PRE-stray" --memory 64m --network none $(labels stray "$DIR/stray.yml") --label patchbreech.follow=1.27 "$WEB" >/dev/null
# Its script ends at once on any Alpine but the first one.
# shellcheck disable=SC2046
docker run -d --name "$PRE-falls" --memory 32m --network none $(labels falls "$DIR/compose.yml") --label patchbreech.follow=3.20 "$FALLS" sh -c 'grep -qx 3.20.0 /etc/alpine-release && exec sleep 600' >/dev/null
for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
	docker exec "$PRE-db" psql -h /var/run/postgresql -U postgres -c 'create table if not exists kept as select 42 as n' >/dev/null 2>&1 && break
	sleep 1
done

echo "1. a look changes nothing"
out=$(run --monitor-only)
like "the update of the line is found" "$out" "Update available for $PRE-web .*: 1\.27\.[1-9][0-9]*-alpine;"
like "the database's own major version is found" "$out" "Update available for $PRE-db .*: 17\.[1-9][0-9]*-alpine;"
like "why one is left alone" "$out" "Skipping $PRE-stray: its new tag cannot be written where Docker Compose reads it: .*not written one below the other"
check "the container is as it was" "$(image web)" "$WEB"
check "the compose file is as it was" "$(cmp "$DIR/before.yml" "$DIR/compose.yml" && echo same)" same

echo "2. the updates"
out=$(run)
like "the container is on the newest of its line" "$(image web)" '^nginx:1\.27\.[1-9][0-9]*-alpine$'
check "and runs" "$(state web)" running
check "its compose file says so" "$(sed -n 's/^    image: \(nginx[^ ]*\)   # the line 1.27$/\1/p' "$DIR/compose.yml")" "$(image web)"
check "nothing else in that file changed" "$(diff "$DIR/before.yml" "$DIR/compose.yml" | grep -c '^>')" 1
check "nor who may read it" "$(stat -c %a "$DIR/compose.yml")" 640
like "the database moved within its major version" "$(image db)" '^postgres:17\.[1-9][0-9]*-alpine$'
check "its tag is in the environment file" "postgres:$(sed -n 's/^PG_TAG=//p' "$DIR/.env")" "$(image db)"
check "beside what was there" "$(sed -n 1p "$DIR/.env")" PG_PASSWORD=not-a-secret
for _ in 1 2 3 4 5 6 7 8 9 10; do
	kept=$(docker exec "$PRE-db" psql -h /var/run/postgresql -U postgres -Atc 'select n from kept' 2>/dev/null) && break
	sleep 1
done
check "and its data is there" "$kept" 42
check "the one Compose would take back is left alone" "$(image stray)" "$WEB"
like "a version that does not stay up is said" "$out" "Unable to update container ..?/$PRE-falls.*the old container was put back"
check "and the old one runs again" "$(image falls) $(state falls)" "$FALLS running"
check "and its file is as it was" "$(grep -c "^    image: $FALLS\$" "$DIR/compose.yml")" 1

echo "3. afterward"
out=$(run --monitor-only)
like "the next major version of the database is told of, not offered" "$out" "Skipping $PRE-db: it would take a database across a major version \(17\.[0-9]+-alpine to (1[89]|[2-9][0-9])"
check "nothing more for the first" "$(printf '%s\n' "$out" | grep -c "Update available for $PRE-web ")" 0
if [ -n "$COMPOSE" ]; then
	was=$(image web)
	docker compose -f "$DIR/compose.yml" up -d web >/dev/null 2>&1
	check "Compose keeps it on that version" "$(image web) $(state web)" "$was running"
fi

echo
if [ "$fails" -gt 0 ]; then echo "$fails FAILED"; exit 1; fi
echo "all passed"
