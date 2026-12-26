#!/bin/sh
# Makes the release download from an exe that scripts/build.sh has built:
#
#   scripts/package.sh [FOLDER]
#
# FOLDER (build/release if not given) gets
#   keepsake-<version>-windows-amd64.zip   keepsake.exe and the documents
#   keepsake.exe                           the same exe, for testing it
#   SHA256SUMS.txt                         the fingerprints of both
#
# The zip has no folder inside: Windows' "Extract All" makes one. The
# release workflow (.github/workflows/release.yml) runs this, and it runs
# the same way on a Mac or Linux. Needs zip.
set -eu
cd "$(dirname "$0")/.."
version=$(sed -n 's/^const Version = "\(.*\)"/\1/p' internal/version/version.go)
exe=dist/keepsake-$version-windows-amd64.exe
[ -f "$exe" ] || { echo "$exe is not there: run scripts/build.sh first" >&2; exit 1; }
out=${1:-build/release}
mkdir -p "$out"
[ -z "$(ls -A "$out")" ] || { echo "$out is not empty" >&2; exit 1; }

files="keepsake.exe LICENSE README.md UNSIGNED-APP-HELP.md PRIVACY.md BRANDING.md THIRD_PARTY_NOTICES.md"
zip=keepsake-$version-windows-amd64.zip
tmp=$(mktemp -d "${TMPDIR:-/tmp}/keepsake-package.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
cp "$exe" "$tmp/keepsake.exe"
cp LICENSE README.md UNSIGNED-APP-HELP.md docs/PRIVACY.md BRANDING.md THIRD_PARTY_NOTICES.md "$tmp/"
# -X leaves out the builder's user number and other extras.
# shellcheck disable=SC2086 # $files is a list
(cd "$tmp" && zip -q -X "$zip" $files)
cp "$tmp/$zip" "$tmp/keepsake.exe" "$out/"
cd "$out"
if command -v sha256sum >/dev/null; then sum=sha256sum; else sum="shasum -a 256"; fi
$sum "$zip" keepsake.exe >SHA256SUMS.txt
echo "$out/$zip"
cat SHA256SUMS.txt
