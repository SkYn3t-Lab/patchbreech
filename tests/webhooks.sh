#!/bin/sh
# End-to-end test of webhooks.
#
#   sh tests/webhooks.sh /path/to/patchbreech
#
# Starts a portal on a loopback port with a throwaway data directory and a
# database of its own (tests/database.sh says what that needs), and a listener
# on another port that stands for a program, and checks:
#
#   1. a webhook without a folder or a file says what it lacks
#   2. one is added by its form, tested, and its call is signed as the secret
#      in its file says
#   3. a new device and a new critical update are told of, by JSON and as a
#      line for a chat
#   4. what is not taken waits, over a start of the portal too, and arrives in
#      its order
#   5. the commands and the setup document do the same, and nothing the portal
#      shows, answers or logs holds the address
#
# Needs curl and python3. Installs nothing.
set -u
PB=${1:?usage: webhooks.sh /path/to/patchbreech}
. "$(dirname "$0")/database.sh"
pb_database
PORT=${WEBHOOKS_TEST_PORT:-18640}
HEARS=$((PORT + 1))
URL=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
JAR=$DIR/erin
fails=0
PID='' LPID=''

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 20 "$@"; }
get() { curl -s --max-time 20 -b "$JAR" "$URL$1"; }
count() { grep -oF "$1" | wc -l | tr -d ' '; }
finish() {
	kill $PID $LPID 2>/dev/null
	wait $PID $LPID 2>/dev/null
	pb_databases_drop
	rm -rf "$DIR"
}
up() { # the portal's further options
	"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" "$@" >>"$DIR/portal.out" 2>&1 &
	PID=$!
	for _ in $(seq 1 60); do
		[ "$(code $URL/login)" = 200 ] && break
		sleep 0.3
	done
}
down() { kill "$PID"; wait "$PID" 2>/dev/null; }
# The listener keeps each call as a line of JSON, with whether its signature
# holds, and answers with the status in the file "status".
cat >"$DIR/listener.py" <<'EOF'
import base64, hashlib, hmac, http.server, json, sys
folder, port, key = sys.argv[1], int(sys.argv[2]), base64.b64decode(sys.argv[3])
class Hears(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        body = self.rfile.read(int(self.headers.get("Content-Length", 0)))
        h = self.headers
        said = "%s.%s." % (h.get("webhook-id"), h.get("webhook-timestamp"))
        want = "v1," + base64.b64encode(hmac.new(key, said.encode() + body, hashlib.sha256).digest()).decode()
        with open(folder + "/heard", "a") as f:
            f.write(json.dumps({"path": self.path, "signed": h.get("webhook-signature") == want, "body": json.loads(body)}) + "\n")
        self.send_response(int(open(folder + "/status").read()))
        self.end_headers()
    def log_message(self, *a):
        pass
http.server.HTTPServer(("127.0.0.1", port), Hears).serve_forever()
EOF
SECRET=$(printf 0123456789abcdef0123456789abcdef | base64)
listen() { python3 "$DIR/listener.py" "$DIR" $HEARS $SECRET & LPID=$!; }
# heard path what -> what the calls to a path say, one a line
heard() {
	python3 -c '
import json, sys
for line in open(sys.argv[1]):
    c = json.loads(line)
    if c["path"] == sys.argv[2]:
        print(eval(sys.argv[3], {"c": c, "b": c["body"]}))' "$DIR/heard" "$1" "$2"
}
until_heard() { # path, how many calls, seconds
	n=0
	while [ "$(heard "$1" 1 | wc -l)" -lt "$2" ] && [ $n -lt "$3" ]; do sleep 1; n=$((n + 1)); done
	heard "$1" 1 | wc -l | tr -d ' '
}
: >"$DIR/heard"
echo 200 >"$DIR/status"
trap finish EXIT

echo "1. what it lacks"
up
code -c "$DIR/token" --data-urlencode "token@$DIR/data/admin-token" $URL/login >/dev/null
C0=$(curl -s -b "$DIR/token" $URL/settings | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
curl -s -b "$DIR/token" -d "csrf=$C0" -d name=erin -d role=admin -d password=erin-password-12345 -o /dev/null $URL/accounts
enter() {
	code -c "$JAR" -d name=erin -d token=erin-password-12345 $URL/login >/dev/null
	CSRF=$(get /settings | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
}
enter
post() { path=$1; shift; code -b "$JAR" -d "csrf=$CSRF" "$@" "$URL$path"; }
token() { curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1; }
enroll() { T=$(token); curl -s -H 'Content-Type: application/json' -d "{\"token\":\"$T\",\"hostname\":\"$1\"}" $URL/api/v1/enroll | sed 's/.*"id":"\([0-9a-f]*\)","secret":"\([0-9a-f]*\)".*/\1.\2/'; }
report() { code -H "Authorization: Bearer $1" -H 'Content-Type: application/json' -d "$2" $URL/api/v1/report; }
check "the page says how the portal is given a folder" "$(get /settings/webhooks | count '<code>--webhook-secrets</code> and the folder')" 1
check "one is added all the same" "$(post /settings/webhooks -d name=Program -d file=program -d form=json -d event=device.added -d event=update.critical)" 303
check "and cannot be called" "$(get /settings/webhooks | count 'cannot be called')" 1
check "an address in place of the file's name is refused" "$(post /settings/webhooks -d name=X --data-urlencode file=https://chat.example/x -d event=attention)" 400
check "a folder that is not there keeps the portal from starting" "$("$PB" portal --listen 127.0.0.1:$((PORT + 2)) --data "$DIR/other" --webhook-secrets "$DIR/nothing" 2>&1 | grep -c 'webhook-secrets names')" 1
down
mkdir -m 700 "$DIR/hooks"
up --webhook-secrets "$DIR/hooks"
enter
check "with the folder it says that the file is missing" "$(get /settings/webhooks | count 'the file program is not in the folder')" 1

echo "2. a test, signed"
listen
(umask 077; printf 'http://127.0.0.1:%s/program-9f3c\nwhsec_%s\n' $HEARS $SECRET >"$DIR/hooks/program"; printf 'http://127.0.0.1:%s/chat-71aa\n' $HEARS >"$DIR/hooks/chat")
sleep 1
ID=$(get /settings/webhooks | sed -n 's/.*data-webhook="\([0-9a-f]*\)".*/\1/p' | head -1)
check "a test is sent" "$(post "/settings/webhooks/$ID/test")" 303
check "it arrives, and its signature holds" "$(heard /program-9f3c '(b["event"], c["signed"])')" "('test', True)"
check "the page says that it was taken" "$(get /settings/webhooks | count '>taken</span>')" 1
check "and that its address is not encrypted" "$(get /settings/webhooks | count 'not encrypted')" 1

echo "3. what happens"
check "a chat is added" "$(post /settings/webhooks -d name=Channel -d file=chat -d form=chat -d event=update.critical)" 303
WEB=$(enroll web-01) BOX=$(enroll box-01)
check "each device is told of" "$(until_heard /program-9f3c 3 20)" 3
check "by its name, with its page" "$(heard /program-9f3c '(b.get("data", {}).get("name"), b["link"].startswith("'$URL'/devices/"))' | tail -2 | tr '\n' ' ')" "('web-01', True) ('box-01', True) "
TLS='{"provider":"apt","name":"acme-tls","current":"3.0.1","target":"3.0.2","security":true,"severity":"critical"}'
LOW='{"provider":"apt","name":"acme-edit","current":"1","target":"2","security":true,"severity":"low"}'
HEAD='"os":"linux","arch":"amd64","agent":"1","interval":3600,"providers":["apt"]'
report "$WEB" "{\"hostname\":\"web-01\",$HEAD,\"updates\":[$TLS,$LOW]}" >/dev/null
report "$BOX" "{\"hostname\":\"box-01\",$HEAD,\"updates\":[$TLS]}" >/dev/null
check "a critical update on two devices is one call" "$(until_heard /chat-71aa 1 100)" 1
check "a line for the chat, and the other update is not in it" "$(heard /chat-71aa 'b["text"]')" "1 critical security update is newly pending: acme-tls on 2 devices. $URL/patches"
check "and JSON for the program" "$(heard /program-9f3c '(b["event"], b.get("data", {}).get("count"))' | tail -1)" "('update.critical', 1)"

echo "4. what is not taken"
echo 503 >"$DIR/status"
enroll first >/dev/null
enroll second >/dev/null
sleep 3
check "both wait" "$(get /settings/webhooks | count '2 waiting')" 1
check "and the page says why" "$(get /settings/webhooks | count 'it answered 503')" 1
down
: >"$DIR/heard"
echo 200 >"$DIR/status"
up --webhook-secrets "$DIR/hooks"
check "after a start they arrive" "$(until_heard /program-9f3c 2 40)" 2
check "in their order" "$(heard /program-9f3c 'b["data"]["name"]' | tr '\n' ' ')" "first second "
enter
sleep 1
check "and none waits" "$(get /settings/webhooks | count ' waiting</span>')" 0

echo "5. by commands and as a file"
KEY=$(curl -s -b "$JAR" -d "csrf=$CSRF" -d label=hooks -d ends=never -d where=all -d p_settings=write $URL/account/keys | sed -n 's/.*<pre class="once">\(pb_[0-9a-f_]*\)<.*/\1/p' | head -1)
[ -n "$KEY" ] || { echo "  FAIL  no key was made"; fails=$((fails + 1)); }
(umask 077; printf '%s\n' "$KEY" >"$DIR/key")
cli() { "$PB" api "$@" --portal "$URL" --api-key-file "$DIR/key" 2>&1; }
check "the command lists both" "$(cli list-webhooks | grep -c '"file":')" 2
check "it changes one and leaves the rest" "$(cli change-webhook --id "$ID" --events attention | python3 -c 'import json,sys; d=json.load(sys.stdin); print(d["name"], d["events"])')" "Program ['attention']"
check "it sends a test" "$(cli test-webhook --id "$ID" | grep -c 'which was taken')" 1
echo 500 >"$DIR/status"
check "and says when that is not taken" "$(cli test-webhook --id "$ID" | grep -c 'it answered 500')" 1
cli export-setup >"$DIR/setup.json"
check "the setup document has both" "$(python3 -c 'import json,sys; print([w["name"] for w in json.load(open(sys.argv[1]))["webhooks"]])' "$DIR/setup.json")" "['Program', 'Channel']"
check "the command deletes one" "$(cli delete-webhook --id "$ID" | grep -c 'deleted')" 1
check "applying the document puts it back" "$(cli apply-setup --setup "$DIR/setup.json" | grep -c '"did": *"add"')" 1
{ get /settings/webhooks; get '/activity'; cli list-webhooks; cat "$DIR/setup.json" "$DIR/portal.out" "$DIR"/data/logs/*; } >"$DIR/all"
check "nothing the portal shows or logs has an address" "$(grep -c 'program-9f3c\|chat-71aa\|whsec_' "$DIR/all")" 0

echo
if [ "$fails" -eq 0 ]; then echo "all passed"; else echo "$fails failed"; fi
exit "$fails"
