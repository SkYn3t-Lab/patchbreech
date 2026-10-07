#!/bin/sh
# Start a portal filled with made-up devices, jobs and accounts, to look at
# or to photograph. Nothing real is scanned and nothing is installed: the
# devices are played by hand over the agent's own API.
#
#   sh tools/demo.sh /path/to/patchbreech [listen address, default 127.0.0.1:18490]
#
# The portal is left running. Its address, its process and the file that
# holds its administrator token are printed at the end; stop it by ending
# that process and delete the folder it names.
set -u
PB=${1:?usage: demo.sh /path/to/patchbreech [listen address]}
LISTEN=${2:-127.0.0.1:18490}
URL=http://127.0.0.1:${LISTEN##*:}
DIR=$(mktemp -d)
JAR=$DIR/cookies

"$PB" portal --listen "$LISTEN" --data "$DIR/data" >"$DIR/portal.log" 2>&1 &
PID=$!
for _ in 1 2 3 4 5 6 7 8 9 10; do
	[ "$(curl -s -o /dev/null -w '%{http_code}' $URL/login)" = 200 ] && break
	sleep 0.3
done
curl -s -o /dev/null -c "$JAR" --data-urlencode "token@$DIR/data/admin-token" $URL/login
CSRF=$(curl -s -b "$JAR" $URL/add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
form() { # path field...
	path=$1
	shift
	curl -s -b "$JAR" -o /dev/null -D - -d "csrf=$CSRF" "$@" "$URL$path" | tr -d '\r' | sed -n 's/^Location: //p'
}
join() { # name -> "id.secret"
	token=$(curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*--enrol \([0-9a-f]*\).*/\1/p' | head -1)
	curl -s -H 'Content-Type: application/json' -d "{\"token\":\"$token\",\"hostname\":\"$1\"}" $URL/api/v1/enrol |
		sed 's/.*"id":"\([0-9a-f]*\)","secret":"\([0-9a-f]*\)".*/\1.\2/'
}
api() { # device path json
	curl -s -H "Authorization: Bearer $1" -H 'Content-Type: application/json' -d "$3" "$URL/api/v1/$2"
}
ask() { api "$1" poll '{"caps":{"root":true,"scripts":true,"reboot":true}}' | sed -n 's/.*"tasks":\[{"id":"\([0-9a-f]*\)".*/\1/p'; }

WEB=$(join web-01)
DB=$(join db-01)
WIN=$(join build-win)
NAS=$(join attic-nas)
BSD=$(join bsd-gw)
ARCH=$(join dev-arch)

api "$WEB" report '{"hostname":"web-01","os":"linux","arch":"amd64","agent":"demo","interval":3600,"reboot_required":true,"providers":["container","apt"],"updates":[
{"provider":"apt","name":"openssl","current":"3.0.13-0ubuntu3.5","target":"3.0.13-0ubuntu3.6","security":true},
{"provider":"apt","name":"curl","current":"8.5.0-2ubuntu10.6","target":"8.5.0-2ubuntu10.7","security":true},
{"provider":"apt","name":"tzdata","current":"2025a-0ubuntu0.24.04","target":"2025b-0ubuntu0.24.04"},
{"provider":"container","name":"proxy","current":"nginx:alpine (5e1bcd7a9c10)","target":"a3f9c21d04be"},
{"provider":"container","name":"paste","current":"paste/app:stable (e3547da54e43)","blocked":"pinned by digest; the pin has to be moved by hand"},
{"provider":"apt","name":"linux-image-generic","current":"6.8.0-48.48","target":"6.8.0-50.51","blocked":"kept back: installing it would add or remove other packages"}]}' >/dev/null
api "$DB" report '{"hostname":"db-01","os":"linux","arch":"amd64","agent":"demo","interval":3600,"providers":["dnf"],"updates":[
{"provider":"dnf","name":"openssl-libs.x86_64","current":"1:3.2.2-6.el9","target":"1:3.2.2-9.el9","security":true},
{"provider":"dnf","name":"curl.x86_64","current":"7.76.1-31.el9","target":"7.76.1-35.el9","security":true},
{"provider":"dnf","name":"kernel-core.x86_64","current":"5.14.0-503.el9","target":"5.14.0-570.el9","security":true},
{"provider":"dnf","name":"tzdata.noarch","current":"2025a-1.el9","target":"2025b-1.el9"}]}' >/dev/null
api "$WIN" report '{"hostname":"build-win","os":"windows","arch":"amd64","agent":"demo","interval":3600,"providers":["windows-update","winget"],"updates":[
{"provider":"windows-update","name":"2026-09 Cumulative Update for Windows 11 (KB5099999)","target":"KB5099999","security":true},
{"provider":"winget","name":"Git.Git","current":"2.50.0","target":"2.51.1"},
{"provider":"winget","name":"PostgreSQL.PostgreSQL.16","current":"16.4","target":"17.0"}]}' >/dev/null
api "$NAS" report '{"hostname":"attic-nas","os":"linux","arch":"arm64","agent":"demo","interval":3600,"providers":["apt","snap"],"updates":[]}' >/dev/null
api "$BSD" report '{"hostname":"bsd-gw","os":"freebsd","arch":"amd64","agent":"demo","interval":3600,"providers":["pkg"],"updates":[
{"provider":"pkg","name":"curl","current":"8.14.1","target":"8.16.0"},
{"provider":"pkg","name":"FreeBSD-clibs","current":"15.0","target":"15.0p14"}]}' >/dev/null
api "$ARCH" report '{"hostname":"dev-arch","os":"linux","arch":"amd64","agent":"demo","interval":3600,"providers":["pacman","flatpak"],"updates":[
{"provider":"pacman","name":"linux","current":"7.1.3.arch1-3","target":"7.2.9.arch1-1"},
{"provider":"pacman","name":"openssl","current":"3.5.1-1","target":"3.5.4-1"}]}' >/dev/null

# Scripts, tags, accounts.
form /scripts -d name=drain-node --data-urlencode 'body=echo "taking this machine out of the pool"' -d shell=sh >/dev/null
form /scripts -d name=health-check --data-urlencode 'body=curl -fsS http://localhost/health' -d shell=sh >/dev/null
DRAIN=$(curl -s -b "$JAR" $URL/scripts | sed -n 's/.*href="\/scripts?edit=\([0-9a-f]*\)">drain-node<.*/\1/p' | head -1)
form /tags -d name=production -d kind=manual >/dev/null
form /tags -d name=canary -d kind=manual >/dev/null
form "/devices/${WEB%.*}/tags" -d tag=production -d tag=canary >/dev/null
form "/devices/${DB%.*}/tags" -d tag=production >/dev/null
form /accounts -d name=alex -d role=operator -d 'password=demo-password-123' >/dev/null
form /accounts -d name=sam -d role=viewer -d 'password=demo-password-123' >/dev/null

# A job that ran and finished, with what it installed.
JOB=$(form /jobs -d 'title=Security fixes on web-01' -d "device=${WEB%.*}" -d mode=security -d when=now -d reboot=if-required -d "pre_script=$DRAIN")
T=$(ask "$WEB")
api "$WEB" result "{\"id\":\"$T\",\"state\":\"done\",\"results\":[
{\"kind\":\"script\",\"name\":\"drain-node\",\"status\":\"ok\",\"output\":\"taking this machine out of the pool\"},
{\"kind\":\"apply\",\"name\":\"Install security fixes\",\"status\":\"ok\",\"items\":[
{\"provider\":\"apt\",\"name\":\"libssl3\",\"from\":\"3.0.13-0ubuntu3.4\",\"to\":\"3.0.13-0ubuntu3.5\",\"status\":\"installed\"},
{\"provider\":\"apt\",\"name\":\"libc6\",\"from\":\"2.39-0ubuntu8.4\",\"to\":\"2.39-0ubuntu8.5\",\"status\":\"installed\"}]},
{\"kind\":\"reboot\",\"name\":\"Restart if required\",\"status\":\"ok\",\"output\":\"No restart is required.\"}]}" >/dev/null

# A job on a schedule, and a roll-out that is part of the way through.
form /jobs -d 'title=Nightly security fixes' -d tag=production -d mode=security -d when=recurring -d 'cron=0 3 * * *' -d reboot=if-required -d window=120 -d rollout=canary >/dev/null
# Two policies: one that patches the routine security fixes by itself every
# night, and one that does everything else on a Sunday after somebody agrees.
POLICY=$(form /jobs -d policy=1 -d 'title=Routine security fixes, every night' -d tag=linux -d tag=windows -d mode=security -d only=routine -d 'cron=0 3 * * *' -d min_age=0 -d reboot=never -d window=180 --data-urlencode 'exclude=postgresql*')
form /jobs -d policy=1 -d 'title=Everything else, Sundays, with approval' -d tag=production -d mode=all -d 'cron=0 4 * * 0' -d min_age=7 -d approve=on -d reboot=if-required -d window=240 -d rollout=canary >/dev/null
ROLL=$(form /jobs -d 'title=Patch the Linux machines, one at a time' -d tag=linux -d mode=all -d when=now -d reboot=never -d rollout=serial)
T=$(ask "$NAS")
api "$NAS" result "{\"id\":\"$T\",\"state\":\"done\",\"results\":[{\"kind\":\"apply\",\"name\":\"Install everything pending\",\"status\":\"ok\",\"output\":\"Nothing to install.\"}]}" >/dev/null
ask "$DB" >/dev/null

echo "portal: $URL (listening on $LISTEN)  pid $PID"
echo "administrator token file: $DIR/data/admin-token"
echo "a finished job: $URL$JOB"
echo "a roll-out under way: $URL$ROLL"
echo "a policy: $URL$POLICY"
echo "accounts: alex (operator) and sam (viewer), password demo-password-123"
