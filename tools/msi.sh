#!/bin/sh
# Build the two Windows installers: patchbreech-personal-<version>.msi, for your
# home computers, without a server, and patchbreech-agent-<version>.msi, for a
# computer that a portal manages.
#
#   sh tools/msi.sh <folder to put it in>
#
# PATCHBREECH_PROGRAMS names a folder of programs built already; with it
# patchbreech-windows-amd64.exe is taken from there, nothing is compiled
# and go is not needed.
#
# Needs go, and wixl from msitools (on Debian and Ubuntu: apt install wixl),
# which turns a description in tools/windows and the program into a package.
# wixl is used to build and is no part of what is installed: each package
# holds the program and nothing else.
set -eu
OUT=${1:?usage: msi.sh <folder to put it in>}
HERE=$(cd "$(dirname "$0")/.." && pwd)
command -v wixl >/dev/null || { echo "CANNOT RUN: wixl is not installed (apt install wixl)"; exit 3; }
command -v msiinfo >/dev/null || { echo "CANNOT RUN: msiinfo is not installed (apt install msitools)"; exit 3; }
mkdir -p "$OUT"
# ordered <package>: wixl can place a step of ours before Windows Installer is
# ready for it, and such a package installs and cannot be removed.
ordered() {
	first=$(msiinfo export "$1" InstallExecuteSequence | tr -d '\r' | tail -n +4 | sort -t"$(printf '\t')" -k3 -n | cut -f1 | head -1)
	[ "$first" = FindRelatedProducts ] && return
	echo "$1 begins with the step $first, which has to come later: Windows could not remove it. It was taken away."
	rm -f "$1"
	exit 1
}
if [ -n "${PATCHBREECH_PROGRAMS:-}" ]; then
	cp "$PATCHBREECH_PROGRAMS/patchbreech-windows-amd64.exe" "$OUT/patchbreech.exe"
else
	( cd "$HERE" && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -o "$OUT/patchbreech.exe" ./cmd/patchbreech )
fi
VERSION=$(sed -n 's/^const Version = "\(.*\)"$/\1/p' "$HERE/internal/version/version.go")
for one in personal:personal agent:patchbreech; do
	wixl -a x64 -D Version="$VERSION" -D Program="$OUT/patchbreech.exe" -o "$OUT/patchbreech-${one%:*}-$VERSION.msi" "$HERE/tools/windows/${one#*:}.wxs"
	ordered "$OUT/patchbreech-${one%:*}-$VERSION.msi"
	echo "$OUT/patchbreech-${one%:*}-$VERSION.msi"
done
rm -f "$OUT/patchbreech.exe"
