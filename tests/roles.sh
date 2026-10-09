#!/bin/sh
# End-to-end test of roles that people make.
#
#   sh tests/roles.sh /path/to/patchbreech
#
# Starts a portal on a loopback port with a throwaway data directory. An
# admin makes a role on the Roles page, gives it to an account, and the
# test checks what that account sees and may do, what it is refused and in
# which words, that a change to the role is in force at its next request and
# narrows its API key at once, that nobody gives more than they hold, that
# the built-in roles cannot be changed, that deleting a role in use says
# where its accounts go, that somebody is always left who can manage
# accounts and roles, that the activity record names each change, and that
# a role is still there after the portal is started again. Installs nothing.
set -u
PB=${1:?usage: roles.sh /path/to/patchbreech}
. "$(dirname "$0")/database.sh"
pb_database
PORT=${ROLES_TEST_PORT:-18512}
URL=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 20 "$@"; }
finish() {
	kill "$PID" 2>/dev/null
	pb_databases_drop
	rm -rf "$DIR"
}
csrf() { curl -s -b "$1" $URL/account | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1; }
signin() { code -c "$1" -d "name=$2" --data-urlencode "token=$3" $URL/login; }
# as jar path [what a form sends] -> the status of posting it; said -> what the portal answered
as() { j=$1; p=$2; shift 2; code -b "$j" -d "csrf=$(csrf "$j")" "$@" "$URL$p"; }
said() { j=$1; p=$2; shift 2; curl -s --max-time 20 -b "$j" -d "csrf=$(csrf "$j")" "$@" "$URL$p"; }
page() { curl -s --max-time 20 -b "$1" "$URL$2"; }
# every form a page offers, and every page of the menu
posts() { page "$1" "$2" | grep -o '<form[^>]*method="post"[^>]*' | grep -o 'action="[^"]*"' | sed 's/action="\(.*\)"/\1/' | sort -u | tr '\n' ' '; }
menu() { page "$1" /account | sed -n '/<nav class="menu"/,/<\/nav>/p' | grep -o '<a href="[^"]*"' | sed 's/<a href="\(.*\)"/\1/' | tr '\n' ' '; }
record() { page "$ROOT" /activity | grep -c "$1"; }
boot() {
	"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" >>"$DIR/portal.log" 2>&1 &
	PID=$!
	for _ in 1 2 3 4 5 6 7 8 9 10; do
		[ "$(code $URL/login)" = 200 ] && break
		sleep 0.3
	done
}
boot
trap finish EXIT
ROOT=$DIR/root.jar
code -c "$ROOT" -d with=token --data-urlencode "token@$DIR/data/admin-token" $URL/login >/dev/null
as "$ROOT" /settings -d sign_in_failures=100 >/dev/null
# A device with something pending, a tag, a script, and an admin.
T=$(said "$ROOT" /add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1)
D=$(curl -s -H 'Content-Type: application/json' -d "{\"token\":\"$T\",\"hostname\":\"web-01\"}" $URL/api/v1/enroll | sed 's/.*"id":"\([0-9a-f]*\)","secret":"\([0-9a-f]*\)".*/\1.\2/')
DEV=${D%.*}
code -H "Authorization: Bearer $D" -H 'Content-Type: application/json' -d '{"hostname":"web-01","os":"linux","arch":"amd64","agent":"0.34.0","interval":3600,"providers":["apt"],"updates":[
 {"provider":"apt","name":"curl","current":"8.5.0-1","target":"8.5.0-2","security":true}],
 "asset":{"maker":"Dell Inc.","serial":"ABC1234"},"software":[{"kind":"apt","name":"openssl","version":"3.0.13"}]}' $URL/api/v1/report >/dev/null
as "$ROOT" /tags -d name=web -d kind=manual >/dev/null
as "$ROOT" /scripts -d name=tidy --data-urlencode 'body=true' -d shell=sh >/dev/null
TIDY=$(page "$ROOT" /scripts | sed -n 's/.*href="\/scripts?edit=\([0-9a-f]*\)">tidy<.*/\1/p' | head -1)
as "$ROOT" /accounts -d name=ada -d role=admin -d 'password=admin-password-123' >/dev/null
A=$DIR/ada.jar
check "an admin signs in" "$(signin "$A" ada admin-password-123)" 303

echo "1. making a role"
check "the Roles page is a tab of Admin for somebody who manages accounts" "$(menu "$A" | grep -c '/accounts\|/settings')$(page "$A" /accounts | grep -q '<nav class="tabs".*<a href="/roles">Roles</a>' && echo 1)" 11
check "it lists the three built-in roles, and says they cannot be changed" "$(page "$A" /roles | grep -c 'Built-in roles cannot be changed or deleted')$(page "$A" /roles | grep -c 'href="/roles?edit=\(viewer\|operator\|admin\)"\|action="/roles/\(viewer\|operator\|admin\)/delete"')" 30
check "it offers every permission, each starting at no access" "$(page "$A" /roles | grep -c '<select id="p_')$(page "$A" /roles | grep -c ' selected')" 170
check "a role is made" "$(as "$A" /roles -d name=helper --data-urlencode 'about=first line of help' -d p_devices=write -d p_install=write -d p_jobs=read -d p_keys=write -d p_restart=none)" 303
check "the page lists it with what it has" "$(page "$A" /roles | grep -c '<summary>devices: read and write; install: write; jobs: read; keys: write</summary>')$(page "$A" /roles | grep -c 'first line of help')" 11
check "and every permission with its level, for every role" "$(page "$A" /roles | grep -o 'data-permission=' | wc -l | tr -d ' ')" 68
check "the record says who made it and with what" "$(record 'Made the role helper with devices: read and write; install: write; jobs: read; keys: write')" 1
check "a role with a name that is taken is refused" "$(as "$A" /roles -d name=helper -d p_devices=read)$(as "$A" /roles -d name=viewer -d p_devices=read)" 400400
check "one with a permission that does not exist, or a level it does not have" "$(as "$A" /roles -d name=x1 -d p_nonsense=read)$(as "$A" /roles -d name=x1 -d p_logs=write)$(as "$A" /roles -d name=x1 -d p_install=read)$(as "$A" /roles -d name=x1 -d p_devices=read -d p_devices=write)" 400400400400
check "a built-in role cannot be changed or deleted" "$(as "$A" /roles -d was=admin -d p_devices=read)$(as "$A" /roles/operator/delete -d move_to=viewer) $(said "$A" /roles -d was=viewer -d p_devices=read | grep -c 'built in: they cannot be changed')" "400400 1"
check "nothing was made by any of those" "$(page "$A" /roles | grep -c 'href="/roles?edit=')" 1

echo "2. an account with it"
check "an account is given the role" "$(as "$A" /accounts -d name=hal -d role=helper -d 'password=helper-password-1')" 303
H=$DIR/hal.jar
check "and signs in" "$(signin "$H" hal helper-password-1)" 303
check "its menu has what it may read, and nothing else" "$(menu "$H")" "/ /patches /jobs "
check "it reads the devices, a device, the patches and the jobs" "$(code -b "$H" $URL/)$(code -b "$H" $URL/devices/$DEV)$(code -b "$H" $URL/patches)$(code -b "$H" $URL/jobs)" 200200200200
check "and nothing else" "$(for p in /overview /vulnerabilities /inventory /activity /scripts /tags /logs /settings /accounts /roles /add /jobs/new; do code -b "$H" $URL$p; done)" 403403403403403403403403403403403403
check "and is told which permission it lacks" "$(page "$H" /activity)" 'Your role is helper, which does not have the permission "Activity record" at the level read.'
check "a device's page offers it what it may do, and nothing else" "$(page "$H" /devices/$DEV | grep -o '<button form="updates"[^>]*value="[a-z]*"' | sed 's/.*value="\(.*\)"/\1/' | tr '\n' ' ')$(posts "$H" /devices/$DEV)$(page "$H" /devices/$DEV | grep -c 'Hardware and system\|href="/jobs/new\|/revoke')" "selected security all check /devices/$DEV/act /logout 0"
check "the patches page offers it installing, and no job to plan" "$(page "$H" /patches | grep -o '<button form="patchjob"[^>]*value="[a-z]*"' | sed 's/.*value="\(.*\)"/\1/' | tr '\n' ' ')" "now "
check "it checks and installs" "$(as "$H" /devices/$DEV/act -d do=check)$(as "$H" /devices/$DEV/act -d do=security)$(as "$H" /patches/job -d do=now -d 'item=apt|curl')" 303303303
check "it does not restart, run a script, tag, end access or make a job" "$(as "$H" /devices/$DEV/act -d do=reboot)$(as "$H" /devices/$DEV/act -d do=script -d "script=$TIDY")$(as "$H" /devices/$DEV/tags -d tag=web)$(as "$H" /devices/$DEV/revoke)$(as "$H" /jobs -d title=x -d "device=$DEV" -d mode=none -d when=now -d reboot=never)$(as "$H" /patches/job -d do=plan -d 'item=apt|curl')" 403403403403403403
check "and is told why, for the button it may press with what it may not do" "$(said "$H" /devices/$DEV/act -d do=reboot)" 'Your role is helper, which does not have the permission "Restarting devices" at the level write. This needs it.'
check "its own account is its own" "$(code -b "$H" $URL/account)$(as "$H" /account/profile --data-urlencode 'display=Hal' -d email=)" 200303

echo "3. its API key"
mk() { j=$1; shift; curl -s -b "$j" -d "csrf=$(csrf "$j")" "$@" $URL/account/keys | sed -n 's/.*<pre class="once">\(pb_[0-9a-f_]*\)<.*/\1/p' | head -1; }
api() { k=$1; p=$2; shift 2; code -H "Authorization: Bearer $k" "$@" "$URL/api/v2$p"; }
why() { k=$1; p=$2; shift 2; curl -s -H "Authorization: Bearer $k" "$@" "$URL/api/v2$p" | sed -n 's/.*"error": *"\(.*\)".*/\1/p'; }
check "the key form offers what the role has, and no more" "$(page "$H" /account | grep -o '<select id="p_[a-z-]*"' | sed 's/.*id="p_\(.*\)"/\1/' | tr '\n' ' ')$(page "$H" /account | grep -c '<option value="write">')" "devices install jobs 2"
check "a key with more than the role has is refused" "$(as "$H" /account/keys -d label=x -d ends=never -d where=all -d p_restart=write)$(as "$H" /account/keys -d label=x -d ends=never -d where=all -d p_jobs=write)$(as "$H" /account/keys -d label=x -d ends=never -d where=all -d p_inventory=read)" 400400400
K=$(mk "$H" -d label=script -d ends=never -d where=all -d p_devices=write -d p_install=write -d p_jobs=read)
check "a key with what the role has is made, and works" "$(echo "$K" | grep -c '^pb_')$(api "$K" /devices)$(api "$K" /devices/$DEV/install -d '{"updates":"security"}')$(api "$K" /jobs)" 1200201200

echo "4. changing the role"
check "the form to change it shows what it has" "$(page "$A" '/roles?edit=helper' | grep -c 'name="was" value="helper"')$(page "$A" '/roles?edit=helper' | grep -c ' selected>')" 14
check "the role loses installing and the jobs" "$(as "$A" /roles -d was=helper --data-urlencode 'about=first line of help' -d p_devices=read -d p_keys=write)" 303
check "the record says what changed" "$(record 'Changed the role helper: devices from read and write to read; install from write to no access; jobs from read to no access')" 1
check "at the account's next request, with the session it had" "$(code -b "$H" $URL/)$(code -b "$H" $URL/jobs)$(as "$H" /devices/$DEV/act -d do=security)$(as "$H" /devices/$DEV/act -d do=check)" 200403403403
check "its menu and its buttons follow" "$(menu "$H")$(page "$H" /devices/$DEV | grep -c '<button form="updates"')" "/ /patches 0"
check "and its key narrows at once" "$(api "$K" /devices)$(api "$K" /devices/$DEV/install -d '{"updates":"security"}')$(api "$K" /jobs)$(api "$K" /devices/$DEV/check -X POST)" 200403403403
check "and says why" "$(why "$K" /devices/$DEV/install -d '{"updates":"security"}')" "this key's account has the role helper, which does not have the permission install at the level write"
check "the role loses API keys: the key stops, and no other is made" "$(as "$A" /roles -d was=helper -d p_devices=read)$(api "$K" /devices) $(why "$K" /devices) $(page "$H" /account | grep -c 'action="/account/keys"')$(as "$H" /account/keys -d label=x -d ends=never -d where=all -d p_devices=read)" "303403 this key's account has the role helper, which may not have API keys 0403"
check "given back, the key does again what it was made for" "$(as "$A" /roles -d was=helper -d p_devices=write -d p_install=write -d p_jobs=read -d p_keys=write)$(api "$K" /devices/$DEV/install -d '{"updates":"security"}')$(api "$K" /jobs)$(as "$H" /devices/$DEV/act -d do=security)" 303201200303

echo "5. nobody gives more than they hold"
check "a role that manages accounts and reads devices is made, and given" "$(as "$A" /roles -d name=doorman -d p_accounts=write -d p_devices=read)$(as "$A" /accounts -d name=dora -d role=doorman -d 'password=doorman-password-1')" 303303
DO=$DIR/dora.jar
signin "$DO" dora doorman-password-1 >/dev/null
check "its holder is offered only what it has, to give" "$(page "$DO" /roles | grep -o '<select id="p_[a-z-]*"' | sed 's/.*id="p_\(.*\)"/\1/' | tr '\n' ' ')" "devices accounts "
check "and only the roles that hold no more than it, for an account" "$(page "$DO" /accounts | sed -n '/<select id="role"/p' | grep -o '<option[^>]*>[a-z]*' | sed 's/.*>//' | tr '\n' ' ')" "doorman "
check "it makes no role with more" "$(as "$DO" /roles -d name=more -d p_devices=write)$(as "$DO" /roles -d name=more -d p_devices=read -d p_settings=read) $(said "$DO" /roles -d name=more -d p_devices=write | grep -c 'you cannot give a role more than your own role holds')" "400400 1"
check "it gives no role that holds more, to a new account or to one that exists" "$(as "$DO" /accounts -d name=eve -d role=operator -d 'password=another-password-1')$(as "$DO" /accounts/hal/role -d role=admin)" 400400
check "it changes no role, and no account, that holds more than it" "$(as "$DO" /roles -d was=helper -d p_devices=read)$(as "$DO" /roles/helper/delete -d move_to=doorman)$(as "$DO" /accounts/ada/password -d 'password=taken-over-password-1')$(as "$DO" /accounts/ada/disable)$(as "$DO" /accounts/hal/delete)" 400400400400400
check "the page offers it no change to them" "$(page "$DO" /accounts | grep -c 'action="/accounts/\(ada\|hal\)/')$(page "$DO" /accounts | grep -c 'its role has more than yours')$(page "$DO" /roles | grep -c 'href="/roles?edit=helper"')" 020
check "the admin's password still works" "$(signin "$DIR/none.jar" ada admin-password-123)" 303
check "what it holds, it gives: a role, and an account with it" "$(as "$DO" /roles -d name=looker -d p_devices=read)$(as "$DO" /accounts -d name=lou -d role=looker -d 'password=looker-password-12')" 303303
check "it does not change the role it has itself" "$(as "$DO" /roles -d was=doorman -d p_accounts=write)" 400

echo "6. deleting a role"
check "one that an account holds is not deleted without saying where the account goes" "$(as "$A" /roles/looker/delete) $(said "$A" /roles/looker/delete | grep -c 'say which role they are given instead')" "400 1"
check "the page asks for it in the same form" "$(page "$A" /roles | grep -c 'name="move_to"')" 3
check "nor to a role that does not exist, nor to itself" "$(as "$A" /roles/looker/delete -d move_to=nope)$(as "$A" /roles/looker/delete -d move_to=looker)" 400400
check "said, it is deleted and the account has the other role" "$(as "$A" /roles/looker/delete -d move_to=helper)$(page "$A" /roles | grep -c 'href="/roles?edit=looker"')$(page "$A" /accounts | grep -c 'action="/accounts/lou/role".*<option selected>helper</option>')" 30301
check "the record says so" "$(record 'Deleted the role looker, and gave the role helper to lou')" 1
check "the account has the other role at its next request" "$(signin "$DIR/lou.jar" lou looker-password-12)$(code -b "$DIR/lou.jar" $URL/jobs)" 303200

echo "7. somebody is always left who can manage accounts and roles"
# ada is an admin and dora a doorman: both can. Take dora's away; ada is the last.
check "the doorman role loses the accounts" "$(as "$A" /roles -d was=doorman -d p_devices=read)$(code -b "$DO" $URL/accounts)" 303403
check "the last one cannot be given less, turned off or deleted, even by the administrator token" "$(as "$ROOT" /accounts/ada/role -d role=operator)$(as "$ROOT" /accounts/ada/disable)$(as "$ROOT" /accounts/ada/delete) $(said "$ROOT" /accounts/ada/disable | grep -c 'that would leave no account that can manage accounts and roles')" "400400400 1"
check "with a second, the first may be" "$(as "$ROOT" /roles -d name=keeper -d p_accounts=write)$(as "$ROOT" /accounts -d name=kay -d role=keeper -d 'password=keeper-password-12')$(as "$ROOT" /accounts/ada/role -d role=operator)" 303303303
check "and then the second's role cannot lose it, or be deleted into less" "$(as "$ROOT" /roles -d was=keeper -d p_accounts=read)$(as "$ROOT" /roles/keeper/delete -d move_to=viewer)" 400400
check "the administrator token is still the way in, with everything" "$(as "$ROOT" /accounts/ada/role -d role=admin)$(code -b "$ROOT" $URL/roles)$(code -b "$ROOT" $URL/settings)" 303200200

echo "8. the built-in roles, and a restart"
as "$ROOT" /accounts -d name=vera -d role=viewer -d 'password=viewer-password-1' >/dev/null
as "$ROOT" /accounts -d name=omar -d role=operator -d 'password=operator-password-1' >/dev/null
V=$DIR/vera.jar O=$DIR/omar.jar
signin "$V" vera viewer-password-1 >/dev/null
signin "$O" omar operator-password-1 >/dev/null
check "a viewer reads, and is offered nothing to press" "$(code -b "$V" $URL/)$(code -b "$V" $URL/scripts)$(as "$V" /devices/$DEV/act -d do=check)$(code -b "$V" $URL/accounts) $(posts "$V" /devices/$DEV)$(posts "$V" /tags)$(posts "$V" /scripts)" "200200403403 /logout /logout /logout "
check "an operator sends work and tags, and writes no script" "$(as "$O" /devices/$DEV/act -d do=reboot)$(as "$O" /tags -d name=canary -d kind=manual)$(as "$O" /scripts -d name=x --data-urlencode 'body=id' -d shell=sh)$(code -b "$O" $URL/roles) $(posts "$O" /scripts)" "303303403403 /logout "
check "an admin does all of it" "$(as "$A" /scripts -d name=hello --data-urlencode 'body=echo hello' -d shell=sh)$(code -b "$A" $URL/logs)$(code -b "$A" $URL/settings)$(code -b "$A" $URL/add)" 303200200200
kill "$PID"
wait "$PID" 2>/dev/null
boot
check "started again, the roles are there with what they had" "$(page "$A" /roles | grep -c '<summary>devices: read and write; install: write; jobs: read; keys: write</summary>')$(page "$A" /roles | grep -c 'href="/roles?edit=\(helper\|doorman\|keeper\)"')" 13
check "and the accounts have them" "$(code -b "$H" $URL/jobs)$(code -b "$H" $URL/activity)$(api "$K" /devices/$DEV/install -d '{"updates":"security"}')$(code -b "$DO" $URL/accounts)" 200403201403
check "nothing in the portal's log is a fault" "$(grep -c 'level=error' "$DIR/portal.log")" 0

echo
if [ "$fails" -eq 0 ]; then echo "PASS"; else echo "FAIL: $fails"; fi
exit "$fails"
