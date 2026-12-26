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
mk looks -d "label=an assistant that looks" $SEES -d p_devices=read -d p_jobs=read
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
check "17 tools that look and 5 that change something" "$(ask looks - '{}' '"%d %d" % (sum(t["annotations"]["readOnlyHint"] for t in a), sum(t["description"].startswith("CHANGES SOMETHING") for t in a))')" "17 5"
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
check "every tool that looks answers" "$(ask looks each "{\"get_device.id\":\"$AID\",\"device_software.id\":\"$AID\",\"device_containers.id\":\"$AID\",\"search_software.name\":\"curl\",\"get_job.id\":\"$J\"}" 'a.strip()')" "17 read, 0 wrong"

echo "6. when it cannot"
echo pb_000000000000_00 >"$DIR/madeup.key"
chmod 600 "$DIR/madeup.key"
check "a key the portal does not know" "$(ask madeup list_devices '{}' 'str(failed) + " " + a[:23]')" "True the portal answered 401"
code -b "$DIR/ada" -d "csrf=$(adacsrf)" "$URL/account/keys/$(cut -d_ -f2 "$DIR/acts.key")/revoke" >/dev/null
check "a key that was revoked" "$(ask acts check_device "{\"id\":\"$AID\"}" 'str(failed) + " " + a[:23]')" "True the portal answered 401"
kill "$PID"
wait "$PID" 2>/dev/null
check "a portal that is not there" "$(ask looks list_devices '{}' 'str(failed) + " " + a[:29]')" "True the portal could not be asked"
check "and for a change, that it is not known whether it was done" "$(ask looks check_device "{\"id\":\"$AID\"}" 'str(failed) + " " + str("Whether it was done is not known" in a)')" "True True"

echo
if [ "$fails" -eq 0 ]; then echo "all passed"; else echo "$fails failed"; fi
exit "$fails"
