#!/bin/sh
# End-to-end test of the container updater telling somebody about a run.
#
#   sh tests/tell.sh /path/to/patchbreech
#
# Starts one stand-in for every service (python3, on loopback ports) and two
# throwaway containers on this machine's container engine, and runs the
# updater on those two alone, by name. A stand-in of a service with a fixed
# public host (Discord, Slack, Telegram, Pushover, Teams) is reached through
# the proxy settings, with a certificate made for this run that only this run
# trusts. It checks:
#
#   1. a run that finds an update waiting tells every service, and each gets
#      what its documentation says
#   2. a run that updates the container names both image IDs and the release
#      notes; --porcelain prints it and the log is JSON on standard error
#   3. a run with nothing to tell sends nothing
#   4. a start of the schedule is told, unless switched off
#   5. an address typed into the command is refused, one service that fails
#      does not stop the others, and no address is in any output
#
# Needs a container engine, openssl, curl and python3. Installs nothing and
# touches no container it did not start.
set -u
PB=${1:?usage: tell.sh /path/to/patchbreech}
PORT=${TELL_TEST_PORT:-18660}
SMTP=$((PORT + 1))
BROKER=$((PORT + 2))
DIR=$(mktemp -d)
PRE=pbtell-$$
OLD=alpine:3.20.0
NEW=ubuntu:jammy-20240111
SECRET=s3cretInTheAddress
SPID=''
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
has() { # description, file, text
	if grep -qF -- "$3" "$2"; then echo "  ok    $1"; else echo "  FAIL  $1: '$3' is not in $(head -c 600 "$2")"; fails=$((fails + 1)); fi
}
finish() {
	[ -n "$SPID" ] && kill "$SPID" 2>/dev/null
	docker rm -f "$PRE-a" "$PRE-b" >/dev/null 2>&1
	docker rmi "$PRE:latest" >/dev/null 2>&1
	rm -rf "$DIR"
}
trap finish EXIT

for need in openssl python3 curl docker; do
	command -v $need >/dev/null || { echo "CANNOT RUN: $need is not installed"; exit 3; }
done
docker info >/dev/null 2>&1 || { echo "CANNOT RUN: no container engine answers this account on this machine"; exit 3; }
for image in $OLD $NEW; do
	if ! docker image inspect "$image" >/dev/null 2>&1 && ! docker pull -q "$image" >/dev/null 2>&1; then
		echo "CANNOT RUN: the image $image is not on this machine and could not be pulled"
		exit 3
	fi
done

openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=pbtell -keyout "$DIR/key.pem" -out "$DIR/cert.pem" \
	-addext "subjectAltName=DNS:discord.com,DNS:hooks.slack.com,DNS:api.telegram.org,DNS:api.pushover.net,DNS:teams.example.com" 2>/dev/null ||
	{ echo "CANNOT RUN: openssl could not make a certificate"; exit 3; }

cat >"$DIR/stand.py" <<'EOF'
import http.server, json, socketserver, ssl, sys, threading
folder, port, smtp, broker = sys.argv[1], int(sys.argv[2]), int(sys.argv[3]), int(sys.argv[4])
lock = threading.Lock()
def keep(**what):
    with lock, open(folder + "/heard", "a") as f:
        f.write(json.dumps(what) + "\n")
tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
tls.load_cert_chain(folder + "/cert.pem", folder + "/key.pem")
class Web(http.server.BaseHTTPRequestHandler):
    def do_CONNECT(self):
        self.send_response(200)
        self.end_headers()
        self.connection = tls.wrap_socket(self.connection, server_side=True)
        self.rfile = self.connection.makefile("rb")
        self.wfile = self.connection.makefile("wb", 0)
        self.close_connection = False
    def do_any(self):
        body = self.rfile.read(int(self.headers.get("Content-Length", 0))).decode("utf-8", "replace")
        keep(host=self.headers.get("Host"), method=self.command, path=self.path, headers=dict(self.headers), body=body)
        answer = b"{}"
        if self.path.startswith("/_matrix"):
            answer = b'{"access_token":"t","room_id":"!r:example.com","joined_rooms":["!r:example.com"]}'
        self.send_response(500 if self.path.startswith("/broken") else 200)
        self.send_header("Content-Length", str(len(answer)))
        self.end_headers()
        self.wfile.write(answer)
    do_POST = do_PUT = do_GET = do_any
    def log_message(self, *a):
        pass
class Mail(socketserver.StreamRequestHandler):
    def handle(self):
        def say(s):
            self.wfile.write((s + "\r\n").encode())
        say("220 stand-in")
        data, said = False, []
        for raw in self.rfile:
            line = raw.decode("utf-8", "replace").rstrip("\r\n")
            said.append(line)
            if data:
                if line == ".":
                    data = False
                    say("250 ok")
            elif line.startswith("DATA"):
                data = True
                say("354 go")
            elif line.startswith("QUIT"):
                say("221 bye")
                break
            else:
                say("250 ok")
        keep(host="smtp", body="\n".join(said))
class Broker(socketserver.StreamRequestHandler):
    def packet(self):
        head = self.rfile.read(1)
        if not head:
            return None, b""
        n = shift = 0
        while True:
            b = self.rfile.read(1)[0]
            n |= (b & 127) << shift
            shift += 7
            if not b & 128:
                break
        return head[0], self.rfile.read(n)
    def handle(self):
        while True:
            kind, body = self.packet()
            if kind is None or kind == 0xE0:
                return
            if kind & 0xF0 == 0x10:
                self.wfile.write(b"\x20\x02\x00\x00")
            elif kind & 0xF0 == 0x30:
                n = body[0] * 256 + body[1]
                rest = body[2 + n:]
                if kind & 6:
                    self.wfile.write(b"\x40\x02" + rest[:2])
                    rest = rest[2:]
                keep(host="mqtt", path=body[2:2 + n].decode(), body=rest.decode("utf-8", "replace"))
class Threaded(socketserver.ThreadingTCPServer):
    allow_reuse_address = True
    daemon_threads = True
for server in (Threaded(("127.0.0.1", smtp), Mail), Threaded(("127.0.0.1", broker), Broker)):
    threading.Thread(target=server.serve_forever, daemon=True).start()
http.server.ThreadingHTTPServer(("127.0.0.1", port), Web).serve_forever()
EOF
python3 -I "$DIR/stand.py" "$DIR" $PORT $SMTP $BROKER 2>"$DIR/stand.err" &
SPID=$!
for _ in $(seq 1 50); do
	curl -s -o /dev/null --max-time 2 http://127.0.0.1:$PORT/ && break
	sleep 0.2
done

cat >"$DIR/script.sh" <<EOF
#!/bin/sh
{ echo "title: \$PATCHBREECH_NOTIFY_TITLE"; cat; } >>"$DIR/script.out"
EOF
chmod 700 "$DIR/script.sh"
H=127.0.0.1:$PORT
cat >"$DIR/addresses" <<EOF
# one of each
discord://$SECRET@123456
slack://hook:AAA-BBB-$SECRET@webhook
telegram://110:$SECRET@telegram?chats=@channel
pushover://shoutrrr:$SECRET@userkey/
teams://?host=https%3A%2F%2Fteams.example.com%2Fworkflows%2F$SECRET
matrix://user:$SECRET@$H/?disabletls=yes&rooms=general
ntfy://$H/topic1?disabletls=yes
gotify://$H/$SECRET?disabletls=yes
signal://$H/+10000000000/+10000000001?disabletls=yes
generic://$H/hook?disabletls=yes&template=json
generic+http://$H/broken/$SECRET
smtp://127.0.0.1:$SMTP/?fromaddress=from@example.com&toaddresses=to@example.com&usestarttls=no
mqtt://127.0.0.1:$BROKER/pb/updates?qos=1
script://$DIR/script.sh
EOF
chmod 600 "$DIR/addresses"

run() { # further options
	rm -f "$DIR/heard" "$DIR/script.out"
	HTTPS_PROXY=http://$H SSL_CERT_FILE="$DIR/cert.pem" "$PB" --run-once --no-pull --stop-timeout 1 --settle 1 \
		--notify-hostname host1 --notify-title-tag test "$@" "$PRE-a" "$PRE-b" >"$DIR/out" 2>"$DIR/err"
	cat "$DIR/out" "$DIR/err" >>"$DIR/all"
}
heard() { # host or path: what arrived there, into the file "one"
	python3 -I -c 'import json,sys
for line in open(sys.argv[1]):
    h = json.loads(line)
    if sys.argv[2] in (h.get("host"), h.get("path")):
        print(json.dumps(h.get("headers", {})), h["body"])' "$DIR/heard" "$1" >"$DIR/one" 2>/dev/null
}

docker tag $OLD "$PRE:latest"
docker run -d --name "$PRE-a" --memory 64m --network none --label org.opencontainers.image.source=https://github.com/example/app "$PRE:latest" sleep 1200 >/dev/null &&
	docker run -d --name "$PRE-b" --memory 64m --network none $OLD sleep 1200 >/dev/null ||
	{ echo "CANNOT RUN: the containers could not be started"; exit 3; }
oldid=$(docker image inspect --format '{{.Id}}' $OLD | cut -c8-19)
newid=$(docker image inspect --format '{{.Id}}' $NEW | cut -c8-19)
docker tag $NEW "$PRE:latest"

echo "1. an update waiting"
run --monitor-only --notify-file "$DIR/addresses"
for where in discord.com hooks.slack.com api.telegram.org api.pushover.net teams.example.com /hook /v2/send smtp mqtt; do
	heard "$where"
	has "$where was told" "$DIR/one" "$PRE-a"
done
heard /message
has "Gotify got its token in a header" "$DIR/one" "\"X-Gotify-Key\": \"$SECRET\""
heard /
has "ntfy was given the topic" "$DIR/one" '"topic":"topic1"'
has "Matrix was sent to the room" "$DIR/heard" "/send/m.room.message/"
has "the script got the title" "$DIR/script.out" "title: [test] patchbreech updates on host1"
has "the script got the report" "$DIR/script.out" "2 scanned, 0 updated, 0 failed, 0 skipped, 1 waiting"
check "the failing address was tried three times" "$(grep -c '"path": "/broken' "$DIR/heard")" 3
has "and said to have failed, by name" "$DIR/out" 'msg="A notification was not sent" service=generic'

echo "2. an update done"
run --porcelain json --log-format json --notify-file "$DIR/addresses"
has "porcelain names the new image" "$DIR/out" "\"latest_image_id\":\"$newid\",\"state\":\"Updated\""
check "standard output is the report alone" "$(wc -l <"$DIR/out" | tr -d ' ')" 1
check "the log is JSON" "$(python3 -I -c 'import json,sys;[json.loads(l) for l in open(sys.argv[1])];print("yes")' "$DIR/err" 2>&1 | tail -1)" yes
has "the message names both images and the notes" "$DIR/script.out" "$oldid updated to $newid https://github.com/example/app/releases"

echo "3. nothing to tell"
run --notify-file "$DIR/addresses"
check "no service was called" "$([ -e "$DIR/heard" ] && echo called || echo quiet)" quiet

echo "4. the start of a schedule"
printf 'script://%s\n' "$DIR/script.sh" >"$DIR/one-address"
for off in false true; do
	rm -f "$DIR/script.out"
	"$PB" --no-pull --interval 3600 --notify-file "$DIR/one-address" --notify-no-startup=$off "$PRE-b" >>"$DIR/all" 2>&1 &
	pid=$!
	sleep 3
	kill $pid
	wait $pid 2>/dev/null
	want=1
	[ $off = true ] && want=0
	check "a start is told unless switched off ($off)" "$(cat "$DIR/script.out" 2>/dev/null | grep -c ' started')" $want
done

echo "5. secrets"
"$PB" --run-once --no-pull --notify-file "discord://$SECRET@1" "$PRE-b" >"$DIR/typed" 2>&1
check "a typed address is refused" "$?" 1
has "and says to use a file" "$DIR/typed" "typed into the command"
cat "$DIR/typed" >>"$DIR/all"
check "no address is in any output" "$(grep -c "$SECRET" "$DIR/all")" 0

if [ $fails -eq 0 ]; then echo "PASS"; else
	echo "$fails FAILED"
	cat "$DIR/stand.err"
	exit 1
fi
