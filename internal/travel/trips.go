package travel

import (
	"sort"
	"strings"
	"time"

	"keepsake/internal/textnorm"
)

// Trip is one arrival as the Travel tab shows it: what Firestorm saved,
// what Keepsake worked out (from, how long the stay was, visits to the
// region) and what the user added. Times are given in UTC (At) and in the
// computer's local time (Day, Time), which is the time the user lived it.
type Trip struct {
	Key     string `json:"key"`
	Avatar  string `json:"avatar"`
	At      string `json:"at"` // UTC, RFC 3339
	Day     string `json:"day"`
	Time    string `json:"time"`
	Weekday int    `json:"weekday"` // 0 is Sunday, local
	Hour    int    `json:"hour"`    // local
	Parcel  string `json:"parcel"`
	Region  string `json:"region"`
	Pos     [3]int `json:"pos"`
	Grid    [2]int `json:"grid"`
	Link    string `json:"link,omitempty"`
	From    *From  `json:"from,omitempty"`
	// StaySec is the time to the avatar's next arrival, -1 for the last
	// one: approximate (a logout or a failed teleport makes it wrong).
	StaySec  int      `json:"staySec"`
	Visits   int      `json:"visits"` // arrivals in this region, for the avatars shown
	Details  Details  `json:"details"`
	Pictures []string `json:"pictures"`
	Pinned   bool     `json:"pinned,omitempty"`
	Hidden   bool     `json:"hidden,omitempty"`
	// Guess are the people who may have been there, worked out from the
	// logs (v0.19.1, "guessing using logs"), leaving out the people in
	// Details.With and in NotWith. They are never saved.
	Guess []Guess `json:"guess,omitempty"`
	// NotWith are the people the user said were not on this trip: their
	// guesses are not shown again.
	NotWith []string `json:"notWith,omitempty"`
	// Group is the day group the Trips list shows it under (GroupTrips),
	// set only on the list's pages.
	Group string `json:"group,omitempty"`

	at        time.Time
	guessAll  []Guess // every guess, settled ones too (see ApplyGuesses)
	regionKey string
	fold      string // what the search box looks in, folded
}

// From is where a hop started: from the chat line (How "chat") or typed
// by the user (How "you", which always wins).
type From struct {
	Region string `json:"region"`
	Pos    [3]int `json:"pos,omitempty"`
	HasPos bool   `json:"hasPos,omitempty"`
	How    string `json:"how"`
}

// RegionSum is a region's visits among the trips shown.
type RegionSum struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
	First string `json:"first"` // local day
	Last  string `json:"last"`
}

// RegionKey folds a region's name for counting: case and accents aside.
func RegionKey(region string) string { return textnorm.Fold(strings.TrimSpace(region)) }

// Build makes the trips of the given avatars from what travel.json keeps
// (seen), the user's changes (st) and the matched chat origins (by trip
// key), newest first. loc is the computer's time zone.
func Build(seen map[string][]Visit, avatars []string, st State, origins map[string]Origin, loc *time.Location) ([]Trip, map[string]RegionSum) {
	if loc == nil {
		loc = time.Local
	}
	var out []Trip
	for _, av := range avatars {
		vs := seen[av]
		for i, v := range vs {
			k := TripKey(av, v)
			parcel, region := SplitTitle(v.Title)
			lt := v.At.In(loc)
			t := Trip{
				Key: k, Avatar: av, At: v.At.UTC().Format(time.RFC3339Nano),
				Day: lt.Format("2006-01-02"), Time: lt.Format("15:04"), Weekday: int(lt.Weekday()), Hour: lt.Hour(),
				Parcel: parcel, Region: region, Pos: v.Local(), Grid: v.Grid(), StaySec: -1,
				Details: st.Details[k], Pictures: st.Pictures[k], Pinned: st.Pinned[k], Hidden: st.Hidden[k], NotWith: st.NotWith[k],
				at: v.At, regionKey: RegionKey(region),
			}
			if t.Pictures == nil {
				t.Pictures = []string{}
			}
			t.Link = MapLink(region, t.Pos[0], t.Pos[1], t.Pos[2])
			if i+1 < len(vs) {
				t.StaySec = int(vs[i+1].At.Sub(v.At) / time.Second)
			}
			switch {
			case t.Details.Origin != "":
				t.From = &From{Region: t.Details.Origin, How: "you"}
			default:
				if o, ok := origins[k]; ok {
					t.From = &From{Region: o.Region, Pos: o.Pos, HasPos: o.HasPos, How: "chat"}
				}
			}
			d := t.Details
			parts := []string{parcel, region, d.Name, d.Notes, strings.Join(d.Tags, " "), strings.Join(d.With, " ")}
			if t.From != nil {
				parts = append(parts, t.From.Region)
			}
			t.fold = textnorm.Fold(strings.Join(parts, "\n"))
			out = append(out, t)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].at.Equal(out[j].at) {
			return out[i].at.After(out[j].at)
		}
		return out[i].Key < out[j].Key
	})
	regions := map[string]RegionSum{}
	for i := len(out) - 1; i >= 0; i-- { // oldest first
		t := out[i]
		if t.regionKey == "" {
			continue
		}
		r := regions[t.regionKey]
		if r.Count == 0 {
			r.Name, r.First = t.Region, t.Day
		}
		r.Count++
		r.Last = t.Day
		regions[t.regionKey] = r
	}
	for i := range out {
		out[i].Visits = regions[out[i].regionKey].Count
	}
	return out, regions
}

// Filter is what the Travel tab's search tools ask for.
type Filter struct {
	Text   string // matches parcel, region, name, notes, tags, people and origin
	Since  string // local day, "" for no limit
	Until  string
	Pinned bool   // pinned only
	Hidden string // "" or "hide": leave hidden trips out; "only": only them; "all": both
}

// Apply keeps the trips that fit, in the same order.
func (f Filter) Apply(trips []Trip) []Trip {
	words := strings.Fields(textnorm.Fold(f.Text))
	out := make([]Trip, 0, len(trips))
	for _, t := range trips {
		switch f.Hidden {
		case "only":
			if !t.Hidden {
				continue
			}
		case "all":
		default:
			if t.Hidden {
				continue
			}
		}
		if f.Pinned && !t.Pinned {
			continue
		}
		if (f.Since != "" && t.Day < f.Since) || (f.Until != "" && t.Day > f.Until) {
			continue
		}
		ok := true
		for _, w := range words {
			if !strings.Contains(t.fold, w) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, t)
		}
	}
	return out
}

// ---------- Stats ----------

// Stats are the Travel tab's numbers and charts, all counted from
// travel.json for the avatars and dates chosen. Hidden trips are left out
// (Hidden says how many).
type Stats struct {
	Trips     int        `json:"trips"`
	Regions   int        `json:"regions"`
	First     string     `json:"first"` // local day of the first trip counted
	Last      string     `json:"last"`
	Busiest   DayCount   `json:"busiest"` // the day with most trips
	ThisMonth int        `json:"thisMonth"`
	LastMonth int        `json:"lastMonth"`
	Month     string     `json:"month"` // this month, "YYYY-MM"
	Top       []Top      `json:"top"`
	Months    []Mon      `json:"months"`
	Heat      [7][24]int `json:"heat"` // trips by local weekday (0 Sunday) and hour
	HeatMax   int        `json:"heatMax"`
	Longest   []Stay     `json:"longest"`  // stays up to MaxStay only
	Quickest  []Stay     `json:"quickest"` // likewise
	LongOut   int        `json:"longOut"`  // stays over MaxStay, not counted
	NewMonth  []Top      `json:"newMonth"` // regions first visited this month
	NewYear   []Top      `json:"newYear"`  // and this year
	NewYearN  int        `json:"newYearCount"`
	Pinned    int        `json:"pinned"`
	Noted     int        `json:"noted"` // with a name, notes, tags or people
	Pictured  int        `json:"pictured"`
	Hidden    int        `json:"hidden"`
	// People (v0.19.1) are everyone the trips counted were with: the
	// user's own With entries and the logs' guesses (High and Medium;
	// "also nearby" never counts), each counted apart so the page can
	// leave the guesses out. Most trips first.
	People []Companion `json:"people"`
	// WithYours are trips with at least one person the user entered;
	// WithGuess are trips with nobody entered but at least one guess.
	WithYours int `json:"withYours"`
	WithGuess int `json:"withGuess"`
}

// Companion is one person's trips with the user.
type Companion struct {
	Name    string `json:"name"`
	Yours   int    `json:"yours"`   // trips where the user entered them
	Guessed int    `json:"guessed"` // trips where only the logs guess them
	Last    string `json:"last"`    // local day of the last such trip
}

// DayCount is a day and its number.
type DayCount struct {
	Day   string `json:"day"`
	Count int    `json:"count"`
}

// Top is a region with its visits and last visit.
type Top struct {
	Region string `json:"region"`
	Count  int    `json:"count"`
	First  string `json:"first"`
	Last   string `json:"last"`
}

// Mon is one month of the span. Gap is a month with no trip saved inside
// the span: the viewer's history may be thin there, so it is shown as a
// gap, not as zero.
type Mon struct {
	Month string `json:"month"`
	Count int    `json:"count"`
	Gap   bool   `json:"gap,omitempty"`
}

// Stay is one trip's approximate stay.
type Stay struct {
	Key    string `json:"key"`
	Day    string `json:"day"`
	Time   string `json:"time"`
	Region string `json:"region"`
	Parcel string `json:"parcel"`
	Name   string `json:"name,omitempty"`
	Sec    int    `json:"sec"`
}

// MaxStay is the longest stay Stats counts (2026-12-05). A stay is the
// time to the next arrival, so a logout or a break from Second Life makes
// it days long; those are left out of Longest stays and Quickest hops,
// and counted in LongOut so the page can say so.
const MaxStay = 24 * 60 * 60

// TopN is how many places "Most visited places" shows.
const TopN = 8

// MakeStats counts the trips (newest first, as Build gives them). now is
// the computer's local time.
func MakeStats(trips []Trip, now time.Time) Stats {
	var s Stats
	s.Month = now.Format("2006-01")
	last := now.AddDate(0, 0, -now.Day()+1).AddDate(0, -1, 0).Format("2006-01")
	year := now.Format("2006")
	perDay := map[string]int{}
	perMonth := map[string]int{}
	type reg struct {
		Top
		firstDay string
	}
	regs := map[string]*reg{}
	var stays []Stay
	people := map[string]*Companion{}
	person := func(name string) *Companion {
		k := nameKey(name)
		c := people[k]
		if c == nil {
			c = &Companion{Name: name}
			people[k] = c
		}
		return c
	}
	for i := len(trips) - 1; i >= 0; i-- { // oldest first
		t := trips[i]
		if t.Hidden {
			s.Hidden++
			continue
		}
		s.Trips++
		if s.First == "" {
			s.First = t.Day
		}
		s.Last = t.Day
		perDay[t.Day]++
		perMonth[t.Day[:7]]++
		switch t.Day[:7] {
		case s.Month:
			s.ThisMonth++
		case last:
			s.LastMonth++
		}
		s.Heat[t.Weekday][t.Hour]++
		if t.regionKey != "" {
			r := regs[t.regionKey]
			if r == nil {
				r = &reg{Top: Top{Region: t.Region, First: t.Day}}
				regs[t.regionKey] = r
			}
			r.Count++
			r.Last = t.Day
		}
		if t.StaySec > MaxStay {
			s.LongOut++
		} else if t.StaySec >= 0 {
			stays = append(stays, Stay{Key: t.Key, Day: t.Day, Time: t.Time, Region: t.Region, Parcel: t.Parcel, Name: t.Details.Name, Sec: t.StaySec})
		}
		if t.Pinned {
			s.Pinned++
		}
		if !t.Details.Empty() && (t.Details.Name != "" || t.Details.Notes != "" || len(t.Details.Tags) > 0 || len(t.Details.With) > 0) {
			s.Noted++
		}
		if len(t.Pictures) > 0 {
			s.Pictured++
		}
		for _, n := range t.Details.With {
			c := person(n)
			c.Name = n // the user's own spelling wins (the latest)
			c.Yours++
			c.Last = t.Day
		}
		guessed := 0
		for _, g := range t.Guess {
			if g.Level == Low || hasName(t.Details.With, g.Name) {
				continue
			}
			c := person(g.Name)
			c.Guessed++
			c.Last = t.Day
			guessed++
		}
		switch {
		case len(t.Details.With) > 0:
			s.WithYours++
		case guessed > 0:
			s.WithGuess++
		}
	}
	for _, row := range s.Heat {
		for _, n := range row {
			s.HeatMax = max(s.HeatMax, n)
		}
	}
	s.Regions = len(regs)
	for d, n := range perDay {
		if n > s.Busiest.Count || (n == s.Busiest.Count && d > s.Busiest.Day) {
			s.Busiest = DayCount{Day: d, Count: n}
		}
	}
	tops := make([]Top, 0, len(regs))
	for _, r := range regs {
		tops = append(tops, r.Top)
		if r.First[:4] == year {
			s.NewYearN++
		}
	}
	sort.Slice(tops, func(i, j int) bool {
		if tops[i].Count != tops[j].Count {
			return tops[i].Count > tops[j].Count
		}
		if tops[i].Last != tops[j].Last {
			return tops[i].Last > tops[j].Last
		}
		return tops[i].Region < tops[j].Region
	})
	s.Top = tops[:min(TopN, len(tops))]
	byFirst := append([]Top(nil), tops...)
	sort.Slice(byFirst, func(i, j int) bool {
		if byFirst[i].First != byFirst[j].First {
			return byFirst[i].First > byFirst[j].First
		}
		return byFirst[i].Region < byFirst[j].Region
	})
	s.NewMonth, s.NewYear = []Top{}, []Top{}
	for _, r := range byFirst {
		if r.First[:7] == s.Month {
			s.NewMonth = append(s.NewMonth, r)
		}
		if r.First[:4] == year && len(s.NewYear) < 12 {
			s.NewYear = append(s.NewYear, r)
		}
	}
	// Every month of the span, gaps included.
	s.Months = []Mon{}
	if s.First != "" {
		m, _ := time.Parse("2006-01", s.First[:7])
		end, _ := time.Parse("2006-01", s.Last[:7])
		for !m.After(end) && len(s.Months) < 1200 {
			k := m.Format("2006-01")
			n := perMonth[k]
			s.Months = append(s.Months, Mon{Month: k, Count: n, Gap: n == 0})
			m = m.AddDate(0, 1, 0)
		}
	}
	sort.SliceStable(stays, func(i, j int) bool { return stays[i].Sec > stays[j].Sec })
	s.Longest = append([]Stay{}, stays[:min(3, len(stays))]...)
	sort.SliceStable(stays, func(i, j int) bool { return stays[i].Sec < stays[j].Sec })
	s.Quickest = append([]Stay{}, stays[:min(3, len(stays))]...)
	if s.Top == nil {
		s.Top = []Top{}
	}
	s.People = make([]Companion, 0, len(people))
	for _, c := range people {
		s.People = append(s.People, *c)
	}
	sort.Slice(s.People, func(i, j int) bool {
		a, b := s.People[i], s.People[j]
		if a.Yours+a.Guessed != b.Yours+b.Guessed {
			return a.Yours+a.Guessed > b.Yours+b.Guessed
		}
		if a.Yours != b.Yours {
			return a.Yours > b.Yours
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	return s
}
