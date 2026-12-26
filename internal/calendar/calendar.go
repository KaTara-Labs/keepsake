// Package calendar works out the Calendar page and the opening banner
// (v0.16.0) from three kinds of date about each friend:
//
//   - Yours: the Rezday the user typed in the friend's "Your notes",
//     read with the Ask line's date reader (package profile).
//   - Anniversary*: the friend's first talking day, repeated every year
//     from the first anniversary on (never on the day itself).
//   - Guess from chat ?: the date the friend's rezday mentions name most
//     often. Never a fact; never in the banner.
//
// It only works dates out: it reads no file and saves nothing. Names
// never go to the log; the callers log counts only.
package calendar

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"keepsake/internal/parser"
	"keepsake/internal/profile"
	"keepsake/internal/region"
)

// The three kinds, in the order a day lists them.
const (
	Yours       = "yours"
	Anniversary = "anniversary"
	Guess       = "guess"
)

var kindOrder = map[string]int{Yours: 0, Anniversary: 1, Guess: 2}

// MonthDay is a day of the year with no year.
type MonthDay struct {
	Month int `json:"month"`
	Day   int `json:"day"`
}

// Label is "Mar 5".
//
// It follows this computer's region (v0.23.0): "5 Mar" where dates are
// written day first, "Mar 5" elsewhere.
func (d MonthDay) Label() string {
	m := time.Month(d.Month).String()[:3]
	if region.Get().Order == parser.OrderDMY {
		return strconv.Itoa(d.Day) + " " + m
	}
	return m + " " + strconv.Itoa(d.Day)
}

// GuessDate is one friend's guess from chat: the date most often named
// in their rezday lines, and its other reading when every mention of it
// could also be read day first ("3/5" is Mar 5 or May 3).
type GuessDate struct {
	MonthDay
	Or *MonthDay `json:"or,omitempty"`
}

// Friend is what the Calendar knows about one Friends row.
type Friend struct {
	Key       string
	Name      string
	Rezday    string     // what the user typed, "" when nothing
	FirstTalk string     // "YYYY-MM-DD", "" when there is no talking day
	Guess     *GuessDate // nil when there is none (or Rezday is typed)
}

// Entry is one chip on one day.
type Entry struct {
	Kind string `json:"kind"`
	Key  string `json:"key"`
	Name string `json:"name"`
	Date string `json:"date"` // the day it shows on, "YYYY-MM-DD"
	// Feb29 is set when the date is February 29 and the year has none,
	// so it shows on February 28 labelled "(Feb 29)".
	Feb29 bool `json:"feb29,omitempty"`
	// Years: for Yours, the years since the year typed (0 when no year
	// was typed); for an anniversary, which one it is (1, 2, ...).
	Years int `json:"years,omitempty"`
	// ReadAs is set for Yours when the typed text could also be read day
	// first: the reading used ("Mar 5").
	ReadAs string `json:"readAs,omitempty"`
	// Or is the other reading of a guess ("May 3").
	Or string `json:"or,omitempty"`
}

// Unread is a typed rezday the date reader cannot read as a month and a
// day.
type Unread struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Text string `json:"text"`
}

// Typed is a typed rezday as read: the month and day, the year when one
// was typed, and the reading used when the text could also be day first.
type Typed struct {
	MonthDay
	Year   int
	ReadAs string
}

// ReadRezday reads what the user typed in the Rezday field with the Ask
// line's date reader: "Mar 5", "March 5th", "5 Mar 2009", "2009-03-05",
// "3/5". The first date in the text is used. ok is false when the text
// holds no month and day the reader knows.
//
// A number date that reads two ways ("3/5") is read the way this
// computer writes dates (v0.23.0): day first (3 May) where the region
// writes the day first, else month first (Mar 5), as before. ReadAs says
// which reading was used.
func ReadRezday(text string) (Typed, bool) {
	dates := profile.Dates(text)
	if len(dates) == 0 {
		return Typed{}, false
	}
	g := dates[0]
	if g.Or != nil && region.Get().Order == parser.OrderDMY {
		g = profile.Guess{Month: g.Or.Month, Day: g.Or.Day, Year: g.Or.Year, Or: &g, Words: g.Words}
	}
	t := Typed{MonthDay: MonthDay{g.Month, g.Day}, Year: g.Year}
	if g.Or != nil {
		t.ReadAs = t.MonthDay.Label()
	}
	return t, true
}

// PickGuess picks one friend's guess from the dates their rezday lines
// name, in the order the lines were said (oldest first): the month and
// day named most often, ties going to the one named first. A "3/5" counts
// as Mar 5, its month-first reading; the guess keeps "or May 3" only when
// every mention of it was such a number date. Years are ignored. Nil when
// there are no dates.
func PickGuess(dates []profile.Guess) *GuessDate {
	type tally struct {
		n, first int
		or       *MonthDay
		sure     bool // one mention could only be read this way
	}
	seen := map[MonthDay]*tally{}
	for i, g := range dates {
		md := MonthDay{g.Month, g.Day}
		t := seen[md]
		if t == nil {
			t = &tally{first: i}
			seen[md] = t
		}
		t.n++
		if g.Or == nil {
			t.sure = true
		} else if t.or == nil {
			t.or = &MonthDay{g.Or.Month, g.Or.Day}
		}
	}
	var best *GuessDate
	bestN, bestFirst := 0, 0
	for md, t := range seen {
		if t.n > bestN || (t.n == bestN && t.first < bestFirst) {
			best, bestN, bestFirst = &GuessDate{MonthDay: md}, t.n, t.first
			if !t.sure {
				best.Or = t.or
			}
		}
	}
	return best
}

// Leap reports whether a year has a February 29.
func Leap(year int) bool { return year%4 == 0 && (year%100 != 0 || year%400 == 0) }

// on places a month and day in a year: February 29 goes on February 28
// when the year has none.
func on(year int, md MonthDay) (string, bool) {
	feb29 := md.Month == 2 && md.Day == 29 && !Leap(year)
	d := md.Day
	if feb29 {
		d = 28
	}
	return time.Date(year, time.Month(md.Month), d, 12, 0, 0, 0, time.UTC).Format("2006-01-02"), feb29
}

// inYear is every entry of every friend that falls in one year.
func inYear(friends []Friend, year int) []Entry {
	var out []Entry
	for _, f := range friends {
		if strings.TrimSpace(f.Rezday) != "" {
			if t, ok := ReadRezday(f.Rezday); ok {
				e := Entry{Kind: Yours, Key: f.Key, Name: f.Name, ReadAs: t.ReadAs}
				e.Date, e.Feb29 = on(year, t.MonthDay)
				if t.Year > 0 && year > t.Year {
					e.Years = year - t.Year
				}
				out = append(out, e)
			}
		} else if f.Guess != nil {
			e := Entry{Kind: Guess, Key: f.Key, Name: f.Name}
			e.Date, e.Feb29 = on(year, f.Guess.MonthDay)
			if f.Guess.Or != nil {
				e.Or = f.Guess.Or.Label()
			}
			out = append(out, e)
		}
		if first, err := time.Parse("2006-01-02", f.FirstTalk); err == nil && year > first.Year() {
			e := Entry{Kind: Anniversary, Key: f.Key, Name: f.Name, Years: year - first.Year()}
			e.Date, e.Feb29 = on(year, MonthDay{int(first.Month()), first.Day()})
			out = append(out, e)
		}
	}
	return out
}

// Sort puts entries in date order; on one day Yours first, then
// anniversaries, then guesses, each by name.
func Sort(es []Entry) {
	sort.SliceStable(es, func(i, j int) bool {
		a, b := es[i], es[j]
		if a.Date != b.Date {
			return a.Date < b.Date
		}
		if kindOrder[a.Kind] != kindOrder[b.Kind] {
			return kindOrder[a.Kind] < kindOrder[b.Kind]
		}
		if x, y := strings.ToLower(a.Name), strings.ToLower(b.Name); x != y {
			return x < y
		}
		return a.Key < b.Key
	})
}

// Month is every entry of one month, in date order.
func Month(friends []Friend, year, month int) []Entry {
	prefix := time.Date(year, time.Month(month), 1, 12, 0, 0, 0, time.UTC).Format("2006-01")
	var out []Entry
	for _, e := range inYear(friends, year) {
		if strings.HasPrefix(e.Date, prefix) {
			out = append(out, e)
		}
	}
	Sort(out)
	if out == nil {
		out = []Entry{}
	}
	return out
}

// Unreadable lists the typed rezdays the date reader cannot read, by name.
func Unreadable(friends []Friend) []Unread {
	out := []Unread{}
	for _, f := range friends {
		if strings.TrimSpace(f.Rezday) == "" {
			continue
		}
		if _, ok := ReadRezday(f.Rezday); !ok {
			out = append(out, Unread{Key: f.Key, Name: f.Name, Text: f.Rezday})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// BannerDays is how many days after today the opening banner looks:
// today and the next 7 days.
const BannerDays = 7

// BannerName is one typed rezday in the banner, and when it is.
type BannerName struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	When string `json:"when"` // "today", "tomorrow", "Saturday", "next Thursday"
	Date string `json:"date"`
}

// Banner is what the opening banner says: the typed rezdays by name and
// the anniversaries as a count. Guesses are never in it.
type Banner struct {
	Rezdays       []BannerName `json:"rezdays"`
	Anniversaries int          `json:"anniversaries"`
}

// Empty reports whether there is nothing to show, so no banner at all.
func (b Banner) Empty() bool { return len(b.Rezdays) == 0 && b.Anniversaries == 0 }

// MakeBanner works out the banner for today (the computer's own date):
// what falls from today to BannerDays days later, both included.
func MakeBanner(friends []Friend, today time.Time) Banner {
	start := time.Date(today.Year(), today.Month(), today.Day(), 12, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 0, BannerDays)
	from, to := start.Format("2006-01-02"), end.Format("2006-01-02")
	var es []Entry
	for y := start.Year(); y <= end.Year(); y++ {
		for _, e := range inYear(friends, y) {
			if e.Date >= from && e.Date <= to {
				es = append(es, e)
			}
		}
	}
	Sort(es)
	b := Banner{Rezdays: []BannerName{}}
	for _, e := range es {
		switch e.Kind {
		case Yours:
			d, _ := time.Parse("2006-01-02", e.Date)
			b.Rezdays = append(b.Rezdays, BannerName{Key: e.Key, Name: e.Name, Date: e.Date, When: when(int(d.Sub(start).Hours()/24+0.5), d.Weekday())})
		case Anniversary:
			b.Anniversaries++
		}
	}
	return b
}

// when says how far off a day is, in words.
func when(days int, wd time.Weekday) string {
	switch {
	case days == 0:
		return "today"
	case days == 1:
		return "tomorrow"
	case days < 7:
		return wd.String()
	}
	return "next " + wd.String()
}
