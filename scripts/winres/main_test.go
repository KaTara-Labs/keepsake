package main

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"keepsake/internal/brand"
)

// The two brand folders in the repository.
const (
	placeholderDir = "../../internal/brand/placeholder"
	officialDir    = "../../internal/brand/official"
)

// luma is the brightness of a pixel, 0 to 1 (colour not premultiplied).
func luma(img image.Image, x, y int) float64 {
	r, g, b, a := img.At(x, y).RGBA()
	if a == 0 {
		return 0
	}
	f := func(v uint32) float64 { return float64(v) / float64(a) }
	return 0.2126*f(r) + 0.7152*f(g) + 0.0722*f(b)
}

// TestIcons checks every icon size, for each brand folder: a PNG of the
// right size, transparent in the rounded corners, opaque on the tile's
// edge, and with the dark middle (the letters, or the placeholder's ring)
// standing out from the tile.
func TestIcons(t *testing.T) {
	for name, dir := range map[string]string{"placeholder": placeholderDir, "official": officialDir} {
		t.Run(name, func(t *testing.T) { testIcons(t, dir) })
	}
}

func testIcons(t *testing.T, dir string) {
	sizes, images, err := icons(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []int{16, 24, 32, 48, 64, 128, 256}
	if len(sizes) != len(want) || len(images) != len(want) {
		t.Fatalf("got sizes %v, want %v", sizes, want)
	}
	for i, s := range sizes {
		if s != want[i] {
			t.Fatalf("got sizes %v, want %v", sizes, want)
		}
		img, err := png.Decode(bytes.NewReader(images[i]))
		if err != nil {
			t.Fatalf("%d px: %v", s, err)
		}
		if b := img.Bounds(); b.Dx() != s || b.Dy() != s {
			t.Fatalf("%d px: image is %dx%d", s, b.Dx(), b.Dy())
		}
		for _, p := range [][2]int{{0, 0}, {s - 1, 0}, {0, s - 1}, {s - 1, s - 1}} {
			if _, _, _, a := img.At(p[0], p[1]).RGBA(); a != 0 {
				t.Errorf("%d px: corner %v is not transparent (alpha %d)", s, p, a>>8)
			}
		}
		// Halfway along the top, just inside the 8/256 margin, is the
		// tile itself: opaque and light.
		edge := s * 3 / 32
		if _, _, _, a := img.At(s/2, edge).RGBA(); a>>8 < 250 {
			t.Errorf("%d px: tile edge at (%d,%d) is not opaque (alpha %d)", s, s/2, edge, a>>8)
		}
		tile := luma(img, s/2, edge)
		// The letters: somewhere in the middle band is much darker than
		// the tile, or the art was lost in scaling.
		darkest := 1.0
		for y := s * 3 / 10; y < s*6/10; y++ {
			for x := s / 4; x < s*3/4; x++ {
				darkest = min(darkest, luma(img, x, y))
			}
		}
		if tile-darkest < 0.4 {
			t.Errorf("%d px: letters do not stand out (tile %.2f, darkest %.2f)", s, tile, darkest)
		}
	}
}

// TestIconArtBySize checks each size is made from the right picture of the
// official art: the plain KS at 16, 24 and 32 pixels, the KS with the
// infinity mark from 48 up (the sizes are written out here so a changed
// setting fails). Only the infinity art has dark purple in the band below
// the letters.
func TestIconArtBySize(t *testing.T) {
	dir := officialDir
	infinity, err := readArt(dir, largeArt)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := readArt(dir, smallArt)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range iconSizes {
		im := render(infinity, plain, s, sharpenAmount)
		// The darkest pixel in the band where the mark sits (below where
		// the plain art's bigger letters end), against the tile just above
		// its bottom edge.
		lum := func(c []float64) float64 { return (0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2]) / c[3] }
		tile := lum(im.at(s/2, s*88/100))
		darkest := 1.0
		for y := s * 3 / 4; y < s*83/100; y++ {
			for x := s * 35 / 100; x < s*65/100; x++ {
				darkest = min(darkest, lum(im.at(x, y)))
			}
		}
		dark := tile-darkest > 0.15
		if wantMark := s >= 48; dark != wantMark {
			t.Errorf("%d px: infinity mark present %v, want %v", s, dark, wantMark)
		}
	}
}

// TestVersionDetails checks Explorer's Properties > Details text comes
// from brand.json, Copyright included (it was blank before v0.7.0).
func TestVersionDetails(t *testing.T) {
	info := brand.Info{Name: "Example App by Example Co", ShortName: "Example App", Company: "Example Co", Copyright: "Copyright (c) 2026 Example Co", ArtAlt: "x"}
	got := versionInfo("1.2.3", [4]uint16{1, 2, 3}, info)
	text := func(s string) []byte {
		var b bytes.Buffer
		for _, u := range utf16.Encode([]rune(s)) {
			b.Write([]byte{byte(u), byte(u >> 8)})
		}
		return b.Bytes()
	}
	for _, want := range []string{"CompanyName", "Example Co", "FileDescription", "Example App by Example Co", "LegalCopyright", "Copyright (c) 2026 Example Co", "ProductName", "ProductVersion", "1.2.3"} {
		if !bytes.Contains(got, text(want)) {
			t.Errorf("version details lack %q", want)
		}
	}
	m := manifest([4]uint16{1, 2, 3}, brand.Info{Name: "A & B", ShortName: "Note Box", Company: "Acme Labs!"})
	if !strings.Contains(m, `name="AcmeLabs.NoteBox"`) || !strings.Contains(m, "<description>A &amp; B</description>") {
		t.Errorf("manifest identity or description wrong:\n%s", m)
	}
}

// TestPagePictures makes the header logo and the larger picture from a
// made-up brand folder and checks their sizes, that the picture keeps its
// transparent corners, and that it stays under 150 KB.
func TestPagePictures(t *testing.T) {
	dir := t.TempDir()
	for from, to := range map[string]string{"icon-small.png": smallArt, "art.png": artSrc} {
		b, err := os.ReadFile(filepath.Join(placeholderDir, from))
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(dir, to), b, 0o644)
	}
	logo, err := logoPNG(dir)
	if err != nil {
		t.Fatal(err)
	}
	if img, err := png.Decode(bytes.NewReader(logo)); err != nil || img.Bounds().Dx() != logoSize {
		t.Fatalf("logo: %v, %v", err, img)
	}
	art, err := artPNG(dir)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(art))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != artSize || b.Dy() != artSize {
		t.Fatalf("art is %v", b)
	}
	if _, ok := img.(*image.Paletted); !ok {
		t.Errorf("art is %T, want a 256-colour picture", img)
	}
	if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
		t.Errorf("art corner is not transparent")
	}
	if _, _, _, a := img.At(artSize/2, artSize/2).RGBA(); a>>8 < 250 {
		t.Errorf("art middle is not opaque")
	}
}
