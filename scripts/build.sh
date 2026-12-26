#!/bin/sh
# Builds the Windows release from macOS or Linux: one static, unsigned .exe.
# CGO is off because the SQLite driver is pure Go; -trimpath keeps local
# folder names out of the binary.
#
# The exe is a window program (-H=windowsgui): double-clicking it opens
# Keepsake's own window and no console. scripts/winres first writes its
# icon, manifest (sharp high-DPI scaling) and version details into a .syso
# file that the linker includes; it is generated each time so the version
# details always match, and is not kept in git.
#
# dist/ holds only the deliverable, keepsake-<version>-windows-amd64.exe.
# The icon file and its preview picture, which the exe does not need (the
# icon is inside it), go to build/ instead, which git ignores. Nothing in
# dist/ is ever deleted here: old builds are cleaned up by hand.
#
# Brand: the name, icon and pictures come from internal/brand/official/,
# which is not covered by the code licence (see BRANDING.md). To build with
# the neutral placeholder pictures instead:
#
#	KEEPSAKE_BRAND=placeholder scripts/build.sh
# A TEST-ONLY build with a build tag of its own (such as one that asks a
# rehearsal repository for updates) gets TESTONLY and the tag in its file
# name, so it can't be mistaken for a release, and is never released:
#
#	KEEPSAKE_TESTONLY=sometag scripts/build.sh
set -eu
cd "$(dirname "$0")/.."
version=$(sed -n 's/^const Version = "\(.*\)"/\1/p' internal/version/version.go)
brand=${KEEPSAKE_BRAND:-official}
case $brand in
official) tags="" ;;
placeholder) tags="placeholder" ;;
*) echo "KEEPSAKE_BRAND is official or placeholder, not $brand" >&2; exit 1 ;;
esac
kind=""
if [ -n "${KEEPSAKE_TESTONLY:-}" ]; then
	tags="$tags $KEEPSAKE_TESTONLY"
	kind="TESTONLY-$KEEPSAKE_TESTONLY-"
	echo "TEST-ONLY build ($KEEPSAKE_TESTONLY): never release it"
fi
echo "brand: $brand"
mkdir -p dist build
go run ./scripts/winres -brand "internal/brand/$brand" -version "$version" -o cmd/keepsake/rsrc_windows_amd64.syso \
	-ico "build/keepsake-$version-icon.ico" -preview "build/keepsake-$version-icon-preview.png"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -tags "$tags" -trimpath -ldflags "-s -w -H=windowsgui" \
	-o "dist/keepsake-$version-${kind}windows-amd64.exe" ./cmd/keepsake
echo "dist/keepsake-$version-${kind}windows-amd64.exe"
echo "icon preview: build/keepsake-$version-icon-preview.png"
