#!/bin/sh
# Test of the PostgreSQL client against real PostgreSQL servers.
#
#   go test -c -o /tmp/postgres.test ./internal/postgres
#   sh tests/postgres.sh /tmp/postgres.test [major version ...]
#
# With PATCHBREECH_PORTAL_TEST the tests of what the portal keeps in the
# database are run against each server too: the path of its test program,
# built the same way from ./internal/portal.
#
# For each version it starts the PostgreSQL project's own image in a
# throwaway container on a loopback port, with TLS on and a pg_hba.conf that
# asks different users to sign in different ways, runs the tests named
# TestPgLive in the test program against it, and removes the container.
# Without versions it tests the oldest and the newest major version the
# PostgreSQL project supports and one between, which on 2026-10-07 were 14,
# 18 and 16
# (https://www.postgresql.org/support/versioning/).
#
# The tests prove, on each server: signing in with SCRAM-SHA-256 and by
# trust, and a plain refusal of every other method; sslmode disable,
# require, verify-ca and verify-full; values of every supported type there
# and back; errors with their SQLSTATE; files of several statements;
# transactions; statements stopped by a deadline; the pool's limit and its
# recovery from connections the server ended; a restart of the server
# under a pool in use; a server frozen in mid-statement; and a soak of mixed
# work while connections are ended and the server is restarted and killed.
#
# POSTGRES_TEST_NAME (pbpg unless set) begins the names of the containers and
# of the directory under /tmp, and POSTGRES_TEST_PORT (18700) is the first
# port, so that two runs on one machine keep out of each other's way. It is
# below the ports a system gives to outgoing connections, one of which can
# otherwise hold the port at the moment the server is to listen on it.
# PATCHBREECH_PG_TEST_SOAK sets how long the soak at the end runs ("4m");
# it is 20 seconds without it.
#
# Needs a container engine and openssl. Exit status 3 and CANNOT RUN when
# either is missing or an image cannot be fetched.
set -u
BIN=${1:?usage: postgres.sh /path/to/postgres.test [major version ...]}
shift
[ $# -gt 0 ] || set -- 14 16 18
PORT=${POSTGRES_TEST_PORT:-18700}
NAME=${POSTGRES_TEST_NAME:-pbpg}
fails=0

cannot() {
	echo "CANNOT RUN: $1"
	exit 3
}
[ -x "$BIN" ] || cannot "$BIN is not a program. Build it with: go test -c -o $BIN ./internal/postgres"
command -v docker >/dev/null 2>&1 || cannot "no container engine (docker) on this machine"
docker info >/dev/null 2>&1 || cannot "the container engine does not answer this user"
command -v openssl >/dev/null 2>&1 || cannot "no openssl on this machine to make the server's certificate with"

DIR=$(mktemp -d "/tmp/$NAME-XXXXXX")
STARTED=""
finish() {
	for name in $STARTED; do docker rm -f -v "$name" >/dev/null 2>&1; done
	rm -rf "$DIR"
}
trap finish EXIT
trap 'exit 1' INT TERM

# A certificate authority and a server certificate made for 127.0.0.1 and
# no name, so that reaching the server as "localhost" is a wrong name.
mkdir "$DIR/server"
(
	cd "$DIR" || exit 1
	openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj "/CN=pbpg test authority" \
		-keyout ca.key -out server/ca.pem 2>/dev/null || exit 1
	openssl req -newkey rsa:2048 -nodes -subj "/CN=pbpg test server" \
		-keyout server/server.key -out server.csr 2>/dev/null || exit 1
	printf 'subjectAltName=IP:127.0.0.1\n' >san.cnf
	openssl x509 -req -in server.csr -CA server/ca.pem -CAkey ca.key -CAcreateserial \
		-days 2 -extfile san.cnf -out server/server.crt 2>/dev/null || exit 1
) || cannot "openssl could not make the test certificates"

# The first line that matches a connection decides how it signs in.
cat >"$DIR/server/pg_hba.conf" <<'EOF'
local     all all                trust
hostnossl all pbmd5     all      md5
hostnossl all pbclear   all      password
hostnossl all pbtrust   all      trust
hostssl   all pbtlsonly all      scram-sha-256
hostnossl all pbtlsonly all      reject
host      all all       all      scram-sha-256
EOF
chmod 755 "$DIR" "$DIR/server"
chmod 644 "$DIR/server/ca.pem" "$DIR/server/server.crt" "$DIR/server/pg_hba.conf"
PASSWORD=$(openssl rand -hex 16)

for version in "$@"; do
	name=$NAME-$version
	image=postgres:$version
	echo "PostgreSQL $version on 127.0.0.1:$PORT"
	docker pull -q "$image" >/dev/null 2>"$DIR/pull.err" || cannot "the image $image could not be fetched: $(tail -1 "$DIR/pull.err")"
	docker rm -f -v "$name" >/dev/null 2>&1
	# The server refuses a key that anyone but its own user can read.
	docker run --rm -v "$DIR/server:/c" "$image" sh -c 'chown postgres /c/server.key && chmod 600 /c/server.key' ||
		cannot "the server's key could not be handed to the container's postgres user"
	STARTED="$STARTED $name"
	docker run -d --name "$name" --memory 512m -e POSTGRES_PASSWORD="$PASSWORD" \
		-p "127.0.0.1:$PORT:5432" -v "$DIR/server:/etc/pbpg:ro" "$image" \
		-c ssl=on -c ssl_cert_file=/etc/pbpg/server.crt -c ssl_key_file=/etc/pbpg/server.key \
		-c hba_file=/etc/pbpg/pg_hba.conf >/dev/null || cannot "the container $name did not start"
	up=no
	for _ in $(seq 1 90); do
		# Over TCP: while the image sets the database up, its server
		# listens on a socket only.
		if docker exec "$name" pg_isready -q -h 127.0.0.1 2>/dev/null; then
			up=yes
			break
		fi
		sleep 1
	done
	if [ "$up" != yes ]; then
		docker logs "$name" 2>&1 | tail -20
		cannot "PostgreSQL $version did not come up within 90 seconds"
	fi

	PATCHBREECH_PG_TEST_ADDRESS="postgres://postgres:$PASSWORD@127.0.0.1:$PORT/postgres?sslmode=disable" \
		PATCHBREECH_PG_TEST_CA="$DIR/server/ca.pem" \
		PATCHBREECH_PG_TEST_RESTART="docker restart $name" \
		PATCHBREECH_PG_TEST_CRASH="docker kill -s KILL $name && docker start $name" \
		PATCHBREECH_PG_TEST_FREEZE="docker pause $name" \
		PATCHBREECH_PG_TEST_THAW="docker unpause $name" \
		PATCHBREECH_PG_TEST_MAJOR="$version" \
		sh -c '"$1" -test.run "^TestPgLive" -test.v -test.count=1 -test.timeout 40m || exit
			[ -z "$2" ] || "$2" -test.run "^TestPgLive" -test.v -test.count=1 -test.timeout 40m' - "$BIN" "${PATCHBREECH_PORTAL_TEST:-}" >"$DIR/out.$version" 2>&1
	status=$?
	grep -v '^=== ' "$DIR/out.$version" | sed 's/^/  /'
	if grep -q -- '--- SKIP' "$DIR/out.$version"; then
		echo "  FAIL  PostgreSQL $version: a test did not run"
		fails=$((fails + 1))
	elif [ "$status" -ne 0 ] || ! grep -q -- '^--- PASS: TestPgLive ' "$DIR/out.$version"; then
		echo "  FAIL  PostgreSQL $version (exit status $status)"
		fails=$((fails + 1))
		echo "  the server's last lines:"
		docker logs "$name" 2>&1 | tail -15 | sed 's/^/    /'
	else
		echo "  ok    PostgreSQL $version"
	fi
	docker rm -f -v "$name" >/dev/null 2>&1
	PORT=$((PORT + 1))
done

if [ "$fails" -ne 0 ]; then
	echo "postgres: $fails FAILED"
	exit 1
fi
echo "postgres: all passed"
