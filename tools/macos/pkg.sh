#!/bin/sh
# Build patchbreech-personal-<version>.pkg, the installer of patchbreech
# Personal for a Mac, for both kinds of processor. Run it ON a Mac.
#
#   sh tools/macos/pkg.sh <folder to put it in> [version]
#
# The version is the program's own unless another is given. PATCHBREECH_PROGRAMS
# names a folder of programs built already, patchbreech-darwin-amd64 and
# patchbreech-darwin-arm64; with it nothing is compiled and go is not needed.
#
# lipo joins the two programs into one that runs on either (Apple, "Building a
# universal macOS binary"); pkgbuild and productbuild come with macOS. The
# package is not signed: docs/INSTALL.md says what a person then sees.
set -eu
OUT=${1:?usage: pkg.sh <folder to put it in> [version]}
HERE=$(cd "$(dirname "$0")/../.." && pwd)
for tool in lipo pkgbuild productbuild; do
	command -v $tool >/dev/null || { echo "CANNOT RUN: $tool is not here; this is run on a Mac"; exit 3; }
done
VERSION=${2:-$(sed -n 's/^const Version = "\(.*\)"$/\1/p' "$HERE/internal/version/version.go")}
mkdir -p "$OUT"
OUT=$(cd "$OUT" && pwd)
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT
mkdir -p "$WORK/root/usr/local/bin" "$WORK/scripts"
for arch in amd64 arm64; do
	if [ -n "${PATCHBREECH_PROGRAMS:-}" ]; then
		cp "$PATCHBREECH_PROGRAMS/patchbreech-darwin-$arch" "$WORK/$arch"
	else
		(cd "$HERE" && CGO_ENABLED=0 GOOS=darwin GOARCH=$arch go build -trimpath -buildvcs=false -ldflags="-s -w" -o "$WORK/$arch" ./cmd/patchbreech)
	fi
done
lipo -create -output "$WORK/root/usr/local/bin/patchbreech" "$WORK/amd64" "$WORK/arm64"
chmod 755 "$WORK/root/usr/local/bin/patchbreech"

# The page is for the person at the screen, who owns /dev/console; over a
# terminal with nobody there it is for whoever used sudo.
cat >"$WORK/scripts/postinstall" <<'EOS'
#!/bin/sh
who=$(stat -f %Su /dev/console)
[ "$who" != root ] || who=${SUDO_USER:-}
if [ -z "$who" ] || [ "$who" = root ]; then
	echo "patchbreech: nobody is signed in at the screen. Sign in and install again, or run: sudo patchbreech install home --user <your account>"
	exit 1
fi
exec /usr/local/bin/patchbreech install home --user "$who"
EOS
chmod 755 "$WORK/scripts/postinstall"

pkgbuild --root "$WORK/root" --identifier com.patchbreech.personal --version "$VERSION" \
	--scripts "$WORK/scripts" --install-location / "$WORK/patchbreech.pkg"
productbuild --package "$WORK/patchbreech.pkg" "$OUT/patchbreech-personal-$VERSION.pkg"
echo "$OUT/patchbreech-personal-$VERSION.pkg"
