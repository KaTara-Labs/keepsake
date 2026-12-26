package brand

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"io/fs"
	"os"
	"strings"
	"testing"
)

// TestBrandFolder checks the embedded brand folder is complete: its text
// is filled in and both pictures are PNGs of the expected sizes.
func TestBrandFolder(t *testing.T) {
	in := Get()
	if in.Name == "" || in.ShortName == "" || !strings.Contains(in.Copyright, in.Company) {
		t.Errorf("brand text: %+v", in)
	}
	for name, size := range map[string]int{Logo: 80, Art: 400} {
		b, err := fs.ReadFile(Files(), name)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if r := img.Bounds(); r.Dx() != size || r.Dy() != size {
			t.Errorf("%s is %v, want %d square", name, r, size)
		}
		if len(b) > 150<<10 {
			t.Errorf("%s is %d KB, want under 150", name, len(b)>>10)
		}
	}
}

// TestPlaceholderIsNeutral checks the repository's placeholder folder: no
// official art, so its pictures are small plain shapes.
func TestPlaceholderIsNeutral(t *testing.T) {
	entries, err := os.ReadDir("placeholder")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		b, err := os.ReadFile("placeholder/" + e.Name())
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(e.Name(), ".png") && len(b) > 40<<10 {
			t.Errorf("%s is %d KB: placeholders are plain shapes, is this official art?", e.Name(), len(b)>>10)
		}
	}
}

// TestOfficialFiles checks the official folder holds only what a build
// reads, with its notice, and that the pictures carry nothing but the
// picture: no hidden text, names or paths from the program that made them.
func TestOfficialFiles(t *testing.T) {
	entries, err := os.ReadDir("official")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
		if !strings.HasSuffix(e.Name(), ".png") {
			continue
		}
		b, err := os.ReadFile("official/" + e.Name())
		if err != nil {
			t.Fatal(err)
		}
		// A PNG is 8 bytes, then parts: length, kind, contents, check sum.
		for at := 8; at < len(b); {
			if at+12 > len(b) {
				t.Fatalf("%s has something after the picture", e.Name())
			}
			switch kind := string(b[at+4 : at+8]); kind {
			case "IHDR", "PLTE", "tRNS", "IDAT", "IEND":
			default:
				t.Errorf("%s has a %q part: take it out", e.Name(), kind)
			}
			at += 12 + int(binary.BigEndian.Uint32(b[at:]))
		}
	}
	if got, want := strings.Join(names, " "), "NOTICE.md art.png brand.json icon-large.png icon-small.png logo.png"; got != want {
		t.Errorf("official/ holds %s, want %s", got, want)
	}
}

func TestParse(t *testing.T) {
	if _, err := Parse([]byte(`{"name":"A"}`)); err == nil {
		t.Error("missing fields accepted")
	}
	if _, err := Parse([]byte(`{`)); err == nil {
		t.Error("broken JSON accepted")
	}
}
