package travel

import (
	"reflect"
	"testing"
	"time"
)

// groupOf builds one trip at the given time in loc, the way the Trips
// list does, and returns the group it falls in, seen from now.
func groupOf(t *testing.T, at, now time.Time, loc *time.Location) string {
	t.Helper()
	seen := map[string][]Visit{"ivo_lark": {{At: at, Title: "Quay, Lantern Isle"}}}
	trips, _ := Build(seen, []string{"ivo_lark"}, State{}, nil, loc)
	if len(trips) != 1 {
		t.Fatalf("%d trips", len(trips))
	}
	GroupTrips(trips, Today(now, loc), false)
	return trips[0].Group
}

// TestDayGroupsMidnightAndClockChanges: the group goes by calendar days
// in local time, so a minute either side of midnight changes it, and a
// 23 or 25 hour day changes nothing.
func TestDayGroupsMidnightAndClockChanges(t *testing.T) {
	loc, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Skip("no time zone data:", err)
	}
	at := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04:05", s, loc)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	cases := []struct {
		name, trip, now, want string
	}{
		{"a second before midnight is yesterday's", "2026-12-05 23:59:59", "2026-12-06 00:00:30", GroupYesterday},
		{"a second after midnight is today's", "2026-12-06 00:00:01", "2026-12-06 00:00:30", GroupToday},
		{"midnight itself is the new day", "2026-12-06 00:00:00", "2026-12-06 23:59:59", GroupToday},
		{"two days back is a day group", "2026-12-04 12:00:00", "2026-12-06 00:00:30", "d:2026-12-04"},
		{"six days back is still a day group", "2026-11-30 23:59:59", "2026-12-06 00:00:30", "d:2026-11-30"},
		{"seven days back is its month", "2026-11-29 23:59:59", "2026-12-06 00:00:30", "m:2026-11"},
		{"older in this month is this month", "2026-12-01 09:00:00", "2026-12-20 09:00:00", "m:2026-12"},
		{"a day after today (clock changed) has its own group", "2026-12-07 09:00:00", "2026-12-06 09:00:00", "d:2026-12-07"},
		// Spring: 29 March 2026 has 23 hours. 23 hours after the trip it
		// is already the next calendar day.
		{"spring: 23 h later is yesterday", "2026-03-28 23:30:00", "2026-03-29 23:30:00", GroupYesterday},
		{"spring: the short day's first minutes", "2026-03-29 00:30:00", "2026-03-30 00:10:00", GroupYesterday},
		{"spring: same short day", "2026-03-29 00:30:00", "2026-03-29 23:59:00", GroupToday},
		// Autumn: 25 October 2026 has 25 hours. 25 h 40 min after a trip
		// late on the 24th it is two calendar days on.
		{"autumn: the long day is one day", "2026-10-25 00:30:00", "2026-10-25 23:59:00", GroupToday},
		{"autumn: after the long day", "2026-10-25 00:30:00", "2026-10-26 00:10:00", GroupYesterday},
		{"autumn: two days on", "2026-10-24 23:30:00", "2026-10-26 00:10:00", "d:2026-10-24"},
	}
	for _, c := range cases {
		if got := groupOf(t, at(c.trip).UTC(), at(c.now), loc); got != c.want {
			t.Errorf("%s: %s seen at %s is in %q, want %q", c.name, c.trip, c.now, got, c.want)
		}
	}
	// The hour the clocks go back happens twice: both are the same day.
	first := time.Date(2026, 10, 25, 0, 30, 0, 0, time.UTC)  // 01:30 BST
	second := time.Date(2026, 10, 25, 1, 30, 0, 0, time.UTC) // 01:30 GMT
	now := time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC)
	if a, b := groupOf(t, first, now, loc), groupOf(t, second, now, loc); a != GroupToday || b != GroupToday {
		t.Errorf("the repeated hour: %q and %q", a, b)
	}
}

func TestDayGroupBadDay(t *testing.T) {
	if k, kind := DayGroup("2026-13-40", "2026-12-06"); k != "m:2026-13" || kind != GroupMonth {
		t.Errorf("bad day: %q %q", k, kind)
	}
	if k, _ := DayGroup("", "2026-12-06"); k != "m:" {
		t.Errorf("empty day: %q", k)
	}
}

// TestOpenGroups: open until about OpenRows trips show; everything open
// while a search or filter is on.
func TestOpenGroups(t *testing.T) {
	cases := []struct {
		counts   []int
		filtered bool
		want     []bool
	}{
		{nil, false, []bool{}},
		{[]int{3, 5, 30, 10, 20}, false, []bool{true, true, true, true, false}},
		{[]int{3, 5, 32, 10}, false, []bool{true, true, true, false}},
		{[]int{100, 2, 1}, false, []bool{true, false, false}},
		{[]int{100, 2, 1}, true, []bool{true, true, true}},
		{[]int{0, 0}, false, []bool{true, true}},
	}
	for _, c := range cases {
		if got := OpenGroups(c.counts, c.filtered); !reflect.DeepEqual(got, c.want) && !(len(got) == 0 && len(c.want) == 0) {
			t.Errorf("%v filtered %v: %v, want %v", c.counts, c.filtered, got, c.want)
		}
	}
}

// TestGroupTrips: counts over the whole list, list order, and each trip
// marked with its group.
func TestGroupTrips(t *testing.T) {
	mk := func(day string, n int) []Trip {
		out := make([]Trip, n)
		for i := range out {
			out[i] = Trip{Day: day}
		}
		return out
	}
	var trips []Trip
	for _, p := range []struct {
		day string
		n   int
	}{{"2026-12-06", 2}, {"2026-12-05", 30}, {"2026-12-03", 9}, {"2026-11-28", 4}, {"2026-11-02", 3}, {"2026-10-31", 5}} {
		trips = append(trips, mk(p.day, p.n)...)
	}
	g := GroupTrips(trips, "2026-12-06", false)
	want := []Group{
		{Key: "today", Kind: GroupToday, Day: "2026-12-06", Count: 2, Open: true},
		{Key: "yesterday", Kind: GroupYesterday, Day: "2026-12-05", Count: 30, Open: true},
		{Key: "d:2026-12-03", Kind: GroupDay, Day: "2026-12-03", Count: 9, Open: true},
		{Key: "m:2026-11", Kind: GroupMonth, Month: "2026-11", Count: 7, Open: false},
		{Key: "m:2026-10", Kind: GroupMonth, Month: "2026-10", Count: 5, Open: false},
	}
	if !reflect.DeepEqual(g, want) {
		t.Errorf("groups:\n%+v\nwant\n%+v", g, want)
	}
	if trips[0].Group != "today" || trips[40].Group != "d:2026-12-03" || trips[len(trips)-1].Group != "m:2026-10" {
		t.Errorf("marks: %q %q %q", trips[0].Group, trips[40].Group, trips[len(trips)-1].Group)
	}
	if g := GroupTrips(nil, "2026-12-06", false); g == nil || len(g) != 0 {
		t.Errorf("no trips: %v", g)
	}
}

func TestPinnedAndActive(t *testing.T) {
	var trips []Trip
	for i := range 14 {
		trips = append(trips, Trip{Key: string(rune('a' + i)), Pinned: i != 3})
	}
	ten, n := Pinned(trips, PinnedShown)
	all, n2 := Pinned(trips, 0)
	if len(ten) != 10 || n != 13 || len(all) != 13 || n2 != 13 || ten[0].Key != "a" || ten[3].Key != "e" {
		t.Errorf("pinned: %d of %d, all %d", len(ten), n, len(all))
	}
	if none, n := Pinned(nil, PinnedShown); none == nil || n != 0 {
		t.Errorf("none: %v %d", none, n)
	}
	for _, c := range []struct {
		f    Filter
		want bool
	}{
		{Filter{}, false}, {Filter{Hidden: "all"}, false}, {Filter{Text: "  "}, false},
		{Filter{Text: "quay"}, true}, {Filter{Since: "2026-01-01"}, true}, {Filter{Until: "2026-01-01"}, true},
		{Filter{Pinned: true}, true}, {Filter{Hidden: "only"}, true},
	} {
		if c.f.Active() != c.want {
			t.Errorf("%+v: %v", c.f, !c.want)
		}
	}
}
