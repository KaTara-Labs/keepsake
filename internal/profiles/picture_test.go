package profiles

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/color/palette"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

// picture draws a made-up picture: w by h, left half red, right half
// blue, with a green square in the very middle.
func picture(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBA{R: 220, A: 255}
			if x >= w/2 {
				c = color.NRGBA{B: 220, A: 255}
			}
			if abs(x-w/2) < 10 && abs(y-h/2) < 10 {
				c = color.NRGBA{G: 220, A: 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func decode(t *testing.T, b []byte) image.Image {
	t.Helper()
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// near reports whether a pixel is close to a colour (JPEG is lossy).
func near(c color.Color, r, g, b uint8) bool {
	cr, cg, cb, _ := c.RGBA()
	d := func(x uint32, y uint8) bool { return abs(int(x>>8)-int(y)) < 40 }
	return d(cr, r) && d(cg, g) && d(cb, b)
}

// A wide PNG is cropped from the middle and shrunk to 256 by 256.
func TestImportPNGCropsAndShrinks(t *testing.T) {
	p, err := Import(encodePNG(t, picture(1200, 600)))
	if err != nil {
		t.Fatal(err)
	}
	img := decode(t, p.Data)
	if b := img.Bounds(); b.Dx() != Side || b.Dy() != Side {
		t.Errorf("size %v", b)
	}
	if len(p.Data) > MaxStored || p.Format != "png" {
		t.Errorf("%d bytes, %s", len(p.Data), p.Format)
	}
	// The middle square of a 1200x600 picture: red left, blue right, the
	// green mark in the middle.
	if !near(img.At(5, 128), 220, 0, 0) || !near(img.At(250, 128), 0, 0, 220) || !near(img.At(128, 128), 0, 220, 0) {
		t.Errorf("not the middle square: %v %v %v", img.At(5, 128), img.At(250, 128), img.At(128, 128))
	}
}

// A photo that would be a big PNG is kept as a JPEG under the limit.
func TestImportNoisyPhotoBecomesJPEG(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 800, 800))
	r := rand.New(rand.NewSource(1))
	for i := range img.Pix {
		img.Pix[i] = uint8(r.Intn(256))
		if i%4 == 3 {
			img.Pix[i] = 255
		}
	}
	var b bytes.Buffer
	jpeg.Encode(&b, img, &jpeg.Options{Quality: 95})
	p, err := Import(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Ext(p.Name) != ".jpg" || len(p.Data) > MaxStored || p.Format != "jpeg" {
		t.Errorf("%s, %d bytes", p.Name, len(p.Data))
	}
}

// A GIF is accepted; an animated one gives its first frame.
func TestImportGIFFirstFrame(t *testing.T) {
	frame := func(c color.Color) *image.Paletted {
		f := image.NewPaletted(image.Rect(0, 0, 100, 100), palette.Plan9)
		for y := 0; y < 100; y++ {
			for x := 0; x < 100; x++ {
				f.Set(x, y, c)
			}
		}
		return f
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, &gif.GIF{Image: []*image.Paletted{frame(color.RGBA{R: 255, A: 255}), frame(color.RGBA{B: 255, A: 255})}, Delay: []int{10, 10}}); err != nil {
		t.Fatal(err)
	}
	p, err := Import(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	img := decode(t, p.Data)
	if b := img.Bounds(); b.Dx() != 100 || !near(img.At(50, 50), 255, 0, 0) || p.Format != "gif" {
		t.Errorf("first frame: %v %v %s", b, img.At(50, 50), p.Format)
	}
}

// Files that are not a picture Keepsake can read are refused plainly.
func TestImportRefuses(t *testing.T) {
	webp := append([]byte("RIFF\x10\x00\x00\x00WEBPVP8 "), make([]byte, 40)...)
	heic := append([]byte("\x00\x00\x00\x18ftypheic"), make([]byte, 40)...)
	cut := encodePNG(t, picture(300, 300))
	cut = cut[:len(cut)/2]
	for name, c := range map[string]struct {
		in   []byte
		want error
	}{
		"empty":          {nil, ErrEmpty},
		"text":           {[]byte("these are not the pixels you are looking for"), ErrUnsupported},
		"webp":           {webp, ErrWebP},
		"heic":           {heic, ErrHEIC},
		"cut short":      {cut, ErrBroken},
		"more than 15MB": {make([]byte, MaxSource+1), ErrTooBig},
		"huge in pixels": {hugePNG(t), ErrTooManyPix},
	} {
		if _, err := Import(c.in); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

// hugePNG is a tiny file that says it is 20000 by 20000 pixels.
func hugePNG(t *testing.T) []byte {
	b := encodePNG(t, picture(4, 4))
	// The IHDR chunk starts at byte 8: length, "IHDR", width, height, ...
	binary.BigEndian.PutUint32(b[16:], 20000)
	binary.BigEndian.PutUint32(b[20:], 20000)
	binary.BigEndian.PutUint32(b[29:], crc32.ChecksumIEEE(b[12:29]))
	return b
}

// The same file is stored once; a damaged copy is put right; the check
// finds a missing or changed file.
func TestKeepOnceAndCheck(t *testing.T) {
	s, _ := openTest(t)
	src := encodePNG(t, picture(500, 400))
	a, _ := Import(src)
	b, _ := Import(src)
	if a.Name != b.Name {
		t.Fatalf("the same file gave two names: %s %s", a.Name, b.Name)
	}
	for _, p := range []Picture{a, b} {
		if err := s.Keep(p); err != nil {
			t.Fatal(err)
		}
	}
	files, _ := os.ReadDir(s.PicturesDir())
	if len(files) != 1 || files[0].Name() != a.Name {
		t.Errorf("pictures folder: %v", files)
	}
	path := filepath.Join(s.PicturesDir(), a.Name)
	if err := CheckFile(path); err != nil {
		t.Errorf("check: %v", err)
	}
	os.WriteFile(path, []byte("scribbled over"), 0o644)
	if err := CheckFile(path); !errors.Is(err, ErrPictureDamaged) {
		t.Errorf("damaged: %v", err)
	}
	if err := s.Keep(a); err != nil || CheckFile(path) != nil {
		t.Errorf("not put right: %v", err)
	}
	os.Remove(path)
	if err := CheckFile(path); !errors.Is(err, ErrPictureMissing) {
		t.Errorf("missing: %v", err)
	}
}

// A phone photo taken sideways (Exif orientation 6) is kept upright.
func TestJPEGOrientation(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			c := color.NRGBA{B: 230, A: 255}
			if y < 32 {
				c = color.NRGBA{R: 230, A: 255} // red on top as stored
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	jpeg.Encode(&b, img, &jpeg.Options{Quality: 95})
	// An APP1 Exif segment with one entry: orientation 6, little-endian.
	tiff := []byte{'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 0x01, 3, 0, 1, 0, 0, 0, 6, 0, 0, 0, 0, 0, 0, 0}
	seg := append([]byte("Exif\x00\x00"), tiff...)
	app1 := []byte{0xFF, 0xE1, byte((len(seg) + 2) >> 8), byte(len(seg) + 2)}
	src := append(append(append([]byte{}, b.Bytes()[:2]...), append(app1, seg...)...), b.Bytes()[2:]...)
	if o := jpegOrientation(src); o != 6 {
		t.Fatalf("orientation %d", o)
	}
	p, err := Import(src)
	if err != nil {
		t.Fatal(err)
	}
	out := decode(t, p.Data)
	// Turned a quarter clockwise: the red top is now on the right.
	if !near(out.At(56, 32), 230, 0, 0) || !near(out.At(8, 32), 0, 0, 230) {
		t.Errorf("not turned: right %v, left %v", out.At(56, 32), out.At(8, 32))
	}
}
