package profiles

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

// A trip picture keeps its whole shape, its longest side at most
// TripSide, and stays under about MaxTripStored.
func TestImportTripKeepsShape(t *testing.T) {
	for _, c := range []struct{ w, h, ww, wh int }{
		{1600, 900, 1280, 720},
		{900, 1600, 720, 1280},
		{640, 480, 640, 480}, // small enough already
	} {
		p, err := ImportTrip(encodePNG(t, picture(c.w, c.h)))
		if err != nil {
			t.Fatalf("%dx%d: %v", c.w, c.h, err)
		}
		b := decode(t, p.Data).Bounds()
		if b.Dx() != c.ww || b.Dy() != c.wh {
			t.Errorf("%dx%d kept as %dx%d, want %dx%d", c.w, c.h, b.Dx(), b.Dy(), c.ww, c.wh)
		}
		if len(p.Data) > MaxTripStored+64<<10 {
			t.Errorf("%dx%d kept as %d bytes", c.w, c.h, len(p.Data))
		}
		if len(p.Name) != 64+4 {
			t.Errorf("name %q is not a hash", p.Name)
		}
	}
}

// A flat drawing is kept as PNG when that is smaller than JPEG.
func TestImportTripFlatIsPNG(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 400, 300))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	p, err := ImportTrip(encodePNG(t, img))
	if err != nil || p.Name[len(p.Name)-4:] != ".png" {
		t.Fatalf("flat picture: %q %v", p.Name, err)
	}
}

// The same files Import refuses are refused, in its words.
func TestImportTripRefuses(t *testing.T) {
	if _, err := ImportTrip(nil); !errors.Is(err, ErrEmpty) {
		t.Errorf("empty: %v", err)
	}
	if _, err := ImportTrip([]byte("not a picture at all")); err == nil {
		t.Error("text taken as a picture")
	}
	var b bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(0, 0, color.White)
	jpeg.Encode(&b, img, nil)
	if _, err := ImportTrip(b.Bytes()[:len(b.Bytes())/2]); err == nil {
		t.Error("a broken JPEG was kept")
	}
}
