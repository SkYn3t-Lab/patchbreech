#!/bin/sh
# End-to-end test of the container updater on a real Podman engine.
#
#   sh tests/podman.sh /path/to/patchbreech
#
# Run as a person (rootless) who has a systemd session. Starts a throwaway
# registry, a Podman API socket of its own, one plain container, one in a pod
# and one that a Quadlet file runs, each on an image that then gets a newer
# version. Looked for: the plain one is made again, the one in the pod is
# listed with the reason and left, and the Quadlet one is updated by its unit.
# Needs Podman 4.4 or later (Quadlet). Looks at these containers alone.
set -u
PB=${1:?usage: podman.sh /path/to/patchbreech}
DIR=$(mktemp -d)
PRE=pbpodman$$
RPORT=${PODMAN_TEST_REGISTRY_PORT:-15444}
IMAGE=localhost:$RPORT/$PRE:1
RUN=${XDG_RUNTIME_DIR:-/run/user/$(id -u)}
SOCK=$RUN/podman/podman.sock
UNIT=${XDG_CONFIG_HOME:-$HOME/.config}/containers/systemd/$PRE-unit.container
PLAIN=$HOME/.config/containers/registries.conf.d/$PRE.conf
fails=0
started_socket=

check() { # description, output, pattern of grep -E
	if printf '%s\n' "$2" | grep -Eq "$3"; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want it like '$3'"; fails=$((fails + 1)); fi
}
cannot() { echo "CANNOT RUN: $1"; exit 3; }
finish() {
	systemctl --user stop "$PRE-unit.service" >/dev/null 2>&1
	rm -f "$UNIT" "$PLAIN"
	systemctl --user daemon-reload >/dev/null 2>&1
	podman pod rm -f "$PRE-pod" >/dev/null 2>&1
	podman rm -f "$PRE-plain" "$PRE-plain-patchbreech-old" "$PRE-registry" >/dev/null 2>&1
	podman image rm -f "$IMAGE" "$PRE-v1" "$PRE-v2" >/dev/null 2>&1
	[ -n "$started_socket" ] && systemctl --user stop podman.socket >/dev/null 2>&1
	rm -rf "$DIR"
}

command -v podman >/dev/null || cannot "Podman is not on this machine"
systemctl --user show-environment >/dev/null 2>&1 || cannot "this account has no systemd session"
trap finish EXIT
# Podman asks every registry over TLS, one of this machine too, unless its own
# settings say otherwise (containers-registries.conf.d(5)). Its service reads them
# as it starts.
mkdir -p "$(dirname "$PLAIN")"
printf '[[registry]]\nlocation = "localhost:%s"\ninsecure = true\n' "$RPORT" >"$PLAIN"
systemctl --user stop podman.service >/dev/null 2>&1
if ! systemctl --user is-active -q podman.socket; then
	systemctl --user start podman.socket || cannot "the Podman socket did not start"
	started_socket=1
fi

podman run -d --name "$PRE-registry" -p "127.0.0.1:$RPORT:5000" docker.io/library/registry:2 >/dev/null || cannot "the registry did not start"
n=0
until curl -s --max-time 3 -o /dev/null "http://localhost:$RPORT/v2/"; do
	n=$((n + 1)); [ $n -lt 30 ] || cannot "the registry did not answer"; sleep 1
done
image() { printf 'FROM docker.io/library/busybox:latest\nRUN echo %s >/version\n' "$1" | podman build -q -t "$PRE-$1" -f - "$DIR" >/dev/null || cannot "no image could be built"; }
push() { podman tag "$PRE-$1" "$IMAGE" && podman push -q --tls-verify=false "$IMAGE" || cannot "the image could not be pushed"; }
image v1
push v1

podman run -d --name "$PRE-plain" --label patchbreech.scope="$PRE" "$IMAGE" sleep 3600 >/dev/null || cannot "the container did not start"
podman pod create --name "$PRE-pod" >/dev/null || cannot "no pod could be made"
podman run -d --pod "$PRE-pod" --name "$PRE-inpod" --label patchbreech.scope="$PRE" "$IMAGE" sleep 3600 >/dev/null || cannot "the container in the pod did not start"
mkdir -p "$(dirname "$UNIT")"
printf '[Container]\nImage=%s\nContainerName=%s-quadlet\nLabel=patchbreech.scope=%s\nExec=sleep 3600\n' "$IMAGE" "$PRE" "$PRE" >"$UNIT"
systemctl --user daemon-reload
systemctl --user start "$PRE-unit.service" || cannot "the Quadlet unit did not start"

image v2
push v2
podman tag "$PRE-v1" "$IMAGE"

out=$("$PB" --run-once --scope "$PRE" --host "unix://$SOCK" --registry-plain "localhost:$RPORT" --stop-timeout 1 --settle 3 2>&1)
check "two containers are updated" "$out" 'Updated=2'
check "the unit is restarted" "$out" "Restarting the unit $PRE-unit.service"
check "the plain container runs the new image" "$(podman exec "$PRE-plain" cat /version)" '^v2$'
check "the Quadlet container runs the new image" "$(podman exec "$PRE-quadlet" cat /version)" '^v2$'
check "and its unit is active" "$(systemctl --user is-active "$PRE-unit.service")" '^active$'
check "the one in the pod keeps its image" "$(podman exec "$PRE-inpod" cat /version)" '^v1$'
check "and stays in its pod" "$(podman inspect -f '{{.Pod}}' "$PRE-inpod")" '^[0-9a-f]+$'

if [ $fails -ne 0 ]; then echo "$fails check(s) failed"; exit 1; fi
echo "all checks passed"
