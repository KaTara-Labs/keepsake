#!/bin/sh
# Builds Keepsake.app, for Macs with Apple's own chip (Apple Silicon). It
# needs a Mac with Apple's command line tools (xcode-select --install):
# Keepsake's window is made with macOS's own AppKit and WebKit, which only
# Apple's compiler can build against. Nothing is downloaded.
#
# The app is NOT signed by an Apple developer. It gets an "ad-hoc"
# signature, which names nobody and only seals the files: without a seal
# that fits, macOS calls a downloaded app damaged and won't open it at all;
# with it, the user can choose Open Anyway (UNSIGNED-APP-HELP.md).
#
# dist/keepsake-<version>-macos-arm64/ gets Keepsake.app. It is made and
# signed in a temporary folder first, because a synced folder may add notes
# to files that spoil a seal. scripts/package-mac.sh makes the download.
#
# The name, icon and details come from the brand folder, as for Windows:
#
#	KEEPSAKE_BRAND=placeholder scripts/build-mac.sh
set -eu
cd "$(dirname "$0")/.."
[ "$(uname -s)" = Darwin ] || { echo "The Mac app can only be built on a Mac" >&2; exit 1; }
version=$(sed -n 's/^const Version = "\(.*\)"/\1/p' internal/version/version.go)
brand=${KEEPSAKE_BRAND:-official}
case $brand in
official) tags="" ;;
placeholder) tags="placeholder" ;;
*) echo "KEEPSAKE_BRAND is official or placeholder, not $brand" >&2; exit 1 ;;
esac
echo "brand: $brand"

# The oldest macOS it opens on, the same as in Info.plist (scripts/winres).
MACOSX_DEPLOYMENT_TARGET=13.0
export MACOSX_DEPLOYMENT_TARGET

tmp=$(mktemp -d "${TMPDIR:-/tmp}/keepsake-mac.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
app=$tmp/Keepsake.app
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"

go run ./scripts/winres -brand "internal/brand/$brand" -version "$version" -mac "$tmp"
iconutil -c icns -o "$app/Contents/Resources/Keepsake.icns" "$tmp/Keepsake.iconset"
mv "$tmp/Info.plist" "$app/Contents/Info.plist"
plutil -lint -s "$app/Contents/Info.plist"
printf 'APPL????' >"$app/Contents/PkgInfo"
GOOS=darwin GOARCH=arm64 CGO_ENABLED=1 go build -tags "$tags" -trimpath -ldflags "-s -w" \
	-o "$app/Contents/MacOS/Keepsake" ./cmd/keepsake
# The documents that come in the Windows zip.
cp LICENSE README.md UNSIGNED-APP-HELP.md docs/PRIVACY.md BRANDING.md THIRD_PARTY_NOTICES.md "$app/Contents/Resources/"
chmod -R u=rwX,go=rX "$app"
xattr -cr "$app"
codesign --force --sign - --timestamp=none "$app"
codesign --verify --strict --deep "$app"

out=dist/keepsake-$version-macos-arm64
mkdir -p "$out"
rm -rf "$out/Keepsake.app"
ditto "$app" "$out/Keepsake.app"
echo "$out/Keepsake.app"
