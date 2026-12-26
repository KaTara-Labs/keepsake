// Package travel is the Travel tab (v0.19.0): where the user's avatars
// teleported to, read from Firestorm's own teleport_history.txt, kept in
// Keepsake's own append-only copy (travel.json), with the user's own names,
// notes, tags, pictures, pins and hides for each trip.
//
// Firestorm's file is only ever read: never written, moved or locked.
// Firestorm may prune it; Keepsake's copy keeps every entry it has seen.
// Nothing here goes to the network: a trip's map link is built from its
// region and position, as text.
package travel

import (
	"bytes"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"keepsake/internal/textnorm"
)

// FileName is Firestorm's file in each avatar folder.
const FileName = "teleport_history.txt"

// Limits on reading Firestorm's file. A file or line bigger than this is
// not one Firestorm wrote; a long line is counted as unreadable, a huge
// file is not read at all.
const (
	MaxFile = 32 << 20
	MaxLine = 64 << 10
)

// RegionSize is a region's side in metres.
const RegionSize = 256

// Visit is one arrival: when (UTC), where in the grid (global metres) and
// what Firestorm called the place ("parcel, region").
type Visit struct {
	At    time.Time  `json:"at"`
	Pos   [3]float64 `json:"pos"`
	Title string     `json:"title"`
}

// Key tells visits apart: the same time and position is the same visit,
// however often the file is read again.
func (v Visit) Key() string {
	return v.At.UTC().Format("2006-01-02T15:04:05.000Z") + "@" +
		strconv.FormatFloat(round2(v.Pos[0]), 'f', 2, 64) + "," +
		strconv.FormatFloat(round2(v.Pos[1]), 'f', 2, 64) + "," +
		strconv.FormatFloat(round2(v.Pos[2]), 'f', 2, 64)
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }

// Parcel and Region split the title from the right: a parcel name may
// hold commas, a region name never does. A title with no comma is taken
// as the region alone.
func (v Visit) Parcel() string { p, _ := SplitTitle(v.Title); return p }

// Region is the region's name, from the title.
func (v Visit) Region() string { _, r := SplitTitle(v.Title); return r }

// SplitTitle splits "parcel, region" at its last comma.
func SplitTitle(title string) (parcel, region string) {
	title = strings.TrimSpace(title)
	i := strings.LastIndexByte(title, ',')
	if i < 0 {
		return "", title
	}
	return strings.TrimSpace(title[:i]), strings.TrimSpace(title[i+1:])
}

// Grid is the region's place on the grid map (global metres / 256).
func (v Visit) Grid() [2]int {
	return [2]int{int(math.Floor(v.Pos[0] / RegionSize)), int(math.Floor(v.Pos[1] / RegionSize))}
}

// Local is the position inside the region, in whole metres.
func (v Visit) Local() [3]int {
	return [3]int{local(v.Pos[0]), local(v.Pos[1]), int(math.Round(v.Pos[2]))}
}

func local(f float64) int {
	m := math.Mod(f, RegionSize)
	if m < 0 {
		m += RegionSize
	}
	n := int(math.Floor(m))
	return min(n, RegionSize-1)
}

// MapLink is a maps.secondlife.com style link to a place, built as text
// from the region's name and the position in it; "" without a region.
// Nothing is fetched or opened.
func MapLink(region string, x, y, z int) string {
	if strings.TrimSpace(region) == "" {
		return ""
	}
	return fmt.Sprintf("http://maps.secondlife.com/secondlife/%s/%d/%d/%d", url.PathEscape(region), x, y, z)
}

// Parsed is what one read of Firestorm's file gave: the visits in the
// file's order, and how many lines could not be read.
type Parsed struct {
	Visits []Visit
	Bad    int
	Lines  int // lines that were not empty
}

// ParseHistory reads teleport_history.txt. It never fails: a line it
// cannot read is skipped and counted. Windows and plain line ends, a
// byte-order mark and accents are all fine; text that is not UTF-8 is
// mended rather than refused.
func ParseHistory(data []byte) Parsed {
	var p Parsed
	data = bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF"))
	for len(data) > 0 {
		line := data
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			line, data = data[:i], data[i+1:]
		} else {
			data = nil
		}
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		p.Lines++
		if len(line) > MaxLine {
			p.Bad++
			continue
		}
		v, ok := parseLine(line)
		if !ok {
			p.Bad++
			continue
		}
		p.Visits = append(p.Visits, v)
	}
	return p
}

func parseLine(line []byte) (Visit, bool) {
	s := string(line)
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "�")
	}
	val, err := parseNotation(s)
	if err != nil {
		return Visit{}, false
	}
	m, ok := val.(map[string]any)
	if !ok {
		return Visit{}, false
	}
	at, ok := m["date"].(time.Time)
	if !ok || at.Year() < 2003 || at.Year() > 9999 {
		return Visit{}, false
	}
	list, ok := m["global_pos"].([]any)
	if !ok || len(list) != 3 {
		return Visit{}, false
	}
	var v Visit
	for i, x := range list {
		f, ok := x.(float64)
		if !ok || math.IsNaN(f) || math.IsInf(f, 0) || math.Abs(f) > 1e9 {
			return Visit{}, false
		}
		v.Pos[i] = f
	}
	v.At = at
	if t, ok := m["title"].(string); ok {
		v.Title = cleanTitle(t)
	}
	return v, true
}

// cleanTitle keeps a title as plain text: accents composed, control
// characters (line breaks, tabs) made spaces. It is never read as markup.
func cleanTitle(t string) string {
	t = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return ' '
		}
		return r
	}, t)
	return strings.TrimSpace(textnorm.Compose(t))
}
