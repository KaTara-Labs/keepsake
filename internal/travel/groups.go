package travel

import (
	"strings"
	"time"
)

// Day groups on the Trips list (v0.19.0, T 2026-12-06), like Firestorm's
// own teleport history: Today, Yesterday, a group for each of the five
// days before, then one per month. Which group a trip falls in goes by
// its local day (Trip.Day) and today's local day, counted in calendar
// days, never in hours: a trip at 23:59 is yesterday's a minute after
// midnight, and a clock change (a 23 or 25 hour day) moves nothing.

// Group kinds.
const (
	GroupToday     = "today"
	GroupYesterday = "yesterday"
	GroupDay       = "day"   // one of the five days before yesterday, or a day after today
	GroupMonth     = "month" // older: one group per month
)

// DayGroups is how many days (today included) have a group of their own
// before the month groups start: today, yesterday and five more, a week.
const DayGroups = 7

// OpenRows is the open/folded rule: groups start open, in order, until
// about this many trips are showing; the rest start folded.
const OpenRows = 40

// Group is one header on the Trips list.
type Group struct {
	Key   string `json:"key"`             // "today", "yesterday", "d:YYYY-MM-DD" or "m:YYYY-MM"
	Kind  string `json:"kind"`            // GroupToday and the rest
	Day   string `json:"day,omitempty"`   // the local day, for today, yesterday and day groups
	Month string `json:"month,omitempty"` // "YYYY-MM", for month groups
	Count int    `json:"count"`           // trips in the group, across every page
	Open  bool   `json:"open"`            // starts open
}

// Today is now's local day in loc.
func Today(now time.Time, loc *time.Location) string {
	if loc == nil {
		loc = time.Local
	}
	return now.In(loc).Format("2006-01-02")
}

// daysBetween counts calendar days from day to today (negative when day
// is later). Both are read as dates, so the count is the same whatever
// the clock did in between.
func daysBetween(day, today string) (int, bool) {
	d, err := time.Parse("2006-01-02", day)
	if err != nil {
		return 0, false
	}
	t, err := time.Parse("2006-01-02", today)
	if err != nil {
		return 0, false
	}
	return int(t.Sub(d).Hours() / 24), true
}

// DayGroup is the group a trip of the given local day falls in, seen from
// today (both "YYYY-MM-DD"): its key and kind. A day after today (the
// computer's clock was changed) gets a day group of its own, so it is
// never hidden among older trips.
func DayGroup(day, today string) (key, kind string) {
	n, ok := daysBetween(day, today)
	switch {
	case !ok:
		if len(day) >= 7 {
			return "m:" + day[:7], GroupMonth
		}
		return "m:", GroupMonth
	case n == 0:
		return GroupToday, GroupToday
	case n == 1:
		return GroupYesterday, GroupYesterday
	case n < 0 || n < DayGroups:
		return "d:" + day, GroupDay
	}
	return "m:" + day[:7], GroupMonth
}

// OpenGroups is the open/folded rule for groups of the given sizes, in
// list order: the first is always open, and each next one too while
// fewer than OpenRows trips are showing above it. While a search or a
// filter is on, every group (each holds a match) is open.
func OpenGroups(counts []int, filtered bool) []bool {
	open := make([]bool, len(counts))
	shown := 0
	for i, n := range counts {
		if filtered || i == 0 || shown < OpenRows {
			open[i] = true
			shown += n
		}
	}
	return open
}

// GroupTrips sets each trip's Group and returns the groups in list order
// (trips newest first), with their counts and whether each starts open.
func GroupTrips(trips []Trip, today string, filtered bool) []Group {
	var groups []Group
	at := map[string]int{}
	for i := range trips {
		key, kind := DayGroup(trips[i].Day, today)
		trips[i].Group = key
		j, ok := at[key]
		if !ok {
			g := Group{Key: key, Kind: kind}
			if kind == GroupMonth {
				g.Month = key[2:]
			} else {
				g.Day = trips[i].Day
			}
			j = len(groups)
			at[key] = j
			groups = append(groups, g)
		}
		groups[j].Count++
	}
	counts := make([]int, len(groups))
	for i, g := range groups {
		counts[i] = g.Count
	}
	for i, o := range OpenGroups(counts, filtered) {
		groups[i].Open = o
	}
	if groups == nil {
		groups = []Group{}
	}
	return groups
}

// Active reports whether the filter narrows the list (a search, dates,
// pinned only or only hidden trips), as the page counts it.
func (f Filter) Active() bool {
	return strings.TrimSpace(f.Text) != "" || f.Since != "" || f.Until != "" || f.Pinned || f.Hidden == "only"
}

// PinnedShown is how many pinned trips the Pinned group shows before
// "Show all pinned".
const PinnedShown = 10

// Pinned returns the pinned trips among trips (newest first, as given),
// at most limit of them (0 for all), and how many there are.
func Pinned(trips []Trip, limit int) ([]Trip, int) {
	out := []Trip{}
	n := 0
	for _, t := range trips {
		if !t.Pinned {
			continue
		}
		n++
		if limit <= 0 || len(out) < limit {
			out = append(out, t)
		}
	}
	return out, n
}
