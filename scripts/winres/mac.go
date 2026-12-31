package main

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"

	"keepsake/internal/brand"
)

// The Mac app's pieces (v1.1.0), from the same brand folder as the Windows
// ones: scripts/build-mac.sh runs this with -mac, turns the icon set into
// one icon file with the Mac's own iconutil, and puts both in Keepsake.app.

// macOldest is the oldest macOS Keepsake opens on: what the Go version in
// go.mod needs. scripts/build-mac.sh builds for the same one.
const macOldest = "13.0"

// A Mac's icon tile is 824 of 1024 across, in the middle, with room round
// it for the shadow the Dock draws. The art's tile is 960 of 1024 (its
// margin is 8/256), so the whole picture is drawn a little smaller.
const (
	macTile = 824.0 / 1024
	artTile = 240.0 / 256
)

// twice is how iconutil marks a picture for a sharp screen.
const twice = "@2x"

// macIcon makes the icon at one size.
func macIcon(large, small pixels, size int) pixels {
	inner := int(float64(size)*macTile/artTile + 0.5)
	if (size-inner)%2 != 0 {
		inner++ // the same room on both sides
	}
	art := render(large, small, inner, sharpenAmount)
	out := pixels{size, size, make([]float64, 4*size*size)}
	edge := (size - inner) / 2
	for y := range inner {
		copy(out.p[4*((y+edge)*size+edge):], art.p[4*y*inner:4*(y+1)*inner])
	}
	return out
}

// macFiles writes Keepsake.iconset and Info.plist into the folder out.
func macFiles(dir, ver, out string) error {
	b, err := os.ReadFile(filepath.Join(dir, brand.FileName))
	if err != nil {
		return err
	}
	info, err := brand.Parse(b)
	if err != nil {
		return err
	}
	if _, err := versionNumbers(ver); err != nil {
		return err
	}
	large, err := readArt(dir, largeArt)
	if err != nil {
		return err
	}
	small, err := readArt(dir, smallArt)
	if err != nil {
		return err
	}
	set := filepath.Join(out, "Keepsake.iconset")
	if err := os.MkdirAll(set, 0o755); err != nil {
		return err
	}
	// iconutil's names: each size, and twice it for sharp screens.
	for _, s := range []int{16, 32, 128, 256, 512} {
		for by, name := range map[int]string{1: fmt.Sprintf("icon_%dx%d.png", s, s), 2: fmt.Sprintf("icon_%dx%d%s.png", s, s, twice)} {
			if err := os.WriteFile(filepath.Join(set, name), encodePNG(macIcon(large, small, s*by)), 0o644); err != nil {
				return err
			}
		}
	}
	return os.WriteFile(filepath.Join(out, "Info.plist"), infoPlist(ver, info), 0o644)
}

// infoPlist is what macOS reads about the app. The sentences are what it
// shows when it asks the user whether Keepsake may use a folder it guards;
// Keepsake only goes to one of those after the user picked it.
func infoPlist(ver string, in brand.Info) []byte {
	var b bytes.Buffer
	text := func(key, value string) {
		b.WriteString("\t<key>" + key + "</key>\n\t<string>")
		xml.EscapeText(&b, []byte(value))
		b.WriteString("</string>\n")
	}
	yes := func(key string) { b.WriteString("\t<key>" + key + "</key>\n\t<true/>\n") }

	b.WriteString(xml.Header + `<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
`)
	text("CFBundleIdentifier", in.MacID)
	text("CFBundleName", in.ShortName)
	text("CFBundleDisplayName", in.ShortName)
	text("CFBundleExecutable", "Keepsake")
	text("CFBundleIconFile", "Keepsake")
	text("CFBundlePackageType", "APPL")
	text("CFBundleInfoDictionaryVersion", "6.0")
	text("CFBundleDevelopmentRegion", "en")
	text("CFBundleShortVersionString", ver)
	text("CFBundleVersion", ver)
	text("CFBundleGetInfoString", in.Name+" "+ver)
	text("NSHumanReadableCopyright", in.Copyright)
	text("LSMinimumSystemVersion", macOldest)
	text("LSApplicationCategoryType", "public.app-category.utilities")
	text("NSPrincipalClass", "NSApplication")
	yes("NSHighResolutionCapable")
	// The page comes from this computer itself (127.0.0.1), over plain
	// http; nothing else may.
	b.WriteString("\t<key>NSAppTransportSecurity</key>\n\t<dict>\n\t\t<key>NSAllowsLocalNetworking</key>\n\t\t<true/>\n\t</dict>\n")
	why := in.ShortName + " only uses a folder here if you chose it in " + in.ShortName + ", to read chat logs or to keep your archive or a backup."
	for _, place := range []string{"DocumentsFolder", "DesktopFolder", "DownloadsFolder", "RemovableVolumes", "NetworkVolumes", "FileProviderDomain"} {
		text("NS"+place+"UsageDescription", why)
	}
	b.WriteString("</dict>\n</plist>\n")
	return b.Bytes()
}
