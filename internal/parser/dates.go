package parser

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Dates and times from anywhere (v0.23.0).
//
// Firestorm and the Second Life Viewer write "[2026/12/14 20:42]" or
// "[2026/12/14 2:18 PM]", which the stamps in parser.go read. Other viewers,
// and other settings, write other shapes: 12-hour clocks with "p.m.", a dot
// between hour and minute, and dates day first or month first
// ("[14/12/2026 20:42]", "[12-14-26 8.42 p.m.]"). Those are read here.
//
// Two promises keep what is archived already exactly as it is:
//
//   - A file is read with the shapes below only up to its first line in one
//     of the shapes earlier versions read. From that line on, the file is
//     read exactly as before, so a Firestorm log (whose every message starts
//     with such a line) gives the very same entries, and a continuation line
//     that happens to start "[20.42]" stays part of its message. The choice
//     for a line depends only on the lines before it, so the first part of
//     a file still being written gives the same entries as the whole file.
//   - The day/month order of a file is never guessed line by line. A date
//     like 03/04/2026 is either settled by the file itself (rules 1 to 3 in
//     decideOrder) or left without a date (DateUnknown). Settling it later,
//     with the user's answer or this computer's region, happens in the
//     search index (package index), never in the archive. So that the
//     answer never changes a fingerprint, an entry whose date depends on
//     the order is fingerprinted by its date as written (Entry.DateKey),
//     not by the date it was read as.
//
// Not covered: month names ("14 Dec 2026"), a time before the date, and
// two-digit years written first unless the first number is above 31.

// Order is how a numeric date puts its year, month and day. The values are
// stored in this computer's settings (dateorder.json), so they must never
// change.
type Order string

// Date orders.
const (
	OrderYMD Order = "ymd" // 2026/12/14
	OrderDMY Order = "dmy" // 14/12/2026
	OrderMDY Order = "mdy" // 12/14/2026
)

// The new shapes. A date is three numbers with the same separator ("/",
// "-", "." or a space) between them; the clock has a colon or a dot between
// hour and minute, optional seconds, and an optional AM or PM in any case,
// with or without dots and a space ("PM", "pm", "p.m.", "P. M."). The date
// and the clock are parted by spaces, a comma and spaces, or a "T".
var (
	newFull = regexp.MustCompile(`^\[(\d{1,4})([/.\- ])(\d{1,2})([/.\- ])(\d{1,4})(?:,? +|T)(\d{1,2})[:.](\d{2})(?:[:.](\d{2}))? ?([AaPp]\.? ?[Mm]\.?)?\]`)
	newTime = regexp.MustCompile(`^\[(\d{1,2})[:.](\d{2})(?:[:.](\d{2}))? ?([AaPp]\.? ?[Mm]\.?)?\]`)

	// stampLike is a line that starts like a timestamp: "[" and a digit,
	// then a "]" soon after. Lines like it that no shape reads are counted
	// (UnknownStamps), so Keepsake can say it met a style it does not know.
	stampLike = regexp.MustCompile(`^\[\d[^\]\n]{0,40}\]`)
)

// StampDate is the date in a timestamp, as written.
type StampDate struct {
	Text string // the date part as written, "03/04/2026"
	Year int
	// For a year-first date, A is the month and B the day. Otherwise A
	// and B are the first two numbers, whose meaning depends on the order.
	A, B      int
	YearFirst bool
}

// In gives the date read in an order as "YYYY-MM-DD", and false when it is
// not a real date that way. A year-first date ignores o.
func (d StampDate) In(o Order) (string, bool) {
	m, day := d.A, d.B
	switch {
	case d.YearFirst:
	case o == OrderDMY:
		m, day = d.B, d.A
	case o == OrderMDY:
	default:
		return "", false
	}
	return isoDate(d.Year, m, day)
}

// Ambiguous reports whether the date reads as two different real days
// day first and month first ("03/04/2026"). "05/05/2026", "13/04/2026" and
// year-first dates are not.
func (d StampDate) Ambiguous() bool {
	if d.YearFirst {
		return false
	}
	a, okA := d.In(OrderDMY)
	b, okB := d.In(OrderMDY)
	return okA && okB && a != b
}

// Sure gives the date when its order does not matter: year first, the same
// either way, or a real date only one way. ok is false when it needs the
// order, or is not a date at all.
func (d StampDate) Sure() (string, bool) {
	if d.YearFirst {
		return d.In(OrderYMD)
	}
	a, okA := d.In(OrderDMY)
	b, okB := d.In(OrderMDY)
	switch {
	case okA && okB && a == b:
		return a, true
	case okA && !okB:
		return a, true
	case okB && !okA:
		return b, true
	}
	return "", false
}

// OrderSure gives the order the date proves on its own: day first when
// only that reads as a real date (13/04/2026), month first when only that
// does (04/13/2026), and "" otherwise.
func (d StampDate) OrderSure() Order {
	if d.YearFirst {
		return ""
	}
	_, okA := d.In(OrderDMY)
	_, okB := d.In(OrderMDY)
	switch {
	case okA && !okB:
		return OrderDMY
	case okB && !okA:
		return OrderMDY
	}
	return ""
}

func isoDate(y, m, d int) (string, bool) {
	if m < 1 || m > 12 || d < 1 || d > 31 || y < 1 || y > 9999 {
		return "", false
	}
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	if t.Day() != d {
		return "", false // 31 April, 29 February in a year without it
	}
	return t.Format("2006-01-02"), true
}

// ReadStampDate reads the date in a stored timestamp (Entry.Stamp, the text
// inside "[ ]"). ok is false for a stamp in the shapes earlier versions read
// (their dates are always year first and stored as written) and for a stamp
// without a date.
func ReadStampDate(stamp string) (StampDate, bool) {
	line := "[" + stamp + "]"
	if stampFull.MatchString(line) || stampTime.MatchString(line) {
		return StampDate{}, false
	}
	m := newFull.FindStringSubmatch(line)
	if m == nil {
		return StampDate{}, false
	}
	return stampDate(m)
}

// MayNeedOrder is a quick test, for every line indexed, that rules out
// the stamps whose date never needs a day/month order: year first ("2026/
// 11/14 20:42", four digits first) and time only ("20:42", "8:42 PM").
// Only a stamp it lets through is worth ReadStampDate.
func MayNeedOrder(stamp string) bool {
	if len(stamp) < 6 || stamp[1] == ':' || stamp[2] == ':' {
		return false
	}
	for i := 0; i < 4; i++ {
		if stamp[i] < '0' || stamp[i] > '9' {
			return true
		}
	}
	return false
}

// NeedsOrder reports whether a stored timestamp holds a date that reads
// as two different days, so its day/month order has to come from outside
// the line.
func NeedsOrder(stamp string) bool {
	if !MayNeedOrder(stamp) {
		return false
	}
	d, ok := ReadStampDate(stamp)
	return ok && d.Ambiguous()
}

// stampDate builds the date from newFull's groups: 1, 3 and 5 are the
// numbers, 2 and 4 the separators, which must be the same.
func stampDate(m []string) (StampDate, bool) {
	if m[2] != m[4] {
		return StampDate{}, false
	}
	g1, g2, g3 := m[1], m[3], m[5]
	n1, _ := strconv.Atoi(g1)
	n2, _ := strconv.Atoi(g2)
	n3, _ := strconv.Atoi(g3)
	text := g1 + m[2] + g2 + m[2] + g3
	switch {
	case len(g1) == 3 || len(g3) == 3:
		return StampDate{}, false
	case len(g1) == 4 && len(g3) <= 2:
		return StampDate{Text: text, Year: n1, A: n2, B: n3, YearFirst: true}, true
	case len(g1) == 4:
		return StampDate{}, false
	case len(g3) == 4:
		return StampDate{Text: text, Year: n3, A: n1, B: n2}, true
	case len(g1) == 2 && n1 > 31:
		// "26/12/14": a first number no day or month can be is a year.
		return StampDate{Text: text, Year: twoDigitYear(n1), A: n2, B: n3, YearFirst: true}, true
	case len(g3) == 2:
		return StampDate{Text: text, Year: twoDigitYear(n3), A: n1, B: n2}, true
	}
	return StampDate{}, false // a one-digit year is no year
}

// twoDigitYear reads a two-digit year: 00 to 69 are 2000 to 2069, 70 to 99
// are 1970 to 1999. Second Life opened in 2003, so no chat log is older
// than that; the split only has to be fixed, so the same text always gives
// the same date on every computer and in every year.
func twoDigitYear(y int) int {
	if y < 70 {
		return 2000 + y
	}
	return 1900 + y
}

// clockOf is clock for the new shapes: the AM/PM may carry dots and a space.
func clockOf(h, m, s, ampm string) (string, bool) {
	ampm = strings.NewReplacer(".", "", " ", "").Replace(ampm)
	return clock(h, m, s, ampm)
}

// parseNewStamp reads a line's timestamp in one of the new shapes. A line
// with a date gives its StampDate too; the entry's Date is filled in later,
// once the file's order is known (decideOrder).
func parseNewStamp(body string) (Entry, *StampDate, bool) {
	if m := newFull.FindStringSubmatch(body); m != nil {
		t, ok := clockOf(m[6], m[7], m[8], m[9])
		if !ok {
			return Entry{}, nil, false
		}
		d, ok := stampDate(m)
		if !ok {
			return Entry{}, nil, false
		}
		if _, sure := d.Sure(); !sure && !d.Ambiguous() {
			return Entry{}, nil, false // no real date either way
		}
		return Entry{
			Stamp: m[0][1 : len(m[0])-1], Time: t, DateSource: DateUnknown,
			Text: strings.TrimLeft(body[len(m[0]):], " \t"),
		}, &d, true
	}
	if m := newTime.FindStringSubmatch(body); m != nil {
		t, ok := clockOf(m[1], m[2], m[3], m[4])
		if !ok {
			return Entry{}, nil, false
		}
		return Entry{
			Stamp: m[0][1 : len(m[0])-1], Time: t, DateSource: DateUnknown,
			Text: strings.TrimLeft(body[len(m[0]):], " \t"),
		}, nil, true
	}
	return Entry{}, nil, false
}

// decideOrder settles the day/month order of one file from the file alone,
// using its dates in the new shapes (dates, aligned with entries; nil for
// an entry without one). The rules, in order:
//
//  1. A date that is a real date only one way decides it (13/04/2026 is
//     day first; 04/13/2026 month first; 31/04 is no date month first
//     either). An order some date of the file cannot be is out.
//  2. Log lines run in time order: an order that makes the dates and times
//     go backwards anywhere in the file is out, if the other does not.
//  3. The date in the file's name (hint): an order under which some line
//     falls on that day (or month) wins, if the other gives none.
//
// It answers "" when the file does not settle it. Rules 4 to 6 (the same
// avatar folder's other files, this computer's region, the user's answer)
// need more than one file and are applied in the search index.
func decideOrder(entries []Entry, dates []*StampDate, hint string) Order {
	any := false
	possible := map[Order]bool{OrderDMY: true, OrderMDY: true}
	for _, d := range dates {
		if d == nil || d.YearFirst {
			continue
		}
		if d.Ambiguous() {
			any = true
		}
		for o := range possible {
			if _, ok := d.In(o); !ok {
				possible[o] = false
			}
		}
	}
	if !any {
		return "" // every date is sure by itself; no order is needed
	}
	switch {
	case possible[OrderDMY] && !possible[OrderMDY]:
		return OrderDMY
	case possible[OrderMDY] && !possible[OrderDMY]:
		return OrderMDY
	case !possible[OrderDMY] && !possible[OrderMDY]:
		return "" // the file mixes orders; only lines sure by themselves get a date
	}

	forward := func(o Order) bool {
		prev := ""
		for i, d := range dates {
			if d == nil {
				continue
			}
			day, _ := d.In(o)
			k := day + " " + entries[i].Time
			if k < prev {
				return false
			}
			prev = k
		}
		return true
	}
	if a, b := forward(OrderDMY), forward(OrderMDY); a != b {
		if a {
			return OrderDMY
		}
		return OrderMDY
	}

	if hint != "" {
		hits := func(o Order) bool {
			for _, d := range dates {
				if d == nil || d.YearFirst {
					continue
				}
				if day, _ := d.In(o); strings.HasPrefix(day, hint) {
					return true
				}
			}
			return false
		}
		if a, b := hits(OrderDMY), hits(OrderMDY); a != b {
			if a {
				return OrderDMY
			}
			return OrderMDY
		}
	}
	return ""
}

// applyDates fills in Date for the entries with a date in a new shape, now
// that the file's order (o, perhaps "") is known. A date that needs the
// order and has none is left out (DateUnknown): never a confident wrong
// date. An entry whose date depends on the order gets DateKey "~", so its
// fingerprint follows the date as written in its stamp.
func applyDates(entries []Entry, dates []*StampDate, o Order) {
	for i, d := range dates {
		if d == nil {
			continue
		}
		e := &entries[i]
		if !d.YearFirst {
			e.DateKey = "~"
		}
		if day, ok := d.Sure(); ok {
			e.Date, e.DateSource = day, DateWritten
			continue
		}
		if day, ok := d.In(o); ok && o != "" {
			e.Date, e.DateSource = day, DateWritten
		}
	}
}

// UnknownStamps counts the physical lines of a parsed file that start like
// a timestamp ("[" and a digit, then "]") but were not read as one: a date
// or time style Keepsake does not know yet. stamped counts the lines that
// were read as one. Counts only; the lines themselves are never logged.
func UnknownStamps(entries []Entry) (unknown, stamped int) {
	for _, e := range entries {
		lines := strings.SplitAfter(e.Raw, "\n")
		for j, l := range lines {
			if l == "" {
				continue
			}
			if j == 0 && e.Kind != KindRaw {
				stamped++
				continue
			}
			if j == 0 {
				l = strings.TrimPrefix(l, "\uFEFF")
			}
			if stampLike.MatchString(l) {
				unknown++
			}
		}
	}
	return unknown, stamped
}

// ManyUnknown says whether a file's count of lines in an unknown style is
// worth telling the user about: at least 20 such lines, and at least as
// many as the lines that were read.
func ManyUnknown(unknown, stamped int) bool { return unknown >= 20 && unknown >= stamped }
