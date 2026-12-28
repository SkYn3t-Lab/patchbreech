#!/bin/sh
# End-to-end test of tools/docker/compose.yaml: a portal and its database in
# Docker, started by the commands docs/INSTALL.md gives.
#
#   sh tests/compose.sh /path/to/patchbreech
#
# The image is made here from the program given, as the Dockerfile's last
# stage makes it, and the file is used with that image, a name and a port of
# its own. It checks:
#
#   1. the two containers come up, and the administrator token can be copied
#      out and opens the portal
#   2. the portal does not run as root and cannot write outside its folders
#   3. an agent enrolls and what it reported is still there after both
#      containers were taken away and made anew
#   4. a backup can be made and copied out while the portal runs
#   5. a new administrator token can be made, with the portal stopped
#
# Needs a container engine with docker compose, and openssl and curl.
# Everything it makes is removed at the end. Installs nothing.
set -u
PB=${1:?usage: compose.sh /path/to/patchbreech}
FILE=$(dirname "$0")/../tools/docker/compose.yaml
PORT=${COMPOSE_TEST_PORT:-18680}
URL=http://127.0.0.1:$PORT
NAME=pbtest-compose
IMAGE=pbtest-compose:local
DIR=$(mktemp -d)
fails=0

cannot() {
	trap - EXIT
	rm -rf "$DIR"
	echo "CANNOT RUN: $1"
	exit 3
}
check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
dc() { docker compose -f "$DIR/portal/compose.yaml" --project-directory "$DIR/portal" -p $NAME "$@"; }
finish() {
	trap - EXIT
	[ $fails = 0 ] || dc logs --tail 30 2>&1 | cut -c1-300
	dc down -v --timeout 5 >/dev/null 2>&1
	docker image rm "$IMAGE" >/dev/null 2>&1
	rm -rf "$DIR"
	[ $fails = 0 ] && echo "PASS" || echo "$fails FAILED"
	exit $fails
}
[ -f "$FILE" ] || cannot "tools/docker/compose.yaml is not beside the tests"
docker compose version >/dev/null 2>&1 || cannot "there is no docker compose here"
docker image inspect postgres:18 >/dev/null 2>&1 || docker pull -q postgres:18 >/dev/null 2>&1 || cannot "the image postgres:18 could not be fetched"
trap finish EXIT

mkdir -p "$DIR/image/programs" "$DIR/image/data" "$DIR/image/tmp"
cp "$PB" "$DIR/image/patchbreech"
cp "$PB" "$DIR/image/programs/patchbreech-linux-amd64"
chmod 1777 "$DIR/image/tmp"
chmod 700 "$DIR/image/data"
cat >"$DIR/image/Dockerfile" <<'EOF'
FROM scratch
COPY tmp /tmp
COPY --chown=65532:65532 data /data
COPY patchbreech /patchbreech
COPY programs /programs
ENTRYPOINT ["/patchbreech"]
EOF
docker build -q -t "$IMAGE" "$DIR/image" >/dev/null 2>"$DIR/built" || cannot "the image could not be made: $(tail -1 "$DIR/built")"

# The words of docs/INSTALL.md, with the file as it is here.
mkdir -m 700 -p "$DIR/portal/secrets"
sed -e "s|ghcr.io/skyn3t-lab/patchbreech:latest|$IMAGE|" -e "s|127.0.0.1:8480:8480|127.0.0.1:$PORT:8480|" "$FILE" >"$DIR/portal/compose.yaml"
check "the image and the port are where this test changes them" "$(grep -c "$IMAGE\|127.0.0.1:$PORT:8480" "$DIR/portal/compose.yaml")" 2
p=$(openssl rand -hex 24)
printf '%s' "$p" >"$DIR/portal/secrets/password"
printf 'postgres://patchbreech:%s@database:5432/patchbreech?sslmode=disable' "$p" >"$DIR/portal/secrets/database"
chmod 644 "$DIR/portal/secrets/password" "$DIR/portal/secrets/database"

up() {
	dc up -d >"$DIR/up" 2>&1 || { sed 's/^/        /' "$DIR/up" | tail -5; return 1; }
	for _ in $(seq 1 60); do
		curl -s -o /dev/null --max-time 2 "$URL/" && return 0
		sleep 1
	done
	return 1
}
signin() { # token file, jar: the status of a page only somebody signed in sees
	curl -s -o /dev/null --max-time 20 -c "$2" --data-urlencode "token@$1" "$URL/login"
	curl -s -o /dev/null -w '%{http_code}' --max-time 20 -b "$2" "$URL/add"
}

echo "1. it starts"
up
check "the portal answers" "$?" 0
dc cp portal:/data/admin-token "$DIR/admin-token" >/dev/null 2>&1
check "the token opens it" "$(signin "$DIR/admin-token" "$DIR/jar")" 200

echo "2. what the portal may do"
c=$(dc ps -q portal)
check "it is not root" "$(ps -o uid= -p "$(docker inspect -f '{{.State.Pid}}' "$c")" | tr -d ' ')" 65532
check "its own files cannot be changed" "$(docker inspect -f '{{.HostConfig.ReadonlyRootfs}} {{.HostConfig.CapDrop}}' "$c")" "true [ALL]"

echo "3. it keeps what it knows"
page() { curl -s --max-time 20 -b "$DIR/jar" "$URL$1"; }
CSRF=$(page /add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
curl -s --max-time 20 -b "$DIR/jar" -d "csrf=$CSRF" "$URL/add" | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1 >"$DIR/enroll"
"$PB" agent --once --portal "$URL" --enroll-file "$DIR/enroll" --host "$DIR/no-engine" --state "$DIR/agent.json" >"$DIR/agent.log" 2>&1
devices() { page / | grep -o 'href="/devices/[0-9a-f]*"' | sort -u | wc -l | tr -d ' '; }
check "an agent enrolled" "$(devices)" 1
dc down --timeout 20 >/dev/null 2>&1
up
check "it starts again from nothing but its volumes" "$?" 0
check "the token still opens it" "$(signin "$DIR/admin-token" "$DIR/jar")" 200
check "the device is still there" "$(devices)" 1

echo "4. a backup"
dc exec -T portal /patchbreech portal backup --database-file /run/secrets/database /data/before-update >"$DIR/backup" 2>&1
check "one can be made" "$?" 0
dc cp portal:/data/before-update "$DIR/before-update" >/dev/null 2>&1
check "and copied out" "$([ -s "$DIR/before-update" ] && echo yes)" yes
[ $fails = 0 ] || cut -c1-300 "$DIR/backup" | tail -4

echo "5. a new administrator token"
dc stop --timeout 20 portal >/dev/null 2>&1
dc run --rm -T portal portal new-admin-token --database-file /run/secrets/database /data/new-token >"$DIR/new" 2>&1
check "one can be made" "$?" 0
[ $fails = 0 ] || cut -c1-300 "$DIR/new" | tail -4
up
dc cp portal:/data/new-token "$DIR/new-token" >/dev/null 2>&1
check "it opens the portal" "$(signin "$DIR/new-token" "$DIR/jar2")" 200
check "the old one does not" "$(signin "$DIR/admin-token" "$DIR/jar3")" 303
