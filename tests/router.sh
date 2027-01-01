# Starts a router of the tests' own: OpenWrt's image for x86, run by QEMU, with
# an address that is nobody's. Read into a test with ".", which has set DIR (a
# folder of its own), FROM (the release), FAR (the port of this machine its SSH
# is reached on) and VM (what is to be stopped at the end), and has the
# functions finish, check, cannot, router and runs.
#
# ADDED is the package somebody has added to it, one whose program has its
# name. OpenWrt's server keeps its word that an image is built for longer than
# it keeps the image, and then answers 404: OPENWRT_TEST_PACKAGE=jq asks for
# one it has not built.
#
# Its two network cards end in QEMU: its own network, on which it answers DHCP,
# is nowhere else, and it reaches the internet as any program here does. No
# machine on this machine's network can see it.

ADDED=${OPENWRT_TEST_PACKAGE:-file}
IMG=openwrt-$FROM-x86-64-generic-ext4-combined.img
AT=https://downloads.openwrt.org/releases/$FROM/targets/x86/64
curl -fsS --max-time 300 -o "$DIR/$IMG.gz" "$AT/$IMG.gz" || cannot "the image of OpenWrt $FROM could not be fetched"
want=$(curl -fsS --max-time 60 "$AT/sha256sums" | sed -n "s/^\([0-9a-f]*\) \*$IMG.gz$/\1/p")
[ -n "$want" ] && [ "$(sha256sum "$DIR/$IMG.gz" | cut -d' ' -f1)" = "$want" ] || cannot "the image does not have the sum OpenWrt published"
# gzip says that something follows the image, which is OpenWrt's signature.
gunzip -qk "$DIR/$IMG.gz" 2>/dev/null
[ -s "$DIR/$IMG" ] || cannot "the image could not be unpacked"
ssh-keygen -q -t ed25519 -N '' -f "$DIR/key"

qemu-system-x86_64 -m 512 -smp 2 -display none -monitor none \
	-serial "unix:$DIR/serial,server=on,wait=off" \
	-drive "file=$DIR/$IMG,format=raw,if=virtio" \
	-netdev "user,id=lan,net=192.0.2.0/24,restrict=on,hostfwd=tcp:127.0.0.1:$FAR-192.0.2.1:22" -device virtio-net-pci,netdev=lan \
	-netdev user,id=wan -device virtio-net-pci,netdev=wan >"$DIR/qemu.log" 2>&1 &
VM=$!
trap finish EXIT
: >"$DIR/console"
# The console of a fresh OpenWrt is open to whoever is in front of it: the
# key goes in there, as a person with a cable would do it.
cat >"$DIR/console.py" <<'EOF'
import socket, sys, time
at, key, log = sys.argv[1:]
s = socket.socket(socket.AF_UNIX)
for _ in range(100):
    try:
        s.connect(at)
        break
    except OSError:  # QEMU has not made it yet
        time.sleep(0.2)
s.settimeout(1)
seen, sent, began = b"", False, time.time()
with open(log, "ab", 0) as out:
    while True:
        try:
            got = s.recv(4096)
            if not got:
                break
            out.write(got)
            seen = (seen + got)[-4000:]
        except socket.timeout:
            if not sent:
                s.sendall(b"\n")
        if not sent and b"root@" in seen and b"# " in seen and time.time() - began > 5:
            sent = True
            s.sendall(b"echo '" + open(key, "rb").read().strip() + b"' >/etc/dropbear/authorized_keys; chmod 600 /etc/dropbear/authorized_keys\n")
            time.sleep(1)
            # The console answers before the router has its settings, much before on a
            # slow machine, so its network service is waited for.
            # An address of its own, so that what survives the upgrade is not
            # what every new router starts with.
            s.sendall(b"until ubus -t 5 wait_for network.interface.lan 2>/dev/null; do sleep 1; done; uci -q delete network.lan.ipaddr; uci set network.lan.ipaddr=192.0.2.1; uci set network.lan.netmask=255.255.255.0; uci commit network; /etc/init.d/network restart\n")
EOF
python3 -I "$DIR/console.py" "$DIR/serial" "$DIR/key.pub" "$DIR/console" &
CONSOLE=$!
VM="$VM $CONSOLE"
n=0
until [ "$(runs)" = "$FROM" ] || [ $n -ge 60 ]; do sleep 5; n=$((n + 1)); done
check "the router runs $FROM" "$(runs)" "$FROM"
[ $fails = 0 ] || exit 1
n=0
until router ping -c1 -W3 downloads.openwrt.org >/dev/null || router uclient-fetch -q -T 10 -O /dev/null https://downloads.openwrt.org/.versions.json || [ $n -ge 20 ]; do sleep 5; n=$((n + 1)); done
router "uci set system.@system[0].hostname=pretend-router; uci commit system; echo pretend-router >/proc/sys/kernel/hostname"
# OpenWrt's server is slow on some days, and one list that is missing fails it all.
n=0
until router "if command -v apk >/dev/null; then apk update && apk add $ADDED; else opkg update && opkg install $ADDED; fi >/tmp/added.log 2>&1" || [ $n -ge 5 ]; do sleep 10; n=$((n + 1)); done
[ $n -lt 5 ] || router tail -5 /tmp/added.log
check "somebody's package is on it" "$(router "command -v $ADDED >/dev/null && echo yes")" yes
