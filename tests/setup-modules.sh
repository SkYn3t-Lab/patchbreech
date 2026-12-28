#!/bin/sh
# End-to-end test of the modules that apply the setup from a file: the one
# for Ansible (tools/ansible) and the one for Terraform and OpenTofu
# (tools/terraform).
#
#   sh tests/setup-modules.sh /path/to/patchbreech
#
# Starts a portal on a loopback port with a throwaway data directory and has
# the real tools apply a document to it: what they say they would do, what
# the portal then holds, that a second run changes nothing, what is said of a
# document that is wrong, and that the API key is in nothing they print or
# keep. Needs ansible-playbook, and tofu or terraform. Installs nothing.
set -u
PB=${1:?usage: setup-modules.sh /path/to/patchbreech}
HERE=$(cd "$(dirname "$0")/.." && pwd)
. "$HERE/tests/database.sh"
command -v ansible-playbook >/dev/null 2>&1 || { echo "CANNOT RUN: needs ansible-playbook"; exit 3; }
TF=$(command -v tofu || command -v terraform) || { echo "CANNOT RUN: needs tofu or terraform"; exit 3; }
command -v python3 >/dev/null 2>&1 || { echo "CANNOT RUN: needs python3"; exit 3; }
pb_database
PORT=${SETUP_TEST_PORT:-18561}
URL=http://127.0.0.1:$PORT
DIR=$(mktemp -d)
fails=0

check() { # description, actual, expected
	if [ "$2" = "$3" ]; then echo "  ok    $1"; else echo "  FAIL  $1: got '$2', want '$3'"; fails=$((fails + 1)); fi
}
code() { curl -s -o /dev/null -w '%{http_code}' --max-time 10 "$@"; }
finish() {
	kill "$PID" 2>/dev/null
	pb_databases_drop
	rm -rf "$DIR"
}
# js reads JSON from standard input and prints what an expression makes of it.
js() { python3 -I -c 'import json, sys; d = json.load(sys.stdin); print(eval(sys.argv[1]))' "$1"; }

"$PB" portal --listen 127.0.0.1:$PORT --data "$DIR/data" >"$DIR/portal.out" 2>&1 &
PID=$!
trap finish EXIT
for _ in 1 2 3 4 5 6 7 8 9 10; do
	[ "$(code $URL/login)" = 200 ] && break
	sleep 0.3
done
code -c "$DIR/token" -d with=token --data-urlencode "token@$DIR/data/admin-token" $URL/login >/dev/null
csrf() { curl -s -b "$DIR/$1" "$URL$2" | sed -n 's/.*name="csrf" value="\([0-9a-f]*\)".*/\1/p' | head -1; }
curl -s -o /dev/null -b "$DIR/token" -d "csrf=$(csrf token /accounts)" -d name=ada -d role=admin -d password=ada-password-12345 $URL/accounts
code -c "$DIR/ada" -d name=ada -d token=ada-password-12345 $URL/login >/dev/null
(
	umask 077
	curl -s -b "$DIR/ada" -d "csrf=$(csrf ada /account)" --data-urlencode "label=the setup, from a repository" -d ends=never -d where=all \
		-d p_settings=write -d p_accounts=write -d p_tags=write -d p_scripts=write -d p_script-editing=write -d p_devices=read -d p_inventory=read \
		-d p_jobs=write -d p_install=write -d p_restart=write $URL/account/keys | sed -n 's/.*<pre class="once">\(pb_[0-9a-f_]*\)<.*/\1/p' | head -1 >"$DIR/key"
)
check "the key was made" "$(grep -c '^pb_' "$DIR/key")" 1
holds() { "$PB" api export-setup --portal $URL --api-key-file "$DIR/key" | js "$1"; }
POLICY='[(j["schedule"], j["tags"]) for j in d["jobs"] if j["title"] == "Security fixes, weekly"]'

write() { # file, schedule
	cat >"$1" <<EOF
{
 "tags": [{"name": "setup:web"}],
 "jobs": [{"title": "Security fixes, weekly", "policy": true, "schedule": "$2", "tags": ["setup:web"], "updates": "security", "restart": "if-required"}]
}
EOF
}
write "$DIR/fleet.json" "0 3 * * 1"

echo "1. Ansible"
export ANSIBLE_NOCOLOR=1 ANSIBLE_LOCALHOST_WARNING=False ANSIBLE_INVENTORY_UNPARSED_WARNING=False ANSIBLE_LOCAL_TEMP="$DIR/ansible" ANSIBLE_REMOTE_TEMP="$DIR/ansible"
play() { # file for the output, then options
	out=$1
	shift
	ansible-playbook "$HERE/tools/ansible/example.yml" -e "portal=$URL" -e "api_key_file=$DIR/key" -e "setup_file=$DIR/fleet.json" "$@" >"$out" 2>&1
}
recap() { sed -n 's/^localhost .*ok=\([0-9]*\) .*changed=\([0-9]*\) .*failed=\([0-9]*\) .*/\1 \2 \3/p' "$1"; }
play "$DIR/check.out" --check --diff
check "a check run says what would change" "$? $(recap "$DIR/check.out") $(grep -c '^add tags: setup:web\|^add jobs: Security fixes, weekly' "$DIR/check.out")" "0 1 1 0 2"
check "and changes nothing" "$(holds "$POLICY")" "[]"
play "$DIR/apply.out" -vvv
check "a run applies it" "$? $(recap "$DIR/apply.out")" "0 1 1 0"
check "the portal has the policy" "$(holds "$POLICY")" "[('0 3 * * 1', ['setup:web'])]"
play "$DIR/again.out"
check "a second run changes nothing" "$? $(recap "$DIR/again.out")" "0 1 0 0"
write "$DIR/fleet.json" "0 4 * * 1"
play "$DIR/moved.out" --diff
check "a changed schedule is the one change" "$? $(recap "$DIR/moved.out") $(grep -c '^change jobs: Security fixes, weekly (schedule)' "$DIR/moved.out") $(holds "$POLICY")" "0 1 1 0 1 [('0 4 * * 1', ['setup:web'])]"
echo '{"tags": []}' >"$DIR/fleet.json"
play "$DIR/kept.out"
check "what the file no longer names stays" "$? $(recap "$DIR/kept.out") $(holds 'sum(t["name"] == "setup:web" for t in d["tags"])')" "0 1 0 0 1"
echo '{"held": [{"pattern": "x", "tag": "no-such"}]}' >"$DIR/fleet.json"
play "$DIR/wrong.out"
check "a wrong document fails in the portal's words" "$(($? != 0)) $(recap "$DIR/wrong.out") $(grep -q 'the portal refused the setup.*no-such' "$DIR/wrong.out" && echo said)" "1 0 0 1 said"
echo 'pb_not_a_key' >"$DIR/other"
play "$DIR/refused.out" -e "api_key_file=$DIR/other"
check "so does a key that is none" "$(($? != 0)) $(grep -q 'the portal refused the setup' "$DIR/refused.out" && echo said)" "1 said"
check "the key is in nothing it printed" "$(cat "$DIR"/*.out | grep -cF "$(cat "$DIR/key")")" 0

echo "2. $(basename "$TF")"
mkdir "$DIR/tf"
write "$DIR/tf/fleet.json" "0 5 * * 1"
cat >"$DIR/tf/main.tf" <<EOF
module "patchbreech" {
  source       = "$HERE/tools/terraform"
  portal       = "$URL"
  api_key_file = "$DIR/key"
  setup_file   = "\${path.module}/fleet.json"
  program      = "$PB"
}
EOF
export CHECKPOINT_DISABLE=1 TF_IN_AUTOMATION=1
tf() { out=$1; shift; "$TF" -chdir="$DIR/tf" "$@" -no-color >"$out" 2>&1; }
tf "$DIR/init.out" init -input=false
check "the module is taken in" "$?" 0
tf "$DIR/plan.out" plan -input=false -detailed-exitcode
check "a plan says there is something to do, and does nothing" "$? $(holds "$POLICY")" "2 [('0 4 * * 1', ['setup:web'])]"
tf "$DIR/applied.out" apply -input=false -auto-approve
check "it is applied" "$? $(holds "$POLICY")" "0 [('0 5 * * 1', ['setup:web'])]"
tf "$DIR/same.out" plan -input=false -detailed-exitcode
check "a second plan has nothing to do" "$?" 0
write "$DIR/tf/fleet.json" "0 6 * * 1"
tf "$DIR/applied2.out" apply -input=false -auto-approve
check "a changed file is applied" "$? $(holds "$POLICY")" "0 [('0 6 * * 1', ['setup:web'])]"
echo '{"held": [{"pattern": "x", "tag": "no-such"}]}' >"$DIR/tf/fleet.json"
tf "$DIR/failed.out" apply -input=false -auto-approve
check "a wrong document fails, and says why" "$(($? != 0)) $(grep -c 'no-such' "$DIR/failed.out" | sed 's/^[1-9].*/said/')" "1 said"
write "$DIR/tf/fleet.json" "0 7 * * 1"
tf "$DIR/applied3.out" apply -input=false -auto-approve
check "and the next right one is applied" "$? $(holds "$POLICY")" "0 [('0 7 * * 1', ['setup:web'])]"
check "the key is in nothing it printed or kept" "$(cat "$DIR"/*.out "$DIR"/tf/*.tfstate* | grep -cF "$(cat "$DIR/key")")" 0

if [ "$fails" -gt 0 ]; then
	echo "$fails failed"
	exit 1
fi
echo "all passed"
