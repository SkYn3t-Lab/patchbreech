#!/bin/sh
# End-to-end test of accounts and roles.
#
#   sh tests/accounts.sh /path/to/patchbreech
#
# Starts a portal on a loopback port with a throwaway data directory, makes
# a viewer, an operator and an admin, and checks what each may and may not
# do, that a password is never stored, that an account turned off is signed
# out at once, and that the activity log names who did what.
set -u
PB=${1:?usage: accounts.sh /path/to/patchbreech}
. "$(dirname "$0")/database.sh"
pb_database
PORT=${PORTAL_TEST_PORT:-18486}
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
# csrf jar -> the form token of that session
csrf() { curl -s -b "$1" $URL/account | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1; }
# signin jar name password -> status
signin() { code -c "$1" -d "name=$2" --data-urlencode "token=$3" $URL/login; }

"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" >"$DIR/portal.log" 2>&1 &
PID=$!
trap finish EXIT
for _ in 1 2 3 4 5 6 7 8 9 10; do
	[ "$(code $URL/login)" = 200 ] && break
	sleep 0.3
done
ROOT=$DIR/root.jar
code -c "$ROOT" --data-urlencode "token@$DIR/data/admin-token" $URL/login >/dev/null
RC=$(csrf "$ROOT")
# This test provokes more refused sign-ins in a minute than the portal
# allows before it pauses them all, so the limit is raised for it.
code -b "$ROOT" -d "csrf=$RC" -d sign_in_failures=100 $URL/settings >/dev/null

echo "1. the administrator token makes accounts"
check "the token signs in as an admin" "$(curl -s -b "$ROOT" $URL/account | grep -c 'Signed in as <strong>administrator</strong>, with the role admin')" 1
check "a short password is refused" "$(code -b "$ROOT" -d "csrf=$RC" -d name=vera -d role=viewer -d password=short $URL/accounts)" 400
check "a name that is not allowed is refused" "$(code -b "$ROOT" -d "csrf=$RC" -d name=administrator -d role=admin -d password=correct-horse-battery $URL/accounts)" 400
check "an unknown role is refused" "$(code -b "$ROOT" -d "csrf=$RC" -d name=vera -d role=owner -d password=correct-horse-battery $URL/accounts)" 400
check "a viewer is made" "$(code -b "$ROOT" -d "csrf=$RC" -d name=vera -d role=viewer -d 'password=viewer-password-1' $URL/accounts)" 303
check "an operator is made" "$(code -b "$ROOT" -d "csrf=$RC" -d name=omar -d role=operator -d 'password=operator-password-1' $URL/accounts)" 303
check "an admin is made" "$(code -b "$ROOT" -d "csrf=$RC" -d name=ada -d role=admin -d 'password=admin-password-123' $URL/accounts)" 303
check "the same name twice is refused" "$(code -b "$ROOT" -d "csrf=$RC" -d name=ada -d role=admin -d 'password=admin-password-123' $URL/accounts)" 400
pb_stored "$DIR/stored"
check "the accounts are kept" "$(grep -c '^{"account":{"name":"' "$DIR/stored")" 3
check "no password is kept" "$(grep -c -E 'viewer-password-1|operator-password-1|admin-password-123' "$DIR/stored")" 0

# A device to act on.
TOKEN=$(curl -s -b "$ROOT" -d "csrf=$RC" $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1)
DEV=$(curl -s -H 'Content-Type: application/json' -d "{\"token\":\"$TOKEN\",\"hostname\":\"web-01\"}" $URL/api/v1/enroll | sed 's/.*"id":"\([0-9a-f]*\)".*/\1/')

echo "2. signing in"
V=$DIR/vera.jar O=$DIR/omar.jar A=$DIR/ada.jar
check "a wrong password is refused" "$(signin "$DIR/none.jar" vera wrong-password-123)" 401
check "an unknown name is refused" "$(signin "$DIR/none.jar" nobody viewer-password-1)" 401
check "a password does not work as the token" "$(code --data-urlencode 'token=viewer-password-1' $URL/login)" 401
check "the viewer signs in" "$(signin "$V" vera viewer-password-1)" 303
check "the operator signs in" "$(signin "$O" omar operator-password-1)" 303
check "the admin signs in" "$(signin "$A" ada admin-password-123)" 303
VC=$(csrf "$V") OC=$(csrf "$O") AC=$(csrf "$A")

echo "3. what a viewer may do"
check "read the devices" "$(code -b "$V" $URL/)" 200
check "read a device" "$(code -b "$V" $URL/devices/$DEV)" 200
check "read the activity log" "$(code -b "$V" $URL/activity)" 200
check "not send work" "$(code -b "$V" -d "csrf=$VC" -d do=check $URL/devices/$DEV/act)" 403
check "not make a tag" "$(code -b "$V" -d "csrf=$VC" -d name=x -d kind=manual $URL/tags)" 403
check "not see the accounts" "$(code -b "$V" $URL/accounts)" 403
check "not add a device" "$(code -b "$V" $URL/add)" 403
check "sees no Accounts tab" "$(curl -s -b "$V" $URL/ | grep -c 'href="/accounts"')" 0
check "not open the new job form" "$(code -b "$V" $URL/jobs/new)" 403
posts() { curl -s -b "$1" "$URL$2" | grep -o '<form[^>]*method="post"[^>]*' | grep -o 'action="[^"]*"' | sort -u | tr '\n' ' '; } # jar page -> every form the page offers
check "is offered nothing to press on a device's page but signing out" "$(posts "$V" /devices/$DEV)$(curl -s -b "$V" $URL/devices/$DEV | grep -c '<button form=\|href="/jobs/new')" 'action="/logout" 0'
check "nor on the tags, the scripts, the jobs and the patches" "$(posts "$V" /tags)$(posts "$V" /scripts)$(posts "$V" /jobs)$(posts "$V" /patches)" 'action="/logout" action="/logout" action="/logout" action="/logout" '
check "and no style hides anything by the name of a role: what is not offered is not on the page" "$(curl -s $URL/static/app.css | grep -c 'role-')$(curl -s -b "$V" $URL/ | grep -c 'role-')" 00

echo "4. what an operator may do"
check "send work to a device" "$(code -b "$O" -d "csrf=$OC" -d do=check $URL/devices/$DEV/act)" 303
check "make a tag" "$(code -b "$O" -d "csrf=$OC" -d name=canary -d kind=manual $URL/tags)" 303
check "open the new job form" "$(code -b "$O" $URL/jobs/new)" 200
check "is offered the buttons of a device, and no end to its access" "$(curl -s -b "$O" $URL/devices/$DEV | grep -c '<button form="updates"') $(posts "$O" /devices/$DEV)" "5 action=\"/devices/$DEV/act\" action=\"/devices/$DEV/tags\" action=\"/logout\" "
check "is offered a new tag, and no saving of a script" "$(posts "$O" /tags | grep -c 'action="/tags"')$(posts "$O" /scripts)" '1action="/logout" '
check "not write a script" "$(code -b "$O" -d "csrf=$OC" -d name=x --data-urlencode 'body=id' -d shell=sh $URL/scripts)" 403
check "not end a device's access" "$(code -b "$O" -d "csrf=$OC" $URL/devices/$DEV/revoke)" 403
check "not make an account" "$(code -b "$O" -d "csrf=$OC" -d name=eve -d role=admin -d 'password=another-password-1' $URL/accounts)" 403
check "not give themselves a role" "$(code -b "$O" -d "csrf=$OC" -d role=admin $URL/accounts/omar/role)" 403

echo "5. what an admin may do"
check "write a script" "$(code -b "$A" -d "csrf=$AC" -d name=hello --data-urlencode 'body=echo hello' -d shell=sh $URL/scripts)" 303
check "see the accounts, and the tab" "$(curl -s -b "$A" $URL/accounts | grep -c 'href="/accounts" aria-current="page"')" 1
check "not take their own rights away" "$(code -b "$A" -d "csrf=$AC" -d role=viewer $URL/accounts/ada/role)" 400
check "not set their own password or address where the current one is not asked for" "$(code -b "$A" -d "csrf=$AC" -d password=another-password-1 $URL/accounts/ada/password)$(code -b "$A" -d "csrf=$AC" -d email=else@example.com $URL/accounts/ada/email)" 400400
check "not delete themselves" "$(code -b "$A" -d "csrf=$AC" $URL/accounts/ada/delete)" 400
check "change another account's role" "$(code -b "$A" -d "csrf=$AC" -d role=operator $URL/accounts/vera/role)" 303
check "which takes effect at once" "$(code -b "$V" -d "csrf=$VC" -d name=fromvera -d kind=manual $URL/tags)" 303

echo "6. passwords and turning an account off"
check "the wrong current password is refused" "$(code -b "$O" -d "csrf=$OC" -d current=not-it-at-all-1 -d 'password=operator-password-2' $URL/account)" 403
check "the operator changes their own password" "$(code -b "$O" -d "csrf=$OC" -d current=operator-password-1 -d 'password=operator-password-2' $URL/account)" 303
check "which signs the old session out" "$(code -b "$O" $URL/)" 303
check "the old password no longer works" "$(signin "$DIR/none.jar" omar operator-password-1)" 401
check "the new one does" "$(signin "$O" omar operator-password-2)" 303
check "an admin turns an account off" "$(code -b "$A" -d "csrf=$AC" $URL/accounts/vera/disable)" 303
check "which signs it out at once" "$(code -b "$V" $URL/)" 303
check "and it cannot sign in" "$(signin "$DIR/none.jar" vera viewer-password-1)" 401
check "an admin deletes an account" "$(code -b "$A" -d "csrf=$AC" $URL/accounts/omar/delete)" 303
check "which signs it out at once" "$(code -b "$O" $URL/)" 303

echo "7. the record"
check "the activity page shows it" "$(curl -s -b "$ROOT" $URL/activity | grep -c 'Made account vera with the role viewer')" 1
check "the activity page finds it by what was done" "$(curl -s -b "$ROOT" "$URL/activity?q=made+account+vera" | grep -c 'Made account vera with the role viewer')" 1
check "and counts what it found" "$(curl -s -b "$ROOT" "$URL/activity?q=made+account+vera" | grep -o '<h1>Activity</h1><span class="count">[0-9]*' | grep -o '[0-9]*$')" 1
check "a search for somebody else does not show it" "$(curl -s -b "$ROOT" "$URL/activity?who=nobody-by-this-name" | grep -c 'Made account')" 0
check "the record downloads as a spreadsheet of what was searched for" "$(curl -s -b "$ROOT" "$URL/activity.csv?q=made+account+vera" | grep -c ',Made account vera with the role viewer')" 1
check "and of nothing else" "$(curl -s -b "$ROOT" "$URL/activity.csv?q=made+account+vera" | grep -c .)" 2
pb_stored "$DIR/stored"
check "who made each account" "$(grep -c '"who":"administrator","what":"Made account ' "$DIR/stored")" 3
check "the operator's work is under their name" "$(grep -c '"who":"omar","what":"Made tag canary"' "$DIR/stored")" 1
check "the admin's script is under their name" "$(grep -c '"who":"ada","what":"Saved script' "$DIR/stored")" 1
check "sign-ins are recorded" "$(grep -c '"what":"Signed in' "$DIR/stored")" 5
check "the token still signs in when accounts exist" "$(code --data-urlencode "token@$DIR/data/admin-token" $URL/login)" 303

check "a password made of names is refused" "$(code -b "$ROOT" -d "csrf=$RC" -d name=easy -d role=viewer -d password=patchbreech-easy-1 $URL/accounts)" 400
check "so is one of the organization's own words" "$(code -b "$ROOT" -d "csrf=$RC" --data-urlencode 'password_words=Rocketworks, Springfield' $URL/settings)$(code -b "$ROOT" -d "csrf=$RC" -d name=easy -d role=viewer -d password=springfield-2026 $URL/accounts)" 303400
check "and no account was made" "$(curl -s -b "$ROOT" $URL/accounts | grep -c 'accounts/easy/')" 0

echo "8. a second factor"
if command -v python3 >/dev/null; then
	# otp key steps-ahead -> the six-digit code an authenticator app would show
	otp() {
		python3 -c 'import base64,hashlib,hmac,struct,sys,time
k=sys.argv[1]; k=base64.b32decode(k+"="*(-len(k)%8))
d=hmac.new(k,struct.pack(">Q",int(time.time())//30+int(sys.argv[2])),hashlib.sha1).digest()
o=d[-1]&15; print("%06d"%((struct.unpack(">I",d[o:o+4])[0]&0x7fffffff)%1000000))' "$1" "$2"
	}
	T=$DIR/tess.jar
	curl -s -o /dev/null -b "$ROOT" -d "csrf=$RC" -d name=tess -d role=operator -d 'password=tess-password-123' $URL/accounts
	signin "$T" tess tess-password-123 >/dev/null
	TC=$(csrf "$T")
	check "a second factor is not begun without the password" "$(code -b "$T" -d "csrf=$TC" $URL/account/second-factor/start)" 403
	KEY=$(curl -s -b "$T" -d "csrf=$TC" -d current=tess-password-123 $URL/account/second-factor/start | sed -n 's/.*<p class="mono key">\([A-Z2-7]*\)<.*/\1/p')
	check "a key is shown to put into an app" "${#KEY}" 32
	check "it is not on until a code proves the key arrived" "$(signin "$DIR/none.jar" tess tess-password-123)" 303
	check "a wrong code does not turn it on" "$(curl -s -o /dev/null -w '%{http_code}' -b "$T" -d "csrf=$TC" -d code=000000 $URL/account/second-factor/confirm)" 400
	# The code is worked out once and used twice. Worked out again for the
	# second use, it is another code whenever half a minute has turned over
	# between the two, and a code never used is rightly taken.
	CODE=$(otp "$KEY" 0)
	check "the right code turns it on" "$(curl -s -o /dev/null -w '%{http_code}' -b "$T" -d "csrf=$TC" -d "code=$CODE" $URL/account/second-factor/confirm)" 303
	check "the password alone no longer signs in" "$(signin "$DIR/none.jar" tess tess-password-123)" 401
	check "a code that was already used is refused" "$(curl -s -o /dev/null -w '%{http_code}' -d name=tess --data-urlencode 'token=tess-password-123' -d "code=$CODE" $URL/login)" 401
	NEXT=$(otp "$KEY" 1)
	check "the password and a fresh code sign in" "$(curl -s -o /dev/null -w '%{http_code}' -c "$T" -d name=tess --data-urlencode 'token=tess-password-123' -d "code=$NEXT" $URL/login)" 303
	check "the accounts page shows who has one" "$(curl -s -b "$ROOT" $URL/accounts | grep -c '<span class="label ok">second factor</span>')" 1
	check "an admin can turn it off for someone who lost their phone" "$(curl -s -o /dev/null -w '%{http_code}' -b "$ROOT" -d "csrf=$RC" $URL/accounts/tess/second-factor-off)" 303
	check "after which the password alone signs in again" "$(signin "$DIR/none.jar" tess tess-password-123)" 303
	leads() { curl -s -o /dev/null -w '%{redirect_url}' --max-time 10 -b "$T" "$URL$1"; }
	check "a second factor can be required of every account" "$(code -b "$ROOT" -d "csrf=$RC" -d second_factor=required $URL/settings)" 303
	signin "$T" tess tess-password-123 >/dev/null
	check "who has none is led to the page that sets one up, from every other" "$(leads /) $(leads /account) $(code -b "$T" $URL/account/second-factor)" "$URL/account/second-factor $URL/account/second-factor 200"
	TC=$(curl -s -b "$T" $URL/account/second-factor | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
	KEY=$(curl -s -b "$T" -d "csrf=$TC" -d current=tess-password-123 $URL/account/second-factor/start | sed -n 's/.*<p class="mono key">\([A-Z2-7]*\)<.*/\1/p')
	check "with one the other pages open" "$(code -b "$T" -d "csrf=$TC" -d "code=$(otp "$KEY" 0)" $URL/account/second-factor/confirm)$(code -b "$T" $URL/)" 303200
	check "the administrator token is asked for none" "$(code -b "$ROOT" $URL/)" 200
	check "and it is each person's choice again" "$(code -b "$ROOT" -d "csrf=$RC" -d second_factor= $URL/settings)$(code -b "$ROOT" -d "csrf=$RC" $URL/accounts/tess/second-factor-off)" 303303
	signin "$T" tess tess-password-123 >/dev/null
	check "so the password alone opens every page" "$(code -b "$T" $URL/)" 200
	check "the token has no second factor to set up" "$(curl -s -o /dev/null -w '%{http_code}' -b "$ROOT" -d "csrf=$RC" $URL/account/second-factor/start)" 400
else
	echo "  skipped: python3 is needed to work out a code"
fi

echo "9. email addresses, and signing in with one"
check "an address that is not one is refused" "$(code -b "$ROOT" -d "csrf=$RC" -d 'email=not an address' $URL/accounts/vera/email)" 400
check "an account is given an address" "$(code -b "$ROOT" -d "csrf=$RC" -d email=Vera@Example.com $URL/accounts/vera/email)" 303
check "the page shows it, in lower case" "$(curl -s -b "$ROOT" $URL/accounts | grep -c 'value="vera@example.com"')" 1
check "a second account may not have the same address" "$(code -b "$ROOT" -d "csrf=$RC" -d email=vera@example.com $URL/accounts/omar/email)" 400
check "an account is made with an address" "$(code -b "$ROOT" -d "csrf=$RC" -d name=erin -d role=viewer -d password=erin-password-123 -d email=erin@example.com $URL/accounts)" 303
check "one is not made with an address that is taken" "$(code -b "$ROOT" -d "csrf=$RC" -d name=eve -d role=viewer -d password=eve-password-1234 -d email=erin@example.com $URL/accounts)" 400
check "signing in with the address works" "$(code -c "$DIR/erin" -d name=erin@example.com -d token=erin-password-123 $URL/login)" 303
check "and is signed in as the account" "$(curl -s -b "$DIR/erin" $URL/ | grep -c '>erin<')" 1
check "the address in capitals works too" "$(code -d name=ERIN@Example.com -d token=erin-password-123 $URL/login)" 303
check "signing in with the name still works" "$(code -d name=erin -d token=erin-password-123 $URL/login)" 303
check "the address with a wrong password is refused" "$(code -d name=erin@example.com -d token=wrong-password-123 $URL/login)" 401
check "an address no account has is refused" "$(code -d name=nobody@example.com -d token=erin-password-123 $URL/login)" 401
check "the address is taken away again" "$(code -b "$ROOT" -d "csrf=$RC" -d email= $URL/accounts/erin/email)" 303
check "and then no longer signs in" "$(code -d name=erin@example.com -d token=erin-password-123 $URL/login)" 401

echo "10. the switch on the sign-in page"
check "the page offers both ways in" "$(curl -s $URL/login | grep -c 'href="/login?with=token"')" 2
check "the account form asks for a name" "$(curl -s $URL/login | grep -c 'id="name"')" 1
check "the token form asks for the token alone" "$(curl -s "$URL/login?with=token" | grep -c 'id="name"\|id="code"')" 0
check "the token form signs in" "$(code -d with=token --data-urlencode "token@$DIR/data/admin-token" $URL/login)" 303
check "a wrong token is refused" "$(code -d with=token -d token=wrong $URL/login)" 401
check "and the token form comes back, not the account form" "$(curl -s -d with=token -d token=wrong $URL/login | grep -c 'id="name"')" 0
check "the token form ignores a name sent with it" "$(code -d with=token -d name=erin -d token=erin-password-123 $URL/login)" 401

echo "11. remember me"
age() { curl -s -D - -o /dev/null "$@" $URL/login | tr -d '\r' | sed -n 's/.*pb_session=[^;]*;.*Max-Age=\([0-9]*\).*/\1/p'; }
check "the account form has the box" "$(curl -s $URL/login | grep -c 'name="remember"')" 1
check "the token form does not" "$(curl -s "$URL/login?with=token" | grep -c 'name="remember"')" 0
check "without it a sign-in lasts twelve hours" "$(age -d name=erin -d token=erin-password-123)" 43200
check "with it a sign-in lasts thirty days" "$(age -d name=erin -d token=erin-password-123 -d remember=1)" 2592000
check "the administrator token is not remembered" "$(age -d remember=1 --data-urlencode "token@$DIR/data/admin-token")" 43200
check "the time is a setting" "$(code -b "$ROOT" -d "csrf=$RC" -d remember_days=7 $URL/settings)" 303
check "and a sign-in follows it" "$(age -d name=erin -d token=erin-password-123 -d remember=1)" 604800

echo "12. your account: name, picture, appearance, sessions"
E=$DIR/erin2
check "erin signs in" "$(code -c "$E" -d name=erin -d token=erin-password-123 $URL/login)" 303
EC=$(curl -s -b "$E" $URL/account | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
page=$(curl -s -b "$E" $URL/account)
check "the page has a profile, a picture, an appearance and a password" "$(echo "$page" | grep -c '<header>Profile</header>\|<header>Picture</header>\|<header>Appearance</header>\|<header>Password</header>')" 4
check "with no picture her initial stands in, in the sidebar and on the page" "$(echo "$page" | grep -o 'class="avatar tint-[0-7]" aria-hidden="true">E<' | wc -l | tr -d ' ')" 2
check "the sidebar links her name to the page" "$(curl -s -b "$E" $URL/ | grep -c 'class="who" href="/account"')" 1
check "the sidebar no longer has a theme button" "$(curl -s -b "$E" $URL/ | grep -c 'action="/theme"')" 0
check "an address is not changed without the password" "$(code -b "$E" -d "csrf=$EC" -d email=erin@example.net $URL/account/profile)" 403
check "a name to be shown by and an address are saved" "$(code -b "$E" -d "csrf=$EC" -d current=erin-password-123 --data-urlencode 'display=Erin  Okafor' -d email=erin@example.net $URL/account/profile)" 303
check "the page and the sidebar show the name" "$(curl -s -b "$E" $URL/account | grep -o 'Erin Okafor' | wc -l | tr -d ' ')" 3
check "her initials are now two letters" "$(curl -s -b "$E" $URL/ | grep -c 'aria-hidden="true">EO<')" 1
check "she can sign in with the address" "$(code -d name=erin@example.net -d token=erin-password-123 $URL/login)" 303
check "a name with markup in it is refused" "$(code -b "$E" -d "csrf=$EC" --data-urlencode 'display=<b>erin</b>' -d email=erin@example.net $URL/account/profile)" 400
check "an address that is not one is refused" "$(code -b "$E" -d "csrf=$EC" -d display=Erin -d email=nope -d current=erin-password-123 $URL/account/profile)" 400
check "the light theme is saved" "$(code -b "$E" -d "csrf=$EC" -d theme=light $URL/account/theme)" 303
check "her pages are light" "$(curl -s -b "$E" $URL/ | grep -c '<html lang="en" data-palette="fox" data-theme="light">')" 1
check "and light in another browser, because it is her account's" "$(code -c "$DIR/erin3" -d name=erin -d token=erin-password-123 $URL/login >/dev/null; curl -s -b "$DIR/erin3" $URL/ | grep -c 'data-theme="light"')" 1
check "following the device is saved" "$(code -b "$E" -d "csrf=$EC" -d theme=system $URL/account/theme)" 303
check "her pages say so" "$(curl -s -b "$E" $URL/ | grep -c 'data-theme="system"')" 1
check "a theme that does not exist is refused" "$(code -b "$E" -d "csrf=$EC" -d theme=neon $URL/account/theme)" 400
check "the account page offers ten sets of colors" "$(curl -s -b "$E" $URL/account | grep -c 'name="palette"')" 10
check "choosing colors is saved" "$(code -b "$E" -d "csrf=$EC" -d palette=fern -d theme=dark $URL/account/theme)" 303
check "her pages are in them" "$(curl -s -b "$E" $URL/ | grep -c '<html lang="en" data-palette="fern">')" 1
check "and in another browser, because they are her account's" "$(curl -s -b "$DIR/erin3" $URL/patches | grep -c 'data-palette="fern"')" 1
check "colors that do not exist are refused" "$(code -b "$E" -d "csrf=$EC" -d palette=neon -d theme=dark $URL/account/theme)" 400
check "and hers are as they were" "$(curl -s -b "$E" $URL/ | grep -c 'data-palette="fern"')" 1
check "the sign-in page keeps the first colors" "$(curl -s $URL/login | grep -c '<html lang="en" data-palette="fox">')" 1
check "another account is still dark, in the first colors" "$(curl -s -b "$ROOT" $URL/ | grep -c '<html lang="en" data-palette="fox">')" 1
if command -v python3 >/dev/null 2>&1; then
	python3 -c "
import struct, zlib
def chunk(kind, data): return struct.pack('>I', len(data)) + kind + data + struct.pack('>I', zlib.crc32(kind + data))
w = h = 64
rows = b''.join(b'\x00' + bytes([200, 120, 40]) * w for _ in range(h))
open('$DIR/pic.png', 'wb').write(b'\x89PNG\r\n\x1a\n' + chunk(b'IHDR', struct.pack('>IIBBBBB', w, h, 8, 2, 0, 0, 0)) + chunk(b'IDAT', zlib.compress(rows)) + chunk(b'IEND', b''))
"
	echo 'this is not a picture' >"$DIR/not.png"
	head -c 3000000 /dev/zero >"$DIR/big.png"
	check "something that is not a picture is refused" "$(code -b "$E" -F "csrf=$EC" -F "picture=@$DIR/not.png" $URL/account/avatar)" 400
	check "a file that is too large is refused" "$(code -b "$E" -F "csrf=$EC" -F "picture=@$DIR/big.png" $URL/account/avatar | grep -c '^4')" 1
	check "a picture needs the form's token" "$(code -b "$E" -F "picture=@$DIR/pic.png" $URL/account/avatar)" 403
	check "a picture is saved" "$(code -b "$E" -F "csrf=$EC" -F "picture=@$DIR/pic.png" $URL/account/avatar)" 303
	check "it is served as a PNG" "$(curl -s -b "$E" -o "$DIR/back.png" -w '%{http_code} %{content_type}' $URL/avatars/erin)" "200 image/png"
	check "re-encoded, not the file that was sent" "$(cmp -s "$DIR/pic.png" "$DIR/back.png" && echo same || echo different) $(head -c 4 "$DIR/back.png" | tail -c 3)" "different PNG"
	check "the sidebar shows it" "$(curl -s -b "$E" $URL/ | grep -c '<img class="avatar" src="/avatars/erin?v=')" 1
	check "nobody sees it without signing in" "$(code $URL/avatars/erin)" 303
	check "a name that is not an account's finds nothing" "$(code -b "$E" $URL/avatars/..%2Faccounts)" 404
	pb_stored "$DIR/stored"
	check "it is kept in the database, not in a file" "$(grep -c '^{"picture":{"account":"erin","png":"iVBOR' "$DIR/stored")$([ -e "$DIR/data/avatars" ] && echo file)" 1
	check "it can be removed" "$(code -b "$E" -d "csrf=$EC" -d remove=1 $URL/account/avatar)" 303
	check "and is gone" "$(code -b "$E" $URL/avatars/erin)" 404
else
	echo "  skipped: python3 is needed to make a picture"
fi
# others lists the browsers she is signed in on beside the one that asks.
others() { curl -s -b "$E" $URL/account | sed -n 's/.*name="session" value="\([^"]*\)".*/\1/p' | sort; }
others >"$DIR/before"
check "her page lists the browsers she is signed in on, and marks this one" "$([ -s "$DIR/before" ] && echo others) $(curl -s -b "$E" $URL/account | grep -c '>this one</span>')" "others 1"
signin "$DIR/erin5" erin erin-password-123 >/dev/null
others >"$DIR/after"
NEW=$(comm -13 "$DIR/before" "$DIR/after")
check "another sign-in is one more" "$(echo "$NEW" | grep -c .)" 1
check "one is not signed out without the password" "$(code -b "$E" -d "csrf=$EC" -d which=ticked -d "session=$NEW" $URL/account/sessions)$(code -b "$DIR/erin5" $URL/account)" 403200
check "with it that one is, and no other" "$(code -b "$E" -d "csrf=$EC" -d which=ticked -d "session=$NEW" -d current=erin-password-123 $URL/account/sessions)$(code -b "$DIR/erin5" $URL/account)$(code -b "$DIR/erin3" $URL/account)" 303303200
check "she does not sign them out without the password" "$(code -b "$E" -d "csrf=$EC" $URL/account/sessions)$(code -b "$DIR/erin3" $URL/account)" 403200
check "she signs out of the others" "$(code -b "$E" -d "csrf=$EC" -d current=erin-password-123 $URL/account/sessions)" 303
check "this browser is still signed in" "$(code -b "$E" $URL/account)" 200
check "the other is not" "$(code -b "$DIR/erin3" $URL/account)" 303
check "the page lists this browser alone" "$(others | grep -c .) $(curl -s -b "$E" $URL/account | grep -c '>this one</span>')" "0 1"
signin "$DIR/erin4" erin erin-password-123 >/dev/null
OLD=$(awk '$6 ~ /pb_session$/ {print $7}' "$DIR/erin4")
check "a browser that signs in again" "$(code -b "$DIR/erin4" -c "$DIR/erin4" -d name=erin -d token=erin-password-123 $URL/login)" 303
check "ends the session it had" "$(code -H "Cookie: pb_session=$OLD" $URL/account)$(code -b "$DIR/erin4" $URL/account)" 303200
check "an administrator signs one account out everywhere" "$(code -b "$ROOT" -d "csrf=$RC" $URL/accounts/erin/sign-out)$(code -b "$DIR/erin4" $URL/account)$(code -b "$E" $URL/account)" 303303303
signin "$E" erin erin-password-123 >/dev/null
check "and everybody but themselves" "$(code -b "$ROOT" -d "csrf=$RC" $URL/accounts/sign-out)$(code -b "$E" $URL/account)$(code -b "$ROOT" $URL/account)" 303303200
signin "$E" erin erin-password-123 >/dev/null
EC=$(csrf "$E")
check "the administrator token has no profile to save" "$(code -b "$ROOT" -d "csrf=$RC" -d display=Root $URL/account/profile)" 400
check "but may choose its theme, kept in the browser" "$(curl -s -b "$ROOT" -c "$ROOT" -o /dev/null -w '%{http_code}' -d "csrf=$RC" -d theme=light $URL/account/theme; curl -s -b "$ROOT" $URL/ | grep -c 'data-theme="light"')" 3031
check "what she changed is in the record" "$(curl -s -b "$ROOT" $URL/activity | grep -o 'Changed the name they are shown by\|Changed their picture\|Signed out of [0-9]* other browser' | sed 's|[0-9][0-9]*|N|' | sort -u | wc -l | tr -d ' ')" 3

echo
[ "$fails" -eq 0 ] && echo "PASS" || echo "FAILED: $fails"
[ "$fails" -eq 0 ]
