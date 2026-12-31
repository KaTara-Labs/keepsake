package main

import (
	"bytes"
	"encoding/xml"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMacFiles(t *testing.T) {
	for _, dir := range []string{"../../internal/brand/official", "../../internal/brand/placeholder"} {
		out := t.TempDir()
		if err := macFiles(dir, "1.2.3", out); err != nil {
			t.Fatal(err)
		}
		icons, _ := filepath.Glob(filepath.Join(out, "Keepsake.iconset", "*.png"))
		if len(icons) != 10 {
			t.Errorf("%s: %d icons, want 10", dir, len(icons))
		}
		b, err := os.ReadFile(filepath.Join(out, "Keepsake.iconset", "icon_512x512"+twice+".png"))
		if err != nil {
			t.Fatal(err)
		}
		im, err := png.Decode(bytes.NewReader(b))
		if err != nil || im.Bounds().Dx() != 1024 {
			t.Fatalf("the largest icon: %v %v", im.Bounds(), err)
		}
		// The tile is where a Mac's icons have it: clear outside 100 to
		// 924, filled just inside, half way down.
		for x, want := range map[int]bool{95: false, 105: true, 918: true, 928: false} {
			if _, _, _, a := im.At(x, 512).RGBA(); (a > 0x8000) != want {
				t.Errorf("%s: at %d filled is %v", dir, x, !want)
			}
		}
		plist, err := os.ReadFile(filepath.Join(out, "Info.plist"))
		if err != nil {
			t.Fatal(err)
		}
		for d := xml.NewDecoder(bytes.NewReader(plist)); ; {
			if _, err := d.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Fatalf("%s: Info.plist: %v", dir, err)
			}
		}
		for _, want := range []string{"<string>1.2.3</string>", "<string>" + macOldest + "</string>", "<string>Keepsake</string>", "NSAllowsLocalNetworking", "NSDocumentsFolderUsageDescription"} {
			if !strings.Contains(string(plist), want) {
				t.Errorf("%s: %s is not in Info.plist", dir, want)
			}
		}
	}
	// Both scripts and Info.plist name one oldest macOS.
	sh, err := os.ReadFile("../build-mac.sh")
	if err != nil || !strings.Contains(string(sh), "MACOSX_DEPLOYMENT_TARGET="+macOldest+"\n") {
		t.Errorf("scripts/build-mac.sh does not build for macOS %s (%v)", macOldest, err)
	}
}
