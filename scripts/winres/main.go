// Command winres writes the Windows resources Keepsake's exe carries: its
// icon, its manifest and its version details. It writes them as a .syso
// file, which the Go linker includes in a Windows build of the package in
// the same folder, so a plain cross-build from the Mac picks them up with
// CGO_ENABLED=0 and no other tools. It also makes the scaled pictures the
// page shows, when the artwork changes.
//
// Everything comes from one brand folder (see internal/brand): the
// official one, or the neutral placeholder.
//
//   - The icon is made from icon-large.png (large sizes) and
//     icon-small.png (small sizes) in the brand folder: scaled down by area
//     averaging to 16, 24, 32, 48, 64, 128 and 256 pixels, and lightly
//     sharpened at 16 and 24. Keepsake's window loads the same icon from
//     the exe for its title bar and taskbar button, so the two always
//     match.
//   - The manifest declares sharp high-DPI scaling (per-monitor), Windows
//     10 and 11, the modern look for message boxes, and that Keepsake runs
//     as the user with no administrator rights.
//   - The version details are what Explorer shows under Properties and
//     what Task Manager names the program, taken from brand.json.
//   - -logo writes the header logo (80 pixels, from icon-small.png) and
//     -art the larger picture (400 pixels, from art-source.png, reduced to
//     256 colours so it stays well under 150 KB).
//
// scripts/build.sh runs it before each Windows build:
//
//	go run ./scripts/winres -brand internal/brand/official -version 0.7.0 -o cmd/keepsake/rsrc_windows_amd64.syso -preview build/icon-preview.png
//
// It uses only the standard library, so it adds no build-tool dependency.
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"keepsake/internal/brand"
)

func main() {
	dir := flag.String("brand", "internal/brand/official", "the brand folder: brand.json, icon-large.png, icon-small.png and, for -art, art-source.png")
	ver := flag.String("version", "", "the program's version, for example 0.7.0")
	out := flag.String("o", "", "the .syso file to write")
	ico := flag.String("ico", "", "also write the icon as an .ico file here (optional)")
	preview := flag.String("preview", "", "also write a PNG showing the icon at 16, 24, 32, 48 and 256 pixels here (optional)")
	logo := flag.String("logo", "", "also write the header logo here (optional)")
	art := flag.String("art", "", "also write the larger picture here (optional)")
	mac := flag.String("mac", "", "write what a Mac app needs into this folder instead: Keepsake.iconset and Info.plist (see mac.go)")
	flag.Parse()
	if *mac != "" && *ver != "" {
		if err := macFiles(*dir, *ver, *mac); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if *ver == "" || *out == "" {
		fmt.Fprintln(os.Stderr, "usage: winres -brand folder -version 0.7.0 -o cmd/keepsake/rsrc_windows_amd64.syso")
		os.Exit(2)
	}
	if err := run(*dir, *ver, *out, *ico, *preview, *logo, *art); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(dir, ver, out, ico, preview, logo, art string) error {
	nums, err := versionNumbers(ver)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(filepath.Join(dir, brand.FileName))
	if err != nil {
		return err
	}
	info, err := brand.Parse(b)
	if err != nil {
		return err
	}
	sizes, images, err := icons(dir)
	if err != nil {
		return err
	}
	r := resources{}
	group := iconGroup(sizes, images)
	for i, img := range images {
		r.add(rtIcon, uint16(i+1), img)
	}
	r.add(rtGroupIcon, 1, group)
	r.add(rtVersion, 1, versionInfo(ver, nums, info))
	r.add(rtManifest, 1, []byte(manifest(nums, info)))

	if err := os.WriteFile(out, r.coff(), 0o644); err != nil {
		return err
	}
	if ico != "" {
		if err := os.WriteFile(ico, icoFile(sizes, images), 0o644); err != nil {
			return err
		}
	}
	if preview != "" {
		if err := writePreview(preview, sizes, images); err != nil {
			return err
		}
	}
	if logo != "" {
		b, err := logoPNG(dir)
		if err != nil {
			return err
		}
		if err := os.WriteFile(logo, b, 0o644); err != nil {
			return err
		}
	}
	if art != "" {
		b, err := artPNG(dir)
		if err != nil {
			return err
		}
		if err := os.WriteFile(art, b, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// versionNumbers turns "0.6.0" into the four numbers Windows uses.
func versionNumbers(v string) ([4]uint16, error) {
	var n [4]uint16
	parts := strings.Split(v, ".")
	if len(parts) > 4 {
		return n, fmt.Errorf("version %q has too many parts", v)
	}
	for i, p := range parts {
		x, err := strconv.ParseUint(p, 10, 16)
		if err != nil {
			return n, fmt.Errorf("version %q: %v", v, err)
		}
		n[i] = uint16(x)
	}
	return n, nil
}

// ---------- the icon ----------

// The icon art is two square pictures with transparent corners and the
// tile inside a margin of 8/256 of the width. In the official brand
// folder they are the "KS" tile T chose on 2026-11-24 (concept C), with
// the lettering already turned into outlines, so no font is needed:
//
//   - icon-large.png has a small infinity mark under the letters and is
//     used from 48 pixels up.
//   - icon-small.png has bigger letters and no mark, which would blur into
//     a smudge at the small sizes, so it is used up to plainUpTo pixels.
//
// The placeholder in the repository has the same layout with a plain ring
// in place of the letters.
const (
	largeArt = "icon-large.png"
	smallArt = "icon-small.png"
	artSrc   = "art-source.png"
)

// iconSizes are the sizes Windows picks from: 16 and 24 for small icons
// (title bar, lists), 32 and 48 for the taskbar and desktop, 64 to 256 for
// large Explorer views and high-DPI screens. All are stored as PNG, which
// Windows Vista and later accept.
var iconSizes = []int{16, 24, 32, 48, 64, 128, 256}

const (
	// plainUpTo is the largest size made from the plain art. At 32 pixels
	// the infinity mark is only about two pixels tall and squeezes the
	// letters, so 32 uses the plain art too (compared side by side).
	plainUpTo = 32
	// sharpenUpTo is the largest size that is sharpened after scaling.
	sharpenUpTo = 24
	// sharpenAmount: the letters have crisp edges, so a lighter sharpen
	// than the old emblem's 0.6 is enough. Of 0.3 to 0.6, 0.3 overshoots
	// least (a pale rim round the strokes and the tile edge grows with the
	// amount and is plain to see at 0.6) while still firming the strokes.
	sharpenAmount = 0.3
)

// icons makes the icon at every size, as PNG, from the brand folder dir.
func icons(dir string) ([]int, [][]byte, error) {
	infinity, err := readArt(dir, largeArt)
	if err != nil {
		return nil, nil, err
	}
	plain, err := readArt(dir, smallArt)
	if err != nil {
		return nil, nil, err
	}
	var out [][]byte
	for _, s := range iconSizes {
		out = append(out, encodePNG(render(infinity, plain, s, sharpenAmount)))
	}
	return iconSizes, out, nil
}

// readArt reads one square picture from the brand folder.
func readArt(dir, name string) (pixels, error) {
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return pixels{}, err
	}
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return pixels{}, fmt.Errorf("%s: %v", name, err)
	}
	if b := src.Bounds(); b.Dx() != b.Dy() {
		return pixels{}, fmt.Errorf("%s is %dx%d; it must be square", name, b.Dx(), b.Dy())
	}
	return toPremultiplied(src), nil
}

// render makes one size: the art for that size, scaled down by area
// averaging, then at the two smallest sizes lightly sharpened so the
// letter strokes stay distinct. The whole picture is used, margin and
// all, because the margin is part of the design.
func render(infinity, plain pixels, size int, amount float64) pixels {
	art := infinity
	if size <= plainUpTo {
		art = plain
	}
	img := shrink(art, size)
	if size <= sharpenUpTo {
		img = sharpen(img, amount)
	}
	return img
}

// pixels is an image as premultiplied red, green, blue and alpha values
// from 0 to 1, which average correctly at transparent edges.
type pixels struct {
	w, h int
	p    []float64 // 4 per pixel, rows from the top
}

func (im pixels) at(x, y int) []float64 { i := 4 * (y*im.w + x); return im.p[i : i+4] }

func toPremultiplied(src image.Image) pixels {
	b := src.Bounds()
	im := pixels{b.Dx(), b.Dy(), make([]float64, 4*b.Dx()*b.Dy())}
	for y := range im.h {
		for x := range im.w {
			r, g, bl, a := src.At(b.Min.X+x, b.Min.Y+y).RGBA() // premultiplied, 0 to 65535
			copy(im.at(x, y), []float64{float64(r) / 65535, float64(g) / 65535, float64(bl) / 65535, float64(a) / 65535})
		}
	}
	return im
}

// shrink scales the square picture down to size×size by area averaging:
// each new pixel is the average of the source area it covers, counting
// source pixels cut by its edges in part. For shrinking this is as sharp
// as a filter can be without ringing.
func shrink(im pixels, size int) pixels {
	out := pixels{size, size, make([]float64, 4*size*size)}
	scale := float64(im.w) / float64(size)
	for y := range size {
		sy0, sy1 := float64(y)*scale, float64(y+1)*scale
		for x := range size {
			sx0, sx1 := float64(x)*scale, float64(x+1)*scale
			var sum [4]float64
			for py := int(sy0); py < im.h && float64(py) < sy1; py++ {
				wy := math.Min(sy1, float64(py+1)) - math.Max(sy0, float64(py))
				for px := int(sx0); px < im.w && float64(px) < sx1; px++ {
					wgt := wy * (math.Min(sx1, float64(px+1)) - math.Max(sx0, float64(px)))
					c := im.at(px, py)
					for i := range 4 {
						sum[i] += c[i] * wgt
					}
				}
			}
			d := out.at(x, y)
			for i := range 4 {
				d[i] = sum[i] / (scale * scale)
			}
		}
	}
	return out
}

// sharpen is an unsharp mask: each pixel moves away from the average of
// itself and its eight neighbours by amount. Colour only; the outline
// (alpha) is left as averaged, so the rounded edge stays smooth.
func sharpen(im pixels, amount float64) pixels {
	out := pixels{im.w, im.h, append([]float64(nil), im.p...)}
	for y := range im.h {
		for x := range im.w {
			var blur [3]float64
			n := 0.0
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					if xx, yy := x+dx, y+dy; xx >= 0 && yy >= 0 && xx < im.w && yy < im.h {
						c := im.at(xx, yy)
						for i := range 3 {
							blur[i] += c[i]
						}
						n++
					}
				}
			}
			c, d := im.at(x, y), out.at(x, y)
			for i := range 3 {
				// Premultiplied colour can never exceed alpha.
				d[i] = math.Max(0, math.Min(c[3], c[i]+amount*(c[i]-blur[i]/n)))
			}
		}
	}
	return out
}

// toNRGBA turns the picture into an ordinary 8-bit image (colour not
// premultiplied), as PNG stores it.
func toNRGBA(im pixels) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, im.w, im.h))
	b8 := func(v float64) uint8 { return uint8(math.Max(0, math.Min(255, v*255+0.5))) }
	for y := range im.h {
		for x := range im.w {
			c := im.at(x, y)
			if c[3] <= 0 {
				continue
			}
			img.SetNRGBA(x, y, color.NRGBA{b8(c[0] / c[3]), b8(c[1] / c[3]), b8(c[2] / c[3]), b8(c[3])})
		}
	}
	return img
}

func encodePNG(im pixels) []byte {
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, toNRGBA(im)); err != nil {
		panic(err) // writing to memory cannot fail
	}
	return buf.Bytes()
}

// ---------- the page's pictures ----------

// logoSize is the header logo's size: it is shown at 36 pixels, so 80
// stays sharp on screens scaled up to 200%.
const logoSize = 80

// logoPNG makes the header logo from the small icon art, the same picture
// as the title bar's icon.
func logoPNG(dir string) ([]byte, error) {
	src, err := readArt(dir, smallArt)
	if err != nil {
		return nil, err
	}
	return encodePNG(shrink(src, logoSize)), nil
}

// artSize is the larger picture's size. It is shown at up to 200 pixels,
// so 400 stays sharp at 200% scaling.
const artSize = 400

// artPNG makes the larger picture: scaled down by area averaging, then
// reduced to 256 colours (see quantize), which keeps a detailed painting
// well under 150 KB where full colour would be about 300 KB.
func artPNG(dir string) ([]byte, error) {
	src, err := readArt(dir, artSrc)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, quantize(toNRGBA(shrink(src, artSize)))); err != nil {
		return nil, err
	}
	if buf.Len() > 150<<10 {
		return nil, fmt.Errorf("%s makes a %d KB picture; keep it under 150 KB", artSrc, buf.Len()>>10)
	}
	return buf.Bytes(), nil
}

// quantize turns a picture into one with at most 256 colours, transparency
// included, by median cut: the colours in use are split again and again
// at the middle of their widest channel, and each group becomes its
// average. Each pixel then takes the nearest colour, with Floyd-Steinberg
// error spreading so soft shading does not turn into bands. Fully clear
// pixels share entry 0.
func quantize(img *image.NRGBA) *image.Paletted {
	type px = [4]uint8
	var cols []px
	for i := 0; i < len(img.Pix); i += 4 {
		if img.Pix[i+3] != 0 {
			cols = append(cols, px(img.Pix[i:i+4]))
		}
	}
	pal := color.Palette{color.NRGBA{}}
	boxes := [][]px{cols}
	for len(boxes) < 255 {
		// Split the box with the widest spread, weighted by its size.
		best, bestCh, bestScore := -1, 0, 0
		for i, b := range boxes {
			if len(b) < 2 {
				continue
			}
			for ch := range 4 {
				lo, hi := uint8(255), uint8(0)
				for _, c := range b {
					lo, hi = min(lo, c[ch]), max(hi, c[ch])
				}
				if score := int(hi-lo) * len(b); score > bestScore {
					best, bestCh, bestScore = i, ch, score
				}
			}
		}
		if best < 0 {
			break
		}
		b := boxes[best]
		sort.Slice(b, func(i, j int) bool { return b[i][bestCh] < b[j][bestCh] })
		boxes[best], boxes = b[:len(b)/2], append(boxes, b[len(b)/2:])
	}
	for _, b := range boxes {
		if len(b) == 0 {
			continue
		}
		var sum [4]int
		for _, c := range b {
			for ch := range 4 {
				sum[ch] += int(c[ch])
			}
		}
		n := len(b)
		pal = append(pal, color.NRGBA{uint8((sum[0] + n/2) / n), uint8((sum[1] + n/2) / n), uint8((sum[2] + n/2) / n), uint8((sum[3] + n/2) / n)})
	}

	w, h := img.Rect.Dx(), img.Rect.Dy()
	out := image.NewPaletted(img.Rect, pal)
	// errs carries each row's spread error for red, green and blue.
	cur, next := make([][3]float64, w+2), make([][3]float64, w+2)
	for y := range h {
		for x := range w {
			o := img.PixOffset(x, y)
			a := img.Pix[o+3]
			if a == 0 {
				continue // entry 0, and no error to spread
			}
			var want [3]float64
			for ch := range 3 {
				want[ch] = math.Max(0, math.Min(255, float64(img.Pix[o+ch])+cur[x+1][ch]))
			}
			bestI, bestD := 1, math.MaxFloat64
			for i := 1; i < len(pal); i++ {
				c := pal[i].(color.NRGBA)
				da := float64(c.A) - float64(a)
				d := 2 * da * da
				for ch, v := range [3]uint8{c.R, c.G, c.B} {
					e := float64(v) - want[ch]
					d += e * e
				}
				if d < bestD {
					bestI, bestD = i, d
				}
			}
			out.Pix[out.PixOffset(x, y)] = uint8(bestI)
			c := pal[bestI].(color.NRGBA)
			for ch, v := range [3]uint8{c.R, c.G, c.B} {
				e := want[ch] - float64(v)
				cur[x+2][ch] += e * 7 / 16
				next[x][ch] += e * 3 / 16
				next[x+1][ch] += e * 5 / 16
				next[x+2][ch] += e * 1 / 16
			}
		}
		cur, next = next, make([][3]float64, w+2)
	}
	return out
}

// writePreview saves a sheet showing the icon at 16, 24, 32, 48 and 256
// pixels, each at its real size and, for the small ones, also enlarged
// four times with square pixels so the detail can be judged, on Keepsake's
// dark and light backgrounds.
func writePreview(path string, sizes []int, images [][]byte) error {
	show := []int{16, 24, 32, 48, 256}
	byS := map[int]image.Image{}
	for i, s := range sizes {
		img, err := png.Decode(bytes.NewReader(images[i]))
		if err != nil {
			return err
		}
		byS[s] = img
	}
	const pad = 24
	rowH := 256 + 2*pad
	w := pad
	for _, s := range show {
		w += s + pad
		if s < 256 {
			w += 4*s + pad
		}
	}
	sheet := image.NewNRGBA(image.Rect(0, 0, w, 2*rowH))
	for row, bg := range []color.NRGBA{{0x17, 0x0c, 0x1c, 255}, {0xfb, 0xf4, 0xf1, 255}} {
		for y := row * rowH; y < (row+1)*rowH; y++ {
			for x := range w {
				sheet.SetNRGBA(x, y, bg)
			}
		}
		x := pad
		for _, s := range show {
			img := byS[s]
			top := row*rowH + pad
			for _, zoom := range []int{1, 4} {
				if zoom == 4 && s == 256 {
					continue
				}
				for py := range s * zoom {
					for px := range s * zoom {
						c := color.NRGBAModel.Convert(img.At(px/zoom, py/zoom)).(color.NRGBA)
						sheet.Set(x+px, top+py, over(c, bg))
					}
				}
				x += s*zoom + pad
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, sheet); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

// over draws c over an opaque background.
func over(c, bg color.NRGBA) color.NRGBA {
	a := float64(c.A) / 255
	m := func(f, b uint8) uint8 { return uint8(float64(f)*a + float64(b)*(1-a) + 0.5) }
	return color.NRGBA{m(c.R, bg.R), m(c.G, bg.G), m(c.B, bg.B), 255}
}

// iconGroup is the RT_GROUP_ICON resource listing the icon images, which
// are RT_ICON resources 1 to n.
func iconGroup(sizes []int, images [][]byte) []byte {
	var b bytes.Buffer
	w := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	w(uint16(0))
	w(uint16(1)) // icons
	w(uint16(len(sizes)))
	for i, s := range sizes {
		w(uint8(s % 256)) // 0 means 256
		w(uint8(s % 256))
		w(uint8(0)) // colour count
		w(uint8(0))
		w(uint16(1))  // planes
		w(uint16(32)) // bits per pixel
		w(uint32(len(images[i])))
		w(uint16(i + 1)) // its RT_ICON id
	}
	return b.Bytes()
}

// icoFile is the same icon as an ordinary .ico file.
func icoFile(sizes []int, images [][]byte) []byte {
	var b bytes.Buffer
	w := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	w(uint16(0))
	w(uint16(1))
	w(uint16(len(sizes)))
	off := 6 + 16*len(sizes)
	for i, s := range sizes {
		w(uint8(s % 256))
		w(uint8(s % 256))
		w(uint8(0))
		w(uint8(0))
		w(uint16(1))
		w(uint16(32))
		w(uint32(len(images[i])))
		w(uint32(off))
		off += len(images[i])
	}
	for _, img := range images {
		b.Write(img)
	}
	return b.Bytes()
}

// ---------- the manifest ----------

// manifest is the program's manifest. Its assembly name is made from the
// brand's company and short name with everything but letters, digits and
// dots left out, as Windows requires.
func manifest(v [4]uint16, info brand.Info) string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <assemblyIdentity type="win32" name="` + assemblyName(info) + `" version="` + fmt.Sprintf("%d.%d.%d.%d", v[0], v[1], v[2], v[3]) + `" processorArchitecture="amd64"/>
  <description>` + xmlText(info.Name) + `</description>
  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3">
    <security>
      <requestedPrivileges>
        <requestedExecutionLevel level="asInvoker" uiAccess="false"/>
      </requestedPrivileges>
    </security>
  </trustInfo>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1">
    <application>
      <!-- Windows 10 and Windows 11 -->
      <supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>
    </application>
  </compatibility>
  <application xmlns="urn:schemas-microsoft-com:asm.v3">
    <windowsSettings>
      <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware>
      <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2, PerMonitor</dpiAwareness>
    </windowsSettings>
  </application>
  <dependency>
    <dependentAssembly>
      <assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/>
    </dependentAssembly>
  </dependency>
</assembly>
`
}

func assemblyName(info brand.Info) string {
	keep := func(r rune) rune {
		if r < 128 && (r == '.' || r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z') {
			return r
		}
		return -1
	}
	return strings.Map(keep, info.Company) + "." + strings.Map(keep, info.ShortName)
}

func xmlText(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

// ---------- the version details ----------

// versionInfo builds a VS_VERSIONINFO resource: fixed numbers, then the
// text Explorer shows under Properties > Details, in US English with
// Unicode text.
func versionInfo(ver string, v [4]uint16, info brand.Info) []byte {
	ms := func(a, b uint16) uint32 { return uint32(a)<<16 | uint32(b) }
	var fixed bytes.Buffer
	for _, x := range []uint32{
		0xFEEF04BD, 0x00010000, // signature, structure version
		ms(v[0], v[1]), ms(v[2], v[3]), // file version
		ms(v[0], v[1]), ms(v[2], v[3]), // product version
		0x3F, 0, // flags mask, flags
		0x00040004, // VOS_NT_WINDOWS32
		1, 0,       // VFT_APP, no subtype
		0, 0, // date
	} {
		binary.Write(&fixed, binary.LittleEndian, x)
	}
	strs := [][2]string{
		{"CompanyName", info.Company},
		{"FileDescription", info.Name},
		{"FileVersion", ver},
		{"InternalName", "keepsake"},
		{"LegalCopyright", info.Copyright},
		{"OriginalFilename", "keepsake.exe"},
		{"ProductName", info.Name},
		{"ProductVersion", ver},
	}
	var table [][]byte
	for _, kv := range strs {
		table = append(table, node(kv[0], 1, utf16z(kv[1]), uint16(len(utf16.Encode([]rune(kv[1])))+1)))
	}
	stringInfo := node("StringFileInfo", 1, nil, 0, node("040904B0", 1, nil, 0, table...))
	var tr bytes.Buffer
	binary.Write(&tr, binary.LittleEndian, [2]uint16{0x0409, 0x04B0})
	varInfo := node("VarFileInfo", 1, nil, 0, node("Translation", 0, tr.Bytes(), uint16(tr.Len())))
	return node("VS_VERSION_INFO", 0, fixed.Bytes(), uint16(fixed.Len()), stringInfo, varInfo)
}

// node is one block of a version resource: its length, its value's length
// (in characters for text, bytes otherwise), its type (1 text, 0 binary),
// its name, its value and its children, each starting on a 4-byte
// boundary.
func node(key string, typ uint16, value []byte, valueLen uint16, children ...[]byte) []byte {
	var b bytes.Buffer
	b.Write(make([]byte, 6))
	b.Write(utf16z(key))
	pad4(&b)
	b.Write(value)
	for _, c := range children {
		pad4(&b)
		b.Write(c)
	}
	out := b.Bytes()
	binary.LittleEndian.PutUint16(out[0:], uint16(len(out)))
	binary.LittleEndian.PutUint16(out[2:], valueLen)
	binary.LittleEndian.PutUint16(out[4:], typ)
	return out
}

func utf16z(s string) []byte {
	var b bytes.Buffer
	for _, u := range utf16.Encode([]rune(s)) {
		binary.Write(&b, binary.LittleEndian, u)
	}
	b.Write([]byte{0, 0})
	return b.Bytes()
}

func pad4(b *bytes.Buffer) {
	for b.Len()%4 != 0 {
		b.WriteByte(0)
	}
}

// ---------- the .syso (COFF object) ----------

// Resource types.
const (
	rtIcon      = 3
	rtGroupIcon = 14
	rtVersion   = 16
	rtManifest  = 24
)

const langEnglishUS = 0x0409

type resource struct {
	typ, id uint16
	data    []byte
}

type resources []resource

func (r *resources) add(typ, id uint16, data []byte) {
	*r = append(*r, resource{typ, id, data})
}

// coff lays the resources out as Windows expects them in a .rsrc section
// (a three-level directory: type, then id, then language, then the data)
// and wraps that in a COFF object for x64 that the Go linker can include.
// Each data entry holds the data's place in the section; a relocation
// tells the linker to turn that into an address in the finished exe.
func (r resources) coff() []byte {
	sort.Slice(r, func(i, j int) bool {
		if r[i].typ != r[j].typ {
			return r[i].typ < r[j].typ
		}
		return r[i].id < r[j].id
	})
	var types []uint16
	byType := map[uint16][]resource{}
	for _, x := range r {
		if len(byType[x.typ]) == 0 {
			types = append(types, x.typ)
		}
		byType[x.typ] = append(byType[x.typ], x)
	}

	// Sizes of each part, to know every offset before writing.
	dirSize := func(entries int) int { return 16 + 8*entries }
	rootSize := dirSize(len(types))
	idDirs, langDirs := 0, 0
	for _, t := range types {
		idDirs += dirSize(len(byType[t]))
		langDirs += dirSize(1) * len(byType[t])
	}
	entriesStart := rootSize + idDirs + langDirs
	dataStart := entriesStart + 16*len(r)

	var sec bytes.Buffer
	w := func(v any) { binary.Write(&sec, binary.LittleEndian, v) }
	dir := func(entries int) {
		w(uint32(0)) // characteristics
		w(uint32(0)) // time stamp
		w(uint16(0)) // major version
		w(uint16(0)) // minor version
		w(uint16(0)) // named entries
		w(uint16(entries))
	}
	const subdir = 0x80000000

	// Root: one entry per type, pointing at its id directory.
	dir(len(types))
	off := rootSize
	for _, t := range types {
		w(uint32(t))
		w(uint32(off) | subdir)
		off += dirSize(len(byType[t]))
	}
	// Id directories: one entry per resource, pointing at its language
	// directory.
	langOff := rootSize + idDirs
	for _, t := range types {
		dir(len(byType[t]))
		for _, x := range byType[t] {
			w(uint32(x.id))
			w(uint32(langOff) | subdir)
			langOff += dirSize(1)
		}
	}
	// Language directories: one entry each, pointing at its data entry.
	entry := entriesStart
	for range r {
		dir(1)
		w(uint32(langEnglishUS))
		w(uint32(entry))
		entry += 16
	}
	// Data entries, then the data, each on an 8-byte boundary.
	var relocs []uint32
	dataOff := dataStart
	var places []int
	for _, x := range r {
		dataOff = (dataOff + 7) &^ 7
		places = append(places, dataOff)
		relocs = append(relocs, uint32(sec.Len()))
		w(uint32(dataOff)) // place in the section; relocated to an address
		w(uint32(len(x.data)))
		w(uint32(0)) // code page
		w(uint32(0))
		dataOff += len(x.data)
	}
	for i, x := range r {
		for sec.Len() < places[i] {
			sec.WriteByte(0)
		}
		sec.Write(x.data)
	}
	for sec.Len()%8 != 0 {
		sec.WriteByte(0)
	}

	// The COFF object: header, one section header, the section, its
	// relocations, then a symbol table with the section's own symbol.
	const (
		headerSize            = 20
		sectionHeaderSize     = 40
		relocSize             = 10
		imageRelAMD64Addr32NB = 3
	)
	rawStart := headerSize + sectionHeaderSize
	relocStart := rawStart + sec.Len()
	symStart := relocStart + relocSize*len(relocs)

	var o bytes.Buffer
	ow := func(v any) { binary.Write(&o, binary.LittleEndian, v) }
	ow(uint16(0x8664)) // x64
	ow(uint16(1))      // sections
	ow(uint32(0))      // time stamp: none, so builds repeat exactly
	ow(uint32(symStart))
	ow(uint32(1)) // symbols
	ow(uint16(0)) // optional header size
	ow(uint16(0)) // characteristics

	o.Write([]byte(".rsrc\x00\x00\x00"))
	ow(uint32(0)) // virtual size
	ow(uint32(0)) // virtual address
	ow(uint32(sec.Len()))
	ow(uint32(rawStart))
	ow(uint32(relocStart))
	ow(uint32(0)) // line numbers
	ow(uint16(len(relocs)))
	ow(uint16(0))
	ow(uint32(0x40000040)) // initialised data, readable

	o.Write(sec.Bytes())
	for _, at := range relocs {
		ow(at)
		ow(uint32(0)) // symbol 0: the section
		ow(uint16(imageRelAMD64Addr32NB))
	}
	o.Write([]byte(".rsrc\x00\x00\x00"))
	ow(uint32(0)) // value
	ow(uint16(1)) // section number
	ow(uint16(0)) // type
	ow(uint8(3))  // storage class: static
	ow(uint8(0))  // auxiliary symbols
	ow(uint32(4)) // string table: just its own length
	return o.Bytes()
}
