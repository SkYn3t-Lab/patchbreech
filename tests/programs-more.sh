#!/bin/sh
# End-to-end test of more kinds a real agent looks after, in a throwaway
# container: an AppImage that carries update information (neovim), an
# extension of VSCodium (from Open VSX), a Nix profile, and the lockfile of a
# project, which is only reported. What is fetched comes from its maker and is
# held to the checksum the maker publishes; an old version is put there,
# patchbreech finds it, a job updates it, and the tool says what is there
# afterward. The container is thrown away at the end.
#
#   sh tests/programs-more.sh /path/to/patchbreech
#
set -u
PB=$(readlink -f "${1:?usage: programs-more.sh /path/to/patchbreech}")
. "$(dirname "$0")/database.sh"
pb_database

PORT=${PORTAL_TEST_PORT:-18491}
URL=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
JAR=$DIR/cookies
fails=0

# What is fetched, and the checksum its maker publishes for it.
NVIM_OLD=v0.12.7
NVIM_OLD_SUM=597eb0fe95d4d82a7f6042c4acb587453cd9368535f913a18a8b1f0a81c7b7f1
CODIUM=1.143.17232
CODIUM_SUM=ca1895aa040bd91a09c709d79eac7862d8c1aa0237fdc25b503deeb8bcd87efd
EXTENSION=EditorConfig.EditorConfig
EXTENSION_OLD=0.17.4
NIX=2.36.1
NIX_SUM=f2e2db957cdd61d1553e1080e984044413cf46c714ce06ba2e2cc9b84297e678
# nixos-24.11, whose hello is 2.12.1.
NIXPKGS_OLD=50ab793786d9de88ee30ec4e4c24fb4236fc2674

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
finish() {
	docker rm -f pbtest-programs >/dev/null 2>&1
	kill "$PID" 2>/dev/null
	pb_databases_drop
	rm -rf "$DIR"
}
page() { curl -s --max-time 15 -b "$JAR" "$URL$1"; }
post() {
	path=$1
	shift
	set -- -d "csrf=$CSRF" "$@"
	curl -s --max-time 15 -b "$JAR" -o /dev/null -D - "$@" "$URL$path" | tr -d '\r' | sed -n 's/^Location: //p'
}
await() {
	n=0
	while [ $n -lt 450 ]; do
		said=$(page "$1")
		if echo "$said" | grep -q "<span class=\"label [a-z]*\">$2</span>"; then return 0; fi
		# A run that failed does not come back.
		if echo "$said" | grep -q '<span class="label [a-z]*">failed</span>'; then return 1; fi
		sleep 2
		n=$((n + 1))
	done
	return 1
}
listed() { page "/devices/$1?q=$(echo "$2" | cut -d' ' -f1)" | grep -c "<strong>$2</strong>" | sed 's/^[1-9][0-9]*$/yes/'; }
update() {
	job=$(post /jobs -d "title=$2" -d "device=$1" -d mode=match --data-urlencode "match=$2" -d when=now -d reboot=never)
	await "$job" done
	ended=$?
	check "the job for $2 finished" "$ended" 0
	# What the run said, when it did not finish well.
	[ "$ended" = 0 ] || page "$job" | sed 's/<[^>]*>/ /g' | tr -s ' \t' ' ' | grep -A4 -m3 -F "$2" | cut -c1-400
}

docker image inspect ubuntu:noble >/dev/null 2>&1 || docker pull -q ubuntu:noble >/dev/null || { echo "CANNOT RUN: the image ubuntu:noble is not available"; exit 3; }
"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" >"$DIR/portal.log" 2>&1 &
PID=$!
trap finish EXIT
for _ in 1 2 3 4 5 6 7 8 9 10; do
	[ "$(curl -s -o /dev/null -w '%{http_code}' $URL/login)" = 200 ] && break
	sleep 0.3
done
curl -s -o /dev/null -c "$JAR" --data-urlencode "token@$DIR/data/admin-token" $URL/login
CSRF=$(page /add | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1)
TOKEN=$(curl -s -b "$JAR" -d "csrf=$CSRF" -d many=1 -d label=test -d uses=5 -d days=1 $URL/add | sed -n 's/.*data-token="\([0-9a-f]*\)".*/\1/p' | head -1)

echo "1. a machine with an old AppImage, an old extension, an old Nix profile and a project"
docker run -d --name pbtest-programs --hostname pbtest-programs --network host -v "$PB":/patchbreech:ro ubuntu:noble sleep 7200 >/dev/null
inside() { docker exec pbtest-programs sh -c "$1"; }
alice() { docker exec -u alice -e HOME=/home/alice -e USER=alice pbtest-programs sh -c "$1"; }
inside 'apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -qq -y ca-certificates curl xz-utils libnss3 libgbm1 libasound2t64 libgtk-3-0t64 libxkbfile1 libsecret-1-0 >/dev/null && useradd -m alice' ||
	{ echo "CANNOT RUN: curl and VSCodium's libraries could not be installed from the Ubuntu archive"; exit 3; }
alice "mkdir -p /home/alice/Applications && curl -fsSL --max-time 300 -o /home/alice/Applications/nvim.appimage https://github.com/neovim/neovim/releases/download/$NVIM_OLD/nvim-linux-x86_64.appimage &&
	echo '$NVIM_OLD_SUM  /home/alice/Applications/nvim.appimage' | sha256sum -c - >/dev/null && chmod +x /home/alice/Applications/nvim.appimage" ||
	{ echo "CANNOT RUN: neovim $NVIM_OLD could not be fetched, or its checksum did not match"; exit 3; }
inside "curl -fsSL --max-time 600 -o /tmp/codium.tgz https://github.com/VSCodium/vscodium/releases/download/$CODIUM/VSCodium-linux-x64-$CODIUM.tar.gz &&
	echo '$CODIUM_SUM  /tmp/codium.tgz' | sha256sum -c - >/dev/null && mkdir -p /opt/vscodium && tar -xzf /tmp/codium.tgz -C /opt/vscodium && rm /tmp/codium.tgz &&
	ln -s /opt/vscodium/bin/codium /usr/local/bin/codium" ||
	{ echo "CANNOT RUN: VSCodium $CODIUM could not be fetched, or its checksum did not match"; exit 3; }
alice "codium --install-extension $EXTENSION@$EXTENSION_OLD >/dev/null 2>&1; codium --list-extensions --show-versions" | grep -qi "^$EXTENSION@$EXTENSION_OLD$" ||
	{ echo "CANNOT RUN: $EXTENSION $EXTENSION_OLD could not be installed from Open VSX"; exit 3; }
# The name as VSCodium itself lists it, which is how patchbreech names it.
EXTENSION=$(alice "codium --list-extensions" | grep -i "^$EXTENSION$" | head -1)
inside "mkdir -m 0755 /nix && chown alice /nix" &&
	alice "curl -fsSL --max-time 300 -o /tmp/nix.txz https://releases.nixos.org/nix/nix-$NIX/nix-$NIX-x86_64-linux.tar.xz &&
	echo '$NIX_SUM  /tmp/nix.txz' | sha256sum -c - >/dev/null && cd /tmp && tar -xJf nix.txz && sh nix-$NIX-x86_64-linux/install --no-daemon --no-channel-add >/dev/null 2>&1 && rm -rf /tmp/nix*" ||
	{ echo "CANNOT RUN: Nix $NIX could not be fetched or installed, or its checksum did not match"; exit 3; }
NIXCMD="~/.nix-profile/bin/nix --extra-experimental-features 'nix-command flakes'"
# The user's registry points nixpkgs at an older revision while hello is put
# in, and is cleared again: the profile then records nixpkgs, whose newest
# revision has another hello.
alice "$NIXCMD registry add nixpkgs github:NixOS/nixpkgs/$NIXPKGS_OLD && $NIXCMD profile install nixpkgs#hello >/dev/null 2>&1 && $NIXCMD registry remove nixpkgs" &&
	alice '~/.nix-profile/bin/hello --version' | grep -q '2.12.1' ||
	{ echo "CANNOT RUN: hello could not be put into a Nix profile from nixpkgs $NIXPKGS_OLD"; exit 3; }
inside 'mkdir -p /srv/project && echo "requests==2.19.0" >/srv/project/requirements.txt'

echo "2. the machine joins, and what is behind is listed"
inside "echo $TOKEN >/enroll-token"
docker exec -d pbtest-programs /patchbreech agent --portal $URL --enroll-file /enroll-token --state /agent.json --poll 2 --allow-software --lockfiles /srv/project
n=0
DEV=""
while [ -z "$DEV" ] && [ $n -lt 60 ]; do
	DEV=$(page / | sed -n 's/.*href="\/devices\/\([0-9a-f]*\)">pbtest-programs<.*/\1/p' | head -1)
	sleep 2
	n=$((n + 1))
done
check "the machine is listed" "${#DEV}" 12
JOB=$(post /devices/$DEV/act -d do=check)
await "$JOB" done
check "the device was asked what is behind" "$?" 0
n=0
while [ $n -lt 120 ] && [ "$(listed "$DEV" 'hello (alice)')" != yes ]; do sleep 2; n=$((n + 1)); done
for item in '/home/alice/Applications/nvim.appimage' "$EXTENSION (alice, VSCodium)" 'hello (alice)'; do
	check "$item is listed" "$(listed "$DEV" "$item")" yes
done
check "the project's vulnerable library is reported" "$(page "/devices/$DEV?q=requests" | grep -c 'requests 2.19.0 (/srv/project/requirements.txt)' | sed 's/^[1-9][0-9]*$/yes/')" yes

echo "3. a job updates each"
for item in '/home/alice/Applications/nvim.appimage' "$EXTENSION (alice, VSCodium)" 'hello (alice)'; do
	update "$DEV" "$item"
done
check "the AppImage is the newest neovim" "$(alice '/home/alice/Applications/nvim.appimage --appimage-extract-and-run --version 2>/dev/null | head -1' | grep -c "NVIM $NVIM_OLD")" 0
check "the old AppImage is kept beside it" "$(alice 'test -s /home/alice/Applications/nvim.appimage.previous && echo yes')" yes
check "the extension is newer" "$(alice 'codium --list-extensions --show-versions' | grep -ci "^$EXTENSION@$EXTENSION_OLD$")" 0
check "hello is newer" "$(alice '~/.nix-profile/bin/hello --version' | grep -c '2.12.1')" 0
check "nothing of alice's belongs to root" "$(inside 'find /home/alice -user root | wc -l')" 0

echo
[ $fails -eq 0 ] && echo "all passed" || { echo "$fails failed"; exit 1; }
