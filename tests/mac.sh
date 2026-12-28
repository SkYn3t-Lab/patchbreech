#!/bin/sh
# Run ON a throwaway Mac with Homebrew, as a user who may use sudo without a
# password, such as a hosted runner of GitHub. Proves patchbreech there: a scan
# finds what Homebrew and macOS have waiting, "patchbreech install home" makes a
# service of launchd that runs and comes back when it ends, its page answers this
# computer alone, one real update is installed, and all of it goes again.
#
#   sh tests/mac.sh /path/to/patchbreech [formula]
#
# It also proves the window, the icon in the menu bar, the application and the
# installer package, as far as a machine without a person can. Pictures of the
# screen go to the folder SHOTS names (mac-pictures when unset). The package is
# built from the sources around this script, with go. INSTALLER names a folder
# to keep that package in when everything passed.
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
echo "macOS $(sw_vers -productVersion) on $(uname -m), Homebrew $(brew --version | head -1 | awk '{print $2}'), an account in $(id -G | wc -w | tr -d ' ') groups"

echo "1. a scan by hand"
sudo "$NEW" scan >"$DIR/scan" 2>"$DIR/scan.err"
check "it ends well" "$?" 0
grep -v '^ *$' "$DIR/scan.err" | tail -5 | sed 's/^/        /'
grep 'scan incomplete' "$DIR/scan" | cut -c1-300 | sed 's/^/        /'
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

echo "3b. the application, the window and the icon"
SHOTS=${SHOTS:-$PWD/mac-pictures}
: >"$DIR/began"
mkdir -p "$SHOTS"
shot() { screencapture -x "$SHOTS/$1.png" 2>/dev/null || echo "        no picture of the screen could be taken"; }
running() { pgrep -x osascript | wc -l | tr -d ' '; }
APP=/Applications/patchbreech.app
SOCKETS=$HOME/Library/Caches/patchbreech
check "the application is in /Applications" "$(plutil -lint $APP/Contents/Info.plist >/dev/null 2>&1 && [ -x $APP/Contents/MacOS/patchbreech ] && echo yes)" yes
check "macOS reads its icon" "$(sips -g pixelWidth $APP/Contents/Resources/patchbreech.icns 2>/dev/null | awk '/pixelWidth/ {print $2}')" 256
check "the icon is started at a sign-in" "$(plutil -lint /Library/LaunchAgents/com.patchbreech.icon.plist >/dev/null 2>&1 && echo yes)" yes
sleep 5
check "and runs already" "$(launchctl print gui/$(id -u)/com.patchbreech.icon 2>/dev/null | grep -c 'state = running')" 1
shot icon
word() { printf '%s\n' "$1" | nc -U "$SOCKETS/window-home.sock"; }
# Nobody has finished the first run, so the icon opens its window by itself.
for _ in $(seq 1 20); do [ -S "$SOCKETS/window-home.sock" ] && break; sleep 1; done
sleep 5
shot first-run
check "the first run opens by itself" "$(running)" 2
word close
sleep 2
before=$(running)
check "and closes" "$before" 1
say open >"$DIR/window" 2>&1 &
for _ in $(seq 1 30); do grep -q 'the page said hello' "$DIR/window" && break; sleep 1; done
check "the window opens and its page says hello" "$(grep -c 'the page said hello' "$DIR/window")" 1
sleep 3
shot window
check "it is one more script" "$(running)" $((before + 1))
say open >"$DIR/second" 2>&1
check "a second start ends at once" "$?" 0
check "and makes no second window" "$(running)" $((before + 1))
word minimize
sleep 2
shot minimized
word show
sleep 2
shot shown
open $APP
sleep 3
check "the application makes no second window either" "$(running)" $((before + 1))
word close
sleep 2
check "the window closes" "$(running)" "$before"
sed 's/^/        /' "$DIR/window" | cut -c1-300 | head -10
# macOS writes a report of every program that crashed, a few seconds later.
sleep 5
crashed() { find "$HOME/Library/Logs/DiagnosticReports" /Library/Logs/DiagnosticReports \( -name 'osascript*' -o -name 'patchbreech*' \) -newer "$DIR/began" 2>/dev/null; }
check "nothing crashed" "$(crashed | wc -l | tr -d ' ')" 0
crashed | while read -r report; do
	sudo cp "$report" "$SHOTS/" && sudo chmod 644 "$SHOTS/${report##*/}"
	sudo cat "$report" | python3 -c '
import json, sys
text = sys.stdin.read().split("\n", 1)[1]
r = json.loads(text)
print("       ", r.get("exception"), r.get("termination"), r.get("asi"))
images = r["usedImages"]
for f in r["threads"][r["faultingThread"]]["frames"][:18]:
    print("       ", images[f["imageIndex"]].get("name"), f.get("symbol"), f.get("symbolLocation"))
'
done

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
check "the application and what starts the icon" "$(ls -d /Applications/patchbreech.app /Library/LaunchAgents/com.patchbreech.icon.plist 2>/dev/null | wc -l | tr -d ' ')" 0

echo "7. the installer package"
AT=http://127.0.0.1:8495 # the package installs with what patchbreech is installed with by default
if sh "$(dirname "$0")/../tools/macos/pkg.sh" "$DIR/pkg" >"$DIR/pkg.log" 2>&1; then
	pkg=$(ls "$DIR"/pkg/patchbreech-personal-*.pkg)
	sudo installer -pkg "$pkg" -target / >"$DIR/installer" 2>&1
	check "it installs" "$?" 0
	sleep 5
	check "the program runs on both processors" "$(lipo -archs /usr/local/bin/patchbreech | tr ' ' '\n' | sort | tr '\n' ' ')" "arm64 x86_64 "
	check "the service answers" "$(code $AT/)" 200
	check "the application is there" "$([ -d /Applications/patchbreech.app ] && echo yes)" yes
	sudo /usr/local/bin/patchbreech uninstall home --program >>"$DIR/gone" 2>&1
	check "and it all goes again" "$?" 0
	sudo pkgutil --forget com.patchbreech.personal >/dev/null
	check "with the program and the application" "$(ls -d /usr/local/bin/patchbreech /Applications/patchbreech.app 2>/dev/null | wc -l | tr -d ' ')" 0
else
	tail -10 "$DIR/pkg.log"
	check "the package is built" failed built
fi

if [ $fails -ne 0 ]; then
	for f in check install gone window installer pkg.log; do
		[ -s "$DIR/$f" ] && echo "--- $f" && tail -15 "$DIR/$f"
	done
	sudo tail -30 /var/log/patchbreech*.log /Library/Logs/patchbreech*.log 2>/dev/null
	echo "$fails failed"
	exit 1
fi
if [ -n "${INSTALLER:-}" ]; then
	mkdir -p "$INSTALLER" && cp "$pkg" "$INSTALLER/" || exit 1
fi
sudo rm -rf "$DIR"
echo "all passed"
