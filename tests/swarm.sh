#!/bin/sh
# End-to-end test of the updates of Docker swarm services.
#
#   sh tests/swarm.sh /path/to/patchbreech
#
# Makes this engine a swarm of one manager and leaves the swarm again at the
# end; refuses to run on a machine that is already in one. A throwaway
# registry, one service whose new version is good and one whose new version
# exits at once and has "rollback" as its update's failure action. Looked
# for: the first is updated, the second is reported as rolled back and runs
# the old version. Every run has a scope of its own.
set -u
PB=${1:?usage: swarm.sh /path/to/patchbreech}
DIR=$(mktemp -d)
PRE=pbswarm$$
RPORT=${SWARM_TEST_REGISTRY_PORT:-15445}
GOOD=localhost:$RPORT/$PRE-good:1
BAD=localhost:$RPORT/$PRE-bad:1
fails=0
joined=

check() { # description, output, pattern of grep -E
	if printf '%s\n' "$2" | grep -Eq "$3"; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want it like '$3'"; fails=$((fails + 1)); fi
}
cannot() { echo "CANNOT RUN: $1"; exit 3; }
finish() {
	if [ -n "$joined" ]; then
		docker service rm "$PRE-good" "$PRE-bad" >/dev/null 2>&1
		docker swarm leave --force >/dev/null 2>&1
	fi
	docker rm -f "$PRE-registry" >/dev/null 2>&1
	docker image rm -f "$GOOD" "$BAD" >/dev/null 2>&1
	rm -rf "$DIR"
}

docker info >/dev/null 2>&1 || cannot "no Docker engine answers this account on this machine"
[ "$(docker info -f '{{.Swarm.LocalNodeState}}')" = inactive ] || cannot "this machine is already in a swarm, which the test must not touch"
trap finish EXIT
docker swarm init --advertise-addr 127.0.0.1 >/dev/null || cannot "no swarm could be made"
joined=1
docker run -d --name "$PRE-registry" -p "127.0.0.1:$RPORT:5000" registry:2 >/dev/null || cannot "the registry did not start"
n=0
until curl -s --max-time 3 -o /dev/null "http://localhost:$RPORT/v2/"; do
	n=$((n + 1)); [ $n -lt 30 ] || cannot "the registry did not answer"; sleep 1
done
push() { # image name, version, command the image runs
	printf 'FROM busybox:latest\nRUN echo %s >/version\nCMD %s\n' "$2" "$3" | docker build -q -t "$1" - >/dev/null && docker push -q "$1" >/dev/null || cannot "no image could be built and pushed"
}
service() { # name, image
	docker service create -q --name "$1" --label patchbreech.scope="$PRE" --update-failure-action rollback --update-monitor 5s --stop-grace-period 1s "$2" >/dev/null || cannot "the service $1 did not start"
}
push "$GOOD" v1 '["sleep","3600"]'
push "$BAD" v1 '["sleep","3600"]'
service "$PRE-good" "$GOOD"
service "$PRE-bad" "$BAD"
push "$GOOD" v2 '["sleep","3600"]'
push "$BAD" v2 '["false"]'

run() { "$PB" --run-once --scope "$PRE" --registry-plain "localhost:$RPORT" --health-timeout 120 "$@" 2>&1; }
image() { docker service inspect -f '{{.Spec.TaskTemplate.ContainerSpec.Image}}' "$1"; }
before=$(image "$PRE-good")
check "monitoring sees both" "$(run --monitor-only)" 'Available=2'
check "and changes nothing" "$(image "$PRE-good")" "^$before\$"
bad=$(image "$PRE-bad")
out=$(run)
check "one is updated and one fails" "$out" 'Failed=1 .*Updated=1'
check "the failure says the swarm went back" "$out" 'went back to the old one'
check "the good service has another digest" "$([ "$(image "$PRE-good")" != "$before" ] && echo changed)" '^changed$'
check "the bad one has its old digest" "$(image "$PRE-bad")" "^$bad\$"

if [ $fails -ne 0 ]; then echo "$fails check(s) failed"; exit 1; fi
echo "all checks passed"
