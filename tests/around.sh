#!/bin/sh
# End-to-end test of how the container updater replaces containers that need
# each other, the commands around an update, and its own container.
#
#   sh tests/around.sh /path/to/patchbreech
#
# Makes images and containers of its own on this machine's container engine,
# all named after this run, and tells the updater to look at those alone. No
# registry is asked: a "new version" is another image given the same tag.
# Everything it made is removed when it ends.
set -u
PB=${1:?usage: around.sh /path/to/patchbreech}
DIR=$(mktemp -d)
PRE=pbar-$$
BASE=alpine:3.20.0
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
finish() {
	docker ps -aq --filter "name=^$PRE-" | xargs -r docker rm -fv >/dev/null 2>&1
	docker volume ls -q --filter "name=$PRE" | xargs -r docker volume rm >/dev/null 2>&1
	docker images --format '{{.Repository}}:{{.Tag}}' | grep "^$PRE/" | xargs -r docker rmi -f >/dev/null 2>&1
	rm -rf "$DIR"
}
trap finish EXIT

if ! docker info >/dev/null 2>&1; then
	echo "CANNOT RUN: this test starts containers, and no container engine answers this account on this machine"
	exit 3
fi
if ! docker image inspect $BASE >/dev/null 2>&1 && ! docker pull -q $BASE >/dev/null 2>&1; then
	echo "CANNOT RUN: the image $BASE is not on this machine and could not be pulled"
	exit 3
fi

# version gives the tag $1 to an image that says it is version $2, and runs $3.
version() {
	mkdir -p "$DIR/$1"
	printf 'FROM %s\nLABEL version=%s\nCMD ["sh","-c","%s"]\n' $BASE "$2" "${3:-trap 'exit 0' TERM HUP; while :; do sleep 0.2; done}" >"$DIR/$1/Dockerfile"
	docker build -q -t "$PRE/$1:test" "$DIR/$1" >/dev/null 2>"$DIR/build.err" || { echo "CANNOT RUN: the engine does not build an image"; exit 3; }
}
start() { # name, image, options...
	n=$1 i=$2
	shift 2
	docker run -d --name "$PRE-$n" --memory 64m "$@" "$PRE/$i:test" >/dev/null || fails=$((fails + 1))
}
run() { "$PB" run --run-once --no-pull --settle 1 --stop-timeout 5 --health-timeout 6 "$@" "$PRE-.*" >"$DIR/out" 2>&1; }
runs() { docker inspect -f '{{index .Config.Labels "version"}} {{.State.Status}}' "$PRE-$1" 2>/dev/null; }
id() { docker inspect -f '{{.Id}}' "$PRE-$1" 2>/dev/null; }
since() { docker inspect -f '{{.State.StartedAt}}' "$PRE-$1" 2>/dev/null; }
said() { grep -c "$1" "$DIR/out"; }
left() { docker ps -a --format '{{.Names}}' | grep -c "^$PRE-.*-patchbreech-"; }
clear_all() { docker ps -aq --filter "name=^$PRE-" | xargs -r docker rm -fv >/dev/null 2>&1; }

echo "1. a container on another one's network, one linked to it and one that says it needs it"
version vpn 1
version app 1
start vpn vpn --network bridge
start loader app --network "container:$PRE-vpn"
start linked app --network bridge --link "$PRE-vpn:tunnel"
start page app --label "patchbreech.depends-on=$PRE-loader"
start other app
loader=$(id loader) linked=$(id linked) page=$(id page) other=$(since other) before=$(since page)
version vpn 2
run
check "it ends well" $? 0
check "one was updated" "$(said 'Failed=0 Scanned=5 Updated=1')" 1
check "to its new version" "$(runs vpn)" "2 running"
check "the one on its network was made again, on the same version" "$([ "$(id loader)" != "$loader" ] && runs loader)" "1 running"
check "and is on the new one's network" "$(docker inspect -f '{{.HostConfig.NetworkMode}}' "$PRE-loader")" "container:$(id vpn)"
check "the linked one was made again" "$([ "$(id linked)" != "$linked" ] && runs linked)" "1 running"
check "and finds the new one by its name" "$(docker exec "$PRE-linked" sh -c 'grep -c tunnel /etc/hosts')" 1
check "the one that says it needs it is the same container" "$(id page)" "$page"
check "started again" "$([ "$(since page)" != "$before" ] && echo yes)" yes
check "one that has nothing to do with it kept running" "$(since other)" "$other"
check "no old container is left" "$(left)" 0

echo "2. the new version does not stay up"
vpn=$(id vpn) loader=$(id loader)
version vpn 3 "exit 4"
run
check "it ends with 1" $? 1
check "the version before is back" "$(id vpn) $(runs vpn)" "$vpn 2 running"
check "with the one on its network" "$(id loader) $(runs loader)" "$loader 1 running"
check "and the linked one" "$(runs linked)" "1 running"
check "and the page" "$(runs page)" "1 running"
check "no old container is left" "$(left)" 0

echo "3. one that hangs on it is left out of updates"
docker rm -f "$PRE-loader" >/dev/null
start loader app --network "container:$PRE-vpn" --label patchbreech.enable=false
version vpn 4
run
check "nothing is replaced" "$(id vpn)" "$vpn"
check "and it is said why" "$(said "$PRE-loader uses its network")" 1
run --monitor-only
check "a look says so too" "$(said 'Updated=0 Available=1')" 1
clear_all

echo "4. commands around an update"
version app 1
start app app --label 'com.centurylinklabs.watchtower.lifecycle.pre-check=echo checking' \
	--label 'com.centurylinklabs.watchtower.lifecycle.pre-update=echo "$WT_CONTAINER" >/kept/before; id -u >>/kept/before; exit $(cat /kept/status)' \
	--label 'com.centurylinklabs.watchtower.lifecycle.post-update=echo warm >/kept/after' \
	--label com.centurylinklabs.watchtower.stop-signal=HUP -v "$PRE-kept:/kept"
version app 2
docker exec "$PRE-app" sh -c 'echo 75 >/kept/status'
run
check "status 75 is no failure" $? 0
check "and puts the update off" "$(runs app)" "1 running"
docker exec "$PRE-app" sh -c 'echo 1 >/kept/status'
run
check "another status is one" $? 1
check "and the container is as it was" "$(runs app)" "1 running"
docker exec "$PRE-app" sh -c 'echo 0 >/kept/status'
printf '#!/bin/sh\necho "$PATCHBREECH_WHEN $PATCHBREECH_NAME $PATCHBREECH_IMAGE" >>%s/host\n' "$DIR" >"$DIR/program"
chmod +x "$DIR/program"
run --host-pre-update "$DIR/program" --host-post-update "$DIR/program"
check "with 0 it is updated" "$? $(runs app)" "0 2 running"
check "the command was told of its container" "$(docker exec "$PRE-app" sh -c "grep -c '\"name\":\"$PRE-app\"' /kept/before")" 1
check "the command after ran in the new one" "$(docker exec "$PRE-app" cat /kept/after)" warm
check "what a command prints is in the log" "$(said 'said: checking')" 1
check "the machine's program ran before and after" "$(cat "$DIR/host" | tr '\n' ';')" "before $PRE-app $PRE/app:test;after $PRE-app $PRE/app:test;"
clear_all

echo "5. files inside, volumes, and stopped containers"
version app 1
start app app -v /data --label 'patchbreech.copy-file=/etc/made/here.conf,/none' --mount type=volume,target=/more
docker exec "$PRE-app" sh -c 'mkdir -p /etc/made; echo hello >/etc/made/here.conf; chmod 640 /etc/made/here.conf; chown 33:33 /etc/made/here.conf; echo a >/data/x; echo b >/more/x'
start asleep app
docker stop -t 1 "$PRE-asleep" >/dev/null
version app 2
run
check "the file came along, with its owner and mode" "$(docker exec "$PRE-app" sh -c 'cat /etc/made/here.conf; stat -c "%a %u:%g" /etc/made/here.conf' | tr '\n' ' ')" "hello 640 33:33 "
check "and so did what is in its unnamed volumes" "$(docker exec "$PRE-app" sh -c 'cat /data/x /more/x' | tr '\n' ' ')" "a b "
check "the stopped one was left alone" "$(runs asleep)" "1 exited"
run --include-stopped
check "it is updated when asked, and stays stopped" "$(runs asleep)" "2 created"
version app 3
volume=$(docker inspect -f '{{range .Mounts}}{{if eq .Destination "/data"}}{{.Name}}{{end}}{{end}}' "$PRE-app")
run --include-stopped --revive-stopped --remove-volumes
check "and is started when that is asked" "$(runs asleep)" "3 running"
check "the unnamed volumes are empty when that is asked" "$(docker exec "$PRE-app" sh -c 'ls /data | wc -l')" 0
check "and the old one is gone" "$(docker volume ls -q | grep -c "$volume")" 0
version app 4
run --no-restart
check "made and not started when that is asked" "$(runs app)" "4 created"
clear_all

echo "6. which containers it looks at"
version app 1
start one app --label team=web
start two app --label team=db
version app 2
run --disable-containers "$PRE-one" --monitor-only
check "one left out by its name" "$(said 'Scanned=1 Updated=0 Available=1')" 1
run --enable-containers-by-label team=web --monitor-only
check "one let in by its label" "$(said "Update available for $PRE-one")" 1
check "and it alone" "$(said 'Scanned=1')" 1
run --skip-image-names "$PRE/app:.*" --monitor-only
check "all left out by their image" "$(said 'Scanned=0')" 1
clear_all

echo "7. its own container"
cp "$PB" "$DIR/patchbreech"
self() { printf 'FROM %s\nLABEL version=%s\nCOPY patchbreech /patchbreech\nENTRYPOINT ["/patchbreech"]\n' $BASE "$1" >"$DIR/Dockerfile"; docker build -q -t "$PRE/self:test" "$DIR" >/dev/null 2>"$DIR/build.err"; }
self 1
docker run -d --name "$PRE-self" --memory 64m --restart unless-stopped -p 127.0.0.1::8080 -v /var/run/docker.sock:/var/run/docker.sock \
	"$PRE/self:test" --no-pull --interval 4 --settle 2 "$PRE-self" >/dev/null
old=$(id self)
self 2
for _ in $(seq 1 60); do
	[ "$(runs self)" = "2 running" ] && [ "$(left)" = 0 ] && break
	sleep 1
done
check "it runs its new version" "$(runs self)" "2 running"
check "in a new container" "$([ "$(id self)" != "$old" ] && echo yes)" yes
check "with the same words" "$(docker inspect -f '{{.Config.Cmd}} {{.HostConfig.RestartPolicy.Name}}' "$PRE-self")" "[--no-pull --interval 4 --settle 2 $PRE-self] unless-stopped"
check "and nothing is left of the change" "$(left)" 0

if [ $fails -ne 0 ]; then
	echo "--- the last run"
	tail -20 "$DIR/out"
	echo "$fails failed"
	exit 1
fi
echo "all passed"
