#!/bin/sh
# End-to-end test of how the container updater reaches engines and
# registries, on a real Docker engine.
#
#   sh tests/engine.sh /path/to/patchbreech
#
# Starts a throwaway registry of its own that asks for a password and has a
# certificate from an authority made here, and a second Docker engine inside
# a container (docker:dind) that is reached over TLS. Then the program looks
# at throwaway containers and no others (every run has a scope of its own):
# a wrong password and an unknown authority are told; a new image that is
# too young is held back and then taken; nothing is pulled over the disk
# limit; and the second engine is read over TLS with a name in the log.
# Needs openssl, curl and a Docker that may start a privileged container.
set -u
PB=${1:?usage: engine.sh /path/to/patchbreech}
DIR=$(mktemp -d)
PRE=pbengine-$$
RPORT=${ENGINE_TEST_REGISTRY_PORT:-15443}
EPORT=${ENGINE_TEST_ENGINE_PORT:-12376}
IMAGE=localhost:$RPORT/$PRE:1
fails=0

check() { # description, output, pattern of grep -E
	if printf '%s\n' "$2" | grep -Eq "$3"; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want it like '$3'"; fails=$((fails + 1)); fi
}
cannot() { echo "CANNOT RUN: $1"; exit 3; }
finish() {
	docker rm -f "$PRE-app" "$PRE-app-patchbreech-old" "$PRE-registry" "$PRE-dind" >/dev/null 2>&1
	docker image rm -f "$IMAGE" "$PRE-v1" "$PRE-v2" >/dev/null 2>&1
	rm -rf "$DIR"
}

docker info >/dev/null 2>&1 || cannot "this test starts containers, and no container engine answers this account on this machine"
command -v openssl >/dev/null || cannot "this test makes certificates with openssl, which is not on this machine"
command -v curl >/dev/null || cannot "this test needs curl, which is not on this machine"
trap finish EXIT
for image in busybox:latest registry:2 httpd:2 docker:dind; do
	docker image inspect "$image" >/dev/null 2>&1 || docker pull -q "$image" >/dev/null 2>&1 || cannot "the image $image could not be pulled"
done

# An authority of its own and the registry's certificate.
mkdir -p "$DIR/certs.d/localhost:$RPORT" "$DIR/reg" "$DIR/dc" "$DIR/empty"
openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj /CN=pbengine-ca -keyout "$DIR/ca.key" -out "$DIR/certs.d/localhost:$RPORT/ca.crt" 2>/dev/null || cannot "openssl made no certificate"
openssl req -newkey rsa:2048 -nodes -subj /CN=localhost -keyout "$DIR/reg/key.pem" -out "$DIR/reg.csr" 2>/dev/null
printf 'subjectAltName=DNS:localhost,IP:127.0.0.1\nextendedKeyUsage=serverAuth\n' >"$DIR/ext"
openssl x509 -req -days 2 -in "$DIR/reg.csr" -CA "$DIR/certs.d/localhost:$RPORT/ca.crt" -CAkey "$DIR/ca.key" -CAcreateserial -extfile "$DIR/ext" -out "$DIR/reg/cert.pem" 2>/dev/null || cannot "openssl signed no certificate"

# The registry, with a password made for this run.
printf 'tester' >"$DIR/user"
openssl rand -hex 12 | tr -d '\n' >"$DIR/pass"
printf 'wrong' >"$DIR/wrong"
docker run --rm -i --entrypoint htpasswd httpd:2 -Bni tester <"$DIR/pass" >"$DIR/reg/htpasswd" || cannot "no password file could be made"
docker create --name "$PRE-registry" -p "127.0.0.1:$RPORT:5000" \
	-e REGISTRY_HTTP_TLS_CERTIFICATE=/reg/cert.pem -e REGISTRY_HTTP_TLS_KEY=/reg/key.pem \
	-e REGISTRY_AUTH=htpasswd -e REGISTRY_AUTH_HTPASSWD_REALM=test -e REGISTRY_AUTH_HTPASSWD_PATH=/reg/htpasswd \
	registry:2 >/dev/null && docker cp "$DIR/reg" "$PRE-registry:/reg" && docker start "$PRE-registry" >/dev/null || cannot "the registry did not start"
n=0
until curl -ks --max-time 3 -o /dev/null "https://localhost:$RPORT/v2/"; do
	n=$((n + 1)); [ $n -lt 30 ] || cannot "the registry did not answer"; sleep 1
done
DOCKER_CONFIG=$DIR/dc docker login -u tester --password-stdin "localhost:$RPORT" <"$DIR/pass" >/dev/null 2>&1 || cannot "the engine could not sign in to the registry"

# Two images under one tag, one after the other.
image() { printf 'FROM busybox:latest\nRUN echo %s >/version\n' "$1" | docker build -q -t "$PRE-$1" - >/dev/null || cannot "no image could be built"; }
push() { docker tag "$PRE-$1" "$IMAGE" && DOCKER_CONFIG=$DIR/dc docker push -q "$IMAGE" >/dev/null || cannot "the image could not be pushed"; }
image v1
push v1
docker run -d --name "$PRE-app" --label patchbreech.scope="$PRE" "$IMAGE" sleep 3600 >/dev/null || cannot "the container did not start"
image v2
push v2
docker tag "$PRE-v1" "$IMAGE"

run() { # options; the login comes from the files alone
	DOCKER_CONFIG=$DIR/empty "$PB" --run-once --scope "$PRE" --stop-timeout 1 --settle 3 --registry-host "localhost:$RPORT" "$@" 2>&1
}
login="--registry-user-file $DIR/user --registry-password-file $DIR/pass"

check "an unknown authority is told" "$(run $login --registry-certs "$DIR/empty" --monitor-only)" 'certificate'
check "a wrong password is told" "$(run --registry-user-file "$DIR/user" --registry-password-file "$DIR/wrong" --registry-certs "$DIR/certs.d" --monitor-only)" 'answered 401'
check "with authority and password the update is seen" "$(run $login --registry-certs "$DIR/certs.d" --monitor-only)" 'Available=1'
check "a young image is held back" "$(run $login --registry-certs "$DIR/certs.d" --min-age 3d)" 'waits until'
check "and the container keeps its image" "$(docker exec "$PRE-app" cat /version)" '^v1$'
check "nothing is pulled over the disk limit" "$(run $login --registry-certs "$DIR/certs.d" --disk-max 1B)" 'nothing is pulled'
check "without the wait it is taken" "$(DOCKER_CONFIG=$DIR/dc "$PB" --run-once --scope "$PRE" --stop-timeout 1 --settle 3 --registry-certs "$DIR/certs.d" --min-age 0 2>&1)" 'Updated=1'
check "and runs the new image" "$(docker exec "$PRE-app" cat /version)" '^v2$'

# A second engine, over TLS.
docker run -d --privileged --name "$PRE-dind" -e DOCKER_TLS_CERTDIR=/certs -p "127.0.0.1:$EPORT:2376" docker:dind >/dev/null || cannot "docker:dind did not start"
n=0
until docker exec "$PRE-dind" docker info >/dev/null 2>&1; do
	n=$((n + 1)); [ $n -lt 60 ] || cannot "the engine inside docker:dind did not answer"; sleep 1
done
docker cp "$PRE-dind:/certs/client" "$DIR/client" || cannot "the client certificates could not be copied"
docker save busybox:latest | docker exec -i "$PRE-dind" docker load >/dev/null || cannot "no image could be loaded into the second engine"
docker exec "$PRE-dind" docker run -d --name inner --label patchbreech.scope="$PRE" busybox:latest sleep 3600 >/dev/null || cannot "no container started in the second engine"
out=$(run --no-pull --host "here=unix:///var/run/docker.sock" --host "there=tcp://localhost:$EPORT,certs=$DIR/client")
check "the second engine is read over TLS" "$out" 'Engine=there Failed=0 Scanned=1'
check "and the first still is" "$out" 'Engine=here Failed=0 Scanned=1'
check "without certificates it is not" "$(run --no-pull --host "tcp://localhost:$EPORT")" 'Cannot reach'

if [ $fails -ne 0 ]; then echo "$fails check(s) failed"; exit 1; fi
echo "all checks passed"
