package calendar

import (
	"os"
	"reflect"
	"testing"
	"time"

	"keepsake/internal/parser"
	"keepsake/internal/profile"
	"keepsake/internal/region"
)

// TestMain reads number dates month first, whatever the computer running
// the tests says (v0.23.0: typed rezdays follow the region).
func TestMain(m *testing.M) {
	region.Override(region.Info{Order: parser.OrderMDY})
	os.Exit(m.Run())
}

// A computer that writes the day first reads a typed "3/5" as 3 May, and
// an ISO date the same everywhere.
func TestReadRezdayDayFirstRegion(t *testing.T) {
	defer region.Override(region.Info{Order: parser.OrderDMY})()
	for _, c := range []struct {
		text   string
		md     MonthDay
		readAs string
	}{
		{"3/5", MonthDay{5, 3}, "3 May"}, // said the region's way
		{"13/5", MonthDay{5, 13}, ""},
		{"2009-03-05", MonthDay{3, 5}, ""},
		{"Mar 5", MonthDay{3, 5}, ""},
	} {
		got, ok := ReadRezday(c.text)
		if !ok || got.MonthDay != c.md || got.ReadAs != c.readAs {
			t.Errorf("ReadRezday(%q) = %+v, %v; want %v %q", c.text, got, ok, c.md, c.readAs)
		}
	}
}

func TestReadRezday(t *testing.T) {
	for _, c := range []struct {
		text   string
		ok     bool
		md     MonthDay
		year   int
		readAs string
	}{
		{"Mar 5", true, MonthDay{3, 5}, 0, ""},
		{"March 5th", true, MonthDay{3, 5}, 0, ""},
		{"5 Mar 2009", true, MonthDay{3, 5}, 2009, ""},
		{"3/5", true, MonthDay{3, 5}, 0, "Mar 5"}, // could be 3 May: say which reading
		{"13/5", true, MonthDay{5, 13}, 0, ""},    // only one reading
		{"5/5", true, MonthDay{5, 5}, 0, ""},      // both readings are the same day
		{"  dec 24  ", true, MonthDay{12, 24}, 0, ""},
		{"Feb 29", true, MonthDay{2, 29}, 0, ""},
		{"2009-03-05", true, MonthDay{3, 5}, 2009, ""},
		{"sometime in spring", false, MonthDay{}, 0, ""},
		{"31st of Feb", false, MonthDay{}, 0, ""},
		{"", false, MonthDay{}, 0, ""},
	} {
		got, ok := ReadRezday(c.text)
		if ok != c.ok || got.MonthDay != c.md || got.Year != c.year || got.ReadAs != c.readAs {
			t.Errorf("ReadRezday(%q) = %+v, %v; want %v %d %q, %v", c.text, got, ok, c.md, c.year, c.readAs, c.ok)
		}
	}
}

func g(month, day int, or ...int) profile.Guess {
	x := profile.Guess{Month: month, Day: day}
	if len(or) == 2 {
		x.Or = &profile.Guess{Month: or[0], Day: or[1]}
	}
	return x
}

func TestPickGuess(t *testing.T) {
	if PickGuess(nil) != nil {
		t.Error("no dates gave a guess")
	}
	// The date named most often wins, years ignored.
	got := PickGuess([]profile.Guess{g(4, 1), g(3, 5), {Month: 3, Day: 5, Year: 2009}})
	if got == nil || got.MonthDay != (MonthDay{3, 5}) || got.Or != nil {
		t.Errorf("most often: %+v", got)
	}
	// A tie goes to the one named first.
	got = PickGuess([]profile.Guess{g(7, 9), g(3, 5), g(3, 5), g(7, 9)})
	if got == nil || got.MonthDay != (MonthDay{7, 9}) {
		t.Errorf("tie: %+v", got)
	}
	// "3/5" alone: Mar 5, or May 3.
	got = PickGuess([]profile.Guess{g(3, 5, 5, 3)})
	if got == nil || got.MonthDay != (MonthDay{3, 5}) || got.Or == nil || *got.Or != (MonthDay{5, 3}) {
		t.Errorf("3/5: %+v", got)
	}
	// "3/5" and "March 5": only one reading is left.
	got = PickGuess([]profile.Guess{g(3, 5, 5, 3), g(3, 5)})
	if got == nil || got.Or != nil {
		t.Errorf("3/5 and March 5: %+v", got)
	}
}

// friends are made-up friends covering every case the brief lists.
func friends() []Friend {
	return []Friend{
		{Key: "alta finch", Name: "Alta Finch", Rezday: "Dec 24"},
		// A guess on the same day as Alta's rezday, and a second
		// anniversary.
		{Key: "bryn hale", Name: "Bryn Hale", FirstTalk: "2024-12-09", Guess: &GuessDate{MonthDay: MonthDay{12, 24}}},
		// A rezday with a year, and a first anniversary.
		{Key: "cass wren", Name: "Cass Wren", Rezday: "5 Dec 2009", FirstTalk: "2025-12-28"},
		// The first talking day itself is not an anniversary.
		{Key: "dara moss", Name: "Dara Moss", FirstTalk: "2026-12-17"},
		// Feb 29, typed and as a first talking day.
		{Key: "eli penn", Name: "Eli Penn", Rezday: "Feb 29"},
		{Key: "fern lowe", Name: "Fern Lowe", FirstTalk: "2024-02-29"},
		// Typed but not readable: listed, and no guess even though there
		// is one (the typed rezday always wins).
		{Key: "gale orr", Name: "Gale Orr", Rezday: "sometime in spring", Guess: &GuessDate{MonthDay: MonthDay{12, 3}}},
		// "3/5" typed, and "3/5" guessed.
		{Key: "hal ives", Name: "Hal Ives", Rezday: "3/5"},
		{Key: "ines roe", Name: "Ines Roe", Guess: &GuessDate{MonthDay: MonthDay{3, 5}, Or: &MonthDay{5, 3}}},
		// Typed and guessed: only Yours shows.
		{Key: "juno vale", Name: "Juno Vale", Rezday: "Dec 12", Guess: &GuessDate{MonthDay: MonthDay{12, 20}}},
		// No talking day, no rezday, no guess: nothing at all.
		{Key: "kit lane", Name: "Kit Lane"},
		// Four entries on one day.
		{Key: "lark day", Name: "Lark Day", Rezday: "Dec 24"},
		{Key: "moss bell", Name: "Moss Bell", FirstTalk: "2020-12-24"},
	}
}

func TestMonth(t *testing.T) {
	got := Month(friends(), 2026, 12)
	want := []Entry{
		{Kind: Yours, Key: "cass wren", Name: "Cass Wren", Date: "2026-12-05", Years: 17},
		{Kind: Anniversary, Key: "bryn hale", Name: "Bryn Hale", Date: "2026-12-09", Years: 2},
		{Kind: Yours, Key: "juno vale", Name: "Juno Vale", Date: "2026-12-12"},
		{Kind: Yours, Key: "alta finch", Name: "Alta Finch", Date: "2026-12-24"},
		{Kind: Yours, Key: "lark day", Name: "Lark Day", Date: "2026-12-24"},
		{Kind: Anniversary, Key: "moss bell", Name: "Moss Bell", Date: "2026-12-24", Years: 6},
		{Kind: Guess, Key: "bryn hale", Name: "Bryn Hale", Date: "2026-12-24"},
		{Kind: Anniversary, Key: "cass wren", Name: "Cass Wren", Date: "2026-12-28", Years: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("December 2026:\n got %+v\nwant %+v", got, want)
	}
	// Dara's first talking day (Dec 17, 2026) shows from 2027 on.
	if got := Month(friends(), 2027, 12); !hasEntry(got, Anniversary, "dara moss", "2027-12-17", 1) {
		t.Errorf("Dara's first anniversary is missing: %+v", got)
	}
	if got := Month(friends(), 2025, 12); hasEntry(got, Anniversary, "cass wren", "2025-12-28", 0) {
		t.Error("an anniversary shows on the first talking day itself")
	}

	// Feb 29 in a year without one shows on Feb 28, marked.
	feb := Month(friends(), 2026, 2)
	wantFeb := []Entry{
		{Kind: Yours, Key: "eli penn", Name: "Eli Penn", Date: "2026-02-28", Feb29: true},
		{Kind: Anniversary, Key: "fern lowe", Name: "Fern Lowe", Date: "2026-02-28", Feb29: true, Years: 2},
	}
	if !reflect.DeepEqual(feb, wantFeb) {
		t.Errorf("February 2026:\n got %+v\nwant %+v", feb, wantFeb)
	}
	leap := Month(friends(), 2028, 2)
	wantLeap := []Entry{
		{Kind: Yours, Key: "eli penn", Name: "Eli Penn", Date: "2028-02-29"},
		{Kind: Anniversary, Key: "fern lowe", Name: "Fern Lowe", Date: "2028-02-29", Years: 4},
	}
	if !reflect.DeepEqual(leap, wantLeap) {
		t.Errorf("February 2028:\n got %+v\nwant %+v", leap, wantLeap)
	}

	// "3/5" typed is read as Mar 5 and says so; "3/5" guessed keeps "or
	// May 3".
	mar := Month(friends(), 2026, 3)
	wantMar := []Entry{
		{Kind: Yours, Key: "hal ives", Name: "Hal Ives", Date: "2026-03-05", ReadAs: "Mar 5"},
		{Kind: Guess, Key: "ines roe", Name: "Ines Roe", Date: "2026-03-05", Or: "May 3"},
	}
	if !reflect.DeepEqual(mar, wantMar) {
		t.Errorf("March 2026:\n got %+v\nwant %+v", mar, wantMar)
	}
	if may := Month(friends(), 2026, 5); len(may) != 0 {
		t.Errorf("the other reading made an entry of its own: %+v", may)
	}
	// An empty month is an empty list, not nil.
	if got := Month(nil, 2026, 7); got == nil || len(got) != 0 {
		t.Errorf("empty month: %#v", got)
	}
}

func hasEntry(es []Entry, kind, key, date string, years int) bool {
	for _, e := range es {
		if e.Kind == kind && e.Key == key && e.Date == date && (years == 0 || e.Years == years) {
			return true
		}
	}
	return false
}

func TestUnreadable(t *testing.T) {
	fs := append(friends(), Friend{Key: "ada fox", Name: "Ada Fox", Rezday: "31st of Feb"})
	got := Unreadable(fs)
	want := []Unread{{Key: "ada fox", Name: "Ada Fox", Text: "31st of Feb"}, {Key: "gale orr", Name: "Gale Orr", Text: "sometime in spring"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if got := Unreadable(nil); got == nil || len(got) != 0 {
		t.Errorf("nobody: %#v", got)
	}
}

func day(s string) time.Time {
	d, err := time.ParseInLocation("2006-01-02 15:04", s, time.Local)
	if err != nil {
		panic(err)
	}
	return d
}

func TestBanner(t *testing.T) {
	fs := []Friend{
		{Key: "a", Name: "Today Friend", Rezday: "Dec 3"},
		{Key: "b", Name: "Tomorrow Friend", Rezday: "Dec 4"},
		{Key: "c", Name: "Saturday Friend", Rezday: "Dec 5"},
		{Key: "d", Name: "Week Friend", Rezday: "Dec 10"},     // today + 7: in
		{Key: "e", Name: "Too Late Friend", Rezday: "Dec 11"}, // today + 8: out
		{Key: "f", Name: "Guess Friend", Guess: &GuessDate{MonthDay: MonthDay{12, 4}}},
		{Key: "g", Name: "Anniv One", FirstTalk: "2025-12-06"},
		{Key: "h", Name: "Anniv Two", FirstTalk: "2019-12-10"},
		{Key: "i", Name: "Anniv Late", FirstTalk: "2019-12-11"},
		{Key: "j", Name: "Anniv Itself", FirstTalk: "2026-12-03"}, // the day itself: none
	}
	b := MakeBanner(fs, day("2026-12-03 23:59")) // a Thursday
	want := []BannerName{
		{Key: "a", Name: "Today Friend", When: "today", Date: "2026-12-03"},
		{Key: "b", Name: "Tomorrow Friend", When: "tomorrow", Date: "2026-12-04"},
		{Key: "c", Name: "Saturday Friend", When: "Saturday", Date: "2026-12-05"},
		{Key: "d", Name: "Week Friend", When: "next Thursday", Date: "2026-12-10"},
	}
	if !reflect.DeepEqual(b.Rezdays, want) || b.Anniversaries != 2 {
		t.Errorf("banner:\n got %+v %d\nwant %+v 2", b.Rezdays, b.Anniversaries, want)
	}
	// Across the end of the year.
	b = MakeBanner([]Friend{{Key: "n", Name: "New Year", Rezday: "Jan 2"}, {Key: "o", Name: "Old Year", Rezday: "Dec 30"}}, day("2026-12-29 08:00"))
	if len(b.Rezdays) != 2 || b.Rezdays[0].Date != "2026-12-30" || b.Rezdays[1].Date != "2027-01-02" || b.Rezdays[1].When != "Saturday" {
		t.Errorf("year end: %+v", b.Rezdays)
	}
	// Nothing coming up, or only guesses: no banner.
	if b := MakeBanner([]Friend{{Key: "f", Name: "Guess Friend", Guess: &GuessDate{MonthDay: MonthDay{12, 4}}}}, day("2026-12-03 09:00")); !b.Empty() {
		t.Errorf("a guess made a banner: %+v", b)
	}
	if b := MakeBanner(nil, day("2026-12-03 09:00")); !b.Empty() || b.Rezdays == nil {
		t.Errorf("nobody: %+v", b)
	}
}
