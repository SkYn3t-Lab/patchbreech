#!/bin/sh
# End-to-end test of the mail the portal sends, against a real mail server.
#
#   sh tests/mail.sh /path/to/patchbreech
#
# Starts a portal on a loopback port with a throwaway data directory and a
# database of its own (tests/database.sh says what that needs), and three
# mail servers in throwaway containers, each a real one that is not this
# program's own code: one that takes mail over TLS from the first byte, one
# that offers STARTTLS, and one that offers no protection at all. It
# checks:
#
#   1. mail is not set up until the Settings page says where it goes, and
#      what is typed there is checked
#   2. a test message reaches the server over TLS from the first byte, and
#      over STARTTLS, signed in with the password from the file the portal
#      was started with
#   3. nothing is sent in the clear: not to a server that offers no
#      STARTTLS, and not with "no protection" to another machine
#   4. a report set up with mail is mailed to its owner when it is made,
#      with a link to the portal and without the report itself; when the
#      mail server is gone the report is still made, and says why no mail
#   5. a wrong password is said to be wrong, and the password is in no
#      page, no log and nothing the portal keeps
#
# Needs a container engine that can fetch the mail server's image, openssl
# and curl. Installs nothing.
set -u
PB=${1:?usage: mail.sh /path/to/patchbreech}
. "$(dirname "$0")/database.sh"
pb_database
PORT=${MAIL_TEST_PORT:-18570}
URL=http://127.0.0.1:$PORT
IMAGE=axllent/mailpit:v1.31.4
DIR=$(mktemp -d)
JAR=$DIR/admin
PASSWORD=mail-s3cret-$(od -An -N6 -tx1 /dev/urandom | tr -d ' \n')
fails=0

cannot() { echo "CANNOT RUN: $1"; exit 3; }
check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 90 "$@"; }
command -v docker >/dev/null 2>&1 || cannot "there is no container engine to run a mail server in"
command -v openssl >/dev/null 2>&1 || cannot "openssl is needed to make the mail servers' certificate"
docker image inspect "$IMAGE" >/dev/null 2>&1 || docker pull -q "$IMAGE" >/dev/null 2>&1 || cannot "the image $IMAGE could not be fetched"

# One certificate for all three, for the address they answer on. The
# portal is told to trust it and nothing else: it talks to nothing else.
mkdir -p "$DIR/mail"
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 2 -subj "/CN=mail.test" \
	-addext "subjectAltName=IP:127.0.0.1,DNS:localhost" -addext "basicConstraints=critical,CA:TRUE" \
	-keyout "$DIR/mail/key.pem" -out "$DIR/mail/cert.pem" >/dev/null 2>&1 || cannot "openssl could not make a certificate"
printf 'portal:%s\n' "$PASSWORD" >"$DIR/mail/users"
chmod 644 "$DIR/mail/key.pem" "$DIR/mail/users"
printf '%s\n' "$PASSWORD" >"$DIR/mail-password"
chmod 600 "$DIR/mail-password"

# server name smtp-port api-port options...
server() {
	name=$1 smtp=$2 api=$3
	shift 3
	docker rm -f "$name" >/dev/null 2>&1
	docker run -d --name "$name" --memory 256m -p "127.0.0.1:$smtp:1025" -p "127.0.0.1:$api:8025" -v "$DIR/mail:/m:ro" "$IMAGE" "$@" >/dev/null ||
		cannot "the mail server $name did not start"
}
TLS=$((PORT + 1)) STARTTLS=$((PORT + 3)) PLAIN=$((PORT + 5))
server pbtest-mail-tls $TLS $((TLS + 1)) --smtp-tls-cert /m/cert.pem --smtp-tls-key /m/key.pem --smtp-require-tls --smtp-auth-file /m/users --smtp-strict-rfc-headers
server pbtest-mail-starttls $STARTTLS $((STARTTLS + 1)) --smtp-tls-cert /m/cert.pem --smtp-tls-key /m/key.pem --smtp-require-starttls --smtp-auth-file /m/users --smtp-strict-rfc-headers
server pbtest-mail-plain $PLAIN $((PLAIN + 1)) --smtp-auth-accept-any --smtp-auth-allow-insecure
# arrived api-port: how many messages that server holds
arrived() { curl -s --max-time 10 "http://127.0.0.1:$1/api/v1/messages" | sed -n 's/.*"total":\([0-9]*\).*/\1/p'; }
# newest api-port: the newest message there, as the server gives it
newest() {
	id=$(curl -s --max-time 10 "http://127.0.0.1:$1/api/v1/messages" | sed -n 's/.*"messages":\[{"ID":"\([^"]*\)".*/\1/p')
	curl -s --max-time 10 "http://127.0.0.1:$1/api/v1/message/$id"
}
for api in $((TLS + 1)) $((STARTTLS + 1)) $((PLAIN + 1)); do
	for _ in $(seq 1 40); do
		[ "$(arrived $api)" = 0 ] && break
		sleep 0.5
	done
	[ "$(arrived $api)" = 0 ] || cannot "a mail server did not come up on port $api"
done

start() { # the password file to start with
	SSL_CERT_FILE="$DIR/mail/cert.pem" "$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" --mail-password-file "$1" >>"$DIR/portal.out" 2>&1 &
	PID=$!
	for _ in $(seq 1 40); do
		[ "$(code $URL/login)" = 200 ] && break
		sleep 0.3
	done
}
finish() {
	kill "$PID" 2>/dev/null
	wait "$PID" 2>/dev/null
	docker rm -f pbtest-mail-tls pbtest-mail-starttls pbtest-mail-plain >/dev/null 2>&1
	pb_databases_drop
	rm -rf "$DIR"
}
trap finish EXIT
start "$DIR/mail-password"
save() { code -b "$JAR" -d "csrf=$CSRF" "$@" $URL/settings; }
# test: asks for a test message, and prints what the page then says.
tried() {
	to=$(curl -s -b "$JAR" -d "csrf=$CSRF" -o /dev/null -w '%{redirect_url}' --max-time 90 $URL/settings/mail-test)
	curl -s -b "$JAR" --max-time 20 "$to" | sed -n 's/.*<p class="flash [a-z]*">\(.*\)<\/p>.*/\1/p' | head -1
}

echo "1. mail is not set up until the Settings page says where it goes"
check "the administrator signs in" "$(code -c "$DIR/token" --data-urlencode "token@$DIR/data/admin-token" $URL/login)" 303
C0=$(curl -s -b "$DIR/token" $URL/settings | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
check "an account with an email address is made" "$(code -b "$DIR/token" -d "csrf=$C0" -d name=erin -d role=admin -d password=erin-password-12345 -d email=erin@example.org $URL/accounts)" 303
check "and signs in" "$(code -c "$JAR" -d name=erin -d token=erin-password-12345 $URL/login)" 303
CSRF=$(curl -s -b "$JAR" $URL/settings | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
check "the Settings page has the five settings of mail" "$(curl -s -b "$JAR" $URL/settings | grep -c -E 'id="mail_(host|port|security|from|user)"')" 5
check "and no field for a password" "$(curl -s -b "$JAR" $URL/settings | grep -c -i 'type="password"')" 0
check "a test message with nothing set says mail is not set up" "$(tried | grep -c 'Mail is not set up')" 1
check "an address with a scheme is not a server's name" "$(save --data-urlencode mail_host=smtp://mail.example.org)" 400
check "nor is a word an address to send from" "$(save -d mail_from=nobody)" 400
check "nor is 70000 a port" "$(save -d mail_port=70000)" 400
check "the Reports page says mail cannot be sent yet, and offers none" "$(curl -s -b "$JAR" $URL/reports | grep -c 'The portal cannot send mail yet') $(curl -s -b "$JAR" $URL/reports | grep -c 'name="mail" disabled')" "1 1"

echo "2. a test message reaches a real mail server, protected and signed in"
check "TLS from the first byte is saved" "$(save -d mail_host=127.0.0.1 -d mail_port=$TLS -d mail_security= --data-urlencode mail_from=portal@example.org -d mail_user=portal)" 303
check "the page says the message was handed over" "$(tried | grep -c 'A test message was handed to the mail server for erin@example.org')" 1
check "the server has it" "$(arrived $((TLS + 1)))" 1
m=$(newest $((TLS + 1)))
check "from the portal, to the one who asked, with its subject" "$(echo "$m" | grep -c '"From":{"Name":"","Address":"portal@example.org"}') $(echo "$m" | grep -c '"Address":"erin@example.org"') $(echo "$m" | grep -c '"Subject":"Test message from patchbreech"')" "1 1 1"
check "its text says who asked" "$(echo "$m" | grep -c 'sent because erin asked for one on the Settings page')" 1
check "the record says it was sent" "$(curl -s -b "$JAR" "$URL/activity?q=test+message" | grep -c 'Sent a test message to erin@example.org through the mail server 127.0.0.1')" 1
check "STARTTLS is saved" "$(save -d mail_port=$STARTTLS -d mail_security=starttls)" 303
check "the page says the message was handed over" "$(tried | grep -c 'A test message was handed to the mail server')" 1
check "that server has it" "$(arrived $((STARTTLS + 1)))" 1

echo "3. nothing is sent in the clear"
check "STARTTLS is asked of a server that does not offer it" "$(save -d mail_port=$PLAIN -d mail_security=starttls)" 303
check "the page says the server does not offer it, and that nothing was sent" "$(tried | grep -c 'does not offer STARTTLS, and nothing is sent to it in the clear')" 1
check "that server has nothing" "$(arrived $((PLAIN + 1)))" 0
check "no protection, to another machine, is saved as any choice is" "$(save -d mail_host=192.0.2.1 -d mail_security=none)" 303
check "and the page refuses to use it" "$(tried | grep -c 'allowed only to a mail server on this same machine')" 1
check "no protection to this same machine is allowed, for a server that asks for none" "$(save -d mail_host=127.0.0.1 -d mail_security=none -d mail_user=)" 303
check "and the message arrives" "$(tried | grep -c 'A test message was handed') $(arrived $((PLAIN + 1)))" "1 1"

echo "4. a report set up with mail is mailed to its owner"
check "back to TLS from the first byte" "$(save -d mail_port=$TLS -d mail_security= -d mail_user=portal)" 303
check "the Reports page offers mail, and says where it goes" "$(curl -s -b "$JAR" $URL/reports | grep -c 'name="mail"> Send me mail') $(curl -s -b "$JAR" $URL/reports | grep -c 'Mail goes to erin@example.org')" "1 1"
check "a report is set up with mail" "$(code -b "$JAR" -d "csrf=$CSRF" --data-urlencode "name=Devices, daily" --data-urlencode 'of=/|' -d every=day -d hour=6 -d keep=3 -d mail=on $URL/reports)" 303
ID=$(curl -s -b "$JAR" $URL/reports | sed -n 's/.*action="\/reports\/\([0-9a-f]*\)\/now".*/\1/p' | head -1)
check "the page says it will be mailed" "$(curl -s -b "$JAR" $URL/reports | grep -c 'mailed to its owner when made')" 1
check "it is made now" "$(code -b "$JAR" -d "csrf=$CSRF" $URL/reports/$ID/now)" 303
check "and its owner has mail" "$(arrived $((TLS + 1)))" 2
m=$(newest $((TLS + 1)))
check "that names the report and how many lines it has" "$(echo "$m" | grep -c '"Subject":"Report made: Devices, daily (0 lines)"')" 1
check "with a link to this portal's Reports page" "$(echo "$m" | grep -c "$URL/reports")" 1
check "and nothing attached" "$(echo "$m" | grep -c '"Attachments":\[\]')" 1
check "the page says when it was mailed" "$(curl -s -b "$JAR" $URL/reports | grep -c 'mailed to its owner [0-9]')" 1
docker stop pbtest-mail-tls >/dev/null 2>&1
check "with the mail server gone, the report is still made" "$(code -b "$JAR" -d "csrf=$CSRF" $URL/reports/$ID/now)" 303
page=$(curl -s -b "$JAR" $URL/reports)
check "it kept what it made both times" "$(echo "$page" | grep -o 'href="/reports/[0-9a-f]*/made/[^"]*"' | wc -l | tr -d ' ')" 2
check "and the page says why no mail was sent" "$(echo "$page" | grep -c 'not mailed</span> the mail server 127.0.0.1:.* could not be reached')" 1
docker start pbtest-mail-tls >/dev/null 2>&1

echo "5. a wrong password is said to be wrong, and the password is nowhere"
kill "$PID"; wait "$PID" 2>/dev/null
printf 'not-the-password\n' >"$DIR/wrong-password"
start "$DIR/wrong-password"
for _ in $(seq 1 40); do
	[ "$(arrived $((TLS + 1)))" != "" ] && break
	sleep 0.5
done
check "started with another password, the portal is told the server did not accept it" "$(tried | grep -c 'did not accept the name and password')" 1
check "the settings survived the restart" "$(curl -s -b "$JAR" $URL/settings | grep -c 'id="mail_host" name="mail_host" type="text" value="127.0.0.1"')" 1
kill "$PID"; wait "$PID" 2>/dev/null
out=$("$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" --mail-password-file "$DIR/no-such-file" 2>&1)
check "a password file that is not there stops the portal, which says so" "$(echo "$out" | grep -c 'the file that holds the mail server.s password cannot be read')" 1
start "$DIR/mail-password"
check "started with the right one again, mail goes" "$(tried | grep -c 'A test message was handed')" 1
pb_stored "$DIR/stored"
check "the password is not in what the portal keeps" "$(grep -c -e "$PASSWORD" -e not-the-password "$DIR/stored")" 0
check "nor in its log" "$(grep -c -e "$PASSWORD" -e not-the-password "$DIR/portal.out")" 0
check "nor on the Settings page or the Reports page" "$(curl -s -b "$JAR" $URL/settings $URL/reports | grep -c -e "$PASSWORD" -e not-the-password)" 0
check "the settings of mail are among what the portal keeps" "$(grep -c '"mail_host":"127.0.0.1"' "$DIR/stored")" 1

echo
if [ "$fails" -eq 0 ]; then echo "all passed"; else echo "$fails failed"; fi
exit "$fails"
