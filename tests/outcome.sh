#!/bin/sh
# Run ON a throwaway Debian or Ubuntu machine, as a user who may use sudo.
# Proves what a job records when an install fails for one package and not
# for another, with real packages and a real apt: the package whose install
# script failed is recorded as failed, with the state dpkg has it in, and
# never as installed because a scan no longer lists it; a package that was
# installed in the same run stays installed; and the step and the run are
# failed.
#
#   sh tests/outcome.sh /path/to/patchbreech
#
# The test makes two packages of its own, patchbreech-test-good and
# patchbreech-test-broken, each one file under /usr/share, installs version
# 1.0 of both, and serves newer versions from a repository of its own on a
# loopback port, which apt is told to trust without a signature. Version
# 2.0 of the broken one has an install script that ends with an error;
# version 3.0 of both is sound. A portal with a database of its own
# (tests/database.sh says what that needs) and an agent of the program
# under test, run as root so that it may install, do the rest.
#
# Needs dpkg-deb, apt-ftparchive (apt install apt-utils), python3 and curl.
# It refuses a machine that dpkg already has an unfinished package on, or
# that knows either of its two packages. Everything it puts on the machine
# is taken off at the end, however it ends.
set -u
PB=${1:?usage: outcome.sh /path/to/patchbreech}
PORT=${OUTCOME_TEST_PORT:-18491}
SERVED=${OUTCOME_TEST_REPOSITORY_PORT:-18492}
URL=http://127.0.0.1:$PORT
REPO=http://127.0.0.1:$SERVED
SOURCE=/etc/apt/sources.list.d/patchbreech-test.sources
GOOD=patchbreech-test-good
BROKEN=patchbreech-test-broken
fails=0
PID=
SERVER=
DIR=
check() { if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi; }
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 10 "$@"; }
# What dpkg has of a package: its version and how far its installation got.
has() { dpkg-query -W -f '${Version} ${db:Status-Status}\n' "$1" 2>/dev/null; }
# What apt keeps of the test's repository, and the packages it fetched.
lists() { sudo find /var/lib/apt/lists -maxdepth 1 -name "127.0.0.1:${SERVED}_*" 2>/dev/null; }
fetched() { sudo find /var/cache/apt/archives -maxdepth 1 -name 'patchbreech-test-*' 2>/dev/null; }
# Every file named after the test's packages where a package manager keeps
# what it knows: dpkg's record of a package's files and scripts is there
# while the package is, so this is not empty until they are purged.
named() { sudo find /etc /var/lib/dpkg /var/lib/apt /var/cache/apt -name '*patchbreech-test*' 2>/dev/null; }

[ -x "$PB" ] || { echo "CANNOT RUN: $PB is not a program that can be run"; exit 3; }
for tool in dpkg-deb dpkg-query apt-get apt-ftparchive python3 curl sudo; do
	command -v "$tool" >/dev/null || { echo "CANNOT RUN: $tool is not installed"; exit 3; }
done
[ -z "$(has $GOOD)$(has $BROKEN)" ] || { echo "CANNOT RUN: dpkg already knows $GOOD or $BROKEN on this machine"; exit 3; }
[ -z "$(sudo dpkg --audit 2>&1)" ] || { echo "CANNOT RUN: dpkg has a package on this machine whose installation did not finish (dpkg --audit says which), and the test must not be taken for its cause"; exit 3; }
[ ! -e "$SOURCE" ] || { echo "CANNOT RUN: $SOURCE is already there"; exit 3; }
[ "$(code "$URL/")" = 000 ] || { echo "CANNOT RUN: something already answers on port $PORT"; exit 3; }
[ "$(code "$REPO/")" = 000 ] || { echo "CANNOT RUN: something already answers on port $SERVED"; exit 3; }
. "$(dirname "$0")/database.sh"
pb_database
DIR=$(mktemp -d)
chmod 755 "$DIR"
mkdir "$DIR/packages" "$DIR/repository" "$DIR/build"
JAR=$DIR/cookies

# takeoff: everything the test puts on the machine outside its own folder,
# taken off. It is run at the end, and again however the test ends.
takeoff() {
	sudo dpkg --purge $GOOD $BROKEN >/dev/null 2>&1
	sudo rm -f "$SOURCE"
	lists | while read -r f; do sudo rm -f "$f"; done
	fetched | while read -r f; do sudo rm -f "$f"; done
}
finish() {
	[ ! -s "$DIR/agent.pid" ] || sudo kill "$(cat "$DIR/agent.pid")" 2>/dev/null
	[ -z "$PID" ] || kill "$PID" 2>/dev/null
	[ -z "$SERVER" ] || kill "$SERVER" 2>/dev/null
	[ -z "$PID$SERVER" ] || wait $PID $SERVER 2>/dev/null
	takeoff
	pb_databases_drop
	sudo rm -rf "$DIR"
	[ "$fails" = 0 ] && echo "all passed" || echo "$fails failed"
	exit "$fails"
}
trap finish EXIT

# deb <name> <version> [fails]: a package of one file. With "fails" its
# install script ends with an error after saying why, which is how dpkg
# comes to leave a package unpacked and not configured.
deb() {
	d=$DIR/build/$1-$2
	mkdir -p "$d/DEBIAN" "$d/usr/share/patchbreech-test"
	echo "$1 $2" >"$d/usr/share/patchbreech-test/$1"
	cat >"$d/DEBIAN/control" <<EOF
Package: $1
Version: $2
Architecture: all
Maintainer: Nobody <nobody@packages.example>
Section: misc
Priority: optional
Description: a package made by a test of patchbreech
 It holds one file, and is removed when the test ends.
EOF
	if [ "${3:-}" = fails ]; then
		cat >"$d/DEBIAN/postinst" <<'EOF'
#!/bin/sh
echo "patchbreech-test: this install script fails on purpose" >&2
exit 1
EOF
		chmod 755 "$d/DEBIAN/postinst"
	fi
	dpkg-deb --root-owner-group --build "$d" "$DIR/packages/$1_$2_all.deb" >/dev/null
}
# publish <version>: the repository offers that version of both packages
# and no other. It is a repository in one folder, with its index beside
# the packages, which apt is given as the suite "./" with no component.
publish() {
	rm -f "$DIR/repository"/*
	cp "$DIR/packages/${GOOD}_$1_all.deb" "$DIR/packages/${BROKEN}_$1_all.deb" "$DIR/repository/"
	(cd "$DIR/repository" && apt-ftparchive packages . >Packages && gzip -9n <Packages >Packages.gz && apt-ftparchive release . >"$DIR/Release") && mv "$DIR/Release" "$DIR/repository/Release"
}
# first: both packages at version 1.0, as they are before each run.
first() {
	sudo dpkg --purge $GOOD $BROKEN >/dev/null 2>&1
	sudo dpkg -i "$DIR/packages/${GOOD}_1.0_all.deb" "$DIR/packages/${BROKEN}_1.0_all.deb" >/dev/null 2>&1
}

page() { curl -s --max-time 15 -b "$JAR" "$URL$1"; }
post() {
	path=$1
	shift
	set -- -d "csrf=$CSRF" "$@"
	curl -s --max-time 15 -b "$JAR" -o /dev/null -D - "$@" "$URL$path" | tr -d '\r' | sed -n 's/^Location: //p'
}
# How a run stands on its job's page, and waiting until it has ended.
state() { page "$1" | sed -n 's/.*<summary><strong>[^<]*<\/strong> <span class="label [a-z ]*">\([a-z]*\)<\/span>.*/\1/p' | head -1; }
settle() {
	n=0
	while [ $n -lt "$2" ]; do
		case $(state "$1") in "" | queued | running | held) ;; *) return 0 ;; esac
		sleep 3
		n=$((n + 3))
	done
	return 1
}
# One update's line on a job's page, what it was recorded as, and whether
# a step of the job is failed.
row() { page "$1" | grep "<td><strong>$2</strong></td>"; }
recorded() { row "$1" "$2" | sed -n 's/.*<span class="label [a-z ]*">\([a-z]*\)<\/span>.*/\1/p' | head -1; }
stepfailed() { page "$1" | grep -c '<p><span class="label [a-z ]*">failed</span> <strong>'; }
# why <job>: for a run that did not end as it should, how it stands and
# the agent's last words.
why() {
	echo "        the run stands at: $(state "$1")"
	page "$1" | sed -e 's/<[^>]*>//g' -e 's/^[ \t]*//' | grep -v '^$' | tail -20 | cut -c1-300 | sed 's/^/        the job says: /'
	tail -6 "$DIR/agent.log" | cut -c1-300 | sed 's/^/        the agent says: /'
}
# scan: the lists refreshed and the machine checked, as a person asks for
# it on the device's page.
scan() {
	JOB=$(post "/devices/$DEV/act" -d do=check)
	settle "$JOB" 300
	[ "$(state "$JOB")" = done ] || why "$JOB" >&2
	state "$JOB"
}
# Whether the device's page offers an update of a package to install, and
# whether its list of updates names the package at all, offered or not.
offered() { page "/devices/$DEV?q=patchbreech-test" | grep -c "name=\"item\" value=\"apt|$1\""; }
shown() { page "/devices/$DEV?q=patchbreech-test" | grep -c "<strong>$1</strong>"; }
# job <title> <pattern>: a job that installs the updates whose names
# fit the pattern, now, on this device, tried once.
job() {
	JOB=$(post /jobs -d "title=$1" -d "device=$DEV" -d mode=match --data-urlencode "match=$2" -d when=now -d reboot=never)
	settle "$JOB" 240 || why "$JOB" >&2
}

echo "1. two packages at version 1.0, and a repository of the test's own that offers 2.0"
deb $GOOD 1.0
deb $BROKEN 1.0
deb $GOOD 2.0
deb $BROKEN 2.0 fails
deb $GOOD 3.0
deb $BROKEN 3.0
check "the six packages are built" "$(ls "$DIR/packages" | wc -l)" 6
first
check "version 1.0 of both is installed" "$(has $GOOD) / $(has $BROKEN)" "1.0 installed / 1.0 installed"
publish 2.0
check "the repository has its index, and it names both at 2.0" "$(grep -c '^Version: 2.0$' "$DIR/repository/Packages" 2>/dev/null) $(ls "$DIR/repository/Release" 2>/dev/null | wc -l)" "2 1"
(cd "$DIR/repository" && exec python3 -m http.server "$SERVED" --bind 127.0.0.1) >"$DIR/server.log" 2>&1 &
SERVER=$!
for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
	[ "$(code "$REPO/")" = 200 ] && break
	sleep 0.5
done
check "the repository is served" "$(code "$REPO/Packages")" 200
printf 'Types: deb\nURIs: %s/\nSuites: ./\nTrusted: yes\n' "$REPO" | sudo tee "$SOURCE" >/dev/null

echo "2. a portal, and an agent that may install, which lists both updates"
"$PB" portal --listen "127.0.0.1:$PORT" --data "$DIR/data" >"$DIR/portal.log" 2>&1 &
PID=$!
for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
	[ "$(code "$URL/login")" = 200 ] && break
	sleep 0.5
done
check "the portal is up" "$(code "$URL/login")" 200
code -c "$JAR" --data-urlencode "token@$DIR/data/admin-token" "$URL/login" >/dev/null
CSRF=$(page /add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
curl -s -b "$JAR" -d "csrf=$CSRF" "$URL/add" | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1 >"$DIR/enroll"
# The agent runs as root, as an installed one does, and writes down which
# process it is so that it can be stopped.
# It is shown no Docker engine: this test is not about containers, and a
# registry that will not answer for one of the machine's own would fail its jobs.
sudo sh -c 'echo $$ >"$1"; exec "$2" agent --portal "$3" --enroll-file "$4" --state "$5" --poll 2 --host "$6"' sh "$DIR/agent.pid" "$PB" "$URL" "$DIR/enroll" "$DIR/agent.json" "$DIR/no-docker" >"$DIR/agent.log" 2>&1 &
n=0
DEV=""
while [ -z "$DEV" ] && [ $n -lt 120 ]; do
	DEV=$(page / | sed -n 's/.*href="\/devices\/\([0-9a-f]*\)".*/\1/p' | head -1)
	sleep 2
	n=$((n + 2))
done
check "the machine is listed" "${#DEV}" 12
[ -n "$DEV" ] || { tail -6 "$DIR/agent.log" | cut -c1-300 | sed 's/^/        the agent says: /'; exit; }
check "the lists were refreshed and the machine checked" "$(scan)" done
check "apt has the lists of the test's repository" "$([ "$(lists | wc -l)" -ge 1 ] && echo yes)" yes
check "both updates are listed, to be installed" "$(offered $GOOD) $(offered $BROKEN)" "1 1"

echo "3. a job that installs both: one is installed, the other failed, and the job says so"
job "Both of them" 'patchbreech-test-*'
check "on the machine, the good one is at 2.0 and the broken one is unpacked and not configured" "$(has $GOOD) / $(has $BROKEN)" "2.0 installed / 2.0 half-configured"
check "the good one is recorded as installed" "$(recorded "$JOB" $GOOD)" installed
check "the broken one is recorded as failed, and not as installed" "$(recorded "$JOB" $BROKEN)" failed
check "its reason has the state dpkg has it in" "$(row "$JOB" $BROKEN | grep -c 'dpkg has this package at 2.0 as half-configured')" 1
check "and what the install itself said, with how apt ended" "$(row "$JOB" $BROKEN | grep -c 'The install said: .*exit status 100')" 1
check "which is the install script's own last word" "$(row "$JOB" $BROKEN | grep -c 'this install script fails on purpose')" 1
check "the step is failed, and so is the run" "$([ "$(stepfailed "$JOB")" -ge 1 ] && echo failed) $(state "$JOB")" "failed failed"
[ "$(state "$JOB")" = failed ] || why "$JOB"
check "a check afterward finishes" "$(scan)" done
check "the good one is no longer offered" "$(offered $GOOD)" 0
check "the broken one is not offered again as an update to install: apt has it at 2.0 already" "$(offered $BROKEN)" 0
# A package whose installation did not finish is not up to date, and every
# later install on the machine ends with an error until it is seen to. So
# the device's page still names it after a check, with the state dpkg has
# it in and the command that sees to it, and does not show a machine with
# nothing waiting.
check "the top of the device's page names the broken one, with dpkg's word for its state and what to run" "$(page "/devices/$DEV" | grep -c "The installation of <code>$BROKEN</code> 2.0 did not finish: dpkg has it as half-configured. On the machine, run <code class=\"keep\">dpkg --configure -a</code> and read what it prints\.")" 1
check "the page counts it by itself, as a package and not as an update, and does not say that nothing is pending" "$(page "/devices/$DEV" | grep -c 'The installation of 1 package did not finish\.') $(page "/devices/$DEV" | grep -c 'Nothing is pending')" "1 0"
check "it is not in the list of updates, which is what can be installed" "$(shown $BROKEN)" 0
# A program is told the same as a person at the page, through the API. The
# administrator token has no keys, so an account is made whose key reads
# devices and jobs.
api() { curl -s --max-time 15 -H "Authorization: Bearer $KEY" "$URL/api/v2$1"; }
js() { python3 -I -c "import json,sys; d=json.load(sys.stdin); print($1)" 2>/dev/null; }
# items <title>: every update of the job of that title as the API answers
# it, "name:status", then the status of each step that has updates and the
# state of each run.
items() {
	id=$(api /jobs | js "next(j['id'] for j in d if j['title'] == '$1')")
	api "/jobs/$id" | js "' '.join(sorted(i['name'] + ':' + i['status'] for r in d['runs'] for s in r.get('steps', []) for i in s.get('items', []))) + ' / ' + ' '.join(s['status'] for r in d['runs'] for s in r.get('steps', []) if s.get('items')) + ' / ' + ' '.join(r['state'] for r in d['runs'])"
}
curl -s -b "$JAR" -d "csrf=$CSRF" -d name=reader -d role=viewer -d password=reader-password-12345 -o /dev/null "$URL/accounts"
code -c "$DIR/reader" -d name=reader -d token=reader-password-12345 "$URL/login" >/dev/null
KEY=$(curl -s -b "$DIR/reader" -d "csrf=$(curl -s -b "$DIR/reader" "$URL/account" | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)" -d label=outcome -d ends=never -d where=all -d p_devices=read -d p_jobs=read "$URL/account/keys" | sed -n 's/.*<pre class="once">\(pb_[0-9a-f_]*\)<.*/\1/p' | head -1)
check "an account's key that reads devices and jobs is made" "$(echo "$KEY" | grep -c '^pb_')" 1
check "the API counts one package on the device that did not finish, in its own answer and in the list of devices" "$(api "/devices/$DEV" | js "d['unfinished']") $(api /devices | js "next(x['unfinished'] for x in d if x['id'] == '$DEV')")" "1 1"
check "it names the broken one under unfinished_packages, as apt's, at the version dpkg has" "$(api "/devices/$DEV" | js "' '.join(p['kind'] + ' ' + p['name'] + ' ' + p['installed'] for p in d['unfinished_packages'])")" "apt $BROKEN 2.0"
check "its detail has dpkg's word for its state and what to run" "$(api "/devices/$DEV" | js "str('half-configured' in d['unfinished_packages'][0]['detail']) + ' ' + str('dpkg --configure -a' in d['unfinished_packages'][0]['detail'])")" "True True"
check "the device's updates do not hold it" "$(api "/devices/$DEV" | js "sum(u['name'] == '$BROKEN' for u in d.get('updates', []))")" 0
check "the job as the API answers it: the good one installed, the broken one failed, the step failed and the run failed" "$(items 'Both of them')" "$BROKEN:failed $GOOD:installed / failed / failed"
check "and the broken one's detail there has the state dpkg has it in" "$(api "/jobs/$(api /jobs | js "next(j['id'] for j in d if j['title'] == 'Both of them')")" | js "sum('half-configured' in i.get('detail', '') for r in d['runs'] for s in r.get('steps', []) for i in s.get('items', []) if i['name'] == '$BROKEN')")" 1
# A row's reason is a summary. The step's own output has everything kept of
# what apt printed, once for the install and not once for each package.
# printed <python over the text t>: asked of the output of that job's step.
printed() {
	api "/jobs/$(api /jobs | js "next(j['id'] for j in d if j['title'] == 'Both of them')")" | js "(lambda t: $1)(chr(10).join(s.get('output', '') for r in d['runs'] for s in r.get('steps', []) if s.get('items')))"
}
check "the step's output there says once that the install failed and how it ended" "$(printed "t.count('apt: the install failed (apt-get: exit status 100). It printed, at the end:')")" 1
check "it has dpkg's own line on the broken one and the script's line, each once" "$(printed "str(t.count('dpkg: error processing package $BROKEN (--configure):')) + ' ' + str(t.count('patchbreech-test: this install script fails on purpose'))")" "1 1"
check "it ends with the line apt ended with, and has none of apt's lines of routine" "$(printed "str(t.rstrip().endswith('E: Sub-process /usr/bin/dpkg returned an error code (1)')) + ' ' + str(sum(w in t for w in ('Reading database', 'Reading package lists', 'Building dependency tree', 'autoremove')))")" "True 0"

echo "4.the broken one alone: failed, and the other left as it was"
first
check "both are back at 1.0, and listed again" "$(has $GOOD) / $(has $BROKEN) / $(scan) $(offered $GOOD) $(offered $BROKEN)" "1.0 installed / 1.0 installed / done 1 1"
job "The one that fails" $BROKEN
check "on the machine, the broken one is unpacked and not configured, and the good one untouched" "$(has $GOOD) / $(has $BROKEN)" "1.0 installed / 2.0 half-configured"
check "it is recorded as failed, with the state dpkg has it in" "$(recorded "$JOB" $BROKEN) $(row "$JOB" $BROKEN | grep -c 'dpkg has this package at 2.0 as half-configured')" "failed 1"
check "the job says nothing of the other package" "$(row "$JOB" $GOOD | wc -l)" 0
check "the step is failed, and so is the run" "$([ "$(stepfailed "$JOB")" -ge 1 ] && echo failed) $(state "$JOB")" "failed failed"
[ "$(state "$JOB")" = failed ] || why "$JOB"

echo "5. with a sound version of both, the same job installs both and is done"
first
publish 3.0
check "both are back at 1.0, and 3.0 of both is listed" "$(has $GOOD) / $(has $BROKEN) / $(scan) $(offered $GOOD) $(offered $BROKEN)" "1.0 installed / 1.0 installed / done 1 1"
job "Both, when both are sound" 'patchbreech-test-*'
check "on the machine, both are at 3.0" "$(has $GOOD) / $(has $BROKEN)" "3.0 installed / 3.0 installed"
check "both are recorded as installed" "$(recorded "$JOB" $GOOD) $(recorded "$JOB" $BROKEN)" "installed installed"
check "no step is failed, and the run is done" "$(stepfailed "$JOB") $(state "$JOB")" "0 done"
[ "$(state "$JOB")" = done ] || why "$JOB"
check "a check afterward finishes, and neither is offered" "$(scan) $(offered $GOOD) $(offered $BROKEN)" "done 0 0"
check "with both whole, the device's page names neither and says nothing of an installation that did not finish" "$(shown $GOOD) $(shown $BROKEN) $(page "/devices/$DEV" | grep -c 'did not finish')" "0 0 0"
check "the API counts no package that did not finish, and its answer about the device has no list of them" "$(api "/devices/$DEV" | js "str(d['unfinished']) + ' ' + str('unfinished_packages' in d)") $(api /devices | js "next(x['unfinished'] for x in d if x['id'] == '$DEV')")" "0 False 0"
check "the sound job as the API answers it: both installed, the step ok and the run done" "$(items 'Both, when both are sound')" "$BROKEN:installed $GOOD:installed / ok / done"

echo "6. a name that is held is installed by nothing, until it is let go"
first
check "both are back at 1.0, and 3.0 of both is offered" "$(has $GOOD) / $(has $BROKEN) / $(scan) $(offered $GOOD) $(offered $BROKEN)" "1.0 installed / 1.0 installed / done 1 1"
# Queued before the hold is made, and handed out after it: the agent is
# stopped meanwhile, as one on a machine that is off would be.
sudo kill -STOP "$(cat "$DIR/agent.pid")"
JOB=$(post /jobs -d "title=Both, one held meanwhile" -d "device=$DEV" -d mode=match --data-urlencode "match=patchbreech-test-*" -d when=now -d reboot=never)
post /settings/held --data-urlencode "pattern=$GOOD" --data-urlencode "why=the test holds it" >/dev/null
sudo kill -CONT "$(cat "$DIR/agent.pid")"
HOLD=$(page /held | sed -n 's/.*action="\/settings\/held\/\([0-9a-f]*\)\/delete".*/\1/p' | head -1)
check "the page lists the hold, and that it holds one back here" "${#HOLD} $(page /held | grep -c 'on 1 device<')" "12 1"
check "the device's page shows the update with the reason and does not offer it" "$(shown $GOOD) $(offered $GOOD) $(page "/devices/$DEV?q=patchbreech-test" | grep -c 'the test holds it')" "1 0 1"
settle "$JOB" 240 || why "$JOB" >&2
check "the job from before the hold leaves the held one and installs the other" "$(has $GOOD) / $(has $BROKEN)" "1.0 installed / 3.0 installed"
check "it says so of the held one, and is done" "$(row "$JOB" $GOOD | grep -c 'Held on the portal') $(state "$JOB")" "1 done"
job "The held one by its name" "$GOOD"
check "a job that asks for it by its name does not install it" "$(has $GOOD)" "1.0 installed"
check "a check afterward does not offer it either" "$(scan) $(offered $GOOD)" "done 0"
post "/settings/held/$HOLD/delete" >/dev/null
check "let go, it is offered at once" "$(offered $GOOD) $(page /held | grep -c 'Nothing is held')" "1 1"
job "Let go" "$GOOD"
check "and installed" "$(has $GOOD)" "3.0 installed"

echo "7. taken off the machine, nothing of the test is left"
# First that there is something to take off, so that each check after it
# could fail: the source, apt's lists of the repository, and dpkg's own
# files for the two packages.
check "before: the source, apt's lists of the repository and dpkg's files for the packages are there" "$(ls "$SOURCE" 2>/dev/null | wc -l) $([ "$(lists | wc -l)" -ge 1 ] && echo lists) $([ "$(named | wc -l)" -ge 2 ] && echo files)" "1 lists files"
sudo kill "$(cat "$DIR/agent.pid")" 2>/dev/null
takeoff
check "dpkg knows neither package any more, not even as removed" "$(has $GOOD)$(has $BROKEN)" ""
check "the files of the packages are gone" "$(ls /usr/share/patchbreech-test 2>/dev/null | wc -l)" 0
check "the source is gone, and with it the word to trust the repository" "$(ls "$SOURCE" 2>/dev/null | wc -l) $(grep -r -l "127.0.0.1:$SERVED" /etc/apt 2>/dev/null | wc -l)" "0 0"
check "apt keeps no list of the repository, and no package it fetched from it" "$(lists | wc -l) $(fetched | wc -l)" "0 0"
check "no file named after the packages is left where apt and dpkg keep things, or in /etc" "$(named | wc -l)" 0
check "dpkg has no package whose installation did not finish" "$(sudo dpkg --audit 2>&1 | wc -l)" 0
