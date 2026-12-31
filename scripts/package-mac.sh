#!/bin/sh
# Makes the Mac download from the app scripts/build-mac.sh has built:
#
#   scripts/package-mac.sh [FOLDER]
#
# FOLDER (build/release-mac if not given) gets
#   keepsake-<version>-macos-arm64.zip   Keepsake.app and nothing beside it
#   SHA256SUMS-macos.txt                 its fingerprint
#
# The fingerprint has a file of its own, so the Windows one (SHA256SUMS.txt)
# and the steps that explain it stay as they are. The app's documents are
# inside it, so opening the zip gives one thing to drag to Applications.
set -eu
cd "$(dirname "$0")/.."
version=$(sed -n 's/^const Version = "\(.*\)"/\1/p' internal/version/version.go)
app=dist/keepsake-$version-macos-arm64/Keepsake.app
[ -d "$app" ] || { echo "$app is not there: run scripts/build-mac.sh first" >&2; exit 1; }
out=${1:-build/release-mac}
mkdir -p "$out"
[ -z "$(ls -A "$out")" ] || { echo "$out is not empty" >&2; exit 1; }

zip=keepsake-$version-macos-arm64.zip
tmp=$(mktemp -d "${TMPDIR:-/tmp}/keepsake-package.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
ditto --norsrc --noextattr --noqtn "$app" "$tmp/Keepsake.app"
built=$(plutil -extract CFBundleShortVersionString raw "$tmp/Keepsake.app/Contents/Info.plist")
[ "$built" = "$version" ] || { echo "the app says it is $built, not $version: build it again" >&2; exit 1; }
# -X leaves out the builder's user number and other extras.
(cd "$tmp" && zip -q -r -X "$zip" Keepsake.app)
# What comes out of the zip must still have its seal, or macOS would call
# it damaged.
mkdir "$tmp/check"
ditto -x -k "$tmp/$zip" "$tmp/check"
codesign --verify --strict --deep "$tmp/check/Keepsake.app"
cp "$tmp/$zip" "$out/"
cd "$out"
shasum -a 256 "$zip" >SHA256SUMS-macos.txt
echo "$out/$zip"
cat SHA256SUMS-macos.txt
