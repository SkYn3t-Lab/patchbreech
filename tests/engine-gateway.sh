#!/bin/sh
# End-to-end test of the agent handing its gateway to Docker, on a throwaway
# Linux machine. It changes that machine's Docker settings.
#
#   sudo sh tests/engine-gateway.sh /path/to/patchbreech
#
# Keeps a copy of /etc/docker/daemon.json, starts a gateway with its
# registry mirror and an agent with --engine-gateway, pulls one small image,
# and checks by the gateway's /status that the pull went through it, that a
# container started beforehand was never restarted, and that the settings are
# as they were once the option is gone and once the agent is uninstalled.
# Needs root, Docker, curl, a way out to Docker Hub, and no patchbreech agent
# installed on the machine. The agent is given an identity for a portal that
# is not there: the engines are set up before the portal is asked anything.
set -u
PB=${1:?usage: engine-gateway.sh /path/to/patchbreech}
cannot() { echo "CANNOT RUN: $1"; exit 3; }
[ "$(id -u)" = 0 ] || cannot "this needs root"
command -v curl >/dev/null || cannot "curl is not installed"
docker info >/dev/null 2>&1 || cannot "no running Docker engine"
[ -s /var/run/docker.pid ] || cannot "there is no /var/run/docker.pid"
[ ! -e /etc/systemd/system/patchbreech-agent.service ] || cannot "a patchbreech agent is installed here, which this test would remove"
[ -z "$(docker ps -aq --filter name=pb-gw-witness)" ] || cannot "a container named pb-gw-witness is there already"

PORT=${GATEWAY_TEST_PORT:-18482}
GW=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
SETTINGS=/etc/docker/daemon.json
PIDS=""
AGENT=""
fails=0
had=no
[ ! -e $SETTINGS ] || { cp -p $SETTINGS "$DIR/daemon.json.before"; had=yes; }

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
count() { curl -s --max-time 5 "$GW/status" | sed -n "s/.*\"$1\":\([0-9]*\).*/\1/p"; }
mirrors() { docker info --format '{{json .RegistryConfig.Mirrors}}'; }
as_before() {
	if [ $had = yes ]; then cmp -s "$DIR/daemon.json.before" $SETTINGS && echo yes || echo no; else [ ! -e $SETTINGS ] && echo yes || echo no; fi
}
finish() {
	for p in $AGENT $PIDS; do kill "$p" 2>/dev/null; done
	if [ "$(as_before)" != yes ]; then
		if [ $had = yes ]; then cp -p "$DIR/daemon.json.before" $SETTINGS; else rm -f $SETTINGS; fi
		kill -HUP "$(cat /var/run/docker.pid)"
		echo "daemon.json was put back by the test"
	fi
	docker rm -f pb-gw-witness >/dev/null 2>&1
	rm -rf "$DIR"
}
trap finish EXIT

agent() { # options
	: >"$DIR/agent.log"
	"$PB" agent --state "$DIR/agent.json" --proxy $GW "$@" >"$DIR/agent.log" 2>&1 &
	AGENT=$!
	for _ in $(seq 1 100); do
		grep -q 'Container engines and the gateway' "$DIR/agent.log" && break
		sleep 0.3
	done
	sed -n 's/.*\(Container engines and the gateway.*\)/  log   \1/p' "$DIR/agent.log"
}
stop_agent() { kill "$AGENT" 2>/dev/null; wait "$AGENT" 2>/dev/null; AGENT=""; }

docker rmi hello-world >/dev/null 2>&1
docker run -d --name pb-gw-witness alpine sleep 900 >/dev/null || cannot "the witness container could not be started"
STARTED=$(docker inspect --format '{{.State.StartedAt}}' pb-gw-witness)
ENGINE=$(cat /var/run/docker.pid)
printf '{"portal":"http://127.0.0.1:1","id":"test","secret":"test"}\n' >"$DIR/agent.json"

"$PB" gateway --listen 127.0.0.1:$PORT --cache "$DIR/cache" >"$DIR/gateway.log" 2>&1 &
PIDS=$!
for _ in $(seq 1 20); do [ -n "$(count mirror_fetched_and_kept)" ] && break; sleep 0.3; done

echo "1. the agent sets Docker up"
agent --engine-gateway
check "Docker names the gateway as a mirror" "$(mirrors | grep -c "127.0.0.1:$PORT")" 1
check "a small image is pulled" "$(docker pull -q hello-world >/dev/null 2>&1; echo $?)" 0
check "and it came through the gateway" "$([ "$(count mirror_fetched_and_kept)" -gt 0 ] && echo yes)" yes

echo "2. the option is gone at the next start"
stop_agent
agent
check "Docker no longer names the gateway" "$(mirrors | grep -c "127.0.0.1:$PORT")" 0
check "daemon.json is as it was" "$(as_before)" yes

echo "3. the agent is uninstalled"
stop_agent
agent --engine-gateway
stop_agent
"$PB" uninstall agent --state "$DIR/agent.json"
check "Docker no longer names the gateway" "$(mirrors | grep -c "127.0.0.1:$PORT")" 0
check "daemon.json is as it was" "$(as_before)" yes

echo "4. the engine and its containers were never restarted"
check "the engine is the same process" "$(cat /var/run/docker.pid)" "$ENGINE"
check "the container started beforehand was not restarted" "$(docker inspect --format '{{.State.Running}} {{.State.StartedAt}}' pb-gw-witness)" "true $STARTED"

echo
if [ "$fails" -eq 0 ]; then echo "PASS"; else
	echo "$fails FAILED"
	exit 1
fi
