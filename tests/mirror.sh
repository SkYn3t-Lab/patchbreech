#!/bin/sh
# End-to-end test of the gateway's mirror for container registries, on one
# machine.
#
#   sh tests/mirror.sh /path/to/patchbreech
#
# Starts gateways on loopback ports with throwaway cache directories and
# pulls two small real images through them, the way a container engine
# does: the tag, the manifest for this machine, then every layer, each
# checked against the digest it is named by. It checks that a second pull
# is served from the cache without the registry being asked for a layer,
# that a tag is checked with the registry every time, that a damaged file
# in the cache is not served, that a request with a login is never kept,
# and that the gateway's limits hold. If this machine has a container
# engine the account may use, the engine pulls through the gateway too.
#
# Needs curl, sha256sum, python3 (to read a manifest) and a way out to
# Docker Hub and registry.k8s.io. It asks Docker Hub for three manifests
# at most, which is two pulls by Docker Hub's count of anonymous pulls;
# asking what a tag points at is not counted. Nothing
# on this machine is installed or changed: an image the engine pulls is
# removed again.
set -u
PB=${1:?usage: mirror.sh /path/to/patchbreech}
PORT=${MIRROR_TEST_PORT:-18491}
GW=http://127.0.0.1:$PORT
HUB=library/hello-world
OTHER=registry.k8s.io
PAUSE=pause

# Exit status 3 means "could not run", which is neither a pass nor a
# failure of what is tested.
# A registry answers a request with no login with 200 or, when it wants a
# token, 401: either way it is there.
for r in registry-1.docker.io $OTHER; do
	case "$(curl -s -o /dev/null -w '%{http_code}' --max-time 20 https://$r/v2/)" in
	200 | 401) ;;
	*)
		echo "CANNOT RUN: $r does not answer from this machine, and this test pulls from it"
		exit 3
		;;
	esac
done

DIR=$(mktemp -d)
PIDS=""
PULLED=""
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 30 "$@"; }
count() { curl -s --max-time 5 "$1/status" | sed -n "s/.*\"$2\":\([0-9]*\).*/\1/p"; }
up() { # address
	for _ in 1 2 3 4 5 6 7 8 9 10; do
		[ "$(code "$1/status")" = 200 ] && return
		sleep 0.3
	done
}
finish() {
	[ -n "$PULLED" ] && docker rmi "$PULLED" >/dev/null 2>&1
	for p in $PIDS; do kill "$p" 2>/dev/null; done
	rm -rf "$DIR"
}
trap finish EXIT

# What a manifest names: for a list of manifests, the one for this machine;
# for an image's manifest, its configuration and then its layers.
cat >"$DIR/parts.py" <<'EOF'
import json, platform, sys
doc = json.load(sys.stdin)
arch = {"x86_64": "amd64", "aarch64": "arm64"}.get(platform.machine(), platform.machine())
if sys.argv[1] == "manifest":
    for m in doc.get("manifests", []):
        p = m.get("platform", {})
        if p.get("os") == "linux" and p.get("architecture") == arch:
            print(m["digest"])
            break
elif "config" in doc:
    print(doc["config"]["digest"])
    for layer in doc["layers"]:
        print(layer["digest"])
EOF
ACCEPT='Accept: application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json'
from() { curl -s -o "$2" -D - --max-time 120 -H "$ACCEPT" "$1" | tr -d '\r' | sed -n 's/^X-Cache: //p'; }
digest() { echo "sha256:$(sha256sum <"$1" | cut -d' ' -f1)"; }

# pull fetches an image as an engine does and prints where the tag came
# from, then "whole" if every part matched its digest. It leaves the
# digests of the parts in <directory>/parts, the configuration first.
pull() { # gateway, registry, repository, tag, directory
	mkdir -p "$5"
	first=$(from "$1/v2/$3/manifests/$4?ns=$2" "$5/tag")
	man=$5/tag
	child=$(python3 "$DIR/parts.py" manifest <"$5/tag" 2>/dev/null)
	if [ -n "$child" ]; then
		man=$5/manifest
		from "$1/v2/$3/manifests/$child?ns=$2" "$man" >/dev/null
		[ "$(digest "$man")" = "$child" ] || { echo "$first: the manifest does not match its digest"; return; }
	fi
	python3 "$DIR/parts.py" parts <"$man" >"$5/parts" 2>/dev/null
	[ -s "$5/parts" ] || { echo "$first: no manifest for this machine was served"; return; }
	while read -r d; do
		from "$1/v2/$3/blobs/$d?ns=$2" "$5/part" >/dev/null
		[ "$(digest "$5/part")" = "$d" ] || { echo "$first: the part $d does not match its digest"; return; }
	done <"$5/parts"
	echo "$first whole"
}

"$PB" gateway --listen 127.0.0.1:$PORT --cache "$DIR/cache" >"$DIR/gateway.log" 2>&1 &
PIDS="$PIDS $!"
up $GW

echo "1. an image from Docker Hub is fetched once"
check "the gateway answers as a registry" "$(code $GW/v2/)" 200
check "the first pull comes from the registry, every part matching its digest" "$(pull $GW docker.io $HUB latest "$DIR/one")" "MISS whole"
KEPT=$(count $GW mirror_fetched_and_kept)
ASKED=$(count $GW mirror_layer_requests_to_registries)
HITS=$(count $GW mirror_served_from_cache)
check "the manifests and the layers were kept" "$([ "${KEPT:-0}" -ge 3 ] && echo yes)" yes
check "the registry was asked for each layer once" "$ASKED" "$(wc -l <"$DIR/one/parts" | tr -d ' ')"
check "nothing came from the cache yet" "$HITS" 0
check "no half-downloaded file is left behind" "$(find "$DIR/cache" -name 'incoming-*' | wc -l)" 0

echo "2. the second pull is served from the cache"
check "the second pull is whole, and its tag comes from the cache" "$(pull $GW docker.io $HUB latest "$DIR/two")" "HIT whole"
check "everything kept the first time was served from the cache" "$(($(count $GW mirror_served_from_cache) - HITS))" "$KEPT"
check "the registry was not asked for a layer again" "$(count $GW mirror_layer_requests_to_registries)" "$ASKED"
check "nothing more was fetched" "$(count $GW mirror_fetched_and_kept)" "$KEPT"
check "the registry was asked what the tag points at both times" "$(count $GW mirror_tag_checks)" 2
check "the log says the registry called the tag unchanged" "$(grep -c 'the registry says the tag is unchanged' "$DIR/gateway.log")" 1
check "bytes served from the cache are counted" "$([ "$(count $GW mirror_bytes_saved)" -gt 0 ] && echo yes)" yes
check "both pulls delivered the same image" "$(cat "$DIR/one/parts")" "$(cat "$DIR/two/parts")"

echo "3. another registry, named the way containerd names it"
check "the first pull comes from the registry" "$(pull $GW $OTHER $PAUSE 3.10 "$DIR/three")" "MISS whole"
ASKED=$(count $GW mirror_layer_requests_to_registries)
check "the second from the cache" "$(pull $GW $OTHER $PAUSE 3.10 "$DIR/four")" "HIT whole"
check "without asking the registry for a layer" "$(count $GW mirror_layer_requests_to_registries)" "$ASKED"
check "a registry that is not on the list is not mirrored" "$(code "$GW/v2/$HUB/manifests/latest?ns=registry.example.com")" 404
check "the mirror cannot be pushed to" "$(code -X PUT -d x "$GW/v2/$HUB/manifests/latest")" 405
check "a name that is not an image's is refused" "$(code "$GW/v2/Not_A_Name/manifests/latest")" 400

echo "4. a damaged file in the cache is not served"
LAYER=$(tail -1 "$DIR/one/parts")
FILE=$DIR/cache/blob-sha256-${LAYER#sha256:}
check "the layer is held under its digest" "$(digest "$FILE")" "$LAYER"
echo damaged >"$FILE"
check "the layer is fetched again instead" "$(from "$GW/v2/$HUB/blobs/$LAYER" "$DIR/again")" MISS
check "what is delivered matches the digest" "$(digest "$DIR/again")" "$LAYER"
check "the damage was counted" "$(count $GW mirror_digest_mismatches)" 1
check "the file held is whole again" "$(digest "$FILE")" "$LAYER"

echo "5. a request with a login is passed on, never kept or written down"
FILES=$(count $GW cache_files)
rm -f "$FILE"
check "it is passed through" "$(curl -s -o /dev/null -D - --max-time 60 -H 'Authorization: Bearer pbmir-not-a-real-token' "$GW/v2/$HUB/blobs/$LAYER" | tr -d '\r' | sed -n 's/^X-Cache: //p')" PASS
check "nothing was kept of it" "$(count $GW cache_files)" "$((FILES - 1))"
check "the login is nowhere in the log" "$(grep -c 'pbmir-not-a-real-token' "$DIR/gateway.log")" 0

echo "6. the gateway's limits hold for the mirror"
"$PB" gateway --listen 127.0.0.1:$((PORT + 1)) --cache "$DIR/cache2" --clients 192.0.2.0/24 >"$DIR/gateway2.log" 2>&1 &
PIDS="$PIDS $!"
"$PB" gateway --listen 127.0.0.1:$((PORT + 2)) --cache "$DIR/cache3" --allow example.com >"$DIR/gateway3.log" 2>&1 &
PIDS="$PIDS $!"
"$PB" gateway --listen 127.0.0.1:$((PORT + 3)) --cache "$DIR/cache4" --cache-size 0 >"$DIR/gateway4.log" 2>&1 &
PIDS="$PIDS $!"
"$PB" gateway --listen 127.0.0.1:$((PORT + 4)) --cache "$DIR/cache5" --registries none >"$DIR/gateway5.log" 2>&1 &
PIDS="$PIDS $!"
for n in 1 2 3 4; do up http://127.0.0.1:$((PORT + n)); done
check "an address outside the client networks is turned away" "$(code http://127.0.0.1:$((PORT + 1))/v2/)" 403
check "a registry off the list of destinations is refused" "$(code "http://127.0.0.1:$((PORT + 2))/v2/$PAUSE/manifests/3.10?ns=$OTHER")" 403
check "with no room in the cache an image is still delivered whole" "$(pull http://127.0.0.1:$((PORT + 3)) $OTHER $PAUSE 3.10 "$DIR/five")" "MISS whole"
check "and nothing is held past the limit" "$(count http://127.0.0.1:$((PORT + 3)) cache_files)" 0
check "with the mirror turned off the gateway is only a proxy" "$(code http://127.0.0.1:$((PORT + 4))/v2/)" 400
check "a registry name that is not one stops the gateway starting" "$("$PB" gateway --registries https://ghcr.io >/dev/null 2>&1; echo $?)" 1

echo "7. a container engine pulls through the gateway"
if docker info >/dev/null 2>&1; then
	# The engine is asked for the image by the gateway's own address, so
	# its settings are not touched. It treats a loopback address as a
	# registry it may reach without TLS.
	NAME=127.0.0.1:$PORT/$HUB:latest
	docker rmi "$NAME" >/dev/null 2>&1
	PULLED=$NAME
	check "the engine's pull succeeds" "$(docker pull -q "$NAME" >"$DIR/docker.log" 2>&1; echo $?)" 0
	# An engine names an image by its configuration, or by its manifest
	# when it keeps images the way containerd does.
	{ cat "$DIR/one/parts"; digest "$DIR/one/tag"; digest "$DIR/one/manifest"; } >"$DIR/names" 2>/dev/null
	check "the image it has is the one the registry published" "$(grep -c "^$(docker image inspect --format '{{.Id}}' "$NAME" 2>/dev/null)\$" "$DIR/names")" 1
	# An engine may fetch more than the image itself, such as the
	# statement of how the image was built. So it pulls twice, and the
	# second pull must ask the registry for nothing.
	docker rmi "$NAME" >/dev/null 2>&1
	KEPT=$(count $GW mirror_fetched_and_kept)
	ASKED=$(count $GW mirror_layer_requests_to_registries)
	HITS=$(count $GW mirror_served_from_cache)
	check "its second pull succeeds, the image having been removed" "$(docker pull -q "$NAME" >>"$DIR/docker.log" 2>&1; echo $?)" 0
	check "the gateway served it from the cache" "$([ "$(count $GW mirror_served_from_cache)" -gt "$HITS" ] && echo yes)" yes
	check "the registry was not asked for a layer" "$(count $GW mirror_layer_requests_to_registries)" "$ASKED"
	check "and nothing more was fetched" "$(count $GW mirror_fetched_and_kept)" "$KEPT"
else
	echo "  not run  this machine has no container engine this account may use"
fi

echo
if [ "$fails" -eq 0 ]; then echo "PASS"; else
	echo "$fails FAILED"
	exit 1
fi
