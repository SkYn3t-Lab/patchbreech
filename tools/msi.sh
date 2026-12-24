#!/bin/sh
# Build the Windows installer of the agent: patchbreech-agent-<version>.msi.
#
#   sh tools/msi.sh <folder to put it in>
#
# PATCHBREECH_PROGRAMS names a folder of programs built already; with it
# patchbreech-windows-amd64.exe is taken from there, nothing is compiled
# and go is not needed.
#
# Needs go, and wixl from msitools (on Debian and Ubuntu: apt install wixl),
# which turns tools/windows/patchbreech.wxs and the program into the package.
# wixl is used to build and is no part of what is installed: the package
# holds the program and nothing else.
set -eu
OUT=${1:?usage: msi.sh <folder to put it in>}
HERE=$(cd "$(dirname "$0")/.." && pwd)
command -v wixl >/dev/null || { echo "CANNOT RUN: wixl is not installed (apt install wixl)"; exit 3; }
mkdir -p "$OUT"
if [ -n "${PATCHBREECH_PROGRAMS:-}" ]; then
	cp "$PATCHBREECH_PROGRAMS/patchbreech-windows-amd64.exe" "$OUT/patchbreech.exe"
else
	( cd "$HERE" && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -o "$OUT/patchbreech.exe" ./cmd/patchbreech )
fi
VERSION=$(sed -n 's/^const Version = "\(.*\)"$/\1/p' "$HERE/internal/version/version.go")
wixl -a x64 -D Version="$VERSION" -D Program="$OUT/patchbreech.exe" -o "$OUT/patchbreech-agent-$VERSION.msi" "$HERE/tools/windows/patchbreech.wxs"
rm -f "$OUT/patchbreech.exe"
echo "$OUT/patchbreech-agent-$VERSION.msi"
