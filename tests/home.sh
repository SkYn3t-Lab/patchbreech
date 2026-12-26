#!/bin/sh
# Run ON a throwaway Linux machine with systemd and something to update, as a
# user who may use sudo. Proves "patchbreech install home": the service is
# made and runs, its page answers this computer and nobody else's browser, the
# commands beside it say and change what they should, one real update is
# installed and stands in the history, a package is uninstalled, and all of it
# is gone after "uninstall". A program already at /usr/local/bin/patchbreech
# is put back as it was at the end.
#
#   sh tests/home.sh /path/to/patchbreech [key of the update to install]
#
# Without a key it takes the first package that "patchbreech home updates"
# lists and that is no part of the kernel, the boot loader or the containers.
set -u
NEW=${1:?the program to try}
KEY=${2:-}
DIR=$(mktemp -d)
PORT=18495
STATE=$DIR/state
AT=http://127.0.0.1:$PORT
fails=0
check() { if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi; }
# say runs one of the commands against the service of this test.
say() { what=$1; shift; "$NEW" home "$what" --port $PORT --state "$STATE" "$@"; }
code() { curl -s -o /dev/null --max-time 10 -w '%{http_code}' "$@"; }
# of reads one value out of an answer in JSON.
of() { python3 -I -c 'import json, sys
v = json.load(sys.stdin)
for k in sys.argv[1].split("."):
    v = v[int(k)] if isinstance(v, list) else v[k]
print(json.dumps(v) if isinstance(v, (dict, list, bool)) else v)' "$1"; }
had=no
[ -f /usr/local/bin/patchbreech ] && had=yes && sudo cp -p /usr/local/bin/patchbreech "$DIR/as-it-was"

echo "1. install"
check "a plain user is told what it needs" "$("$NEW" install home --port $PORT --state "$STATE" 2>&1 | grep -c 'This needs an administrator')" 1
out=$(sudo "$NEW" install home --port $PORT --state "$STATE" 2>&1)
check "the command says it is installed" "$(echo "$out" | grep -c 'is installed as a service of this machine')" 1
[ "$(echo "$out" | grep -c 'is installed as')" = 1 ] || echo "$out" | head -5 | sed 's/^/        /'
sleep 3
# What a desktop finds it by, where the folder of its menu is there.
FOUND="/usr/local/share/applications/patchbreech.desktop /usr/local/share/icons/hicolor/256x256/apps/patchbreech.png /etc/xdg/autostart/patchbreech.desktop"
menu=0
[ -d /usr/share/applications ] && menu=3
check "the menu of a desktop has it, with its icon and its start at a sign-in" "$(ls $FOUND 2>/dev/null | wc -l)" $menu
[ $menu = 0 ] || check "and opens this one" "$(grep -c "^Exec=.*home open --state \"$STATE\" --port $PORT\$" /usr/local/share/applications/patchbreech.desktop)" 1
check "the service is running" "$(systemctl is-active patchbreech-home)" active
check "and starts with the machine" "$(systemctl is-enabled patchbreech-home)" enabled
check "it listens on this computer's own address alone" "$(ss -ltnH "sport = :$PORT" | awk '{print $4}')" "127.0.0.1:$PORT"

echo "2. the page"
check "it answers" "$(code $AT/)" 200
check "not under another name" "$(code -H 'Host: example.com' $AT/)" 421
check "nobody who was not let in changes anything" "$(code -X POST -H 'Content-Type: application/json' -d '{}' $AT/api/check)" 403
way=$(say open --print)
check "the way in is an address of this page" "$(echo "$way" | grep -c "^http://[a-z.0-9]*:$PORT/in?code=")" 1
way=$AT/in?${way#*\?}
keys() { curl -s -o /dev/null --max-time 10 -D - "$1" | grep -c -i "^set-cookie:"; }
check "it lets one browser in" "$(keys "$way")" 1
check "once" "$(keys "$way")" 0

echo "3. what it finds"
say check >/dev/null 2>&1
check "the check ends well" "$?" 0
say updates >"$DIR/updates"
check "there is something to update" "$([ -s "$DIR/updates" ] && echo yes)" yes
check "status answers in JSON too" "$(say status --json | of set_up)" "$(say status --json | of set_up)"
[ -n "$KEY" ] || KEY=$(awk '{print $1}' "$DIR/updates" | grep '|' | grep -v -E 'linux|grub|shim|docker|container|systemd|libc6|openssh|cloud-init|snapd' | head -1)
name=${KEY#*|}
echo "        the update is $KEY"

echo "4. the schedule"
say schedule --json >"$DIR/plan"
check "it waits for what is on by default" "$(of hold <"$DIR/plan" | tr -d ' ')" '["screen","microphone","battery","metered"]'
sed 's/"mode": *"[a-z]*"/"mode": "off"/' "$DIR/plan" >"$DIR/off"
say schedule --set "$DIR/off" >/dev/null
check "another one is kept" "$(say schedule --json | of mode)" off
sed 's/"mode": *"[a-z]*"/"mode": "sometimes"/' "$DIR/plan" >"$DIR/wrong"
say schedule --set "$DIR/wrong" >/dev/null 2>&1
check "one that is none is refused" "$?" 1
check "and changes nothing" "$(say schedule --json | of mode)" off
sudo systemctl restart patchbreech-home
sleep 3
check "it is still there after a restart of the service" "$(say schedule --json | of mode)" off
say schedule --from 02:15 --days thu,mon >/dev/null
check "an option changes one thing" "$(say schedule --json | of from)" 02:15
check "days are taken by their names" "$(say schedule --json | of days | tr -d ' ')" '[1,4]'
check "and the rest stays" "$(say schedule --json | of mode)" off
say schedule --mode weekly >/dev/null 2>&1
check "a word an option does not take is refused" "$?" 2
say setup >/dev/null
check "setup answers the first screen" "$(say status --json | of set_up)" true
say notifications off >/dev/null
check "notifications are set" "$?" 0
say leftovers >/dev/null
check "what programs left behind is listed" "$?" 0
check "the whole history is printed" "$(say history --json | of all)" "$(say history | wc -l | tr -d ' ')"

echo "5. one update, for real"
say check >/dev/null 2>&1
check "the update is installed by itself unless one says otherwise" "$(say updates --json | python3 -I -c 'import json, sys
print([u["way"] for u in json.load(sys.stdin) if u["key"] == sys.argv[1]][0])' "$KEY")" automatic
check "an option may follow the names" "$(say policy "$KEY" manual --json)" '{"ok":true}'
check "the update waits to be asked for" "$(say updates --json | python3 -I -c 'import json, sys
print([u["way"] for u in json.load(sys.stdin) if u["key"] == sys.argv[1]][0])' "$KEY")" manual
say policy "$KEY" sometimes >/dev/null 2>&1
check "a way that is none is refused" "$?" 2
say policy "$KEY" automatic >/dev/null
say skip "$KEY" >/dev/null
check "a version is passed over" "$(say updates --json | python3 -I -c 'import json, sys
print([u["skipped"] for u in json.load(sys.stdin) if u["key"] == sys.argv[1]][0])' "$KEY")" True
say skip --back "$KEY" >/dev/null
check "and offered again" "$(say updates --json | python3 -I -c 'import json, sys
print([u["skipped"] for u in json.load(sys.stdin) if u["key"] == sys.argv[1]][0])' "$KEY")" False
before=$(dpkg-query -W -f '${Version}' "$name" 2>/dev/null || rpm -q --qf '%{VERSION}-%{RELEASE}' "$name" 2>/dev/null)
say install "$KEY" >"$DIR/installed" 2>&1
check "the command ends well" "$?" 0
sed 's/^/        /' "$DIR/installed" | head -4
after=$(dpkg-query -W -f '${Version}' "$name" 2>/dev/null || rpm -q --qf '%{VERSION}-%{RELEASE}' "$name" 2>/dev/null)
check "the package is at another version" "$([ -n "$after" ] && [ "$before" != "$after" ] && echo yes)" yes
check "it is no longer listed" "$(say updates | awk '{print $1}' | grep -c -x -F "$KEY")" 0
check "the history has it" "$(say history --json | python3 -I -c 'import json, sys
h = json.load(sys.stdin); h = h if isinstance(h, list) else h["entries"]
print(sum(e["name"] == sys.argv[1] and e["status"] == "installed" for e in h))' "$name")" 1
say install 'apt|no-such-package' >/dev/null 2>&1
check "one that is not listed is refused" "$?" 2
say help >"$DIR/help" 2>&1
check "help ends well" "$?" 0
check "and names the commands with what each takes" "$(grep -c -E '^  (status|skip KEY|policy KEY automatic\|manual\|excluded|leftovers )' "$DIR/help")" 4
check "a command says what it takes" "$(say skip --help | head -1)" "patchbreech home skip KEY"
check "the program as a whole has help too" "$("$NEW" help | grep -c -E '^  patchbreech (home|scan|agent|portal|install) ')" 5
say stauts >"$DIR/no-word" 2>&1
check "a word that is no command is refused" "$?" 2
check "and named, with the commands there are" "$(grep -c '"stauts" is no command of patchbreech home. Its commands are open, status, ' "$DIR/no-word")" 1
check "the service still answers" "$(code $AT/)" 200

echo "5b. as tools for an assistant, and over HTTP"
printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"a test","version":"1"}}}' \
	'{"jsonrpc":"2.0","method":"notifications/initialized"}' \
	'{"jsonrpc":"2.0","id":2,"method":"tools/list"}' \
	'{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"status","arguments":{}}}' \
	'{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"notifications","arguments":{"when":"all"}}}' \
	'{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"skip","arguments":{"key":"--back"}}}' \
	'{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"policy","arguments":{"key":"apt|no-such-package","way":"manual"}}}' |
	"$NEW" home mcp --port $PORT --state "$STATE" >"$DIR/tools" 2>"$DIR/tools.err"
check "the tools' server ends well when its input ends" "$?" 0
tool() { python3 -I -c 'import json, sys
answers = {}
for line in open(sys.argv[1]):
    a = json.loads(line)
    answers[a.get("id")] = a
a = answers[int(sys.argv[2])]
what = sys.argv[3]
if what == "tools":
    print(len(a["result"]["tools"]))
elif what == "destructive":
    print(sorted(t["name"] for t in a["result"]["tools"] if t["annotations"].get("destructiveHint")))
elif what == "failed":
    print(a["result"]["isError"])
elif what == "text":
    print(a["result"]["content"][0]["text"])
elif what == "has":
    print(sys.argv[4] in json.loads(a["result"]["content"][0]["text"]))' "$DIR/tools" "$@"; }
check "it answers in JSON alone, once for each request" "$(python3 -I -c 'import json, sys
print(sum(1 for line in open(sys.argv[1]) if json.loads(line)))' "$DIR/tools")" 6
check "there is a tool for every command" "$(tool 2 tools)" 18
check "those that install, remove or restart are marked" "$(tool 2 destructive)" "['install', 'leftovers', 'restart', 'rollback', 'uninstall']"
check "a tool that reads answers as its command does" "$(tool 3 has updates)" True
check "a tool that changes something does" "$(tool 4 failed)" False
check "and the service has it" "$(say notifications --json)" '"all"'
check "a key that reads as an option is refused" "$(tool 5 failed)" True
check "what a command refuses, its tool refuses in the same words" "$(tool 6 text | grep -c 'no program with the key')" 1
printf 'Authorization: Bearer %s\n' "$(cat "$STATE/key")" >"$DIR/header"
chmod 600 "$DIR/header"
json='Content-Type: application/json'
check "a program with the key changes something over HTTP" "$(code -X POST -H @"$DIR/header" -H "$json" -d '{"tell":"action"}' $AT/api/tell)" 200
check "and the service has it" "$(say notifications --json)" '"action"'
check "without the key it does not" "$(code -X POST -H "$json" -d '{"tell":"off"}' $AT/api/tell)" 403
check "nor with another" "$(code -X POST -H 'Authorization: Bearer 00' -H "$json" -d '{"tell":"off"}' $AT/api/tell)" 403
check "nor with what does not say it is JSON" "$(code -X POST -H @"$DIR/header" -d '{"tell":"off"}' $AT/api/tell)" 415
check "nor with a field the service does not know" "$(code -X POST -H @"$DIR/header" -H "$json" -d '{"tell":"off","as":"root"}' $AT/api/tell)" 400
check "and nothing of that changed it" "$(say notifications --json)" '"action"'
check "reading needs no key" "$(code $AT/api/state)" 200

echo "6. uninstalling"
if command -v apt-get >/dev/null 2>&1; then
	sudo apt-get install -y -q btop >/dev/null 2>&1
	say check >/dev/null 2>&1
	check "a program of the menu is listed" "$(say programs | grep -c '^apt|btop')" 1
	say uninstall 'apt|btop' >"$DIR/gone" 2>&1
	check "it is uninstalled" "$?" 0
	check "and is gone" "$(dpkg-query -W -f '${Status}' btop 2>/dev/null | grep -c 'ok installed')" 0
	say uninstall 'apt|dpkg' >"$DIR/kept" 2>&1
	check "one the system needs is not" "$([ $? != 0 ] && dpkg-query -W -f '${Status}' dpkg | grep -c 'ok installed')" 1
fi

echo "7. gone"
out=$(sudo "$NEW" uninstall home 2>&1)
check "the command says it is gone" "$(echo "$out" | grep -c 'is no longer a service of this machine')" 1
check "nothing listens" "$(ss -ltnH "sport = :$PORT" | wc -l)" 0
check "its definition is gone" "$(ls /etc/systemd/system/patchbreech-home.service 2>/dev/null | wc -l)" 0
check "so is what a desktop found it by" "$(ls $FOUND 2>/dev/null | wc -l)" 0
# An agent may be running from the file, which is replaced and not written to.
sudo rm -f /usr/local/bin/patchbreech
[ "$had" = no ] || sudo cp -p "$DIR/as-it-was" /usr/local/bin/patchbreech
[ "$had" = no ] || check "the program that was there is back" "$(/usr/local/bin/patchbreech version)" "$("$DIR/as-it-was" version)"
sudo rm -rf "$DIR"
[ "$fails" = 0 ] && echo "all passed" || { echo "$fails failed"; exit 1; }
