#!/bin/sh
# End-to-end test of the portal's Settings page.
#
#   sh tests/settings.sh /path/to/patchbreech
#
# Starts a portal on a loopback port with a throwaway data directory and
# checks that every setting is validated, takes effect at once, is recorded,
# survives a restart and can be put back; that only an admin may see or
# change them; and that an agent takes its log settings and scan interval
# from the portal. Installs nothing.
set -u
PB=${1:?usage: settings.sh /path/to/patchbreech}
. "$(dirname "$0")/database.sh"
pb_database
PORT=${SETTINGS_TEST_PORT:-18498}
URL=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
JAR=$DIR/cookies
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
atleast() { # description, actual, least
	if [ "$2" -ge "$3" ] 2>/dev/null; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want at least $3"; fails=$((fails + 1)); fi
}
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 10 "$@"; }
start() {
	"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" >>"$DIR/portal.out" 2>&1 &
	PID=$!
	for _ in 1 2 3 4 5 6 7 8 9 10; do
		[ "$(code $URL/login)" = 200 ] && break
		sleep 0.3
	done
}
finish() {
	kill "$PID" 2>/dev/null
	pb_databases_drop
	rm -rf "$DIR"
}
value() { curl -s -b "$JAR" $URL/settings | sed -n "s/.*id=\"$1\" name=\"$1\" type=\"number\" value=\"\([0-9]*\)\".*/\1/p"; }
save() { code -b "$JAR" -d "csrf=$CSRF" "$@" $URL/settings; }

start
trap finish EXIT
TODAY=$(date +%F)

echo "1. who may see them"
check "the page needs a session" "$(code $URL/settings)" 303
check "the administrator signs in" "$(code -c "$JAR" --data-urlencode "token@$DIR/data/admin-token" $URL/login)" 303
check "the page opens" "$(code -b "$JAR" $URL/settings)" 200
CSRF=$(curl -s -b "$JAR" $URL/settings | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
check "the navigation shows Settings to an admin" "$(curl -s -b "$JAR" $URL/ | grep -c 'href="/settings"')" 1
check "a change without the form's token is refused" "$(code -b "$JAR" -d log_days=5 $URL/settings)" 403
curl -s -b "$JAR" -d "csrf=$CSRF" -d name=vera -d role=viewer -d password=viewer-password-123 -o /dev/null $URL/accounts
curl -s -b "$JAR" -d "csrf=$CSRF" -d name=oscar -d role=operator -d password=operator-password-123 -o /dev/null $URL/accounts
for who in vera:viewer-password-123 oscar:operator-password-123; do
	name=${who%%:*}
	check "$name signs in" "$(code -c "$DIR/$name" -d "name=$name" -d "token=${who#*:}" $URL/login)" 303
	check "$name may not open the page" "$(code -b "$DIR/$name" $URL/settings)" 403
	c=$(curl -s -b "$DIR/$name" $URL/ | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
	check "$name may not change a setting" "$(code -b "$DIR/$name" -d "csrf=$c" -d log_days=5 $URL/settings)" 403
	check "$name is not shown Settings in the navigation" "$(curl -s -b "$DIR/$name" $URL/ | grep -c 'href="/settings"')" 0
done

echo "2. the defaults"
check "logs are kept for thirty days" "$(value log_days)" 30
check "a session lasts twelve hours" "$(value session_hours)" 12
check "a browser nobody uses is not signed out by that alone" "$(value idle_minutes)" 0
check "sign-ins pause after ten failures" "$(value sign_in_failures)" 10
check "a token to add a device lasts a day" "$(value enroll_hours)" 24
check "agents are left on their own scan interval" "$(value agent_scan_minutes)" 0
check "a device is given up on after six hours" "$(value running_hours)" 6
check "finished runs are kept for ninety days" "$(value job_history_days)" 90
check "\"remember me\" lasts thirty days" "$(value remember_days)" 30
check "a silent device is never ended by itself" "$(value silent_end_days)" 0
check "a job that ran once is never removed by itself" "$(value one_time_job_days)" 0
check "an update has waited too long after thirty days" "$(value stuck_days)" 30
check "a device that has been silent for a day is news" "$(value alert_silent_hours)" 24
check "and so is a kind of update that could not be checked for a day" "$(value alert_unchecked_hours)" 24
check "every setting says what its default is" "$(curl -s -b "$JAR" $URL/settings | grep -c 'Default: ')" 31
check "the page speaks of the one cleaning-up rule that is in force from the start, and of no other" "$(curl -s -b "$JAR" $URL/settings | grep -c 'If that pass ran now, it would remove 0 devices altogether\.')" 1
check "nothing is marked as changed" "$(curl -s -b "$JAR" $URL/settings | grep -c '>changed<')" 0

echo "3. what is refused"
check "a number that is too large" "$(save -d log_days=99999)" 400
check "a number that is too small" "$(save -d session_hours=0)" 400
check "fewer than five minutes without use" "$(save -d idle_minutes=4)" 400
check "something that is not a number" "$(save -d sign_in_failures=ten)" 400
check "a level that does not exist" "$(save -d log_level=loud)" 400
check "a scan interval under five minutes" "$(save -d agent_scan_minutes=3)" 400
page=$(curl -s -b "$JAR" -d "csrf=$CSRF" -d log_days=14 -d session_hours=0 $URL/settings)
check "the page says nothing was saved" "$(echo "$page" | grep -c 'Nothing was saved')" 1
check "it marks the value that is wrong" "$(echo "$page" | grep -c 'This must be between 1 and 720')" 1
check "it gives back what was typed" "$(echo "$page" | grep -c 'name="log_days" type="number" value="14"')" 1
check "a good value beside a bad one is not saved" "$(value log_days)" 30

echo "4. what is accepted, and that it is in force"
check "four settings are saved together" "$(save -d log_days=14 -d session_hours=1 -d sign_in_failures=3 -d agent_scan_minutes=15 -d agent_log_level=debug)" 303
check "logs are now kept for fourteen days" "$(value log_days)" 14
check "four settings are marked as changed" "$(curl -s -b "$JAR" $URL/settings | grep -c '>changed<')" 5
check "each change is in the activity record with who made it" "$(curl -s -b "$JAR" $URL/activity | grep -o 'Changed the setting' | wc -l)" 5
check "the record says from what to what" "$(curl -s -b "$JAR" $URL/activity | grep -c 'from 30 days to 14 days')" 1
check "the changes are in the log" "$(grep -c 'Changed the setting' "$DIR/data/logs/portal-$TODAY.log")" 5
check "the Logs page says fourteen days" "$(curl -s -b "$JAR" $URL/logs | grep -c 'kept for 14 days')" 1
check "saving the same values again records nothing" "$(save -d log_days=14 >/dev/null; curl -s -b "$JAR" $URL/activity | grep -o 'Changed the setting' | wc -l)" 5

echo "5. old log files go when the time is shortened"
OLD=$(date -d '20 days ago' +%F)
OLDER=$(date -d '40 days ago' +%F)
echo 'time="x" level=info msg="twenty days ago"' >"$DIR/data/logs/portal-$OLD.log"
echo 'time="x" level=info msg="forty days ago"' >"$DIR/data/logs/portal-$OLDER.log"
echo 'time="x" level=info msg="a device, forty days ago"' >"$DIR/data/logs/device-abc-$OLDER.log"
check "an earlier day is offered on the Logs page" "$(curl -s -b "$JAR" $URL/logs | grep -c "day=$OLD&")" 1
check "and can be read" "$(curl -s -b "$JAR" "$URL/logs?day=$OLD" | grep -c 'twenty days ago')" 1
check "keeping twenty-five days is saved" "$(save -d log_days=25)" 303
check "the file from forty days ago is gone" "$([ -e "$DIR/data/logs/portal-$OLDER.log" ] && echo there || echo gone)" gone
check "so is a device's file from forty days ago" "$([ -e "$DIR/data/logs/device-abc-$OLDER.log" ] && echo there || echo gone)" gone
check "the file from twenty days ago is kept" "$([ -e "$DIR/data/logs/portal-$OLD.log" ] && echo there || echo gone)" there
check "today's file is kept" "$([ -s "$DIR/data/logs/portal-$TODAY.log" ] && echo there)" there

echo "6. the portal's own level"
check "the level is turned up to debug" "$(save -d log_level=debug)" 303
curl -s -b "$JAR" -o /dev/null $URL/dashboard
atleast "a page being read is now written to the file" "$(grep -c 'method=GET path=/dashboard' "$DIR/data/logs/portal-$TODAY.log")" 1
check "the level is turned down to warn" "$(save -d log_level=warn)" 303
n=$(grep -c 'level=info' "$DIR/data/logs/portal-$TODAY.log")
curl -s -b "$JAR" -d "csrf=$CSRF" -d name=tmp1 -d role=viewer -d password=another-password-123 -o /dev/null $URL/accounts
check "what is routine is no longer written" "$(grep -c 'level=info' "$DIR/data/logs/portal-$TODAY.log")" "$n"
atleast "but is still held for the Logs page" "$(curl -s -b "$JAR" "$URL/logs?level=info" | grep -c 'Made account tmp1')" 1
check "the level is given back to how the portal was started" "$(save -d log_level=)" 303

echo "7. an agent takes its settings from the portal"
T=$(curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1)
check "an enrollment token was made" "${#T}" 32
out=$(echo "$T" | "$PB" agent --portal $URL --enroll-file - --state "$DIR/agent.json" --once 2>&1)
check "the agent enrolled and reported" "$(echo "$out" | grep -c 'Reported')" 1
check "it was told to scan every fifteen minutes" "$(echo "$out" | grep -c 'The portal changed how often this agent scans" seconds=900')" 1
mkdir -p "$DIR/logs"
echo 'time="x" level=info msg="forty days ago"' >"$DIR/logs/agent-$OLDER.log"
echo 'time="x" level=info msg="twenty days ago"' >"$DIR/logs/agent-$OLD.log"
out=$("$PB" agent --state "$DIR/agent.json" --once 2>&1)
check "it deletes its own log files older than the portal says" "$([ -e "$DIR/logs/agent-$OLDER.log" ] && echo there || echo gone)" gone
check "and keeps the ones that are not" "$([ -e "$DIR/logs/agent-$OLD.log" ] && echo there || echo gone)" there

echo "8. signing in follows the settings"
for i in 1 2 3; do code -d token=wrong $URL/login >/dev/null; done
check "after three failures the right token is refused too" "$(code --data-urlencode "token@$DIR/data/admin-token" $URL/login)" 401
check "the pause is said to be one" "$(curl -s --data-urlencode "token@$DIR/data/admin-token" $URL/login | grep -c 'Too many failed attempts')" 1
check "a session already open still works" "$(code -b "$JAR" $URL/settings)" 200

echo "9. they survive a restart, and can be put back"
kill "$PID"; wait "$PID" 2>/dev/null
start
check "the portal is back" "$(code -b "$JAR" $URL/settings)" 200
check "logs are still kept for twenty-five days" "$(value log_days)" 25
check "a session still lasts one hour" "$(value session_hours)" 1
pb_stored "$DIR/stored"
check "the settings are kept" "$(grep -c '^{"portal":{.*"settings":{"log_days":25,' "$DIR/stored")" 1
check "and no secret among them" "$(grep -c "$(cat "$DIR/data/admin-token")" "$DIR/stored")" 0
check "every setting is put back" "$(code -b "$JAR" -d "csrf=$CSRF" $URL/settings/reset)" 303
check "logs are kept for thirty days again" "$(value log_days)" 30
check "sign-ins pause after ten failures again" "$(value sign_in_failures)" 10
check "nothing is marked as changed" "$(curl -s -b "$JAR" $URL/settings | grep -c '>changed<')" 0
check "putting them back is in the activity record" "$(curl -s -b "$JAR" $URL/activity | grep -c 'from 25 days to 30 days')" 1

echo "10. the rules for cleaning up"
check "fewer than seven days of silence is refused" "$(save -d silent_end_days=3)" 400
check "so is a job removed after more than ten years" "$(save -d one_time_job_days=99999)" 400
check "both rules are saved" "$(save -d silent_end_days=30 -d one_time_job_days=45)" 303
check "and shown" "$(value silent_end_days) $(value one_time_job_days)" "30 45"
page=$(curl -s -b "$JAR" $URL/settings)
check "the page says when they act, and that it is never at the moment they are saved" "$(echo "$page" | grep -c 'in the first minutes after midnight and when the portal is started, never at the moment they are saved')" 1
check "and what the next pass would take, which here is nothing" "$(echo "$page" | grep -c 'it would end the access of 0 devices, and it would remove 0 finished jobs and 0 runs of theirs, and it would remove 0 devices altogether\.')" 1
check "the record says each rule was set, from never" "$(curl -s -b "$JAR" "$URL/activity?q=from+never+to" | grep -o 'from never to [0-9]* days' | sort | tr '\n' ' ')" "from never to 30 days from never to 45 days "
kill "$PID"; wait "$PID" 2>/dev/null
start
check "they survive a restart, whose pass takes nothing it should not" "$(value silent_end_days) $(value one_time_job_days) $(curl -s -b "$JAR" "$URL/activity?q=the+settings+page+says+to" | grep -c 'the Settings page says to')" "30 45 0"
check "set back to never" "$(save -d silent_end_days=0 -d one_time_job_days=0)" 303
check "the page speaks of the one rule that is in force from the start" "$(curl -s -b "$JAR" $URL/settings | grep -c 'If that pass ran now, it would remove 0 devices altogether\.')" 1

echo "11. a device is removed thirty days after its access was ended"
check "the rule starts at thirty days, and is not marked as changed" "$(value ended_remove_days) $(curl -s -b "$JAR" $URL/settings | grep -c '>changed<')" "30 0"
check "less than a day is refused, and more than ten years" "$(save -d ended_remove_days=-1) $(save -d ended_remove_days=99999)" "400 400"
mint() { curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1; }
join() {
	curl -s -H 'Content-Type: application/json' -d "{\"token\":\"$(mint)\",\"hostname\":\"$1\"}" $URL/api/v1/enroll |
		sed -n 's/.*"id":"\([0-9a-f]*\)".*"secret":"\([0-9a-f]*\)".*/\1.\2/p'
}
report() { code -H "Authorization: Bearer $1" -H 'Content-Type: application/json' -d "{\"hostname\":\"$2\",\"os\":\"linux\",\"arch\":\"amd64\",\"agent\":\"1\",\"providers\":[\"apt\"],\"updates\":[{\"provider\":\"apt\",\"name\":\"curl\",\"current\":\"1\",\"target\":\"2\"}],\"software\":[{\"kind\":\"apt\",\"name\":\"curl\",\"version\":\"1\"},{\"kind\":\"apt\",\"name\":\"only-on-$2\",\"version\":\"1\"}]}" $URL/api/v1/report; }
OLD=$(join old-machine)
KEPT=$(join kept-machine)
check "two devices join and report" "$(report "$OLD" old-machine) $(report "$KEPT" kept-machine)" "200 200"
listed() { curl -s -b "$JAR" $URL/ | grep -c ">$1</a>"; }
check "both are listed" "$(listed old-machine) $(listed kept-machine)" "1 1"
check "the access of one is ended" "$(code -b "$JAR" -d "csrf=$CSRF" $URL/devices/${OLD%.*}/revoke)" 303
check "it is still listed" "$(listed old-machine)" 1
check "its page says the day it will be removed, and what says so" "$(curl -s -b "$JAR" $URL/devices/${OLD%.*} | tr "\n" " " | grep -c "access was ended on [0-9]* [A-Z][a-z]* 20[0-9]*\. It can no longer report or take work\. *It will be removed altogether, with its runs, in the first daily pass after [0-9]* [A-Z][a-z]* 20[0-9]*: .* says to 30 days after access is ended")" 1
check "the button that ends access says what follows" "$(curl -s -b "$JAR" $URL/devices/${KEPT%.*} | grep -c "Its record stays here for 30 days and is then removed altogether")" 1
check "the page says the next pass would remove nothing yet" "$(curl -s -b "$JAR" $URL/settings | grep -c 'it would remove 0 devices altogether')" 1
check "the one that stays is given a job, so that it has a run" "$(code -b "$JAR" -d "csrf=$CSRF" $URL/devices/${KEPT%.*}/act -d do=check)" 303
kill "$PID"; wait "$PID" 2>/dev/null
check "forty days pass, by the tests' own hand" "$("$PB" portal test-database ended "$PATCHBREECH_DATABASE" 2>&1)" ""
start
check "after the pass at the start, the one ended forty days ago is gone and the other is not" "$(listed old-machine) $(listed kept-machine)" "0 1"
check "its page is gone" "$(code -b "$JAR" $URL/devices/${OLD%.*})" 404
check "the record says what was removed, and why" "$(curl -s -b "$JAR" "$URL/activity?q=removed+device+old-machine" | grep -c 'Removed device old-machine (.*) with 0 runs: its access was ended 40 days ago, and the Settings page says to after 30')" 1
check "its agent is refused" "$(report "$OLD" old-machine)" 401
check "the other still reports" "$(report "$KEPT" kept-machine)" 200
check "the counts of installed software agree with a fresh count" "$("$PB" portal test-database software "$PATCHBREECH_DATABASE" 2>&1 | cut -d' ' -f1)" agrees
check "the rule is switched off" "$(save -d ended_remove_days=0)" 303
check "and reads as never, marked as changed" "$(value ended_remove_days) $(curl -s -b "$JAR" $URL/settings | grep -c '>changed<')" "0 1"
check "the record says so" "$(curl -s -b "$JAR" "$URL/activity?q=its+access+has+been+ended" | grep -c "from 30 days to never")" 1
check "the page promises nothing now" "$(curl -s -b "$JAR" $URL/settings | grep -c 'If that pass ran now')" 0
check "with the rule off, the button that ends access promises no removal" "$(curl -s -b "$JAR" $URL/devices/${KEPT%.*} | grep -c "Its record stays here\. To bring it back")" 1
check "the access of the other is ended" "$(code -b "$JAR" -d "csrf=$CSRF" $URL/devices/${KEPT%.*}/revoke)" 303
check "and the page of a device whose access was ended says nothing removes it" "$(curl -s -b "$JAR" $URL/devices/${KEPT%.*} | grep -c "Nothing removes it: the rule on the")" 1
kill "$PID"; wait "$PID" 2>/dev/null
"$PB" portal test-database ended "$PATCHBREECH_DATABASE" >/dev/null 2>&1
start
check "switched off, it survives a restart and removes nothing, however long ago" "$(value ended_remove_days) $(listed kept-machine)" "0 1"
check "put back to thirty days" "$(save -d ended_remove_days=30)" 303
check "the page says the next pass would take it" "$(curl -s -b "$JAR" $URL/settings | grep -c 'it would remove 1 device altogether (kept-machine)')" 1

echo "12. sign-in providers"
P=$URL/settings/sign-in
LONG=https://login.example.com/00000000-0000-4000-8000-000000000000/a-path-that-makes-it-long/v2.0
check "the page opens, with no provider yet" "$(curl -s -b "$JAR" $P | grep -c 'No provider yet')" 1
check "vera, a viewer, may not open it" "$(code -b "$DIR/vera" $P)" 403
check "an issuer address that is not protected is refused" "$(code -b "$JAR" -d "csrf=$CSRF" -d id=acme -d name=Acme -d kind=oidc --data-urlencode issuer=http://idp.example.com -d client=portal -d secret=acme-secret $P)" 400
check "a secret typed where its file's name goes is refused" "$(code -b "$JAR" -d "csrf=$CSRF" -d id=acme -d name=Acme -d kind=oidc --data-urlencode issuer=https://idp.example.com -d client=portal --data-urlencode 'secret=a secret/typed here' $P)" 400
check "a provider with a long issuer address is added" "$(code -b "$JAR" -d "csrf=$CSRF" -d id=acme -d name=Acme -d kind=oidc --data-urlencode "issuer=$LONG" -d client=portal -d secret=acme-secret $P)" 303
check "its issuer address is kept whole" "$(curl -s -b "$JAR" $P | grep -c "name=\"issuer\" type=\"text\" value=\"$LONG\"")" 1
check "the page gives the address to hand the provider" "$(curl -s -b "$JAR" $P | grep -c "<code>$URL/login/sso/acme/back</code>")" 1
check "started with no folder of secrets, it cannot be used, and the page says why" "$(curl -s -b "$JAR" $P | grep -c 'cannot be used</span><br><span class="meta">The portal was started without a folder of secrets: start it with --sso-secrets')" 1
check "so the sign-in page offers nothing more" "$(curl -s $URL/login | grep -c '/login/sso/')" 0
check "a second provider with the same ID is refused" "$(code -b "$JAR" -d "csrf=$CSRF" -d id=acme -d name=Other -d kind=saml --data-urlencode metadata=https://idp.example.com/metadata $P)" 400
check "a SAML provider is added by its metadata address" "$(code -b "$JAR" -d "csrf=$CSRF" -d id=corp -d name=Corp -d kind=saml --data-urlencode metadata=https://idp.example.com/metadata $P)" 303
check "it needs no secret, so the sign-in page offers it" "$(curl -s $URL/login | grep -c 'href="/login/sso/corp">Sign in with Corp</a>')" 1
check "the page gives its two addresses" "$(curl -s -b "$JAR" $P | grep -c "<code>$URL/login/sso/corp/acs</code><br>Audience (entity ID): <code>$URL/login/sso/corp/metadata</code>")" 1
check "the portal serves its own metadata there" "$(curl -s $URL/login/sso/corp/metadata | grep -c "Location=\"$URL/login/sso/corp/acs\"")" 1
check "turned off, it is offered no more" "$(code -b "$JAR" -d "csrf=$CSRF" -d change=1 -d id=corp -d name=Corp -d kind=saml --data-urlencode metadata=https://idp.example.com/metadata -d off=1 $P; curl -s $URL/login | grep -c '/login/sso/corp')" 3030
check "both are in the activity record" "$(curl -s -b "$JAR" $URL/activity | grep -o 'Added the sign-in provider' | wc -l)" 2
kill "$PID"; wait "$PID" 2>/dev/null
start
check "they survive a restart" "$(curl -s -b "$JAR" $P | grep -c 'data-provider="')" 2
check "one is removed" "$(code -b "$JAR" -d "csrf=$CSRF" $P/acme/delete)" 303
check "and the other" "$(code -b "$JAR" -d "csrf=$CSRF" $P/corp/delete; curl -s -b "$JAR" $P | grep -c 'No provider yet')" 3031

echo
if [ "$fails" -eq 0 ]; then echo "all passed"; else echo "$fails failed"; fi
exit "$fails"
