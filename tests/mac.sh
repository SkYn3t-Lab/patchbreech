#!/bin/sh
# Run ON a throwaway Mac with Homebrew, as a user who may use sudo without a
# password, such as a hosted runner of GitHub. Proves patchbreech there: a scan
# finds what Homebrew and macOS have waiting, "patchbreech install home" makes a
# service of launchd that runs and comes back when it ends, its page answers this
# computer alone, one real update is installed, and all of it goes again.
#
#   sh tests/mac.sh /path/to/patchbreech [formula]
#
# The formula to update is the first small one that is out of date, unless one is
# named. A scan and the whole update can take ten minutes.
set -u
NEW=${1:?the program to try}
WANT=${2:-}
DIR=$(mktemp -d)
PORT=18495
STATE=$DIR/state
AT=http://127.0.0.1:$PORT
LABEL=com.patchbreech.home
fails=0
check() { if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi; }
say() { what=$1; shift; "$NEW" home "$what" --port $PORT --state "$STATE" "$@"; }
code() { curl -s -o /dev/null --max-time 10 -w '%{http_code}' "$@"; }
pid() { sudo launchctl print system/$LABEL 2>/dev/null | awk '$1 == "pid" {print $3; exit}'; }

if [ "$(uname -s)" != Darwin ] || ! command -v brew >/dev/null || ! sudo -n true 2>/dev/null; then
	echo "CANNOT RUN: this test needs a Mac with Homebrew and an account that may use sudo without a password"
	exit 3
fi
echo "macOS $(sw_vers -productVersion) on $(uname -m), Homebrew $(brew --version | head -1 | awk '{print $2}')"

echo "1. a scan by hand"
sudo "$NEW" scan >"$DIR/scan" 2>"$DIR/scan.err"
check "it ends well" "$?" 0
grep -v '^ *$' "$DIR/scan.err" | tail -5 | sed 's/^/        /'
brew update --quiet >/dev/null 2>&1
brew outdated --formula --quiet >"$DIR/outdated"
echo "        Homebrew says $(wc -l <"$DIR/outdated" | tr -d ' ') formulae are out of date"
softwareupdate --list 2>&1 | grep -E 'Label|No new' | head -5 | sed 's/^/        macOS: /'

echo "2. install"
check "a plain user is told what it needs" "$("$NEW" install home --port $PORT --state "$STATE" 2>&1 | grep -c 'This needs an administrator')" 1
out=$(sudo "$NEW" install home --port $PORT --state "$STATE" 2>&1)
check "the command says it is installed" "$(echo "$out" | grep -c 'is installed as a service of this machine')" 1
echo "$out" | head -8 | sed 's/^/        /'
sleep 4
first=$(pid)
check "the service runs" "$([ -n "$first" ] && echo yes)" yes
check "its page answers" "$(code $AT/)" 200
check "not under another name" "$(code -H 'Host: example.com' $AT/)" 421
check "on this computer's own address alone" "$(sudo lsof -nP -iTCP:$PORT -sTCP:LISTEN | awk 'NR > 1 {print $9}' | sort -u)" "127.0.0.1:$PORT"

echo "3. it comes back when it ends"
sudo kill -9 "$first"
for _ in $(seq 1 30); do
	now=$(pid)
	[ -n "$now" ] && [ "$now" != "$first" ] && break
	sleep 1
done
check "launchd started it again" "$([ -n "$now" ] && [ "$now" != "$first" ] && echo yes)" yes
out=$(sudo "$NEW" install home --port $PORT --state "$STATE" 2>&1)
check "it is installed over itself" "$?" 0
echo "$out" | tail -4 | cut -c1-300 | sed 's/^/        /'
sleep 4
check "and runs" "$([ -n "$(pid)" ] && code $AT/)" 200

echo "4. what it finds"
say check >"$DIR/check" 2>&1
check "the check ends well" "$?" 0
tail -4 "$DIR/check" | cut -c1-300 | sed 's/^/        /'
say updates >"$DIR/updates"
sed 's/^/        /' "$DIR/updates" | cut -c1-150 | head -12
check "it lists every formula Homebrew says is out of date" "$(grep '^brew|' "$DIR/updates" | grep -vc '^brew|cask/')" "$(brew outdated --formula --quiet | wc -l | tr -d ' ')"
check "it says which macOS this is" "$(say status | grep -c "macOS $(sw_vers -productVersion)" | sed 's/^[1-9][0-9]*$/yes/')" yes
check "it lists what Homebrew installed" "$(sudo "$NEW" scan --json 2>/dev/null | python3 -c 'import json, sys; print(len({p["name"] for p in json.load(sys.stdin)["software"] if p["kind"] == "brew" and not p["name"].startswith("cask/")}))')" "$(ls "$(brew --cellar)" | wc -l | tr -d ' ')"
check "and applications with their version" "$(sudo "$NEW" scan --json 2>/dev/null | python3 -c 'import json, sys; print("yes" if any(p["kind"] == "macos-app" and p.get("version") for p in json.load(sys.stdin)["software"]) else "")')" yes

echo "5. one update, for real"
name=$WANT
for small in jq wget tree xz zstd lz4 pcre2 gmp libyaml oniguruma sqlite readline ca-certificates openssl@3 git; do
	[ -z "$name" ] && grep -qx "$small" "$DIR/outdated" && name=$small
done
[ -z "$name" ] && name=$(head -1 "$DIR/outdated")
if [ -z "$name" ]; then
	echo "  CANNOT RUN: nothing of Homebrew's is out of date here"
	fails=$((fails + 1))
else
	was=$(brew list --versions "$name")
	say install "brew|$name" >"$DIR/install" 2>&1
	check "installing $name ends well" "$?" 0
	tail -4 "$DIR/install" | cut -c1-200 | sed 's/^/        /'
	echo "        was: $was, is: $(brew list --versions "$name")"
	check "Homebrew no longer lists it" "$(brew outdated --formula --quiet | grep -cx "$name")" 0
	check "nor does patchbreech" "$(say updates | grep -c "^brew|$name ")" 0
	check "the history has it" "$(say history | grep -c "$name" | sed 's/^[1-9][0-9]*$/yes/')" yes
	check "what it installed belongs to Homebrew's own account" "$(find "$(brew --prefix)/Cellar/$name" -user root | wc -l | tr -d ' ')" 0
fi

echo "6. all of it goes again"
sudo "$NEW" uninstall home --program >"$DIR/gone" 2>&1
check "the uninstall ends well" "$?" 0
sleep 2
check "the service is gone" "$(sudo launchctl print system/$LABEL >/dev/null 2>&1; echo $?)" 113
check "with its file and the program" "$(ls /Library/LaunchDaemons/$LABEL.plist /usr/local/bin/patchbreech 2>/dev/null | wc -l | tr -d ' ')" 0
check "and the page" "$(code $AT/)" 000

if [ $fails -ne 0 ]; then
	for f in check install gone; do
		[ -s "$DIR/$f" ] && echo "--- $f" && tail -15 "$DIR/$f"
	done
	sudo tail -30 /var/log/patchbreech*.log /Library/Logs/patchbreech*.log 2>/dev/null
	echo "$fails failed"
	exit 1
fi
sudo rm -rf "$DIR"
echo "all passed"
