#!/bin/sh
# End-to-end test of accounts made by an identity provider (SCIM 2.0).
#
#   sh tests/scim.sh /path/to/patchbreech
#
# Starts a portal on a loopback port with a throwaway data directory and a
# database of its own (tests/database.sh says what that needs), plays the
# provider with curl, and checks:
#
#   1. a provider is let make accounts on the page, which shows the token once
#   2. it makes, finds, changes, turns off and removes an account, and the
#      portal's own accounts are neither shown to it nor taken over
#   3. all of it is there after a start of the portal, and after a backup is
#      restored into an empty database
#   4. the commands do what the page does, and keep the token out of what they
#      print
#   5. stopped, the token opens nothing and the accounts stay
#
# Signing in to such an account is in the unit tests, which have a stand-in for
# the provider. Needs curl and python3. Installs nothing.
set -u
PB=${1:?usage: scim.sh /path/to/patchbreech}
. "$(dirname "$0")/database.sh"
pb_database
PORT=${SCIM_TEST_PORT:-18660}
URL=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
JAR=$DIR/erin
fails=0
PID=''

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 20 "$@"; }
get() { curl -s --max-time 20 -b "$JAR" "$URL$1"; }
count() { grep -oF "$1" | wc -l | tr -d ' '; }
finish() {
	kill $PID 2>/dev/null
	wait $PID 2>/dev/null
	pb_databases_drop
	rm -rf "$DIR"
}
up() { # the folder of its data
	"$PB" portal --listen 127.0.0.1:$PORT --data "$1" >>"$DIR/portal.out" 2>&1 &
	PID=$!
	for _ in $(seq 1 60); do
		[ "$(code $URL/login)" = 200 ] && break
		sleep 0.3
	done
}
down() { kill "$PID"; wait "$PID" 2>/dev/null; }
trap finish EXIT

# scim method path [body]: the status, with the answer kept in $DIR/said
scim() {
	if [ $# -gt 2 ]; then
		curl -s -o "$DIR/said" -w '%{http_code}' --max-time 20 -X "$1" -H @"$DIR/header" -H 'Content-Type: application/scim+json' -d "$3" "$URL/scim/v2/acme$2"
	else
		curl -s -o "$DIR/said" -w '%{http_code}' --max-time 20 -X "$1" -H @"$DIR/header" "$URL/scim/v2/acme$2"
	fi
}
said() { python3 -c 'import json, sys; d = json.load(open(sys.argv[1])); print(eval(sys.argv[2], {"d": d}))' "$DIR/said" "$1"; }

echo "1. letting a provider make accounts"
up "$DIR/data"
code -c "$DIR/token" --data-urlencode "token@$DIR/data/admin-token" $URL/login >/dev/null
C0=$(curl -s -b "$DIR/token" $URL/settings | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
curl -s -b "$DIR/token" -d "csrf=$C0" -d name=erin -d role=admin -d password=erin-password-12345 -d email=erin@example.com -o /dev/null $URL/accounts
enter() {
	code -c "$JAR" -d name=erin -d token=erin-password-12345 $URL/login >/dev/null
	CSRF=$(get /settings | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
}
enter
post() { path=$1; shift; code -b "$JAR" -d "csrf=$CSRF" "$@" "$URL$path"; }
check "a provider is added" "$(post /settings/sign-in -d id=acme -d name=Acme -d kind=saml --data-urlencode metadata=https://idp.example.com/metadata)" 303
check "it makes no accounts by itself" "$(code -H 'Authorization: Bearer x' $URL/scim/v2/acme/Users)" 401
curl -s -b "$JAR" -d "csrf=$CSRF" -d role=viewer $URL/settings/sign-in/acme/accounts >"$DIR/page"
sed -n 's/.*id="scim-token">\([^<]*\)<.*/Authorization: Bearer \1/p' "$DIR/page" >"$DIR/header"
check "the page shows the token" "$(grep -c '^Authorization: Bearer pbscim_' "$DIR/header")" 1
check "with the address for the provider" "$(count "id=\"scim-address\">$URL/scim/v2/acme<" <"$DIR/page")" 1
check "and only once" "$(get /settings/sign-in | count pbscim_)" 0

echo "2. what the provider does"
check "the token opens it" "$(scim GET /ServiceProviderConfig)" 200
check "nobody is there" "$(scim GET '/Users?filter=userName%20eq%20%22kim@example.com%22')$(said 'd["totalResults"]')" 2000
KIM='{"schemas":["urn:ietf:params:scim:schemas:core:2.0:User"],"userName":"kim@example.com","externalId":"kim-there","active":true,"displayName":"Kim Doe","emails":[{"type":"work","value":"kim@example.com","primary":true}]}'
check "an account is made" "$(scim POST /Users "$KIM")" 201
ID=$(said 'd["id"]')
check "it is on the Accounts page, and says who keeps it" "$(get /accounts | count 'kept by acme')" 1
check "nobody can sign in to it with a password" "$(code -d name=kim -d token= $URL/login)$(code -d name=kim -d token=kim-password-12345 $URL/login)" 401401
check "it is found" "$(scim GET '/Users?filter=externalId%20eq%20%22kim-there%22')$(said 'd["Resources"][0]["userName"]')" 200kim@example.com
check "an account of the portal's own is not" "$(scim GET '/Users?filter=userName%20eq%20%22erin@example.com%22')$(said 'd["totalResults"]')" 2000
check "and is not taken over" "$(scim POST /Users '{"userName":"erin@example.com","emails":[{"value":"erin@example.com"}]}')$(said 'd["scimType"]')" 409uniqueness
check "it is turned off, by Entra's words" "$(scim PATCH "/Users/$ID" '{"Operations":[{"op":"Replace","path":"active","value":"False"}]}')$(get /accounts | count 'turned off</span>')" 2001
check "and on again" "$(scim PATCH "/Users/$ID" '{"Operations":[{"op":"replace","value":{"active":true}}]}')$(said 'd["active"]')" 200True
check "a role is the portal's to say" "$(scim PATCH "/Users/$ID" '{"Operations":[{"op":"replace","path":"roles","value":[{"value":"admin"}]}]}')$(said 'd["roles"][0]["value"]')" 200viewer
check "the record says who did it" "$(get /activity | count 'Made account kim for kim@example.com')" 1

echo "3. kept"
check "a backup is made" "$("$PB" portal backup "$DIR/b.backup" >"$DIR/backup.out" 2>&1; echo $?)" 0
down
up "$DIR/data"
check "after a start the token and the account are there" "$(scim GET "/Users/$ID")$(said 'd["externalId"]')" 200kim-there
down
pb_database
check "the backup is restored into an empty database" "$("$PB" portal restore "$DIR/b.backup" >"$DIR/restore.out" 2>&1; echo $?)" 0
up "$DIR/data2"
check "and they are there too" "$(scim GET "/Users/$ID")$(said 'd["externalId"]')" 200kim-there

echo "4. the commands"
enter
KEY=$(curl -s -b "$JAR" -d "csrf=$CSRF" -d label=people -d ends=never -d where=all -d p_accounts=write -d p_settings=write $URL/account/keys | sed -n 's/.*<pre class="once">\(pb_[0-9a-f_]*\)<.*/\1/p' | head -1)
(umask 077; printf '%s\n' "$KEY" >"$DIR/key")
api() { "$PB" api "$@" --portal "$URL" --api-key-file "$DIR/key" 2>&1; }
check "what it may do is read" "$(api get-account-provisioning --id acme | python3 -c 'import json, sys; d = json.load(sys.stdin); print(d["role"], d["accounts"], "token" in d)')" "viewer 1 False"
check "a new token goes into a file, and not into the answer" "$(api set-account-provisioning --id acme --role viewer --new-token --file "$DIR/new" | count pbscim_)$(grep -c '^pbscim_' "$DIR/new")" 01
check "for its owner alone" "$(stat -c %a "$DIR/new")" 600
check "the token before stops working" "$(scim GET /Users)" 401
printf 'Authorization: Bearer %s\n' "$(cat "$DIR/new")" >"$DIR/header"
check "and the new one works" "$(scim GET /Users)" 200
check "the account is removed by the provider" "$(scim DELETE "/Users/$ID")$(get /accounts | count 'kept by acme')" 2040

echo "5. stopped"
check "another account is made" "$(scim POST /Users "$KIM")" 201
check "the provider is stopped by a command" "$(api stop-account-provisioning --id acme >/dev/null; echo $?)" 0
check "its token opens nothing" "$(scim GET /Users)" 401
check "the account stays" "$(get /accounts | count 'kept by acme')" 1
check "no token is in the log" "$(grep -c pbscim_ "$DIR/portal.out")" 0

echo
if [ "$fails" -eq 0 ]; then echo "all passed"; else echo "$fails failed"; fi
exit "$fails"
