package profiles

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
)

// A trip picture (v0.19.0) is a screenshot of a place, so it is kept
// differently from a friend's square picture: the whole picture, never
// cropped, shrunk so its longest side is at most TripSide, and saved as
// JPEG, or as PNG when that is smaller (a flat drawing). The same limits
// on the user's file apply (MaxSource, the pixel limit, PNG, JPEG or GIF
// only), and the user's own file is read once and never touched, moved or
// kept. It goes in the same pictures folder, named by its SHA-256, so
// backups, Check archive health and Delete everything cover it already.
const (
	// TripSide is the longest side of a kept trip picture ("Standard";
	// a setting may later offer Small 800 or Large 1920).
	TripSide = 1280
	// MaxTripStored is roughly how big a kept trip picture may be: the
	// JPEG quality steps down until it fits (or reaches the lowest step).
	MaxTripStored = 400 << 10
)

// ImportTrip makes the kept copy of a trip picture from a picture file's
// bytes. It refuses, in plain words, the same files Import refuses.
func ImportTrip(src []byte) (Picture, error) {
	img, format, err := decodeSource(src)
	if err != nil {
		return Picture{}, err
	}
	small := fitResize(img, TripSide)
	if format == "jpeg" {
		small = orientAny(small, jpegOrientation(src))
	}
	data, ext, err := encodeTrip(small)
	if err != nil {
		return Picture{}, err
	}
	sum := sha256.Sum256(data)
	return Picture{Name: hex.EncodeToString(sum[:]) + ext, Data: data, Format: format}, nil
}

// decodeSource checks and decodes a picture file, as Import does.
func decodeSource(src []byte) (image.Image, string, error) {
	switch {
	case len(src) == 0:
		return nil, "", ErrEmpty
	case len(src) > MaxSource:
		return nil, "", ErrTooBig
	}
	if err := knownKind(src); err != nil {
		return nil, "", err
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(src))
	if errors.Is(err, image.ErrFormat) {
		return nil, "", ErrUnsupported
	}
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, "", ErrBroken
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		return nil, "", ErrTooManyPix
	}
	var img image.Image
	switch format {
	case "png":
		img, err = png.Decode(bytes.NewReader(src))
	case "jpeg":
		img, err = jpeg.Decode(bytes.NewReader(src))
	case "gif":
		img, err = gif.Decode(bytes.NewReader(src))
	default:
		return nil, "", ErrUnsupported
	}
	if err != nil {
		return nil, "", ErrBroken
	}
	return img, format, nil
}

// fitResize shrinks img so its longest side is at most side, keeping its
// shape, with the same box filter as squareResize. A smaller picture is
// copied as it is.
func fitResize(img image.Image, side int) *image.NRGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	nw, nh := w, h
	if w >= h && w > side {
		nw, nh = side, max(1, h*side/w)
	} else if h > w && h > side {
		nw, nh = max(1, w*side/h), side
	}
	out := image.NewNRGBA(image.Rect(0, 0, nw, nh))
	span := func(i, src, dst int) (int, int) { return i * src / dst, max((i+1)*src/dst, i*src/dst+1) }
	for oy := 0; oy < nh; oy++ {
		sy0, sy1 := span(oy, h, nh)
		for ox := 0; ox < nw; ox++ {
			sx0, sx1 := span(ox, w, nw)
			var r, g, bl, a, cnt uint64
			for y := sy0; y < sy1; y++ {
				for x := sx0; x < sx1; x++ {
					cr, cg, cb, ca := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
					r, g, bl, a = r+uint64(cr), g+uint64(cg), bl+uint64(cb), a+uint64(ca)
					cnt++
				}
			}
			px := color.NRGBA{}
			if a > 0 {
				px = color.NRGBA{R: uint8(r * 255 / a), G: uint8(g * 255 / a), B: uint8(bl * 255 / a), A: uint8(a / cnt >> 8)}
			}
			out.SetNRGBA(ox, oy, px)
		}
	}
	return out
}

// orientAny turns or flips a picture of any shape by an Exif orientation.
func orientAny(img *image.NRGBA, o int) *image.NRGBA {
	if o <= 1 || o > 8 {
		return img
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	ow, oh := w, h
	if o >= 5 { // a quarter turn swaps the sides
		ow, oh = h, w
	}
	out := image.NewNRGBA(image.Rect(0, 0, ow, oh))
	for y := 0; y < oh; y++ {
		for x := 0; x < ow; x++ {
			var sx, sy int
			switch o {
			case 2:
				sx, sy = w-1-x, y
			case 3:
				sx, sy = w-1-x, h-1-y
			case 4:
				sx, sy = x, h-1-y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, h-1-x
			case 7:
				sx, sy = w-1-y, h-1-x
			case 8:
				sx, sy = w-1-y, x
			}
			out.SetNRGBA(x, y, img.NRGBAAt(sx, sy))
		}
	}
	return out
}

// encodeTrip saves a trip picture as JPEG (see-through parts laid on
// black), stepping the quality down until it fits MaxTripStored, or as
// PNG when the PNG is smaller.
func encodeTrip(img *image.NRGBA) ([]byte, string, error) {
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		return nil, "", err
	}
	flat := image.NewRGBA(img.Bounds())
	for i := 0; i < len(img.Pix); i += 4 {
		a := uint32(img.Pix[i+3])
		flat.Pix[i] = uint8(uint32(img.Pix[i]) * a / 255)
		flat.Pix[i+1] = uint8(uint32(img.Pix[i+1]) * a / 255)
		flat.Pix[i+2] = uint8(uint32(img.Pix[i+2]) * a / 255)
		flat.Pix[i+3] = 255
	}
	var jpg bytes.Buffer
	for q := 85; q >= 40; q -= 9 {
		jpg.Reset()
		if err := jpeg.Encode(&jpg, flat, &jpeg.Options{Quality: q}); err != nil {
			return nil, "", err
		}
		if jpg.Len() <= MaxTripStored {
			break
		}
	}
	if pngBuf.Len() <= jpg.Len() {
		return pngBuf.Bytes(), ".png", nil
	}
	return jpg.Bytes(), ".jpg", nil
}
