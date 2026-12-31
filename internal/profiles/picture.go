package profiles

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"

	"keepsake/internal/archive"
	"keepsake/internal/fsretry"
)

// A picture is kept as a small square copy: cropped from the middle,
// resized to at most Side by Side and saved as PNG, or as JPEG when a PNG
// would be bigger than MaxStored. Only Go's standard library reads and
// writes it. The user's own file is read once and never touched, moved
// or kept.
const (
	Side      = 256
	MaxSource = 15 << 20 // bytes: a bigger file is refused
	MaxStored = 150 << 10
	// maxPixels refuses a picture whose size in pixels would need far
	// more memory than any profile picture is worth (a 15 MB PNG can
	// hold a huge blank picture).
	maxPixels = 50_000_000
)

// Plain words for a picture that cannot be used.
var (
	ErrTooBig      = errors.New("That picture is too big (more than 15 MB). Choose a smaller one: Keepsake only keeps a small copy anyway.")
	ErrTooManyPix  = errors.New("That picture is too big (more than 50 million pixels). Choose a smaller one.")
	ErrEmpty       = errors.New("That file is empty.")
	ErrWebP        = errors.New("WebP pictures are not supported yet. Choose a PNG, JPEG or GIF picture.")
	ErrHEIC        = errors.New("HEIC and HEIF pictures are not supported yet. Choose a PNG, JPEG or GIF picture.")
	ErrUnsupported = errors.New("That file is not a picture Keepsake can read. Choose a PNG, JPEG or GIF picture (other kinds are not supported yet).")
	ErrBroken      = errors.New("That picture could not be read: the file may be damaged or cut short. Nothing was saved.")
)

// Picture is a picture ready to keep: its file name (the SHA-256 of its
// bytes, then .png or .jpg) and its bytes.
type Picture struct {
	Name   string
	Data   []byte
	Format string // what the user's file was: "png", "jpeg" or "gif"
}

// Import makes the small copy of a picture file's bytes. It refuses, in
// plain words, a file that is too big or not a PNG, JPEG or GIF (a GIF
// gives its first frame).
func Import(src []byte) (Picture, error) {
	switch {
	case len(src) == 0:
		return Picture{}, ErrEmpty
	case len(src) > MaxSource:
		return Picture{}, ErrTooBig
	}
	if err := knownKind(src); err != nil {
		return Picture{}, err
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(src))
	if errors.Is(err, image.ErrFormat) {
		return Picture{}, ErrUnsupported
	}
	if err != nil {
		return Picture{}, ErrBroken
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return Picture{}, ErrBroken
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		return Picture{}, ErrTooManyPix
	}
	var img image.Image
	switch format {
	case "png":
		img, err = png.Decode(bytes.NewReader(src))
	case "jpeg":
		img, err = jpeg.Decode(bytes.NewReader(src))
	case "gif":
		img, err = gif.Decode(bytes.NewReader(src)) // the first frame
	default:
		return Picture{}, ErrUnsupported
	}
	if err != nil {
		return Picture{}, ErrBroken
	}
	small := squareResize(img, Side)
	if format == "jpeg" {
		small = orient(small, jpegOrientation(src))
	}
	data, ext, err := encode(small)
	if err != nil {
		return Picture{}, err
	}
	sum := sha256.Sum256(data)
	return Picture{Name: hex.EncodeToString(sum[:]) + ext, Data: data, Format: format}, nil
}

// knownKind refuses the picture formats people are most likely to try
// that the standard library cannot read, by their first bytes, so the
// message can name them.
func knownKind(b []byte) error {
	switch {
	case len(b) >= 12 && string(b[0:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return ErrWebP
	case len(b) >= 12 && string(b[4:8]) == "ftyp":
		switch string(b[8:12]) {
		case "heic", "heix", "hevc", "hevx", "mif1", "msf1", "heim", "heis":
			return ErrHEIC
		}
		return ErrUnsupported // AVIF and other boxed formats
	}
	return nil
}

// squareResize crops the middle square of img and shrinks it to at most
// side pixels a side by averaging every source pixel that falls in each
// new one (a box filter, which looks smooth when shrinking). A picture
// smaller than side is only cropped.
func squareResize(img image.Image, side int) *image.NRGBA {
	b := img.Bounds()
	s := min(b.Dx(), b.Dy())
	x0, y0 := b.Min.X+(b.Dx()-s)/2, b.Min.Y+(b.Dy()-s)/2
	n := min(side, s)
	out := image.NewNRGBA(image.Rect(0, 0, n, n))
	// The source columns and rows each new pixel covers.
	span := func(i int) (int, int) { return i * s / n, max((i+1)*s/n, i*s/n+1) }
	for oy := 0; oy < n; oy++ {
		sy0, sy1 := span(oy)
		for ox := 0; ox < n; ox++ {
			sx0, sx1 := span(ox)
			var r, g, bl, a, cnt uint64
			for y := sy0; y < sy1; y++ {
				for x := sx0; x < sx1; x++ {
					cr, cg, cb, ca := img.At(x0+x, y0+y).RGBA() // premultiplied, 16-bit
					r, g, bl, a = r+uint64(cr), g+uint64(cg), bl+uint64(cb), a+uint64(ca)
					cnt++
				}
			}
			px := color.NRGBA{}
			if a > 0 {
				// Back from premultiplied to plain colour.
				px = color.NRGBA{R: uint8(r * 255 / a), G: uint8(g * 255 / a), B: uint8(bl * 255 / a), A: uint8(a / cnt >> 8)}
			}
			out.SetNRGBA(ox, oy, px)
		}
	}
	return out
}

// encode saves the small copy as PNG, or as JPEG when the PNG would be
// bigger than MaxStored (a photo). A JPEG has no see-through parts, so
// those are laid on black first.
func encode(img *image.NRGBA) ([]byte, string, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, "", err
	}
	if buf.Len() <= MaxStored {
		return buf.Bytes(), ".png", nil
	}
	flat := image.NewRGBA(img.Bounds())
	for i := 0; i < len(img.Pix); i += 4 {
		a := uint32(img.Pix[i+3])
		flat.Pix[i] = uint8(uint32(img.Pix[i]) * a / 255)
		flat.Pix[i+1] = uint8(uint32(img.Pix[i+1]) * a / 255)
		flat.Pix[i+2] = uint8(uint32(img.Pix[i+2]) * a / 255)
		flat.Pix[i+3] = 255
	}
	for q := 90; q >= 40; q -= 10 {
		buf.Reset()
		if err := jpeg.Encode(&buf, flat, &jpeg.Options{Quality: q}); err != nil {
			return nil, "", err
		}
		if buf.Len() <= MaxStored {
			break
		}
	}
	return buf.Bytes(), ".jpg", nil
}

// jpegOrientation reads the Exif orientation (1 to 8) a camera or phone
// writes into a JPEG, so a photo taken sideways is shown the right way
// up; 1 (as it is) when there is none.
func jpegOrientation(b []byte) int {
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return 1
	}
	i := 2
	for i+4 <= len(b) {
		if b[i] != 0xFF {
			return 1
		}
		marker := b[i+1]
		if marker == 0xDA || marker == 0xD9 { // the picture data starts: no Exif before it
			return 1
		}
		size := int(binary.BigEndian.Uint16(b[i+2:]))
		if size < 2 || i+2+size > len(b) {
			return 1
		}
		seg := b[i+4 : i+2+size]
		if marker == 0xE1 && len(seg) >= 14 && string(seg[:6]) == "Exif\x00\x00" {
			return exifOrientation(seg[6:])
		}
		i += 2 + size
	}
	return 1
}

// exifOrientation finds tag 0x0112 in the first directory of a TIFF
// block.
func exifOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	off := int(bo.Uint32(t[4:]))
	if off < 8 || off+2 > len(t) {
		return 1
	}
	n := int(bo.Uint16(t[off:]))
	for k := 0; k < n; k++ {
		e := off + 2 + k*12
		if e+12 > len(t) {
			return 1
		}
		if bo.Uint16(t[e:]) == 0x0112 {
			if v := int(bo.Uint16(t[e+8:])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}

// orient turns or flips a square picture by an Exif orientation.
func orient(img *image.NRGBA, o int) *image.NRGBA {
	if o <= 1 || o > 8 {
		return img
	}
	n := img.Bounds().Dx()
	out := image.NewNRGBA(image.Rect(0, 0, n, n))
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			var sx, sy int
			switch o {
			case 2: // mirrored
				sx, sy = n-1-x, y
			case 3: // upside down
				sx, sy = n-1-x, n-1-y
			case 4: // upside down, mirrored
				sx, sy = x, n-1-y
			case 5: // transposed
				sx, sy = y, x
			case 6: // turned a quarter clockwise to be upright
				sx, sy = y, n-1-x
			case 7:
				sx, sy = n-1-y, n-1-x
			case 8: // turned a quarter anticlockwise to be upright
				sx, sy = n-1-y, x
			}
			out.SetNRGBA(x, y, img.NRGBAAt(sx, sy))
		}
	}
	return out
}

// Keep puts a picture in the pictures folder, once: a picture with the
// same contents is already there under the same name. A file of that name
// whose contents do not match is a damaged copy of the same picture, and
// is put right.
func (s *Store) Keep(p Picture) error {
	if _, ok := archive.PictureSum(p.Name); !ok {
		return errors.New("not a picture name")
	}
	dir := s.PicturesDir()
	path := filepath.Join(dir, p.Name)
	if CheckFile(path) == nil {
		return nil
	}
	if err := fsretry.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return writeAtomic(path, p.Data)
}

// Plain words for a picture file that is not as it should be.
var (
	ErrPictureMissing = errors.New("missing")
	ErrPictureDamaged = errors.New("damaged")
)

// CheckFile checks one kept picture: it is there, its contents match the
// SHA-256 in its name, and it decodes.
func CheckFile(path string) error {
	want, ok := archive.PictureSum(filepath.Base(path))
	if !ok {
		return ErrPictureDamaged
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return ErrPictureMissing
	}
	if err != nil {
		return err
	}
	sum := sha256.Sum256(b)
	if hex.EncodeToString(sum[:]) != want {
		return ErrPictureDamaged
	}
	return CheckBytes(b)
}

// CheckBytes checks that a kept picture's contents decode.
func CheckBytes(b []byte) error {
	if _, _, err := image.Decode(bytes.NewReader(b)); err != nil {
		return ErrPictureDamaged
	}
	return nil
}
