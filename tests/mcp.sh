#!/bin/sh
# End-to-end test of the server for AI assistants, `patchbreech mcp`.
#
#   sh tests/mcp.sh /path/to/patchbreech
#
# Starts a portal on a loopback port with a throwaway data directory and a
# device in it, makes API keys, and talks to `patchbreech mcp` as an
# assistant does, over its standard input and output: how it starts and
# ends, what it offers, what a key made for looking sees and is refused,
# what a key made for acting does on the portal, and what is said when the
# portal cannot be reached. Needs python3 to be the assistant. Installs
# nothing.
set -u
PB=${1:?usage: mcp.sh /path/to/patchbreech}
. "$(dirname "$0")/database.sh"
pb_database
command -v python3 >/dev/null 2>&1 || { echo "CANNOT RUN: python3 is needed to be the assistant"; exit 3; }
PORT=${MCP_TEST_PORT:-18537}
URL=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
JAR=$DIR/cookies
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 10 "$@"; }
get() { curl -s --max-time 10 -b "$JAR" "$URL$1"; }
finish() {
	kill "$PID" 2>/dev/null
	pb_databases_drop
	rm -rf "$DIR"
}

# The assistant. It starts the server, opens the session in one of the two
# ways the protocol has, calls one tool or asks for the list, and prints
# what an expression makes of the answer: a is the answer's own JSON, or
# its text where it is an error, failed says which, and r is the whole
# result. Whatever else is on standard output fails it.
cat >"$DIR/assistant.py" <<'EOF'
import json, os, subprocess, sys

pb, url, key, way, tool, args, expression = sys.argv[1:8]
server = subprocess.Popen([pb, "mcp", "--portal", url, "--api-key-file", key], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
heard = []


def say(message):
    server.stdin.write(json.dumps(message) + "\n")
    server.stdin.flush()


def ask(number, method, params):
    if way == "new":
        params = dict(params, _meta={"io.modelcontextprotocol/protocolVersion": "2026-07-28", "io.modelcontextprotocol/clientCapabilities": {}})
    say({"jsonrpc": "2.0", "id": number, "method": method, "params": params})
    line = server.stdout.readline()
    heard.append(line)
    answer = json.loads(line)
    assert answer["jsonrpc"] == "2.0" and answer["id"] == number, line
    return answer


try:
    if way == "new":
        opening = ask(1, "server/discover", {})["result"]
    else:
        opening = ask(1, "initialize", {"protocolVersion": "2025-11-25", "capabilities": {}, "clientInfo": {"name": "test", "version": "1"}})["result"]
        say({"jsonrpc": "2.0", "method": "notifications/initialized"})
    if tool == "-":
        r = ask(2, "tools/list", {})["result"]
        a, failed = r["tools"], False
    elif tool == "each":
        # Every tool that reads, in one session; args holds what they need.
        given, wrong = json.loads(args), []
        listed = [t for t in ask(2, "tools/list", {})["result"]["tools"] if t["annotations"]["readOnlyHint"]]
        for number, t in enumerate(listed, 3):
            needs = {n: given[t["name"] + "." + n] for n in t["inputSchema"].get("required", [])}
            r = ask(number, "tools/call", {"name": t["name"], "arguments": needs})["result"]
            if r["isError"]:
                wrong.append(t["name"] + ": " + r["content"][0]["text"])
        a, failed = "%d read, %d wrong %s" % (len(listed), len(wrong), "; ".join(wrong)), False
    else:
        r = ask(2, "tools/call", {"name": tool, "arguments": json.loads(args)})["result"]
        failed, a = r["isError"], r["content"][0]["text"]
        if not failed:
            a = json.loads(a)
    server.stdin.close()
    rest = server.stdout.read()
    end = server.wait(10)
    errors = server.stderr.read()
    with open(key) as f:
        secret = f.read().strip()
    if rest or end != 0:
        print("the server ended with %s and said more: %r %r" % (end, rest[:80], errors[:200]))
    elif secret in "".join(heard) + errors:
        print("the key is in what the server said")
    else:
        print(eval(expression))
finally:
    server.kill()
EOF
# ask key-name tool arguments expression
ask() { python3 -I "$DIR/assistant.py" "$PB" "$URL" "$DIR/$1.key" old "$2" "$3" "$4" 2>&1 | tail -1; }
asknew() { python3 -I "$DIR/assistant.py" "$PB" "$URL" "$DIR/$1.key" new "$2" "$3" "$4" 2>&1 | tail -1; }

"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" >>"$DIR/portal.out" 2>&1 &
PID=$!
trap finish EXIT
for _ in 1 2 3 4 5 6 7 8 9 10; do
	[ "$(code $URL/login)" = 200 ] && break
	sleep 0.3
done
code -c "$JAR" -d with=token --data-urlencode "token@$DIR/data/admin-token" $URL/login >/dev/null
CSRF=$(get /add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
T=$(curl -s -b "$JAR" -d "csrf=$CSRF" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1)
A=$(curl -s -H 'Content-Type: application/json' -d "{\"token\":\"$T\",\"hostname\":\"web-01\"}" $URL/api/v1/enroll | sed 's/.*"id":"\([0-9a-f]*\)","secret":"\([0-9a-f]*\)".*/\1.\2/')
AID=${A%.*}
code -H "Authorization: Bearer $A" -H 'Content-Type: application/json' -d '{"hostname":"web-01","os":"linux","arch":"amd64","agent":"26.12.1","interval":3600,"providers":["apt"],"updates":[
 {"provider":"apt","name":"curl","current":"8.5.0-1","target":"8.5.0-2","security":true},
 {"provider":"apt","name":"tzdata","current":"2025a","target":"2025b"},
 {"provider":"apt","name":"held-back","current":"1.0","blocked":"kept back"}],
 "software":[{"kind":"apt","name":"openssl","version":"3.0.13"},{"kind":"apt","name":"curl","version":"8.5.0-1"}]}' $URL/api/v1/report >/dev/null
curl -s -b "$JAR" -d "csrf=$CSRF" -d name=ada -d role=admin -d password=ada-password-12345 -o /dev/null $URL/accounts
code -c "$DIR/ada" -d name=ada -d token=ada-password-12345 $URL/login >/dev/null
adacsrf() { curl -s -b "$DIR/ada" $URL/account | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1; }
mk() { # file [what the form sends]: a key of ada's, kept in that file
	f=$DIR/$1.key; shift
	(umask 077; curl -s -b "$DIR/ada" -d "csrf=$(adacsrf)" -d ends=never -d where=all "$@" $URL/account/keys | sed -n 's/.*<pre class="once">\(pb_[0-9a-f_]*\)<.*/\1/p' | head -1 >"$f")
}
SEES="-d p_inventory=read -d p_vulnerabilities=read -d p_tags=read -d p_activity=read -d p_overview=read"
mk looks -d "label=an assistant that looks" $SEES -d p_devices=read -d p_jobs=read -d p_scripts=read -d p_settings=read -d p_logs=read -d p_reports=read -d p_accounts=read
mk arranges -d "label=an assistant that arranges" -d p_scripts=write -d p_script-editing=write -d p_settings=write -d p_devices=read -d p_enrollment=write
mk acts -d "label=an assistant that acts" $SEES -d p_devices=write -d p_install=write -d p_jobs=write
mk little -d "label=an assistant for tags" -d p_tags=read

echo "1. starting"
check "the keys were made" "$(cat "$DIR"/looks.key "$DIR"/acts.key "$DIR"/little.key | grep -c '^pb_')" 3
said=$("$PB" mcp --portal $URL 2>&1 </dev/null); check "without a key it does not start" "$? $(echo "$said" | grep -c 'api-key-file')" "1 1"
said=$("$PB" mcp --portal http://portal.example --api-key-file "$DIR/looks.key" 2>&1 </dev/null); check "a key is not sent to another machine without encryption" "$?" 1
said=$("$PB" mcp --portal $URL --api-key-file - 2>&1 <"$DIR/looks.key"); check "a key on standard input is refused, which is the assistant's" "$? $(echo "$said" | grep -c 'standard input')" "1 1"
said=$("$PB" mcp --portal $URL --api-key-file "$DIR/looks.key" 2>&1 </dev/null); check "it ends by itself when the assistant goes, and says nothing" "$?$said" 0

echo "2. what it offers"
check "a session opened the older way" "$(ask looks - '{}' 'opening["protocolVersion"] + " " + opening["serverInfo"]["name"]')" "2025-11-25 patchbreech"
check "and the newer way" "$(asknew looks - '{}' '" ".join(opening["supportedVersions"])')" "2026-07-28 2025-11-25"
check "34 tools that look and 52 that change something" "$(ask looks - '{}' '"%d %d" % (sum(t["annotations"]["readOnlyHint"] for t in a), sum(t["description"].startswith("CHANGES SOMETHING") for t in a))')" "34 52"
check "the one that makes a token for adding devices has to be told a file, and is one to ask about" "$(ask looks - '{}' '[("file" in t["inputSchema"]["required"], t["annotations"]["destructiveHint"]) for t in a if t["name"] == "create_enrollment_token"]')" "[(True, True)]"
check "the same both ways" "$(ask looks - '{}' '" ".join(t["name"] for t in a)')" "$(asknew looks - '{}' '" ".join(t["name"] for t in a)')"

echo "3. looking"
check "whose key it is" "$(ask looks key_info '{}' 'a["you"]')" ada
check "the devices" "$(ask looks list_devices '{}' '"%d %s %d" % (a["total"], a["result"][0]["name"], a["result"][0]["pending"])')" "1 web-01 2"
check "the same the newer way" "$(asknew looks list_devices '{}' '"%d %s" % (a["total"], a["result"][0]["id"])')" "1 $AID"
check "one device with its updates" "$(ask looks get_device "{\"id\":\"$AID\"}" '" ".join(u["name"] for u in a["updates"])')" "curl tzdata held-back"
check "where a package is" "$(ask looks search_software '{"name":"openss"}' '"%d %s" % (a["total"], "3.0.13" in json.dumps(a["result"]))')" "1 True"
NEXT=$(ask looks device_software "{\"id\":\"$AID\",\"limit\":1}" 'a["next_after"]')
check "a list in pages goes on where it stopped" "$(ask looks device_software "{\"id\":\"$AID\",\"limit\":1,\"after\":\"$NEXT\"}" '"%d %d %s" % (a["total"], len(a["result"]), "next_after" in a)')" "2 1 False"
check "a device that does not exist" "$(ask looks get_device '{"id":"ffffffffffff"}' 'str(failed) + " " + a[:23]')" "True the portal answered 404"
check "a path is no device" "$(ask looks get_device '{"id":"../jobs"}' 'str(failed) + " " + a')" "True there is nothing with that id"
check "an argument nobody asked for is refused" "$(ask looks list_devices '{"color":"red"}' 'str(failed) + " " + a')" "True list_devices takes no argument \"color\""

echo "4. a key made for looking changes nothing"
check "checking a device is refused in the portal's words" "$(ask looks check_device "{\"id\":\"$AID\"}" 'str(failed) + " " + str(a.startswith("the portal refused this: this key")) + " " + str("devices" in a and "write" in a)')" "True True True"
check "so is installing" "$(ask looks install_updates "{\"id\":\"$AID\",\"updates\":\"all\"}" 'str(failed) + " " + str(a.startswith("the portal refused this: "))')" "True True"
check "so is restarting" "$(ask looks restart_device "{\"id\":\"$AID\"}" 'str(failed) + " " + str(a.startswith("the portal refused this: "))')" "True True"
check "so is a job" "$(ask looks create_job "{\"title\":\"x\",\"devices\":[\"$AID\"],\"updates\":\"all\"}" 'str(failed) + " " + str(a.startswith("the portal refused this: "))')" "True True"
check "and no job was made" "$(ask looks list_jobs '{}' 'a["total"]')" 0
check "a key for tags sees no devices" "$(ask little list_devices '{}' 'str(failed) + " " + str(a.startswith("the portal refused this: "))')" "True True"
check "but the tags a new portal has" "$(ask little list_tags '{}' 'a["total"] > 0')" True

echo "5. a key made for acting"
J=$(ask acts check_device "{\"id\":\"$AID\"}" 'a["job"]')
check "a check becomes a job on the portal" "$(ask looks get_job "{\"id\":\"$J\"}" 'a["title"] + " " + str(len(a["runs"]))')" "Check web-01 for updates 1"
I=$(ask acts install_updates "{\"id\":\"$AID\",\"items\":[{\"provider\":\"apt\",\"name\":\"curl\"}]}" 'a["job"]')
check "an install of one named update is only that" "$(ask looks get_job "{\"id\":\"$I\"}" 'a["does"]')" "refresh package lists, then install 1 chosen update"
check "an install with nothing named is refused by the portal" "$(ask acts install_updates "{\"id\":\"$AID\"}" 'str(failed) + " " + a[:23]')" "True the portal answered 400"
check "restarting is still refused: the key may not" "$(ask acts restart_device "{\"id\":\"$AID\"}" 'str(failed) + " " + str("restart" in a)')" "True True"
P=$(ask acts create_job "{\"title\":\"Nightly\",\"devices\":[\"$AID\"],\"updates\":\"security\",\"policy\":true,\"when\":\"recurring\",\"schedule\":\"0 3 * * *\",\"min_age_days\":3}" 'a["job"]')
check "a policy is made" "$(ask looks list_policies '{}' '"%d %s" % (a["total"], a["result"][0]["title"])')" "1 Nightly"
check "and turned off" "$(ask acts job_action "{\"id\":\"$P\",\"action\":\"disable\"}" 'a["did"]') $(ask looks get_job "{\"id\":\"$P\"}" 'a["enabled"]')" "disable False"
check "the activity record names the key" "$(ask looks list_activity '{"q":"an assistant that acts"}' 'a["total"] > 0')" True
SID=$(ask arranges create_script '{"name":"is it up","body":"true"}' 'a["id"]')
check "a script is saved by a tool, and read by one" "$(ask looks get_script "{\"id\":\"$SID\"}" 'a["name"] + " " + a["shell"] + " " + a["body"]')" "is it up sh true"
check "a key that looks saves none" "$(ask looks create_script '{"name":"x","body":"true"}' 'str(failed) + " " + str(a.startswith("the portal refused this: "))')" "True True"
HID=$(ask arranges hold_updates '{"pattern":"nginx*","why":"waits for the vendor"}' 'a["id"]')
check "a name is held by a tool" "$(ask looks list_held '{}' '"%d %s" % (a["total"], a["result"][0]["pattern"])')" "1 nginx*"
check "and let go" "$(ask arranges release_hold "{\"id\":\"$HID\"}" 'a["did"]') $(ask looks list_held '{}' 'a["total"]')" "deleted 0"
TF="$DIR/made.token"
check "a token is made by a tool, and is not in what the tool answers" "$(ask arranges create_enrollment_token "{\"label\":\"by an assistant\",\"file\":\"$TF\"}" '"%s %s %s" % ("token" in a, a["label"], a["written_to"] == "'"$TF"'")')" "False by an assistant True"
check "it is in the file, for its owner alone" "$(wc -c <"$TF" | tr -d ' ') $(stat -c %a "$TF")" "33 600"
T1=$(ask arranges list_enrollment_tokens '{}' 'a["total"]')
check "a file that is there is not written over, and no second token is made" "$(ask arranges create_enrollment_token "{\"file\":\"$TF\"}" 'str(failed) + " " + str("so nothing was asked" in a)') $(ask arranges list_enrollment_tokens '{}' 'a["total"]') $(wc -c <"$TF" | tr -d ' ')" "True True $T1 33"
check "without a file an assistant gets none" "$(ask arranges create_enrollment_token '{}' 'str(failed) + " " + a')" 'True create_enrollment_token needs the argument "file"'
check "every tool that looks answers, but for the list of tokens, which a key made for looking is refused, and a provider that is not there" "$(ask looks each "{\"get_script.id\":\"$SID\",\"get_device.id\":\"$AID\",\"device_software.id\":\"$AID\",\"device_containers.id\":\"$AID\",\"search_software.name\":\"curl\",\"get_job.id\":\"$J\",\"get_account_provisioning.id\":\"none\"}" 'a.strip()')" "34 read, 2 wrong list_enrollment_tokens: the portal refused this: this key needs the permission enrollment at the level write, and has no access to it; get_account_provisioning: the portal answered 404: there is nothing with that ID"

echo "6. when it cannot"
echo pb_000000000000_00 >"$DIR/madeup.key"
chmod 600 "$DIR/madeup.key"
check "a key the portal does not know" "$(ask madeup list_devices '{}' 'str(failed) + " " + a[:23]')" "True the portal answered 401"
code -b "$DIR/ada" -d "csrf=$(adacsrf)" "$URL/account/keys/$(cut -d_ -f2 "$DIR/acts.key")/revoke" >/dev/null
check "a key that was revoked" "$(ask acts check_device "{\"id\":\"$AID\"}" 'str(failed) + " " + a[:23]')" "True the portal answered 401"
echo "at the portal's own address"
mk far -d "label=an assistant elsewhere" $SEES -d p_devices=write -d p_install=write -d p_jobs=write
# post key-name message [curl options]: the answer's status, then its text
post() { k=$1; m=$2; shift 2; curl -s --max-time 20 -w '\n%{http_code}' -H "Authorization: Bearer $(cat "$DIR/$k.key")" -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' "$@" -d "$m" $URL/mcp; }
said() { python3 -I -c "import json,sys; body,_,status=sys.stdin.read().rpartition(chr(10)); a=json.loads(body or '{}'); print(status, $1)"; }
check "it is opened the older way" "$(post looks '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}' | said 'a["result"]["protocolVersion"]')" "200 2025-11-25"
check "it offers the tools that use no file of the portal's machine" "$(post looks '{"jsonrpc":"2.0","id":2,"method":"tools/list"}' -H 'MCP-Protocol-Version: 2025-11-25' | said '" ".join(t["name"] for t in a["result"]["tools"])')" "200 $(ask looks - '{}' '" ".join(t["name"] for t in a if t["name"] not in ("create_enrollment_token", "create_account", "set_account_password", "set_account_provisioning"))')"
check "a tool answers as the program's does" "$(post looks '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_devices","arguments":{}}}' | said 'json.loads(a["result"]["content"][0]["text"])["total"]')" "200 $(ask looks list_devices '{}' 'a["total"]')"
META='"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}'
NEW="-H MCP-Protocol-Version:2026-07-28 -H Mcp-Method:tools/call"
check "and the newer way" "$(post looks "{\"jsonrpc\":\"2.0\",\"id\":4,\"method\":\"tools/call\",\"params\":{\"name\":\"get_device\",\"arguments\":{\"id\":\"$AID\"},$META}}" $NEW -H Mcp-Name:get_device | said 'json.loads(a["result"]["content"][0]["text"])["name"]')" "200 web-01"
check "a header that says something else is refused" "$(post looks "{\"jsonrpc\":\"2.0\",\"id\":5,\"method\":\"tools/call\",\"params\":{\"name\":\"get_device\",\"arguments\":{},$META}}" $NEW -H Mcp-Name:list_devices | said 'a["error"]["code"]')" "400 -32020"
check "a key that looks changes nothing here either" "$(post looks "{\"jsonrpc\":\"2.0\",\"id\":6,\"method\":\"tools/call\",\"params\":{\"name\":\"check_device\",\"arguments\":{\"id\":\"$AID\"}}}" | said 'str(a["result"]["isError"]) + " " + str("the portal refused this" in a["result"]["content"][0]["text"])')" "200 True True"
check "a key that acts starts a check" "$(post far "{\"jsonrpc\":\"2.0\",\"id\":7,\"method\":\"tools/call\",\"params\":{\"name\":\"check_device\",\"arguments\":{\"id\":\"$AID\"}}}" | said '"job" in json.loads(a["result"]["content"][0]["text"])')" "200 True"
check "and the log has it under the key's name" "$(grep -c 'msg="Request" method=POST path=/api/v2/devices/'"$AID"'/check status=20. .*note="key an assistant elsewhere of ada"' "$DIR/portal.out" | sed 's/^[1-9][0-9]*$/yes/')" yes
check "without a key nothing is answered" "$(code -H 'Content-Type: application/json' -d '{"jsonrpc":"2.0","id":8,"method":"tools/list"}' $URL/mcp)" 401
check "nor for the page of another site" "$(post looks '{"jsonrpc":"2.0","id":9,"method":"tools/list"}' -H 'Origin: https://elsewhere.example' | tail -1)" 403
check "there is no stream to open" "$(code $URL/mcp)" 405

kill "$PID"
wait "$PID" 2>/dev/null
check "a portal that is not there" "$(ask looks list_devices '{}' 'str(failed) + " " + a[:29]')" "True the portal could not be asked"
check "and for a change, that it is not known whether it was done" "$(ask looks check_device "{\"id\":\"$AID\"}" 'str(failed) + " " + str("Whether it was done is not known" in a)')" "True True"

echo
if [ "$fails" -eq 0 ]; then echo "all passed"; else echo "$fails failed"; fi
exit "$fails"
