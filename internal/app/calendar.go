package app

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"sort"
	"time"

	"keepsake/internal/calendar"
	"keepsake/internal/index"
	"keepsake/internal/profile"
	"keepsake/internal/profiles"
	"keepsake/internal/query"
	"keepsake/internal/sorting"
)

// The Calendar page and the opening banner (v0.16.0). Both only read: the
// typed rezdays come from profiles.json, the anniversaries from the
// index's talking days, the guesses from the Rezday button's own search.
// Nothing is saved and no file is written, except the banner's two small
// settings (its switch and the day Not today was pressed), which go in the
// settings file. Logs get counts and timings only.

// CalendarPerson is a friend named on the Calendar or the banner, with
// what the page needs to open their profile.
type CalendarPerson struct {
	index.Person
	Picture string `json:"picture,omitempty"`
}

// CalendarView is one month of the Calendar.
type CalendarView struct {
	Year    int                       `json:"year"`
	Month   int                       `json:"month"`
	Today   string                    `json:"today"` // this computer's date, "YYYY-MM-DD"
	Entries []calendar.Entry          `json:"entries"`
	Unread  []calendar.Unread         `json:"unread"`
	People  map[string]CalendarPerson `json:"people"`
	Friends int                       `json:"friends"` // Friends rows for the avatar on screen
}

// BannerView is the opening banner; Show is false when there is nothing
// to show, the switch is off, or Not today was pressed today.
type BannerView struct {
	Show bool `json:"show"`
	calendar.Banner
	People map[string]CalendarPerson `json:"people"`
}

// calendarCounts are what one Calendar or banner worked out, for the log.
type calendarCounts struct {
	friends, typed, candidates, searched, guesses int
	guessMs                                       int64
	cached                                        bool
}

// calendarFriends gathers what the Calendar knows about every Friends row
// of one avatar ("" for all). Guesses are worked out only when guesses is
// true (never for the banner).
func (a *App) calendarFriends(avatar string, guesses bool) ([]calendar.Friend, map[string]index.Person, calendarCounts, error) {
	var n calendarCounts
	lists, err := a.Lists(avatar)
	if err != nil {
		return nil, nil, n, err
	}
	var rows []index.Person
	byKey := map[string]index.Person{}
	for _, p := range lists.Rows {
		if p.Place == sorting.Friends {
			rows = append(rows, p)
			byKey[p.Key] = p
		}
	}
	n.friends = len(rows)
	entries, _, err := a.profilesStore().Entries()
	if err != nil && !profiles.IsDamaged(err) {
		return nil, nil, n, err
	}
	st := profiles.Derive(entries)
	ix := a.Index()
	first, err := ix.FirstTalks(rows, avatar)
	if err != nil {
		return nil, nil, n, err
	}
	friends := make([]calendar.Friend, 0, len(rows))
	var needGuess []int
	for _, row := range rows {
		f := calendar.Friend{Key: row.Key, Name: row.Name, Rezday: typedRezday(row, st), FirstTalk: first[row.Key]}
		if f.Rezday != "" {
			n.typed++
		} else {
			needGuess = append(needGuess, len(friends))
		}
		friends = append(friends, f)
	}
	if guesses && len(needGuess) > 0 {
		start := time.Now()
		if err := a.guesses(ix, rows, friends, needGuess, avatar, &n); err != nil {
			return nil, nil, n, err
		}
		n.guessMs = time.Since(start).Milliseconds()
	}
	return friends, byKey, n, nil
}

// typedRezday is the Rezday a row's notes hold: the row's own, else the
// first one in a row joined into it (the same order the profile page lists
// them).
func typedRezday(row index.Person, st profiles.State) string {
	if r := st.Rezday(row.Key); r != "" {
		return r
	}
	for _, j := range rowKeys(row) {
		if r := st.Rezday(j.Key); r != "" {
			return r
		}
	}
	return ""
}

// guesses fills in the "Guess from chat" of the friends at need (indexes
// into friends, which match rows). One search finds every line of the
// avatar that says a rezday word; each friend's Rezday button searches are
// then worked out from those lines in memory, with the same rules and
// limits (index.RezScope, cardsOf, rezdayMax), so the guess is exactly
// what that button would find, from one search instead of several per
// friend. The guesses are kept until the index or the rows change.
func (a *App) guesses(ix *index.Index, rows []index.Person, friends []calendar.Friend, need []int, avatar string, n *calendarCounts) error {
	stats, err := ix.Stats()
	if err != nil {
		return err
	}
	stamp := guessStamp(avatar, stats.Lines, rows)
	a.mu.Lock()
	cached := a.calGuesses
	a.mu.Unlock()
	if cached == nil || cached.stamp != stamp {
		lines, err := ix.Find(profile.Query(), index.Filters{Avatar: avatar}, 1<<30)
		if err != nil {
			return err
		}
		// Most new lines say nothing about a rezday: the same lines and the
		// same rows give the same guesses (v1.2.7).
		from := guessFromStamp(avatar, lines, rows)
		if cached != nil && cached.from == from {
			same := *cached
			same.stamp = stamp
			cached = &same
			n.cached = true
		} else {
			all, cands, searched := guessAll(lines, rows)
			cached = &guessCache{stamp: stamp, from: from, guesses: all, candidates: cands, searched: searched}
		}
		a.mu.Lock()
		a.calGuesses = cached
		a.mu.Unlock()
	} else {
		n.cached = true
	}
	n.candidates, n.searched = cached.candidates, cached.searched
	for _, i := range need {
		if g := cached.guesses[rows[i].Key]; g != nil {
			friends[i].Guess = g
			n.guesses++
		}
	}
	return nil
}

// guessCache is the last guesses worked out, and what they were worked
// out from.
type guessCache struct {
	stamp      string // see guessStamp
	from       string // see guessFromStamp
	guesses    map[string]*calendar.GuessDate
	candidates int // lines with a rezday word and a date
	searched   int // friends one of them is about
}

// guessStamp says what the guesses depend on: the avatar, the index's
// lines and every Friends row's chats, nicknames and first-name switch.
func guessStamp(avatar string, lines int, rows []index.Person) string {
	h := sha256.New()
	fmt.Fprintf(h, "%q %d\n", avatar, lines)
	for _, r := range rows {
		fmt.Fprintf(h, "%q %q %q %v %v\n", r.Key, r.Name, r.FirstName, r.Nicknames, r.NoFirst)
		for _, m := range r.Members {
			fmt.Fprintf(h, " %q %q", m.Type, m.Key)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// guessFromStamp says what they are really worked out from: the rows, and
// the lines that say a rezday word.
func guessFromStamp(avatar string, lines []index.Line, rows []index.Person) string {
	h := sha256.New()
	w := bufio.NewWriter(h)
	fmt.Fprintln(w, guessStamp(avatar, 0, rows))
	for _, l := range lines {
		fmt.Fprintf(w, "%+v\n", l)
	}
	w.Flush()
	return hex.EncodeToString(h.Sum(nil))
}

// guessAll works out every friend's guess from the lines that say a rezday
// word, newest first.
func guessAll(lines []index.Line, rows []index.Person) (guesses map[string]*calendar.GuessDate, candidates, searchedRows int) {
	out := map[string]*calendar.GuessDate{}
	dates := make([]bool, len(lines)) // says a rezday word and names a date
	var dated []index.Line
	for i, l := range lines {
		if profile.Kind(l.Text) == "rezday" && len(profile.Dates(l.Text)) > 0 {
			dates[i] = true
			dated = append(dated, l)
		}
	}
	searched, cands := 0, len(dated)
	if cands == 0 {
		return out, 0, 0
	}
	// Most friends have no line with a date at all. They are passed over
	// by looking through those few lines only.
	all, few := index.NewRezLines(lines), index.NewRezLines(dated)
	for _, row := range rows {
		groups := index.MentionGroups(row, row.Nicknames, row.NoFirst)
		scope := index.NewRezScope(row, groups)
		any := false
		few.Each(scope, func(int, int) { any = true })
		if !any {
			continue
		}
		// The lines of each search, newest first, as the button reads them.
		found := make([][]index.Line, len(groups)+1)
		any = false
		all.Each(scope, func(i, w int) {
			if len(found[w]) <= rezdayRead {
				found[w] = append(found[w], lines[i])
				any = any || dates[i]
			}
		})
		if !any {
			continue
		}
		searched++
		var cards []AskCard
		for w, ls := range found {
			note := ""
			if w > 0 {
				note = groupNote(groups[w-1])
			}
			c, _ := cardsOf(ls, w == 0, note)
			cards = append(cards, c...)
		}
		if len(cards) > rezdayMax {
			cards = cards[:rezdayMax]
		}
		if g := guessFrom(cards); g != nil {
			out[row.Key] = g
		}
	}
	return out, cands, searched
}

// guessFrom picks the guess from the Rezday button's cards: the dates of
// its "Possible rezday" cards, in the order they were said.
func guessFrom(cards []AskCard) *calendar.GuessDate {
	var withDates []AskCard
	for _, c := range cards {
		if len(c.dates) > 0 && len(c.Lines) > 0 {
			withDates = append(withDates, c)
		}
	}
	sort.SliceStable(withDates, func(i, j int) bool { return index.Older(withDates[i].Lines[0], withDates[j].Lines[0]) })
	var dates []profile.Guess
	for _, c := range withDates {
		dates = append(dates, c.dates...)
	}
	return calendar.PickGuess(dates)
}

// people are the rows the page may open from the Calendar or the banner.
func (a *App) people(byKey map[string]index.Person, keys []string) map[string]CalendarPerson {
	out := map[string]CalendarPerson{}
	var rows []index.Person
	for _, k := range keys {
		if _, done := out[k]; done {
			continue
		}
		if p, ok := byKey[k]; ok {
			out[k] = CalendarPerson{Person: p}
			rows = append(rows, p)
		}
	}
	for k, pic := range a.Pictures(rows) {
		p := out[k]
		p.Picture = pic
		out[k] = p
	}
	return out
}

var errMonth = &query.Error{Msg: "Unknown month."}

// Calendar works out one month of the Calendar for one avatar ("" for
// all). year and month 0 mean the month of now; now is this computer's
// local time.
func (a *App) Calendar(avatar string, year, month int, now time.Time) (CalendarView, error) {
	start := time.Now()
	if year == 0 && month == 0 {
		year, month = now.Year(), int(now.Month())
	}
	if year < 1 || year > 9999 || month < 1 || month > 12 {
		return CalendarView{}, errMonth
	}
	friends, byKey, n, err := a.calendarFriends(avatar, true)
	if err != nil {
		return CalendarView{}, err
	}
	v := CalendarView{Year: year, Month: month, Today: now.Format("2006-01-02"), Friends: n.friends,
		Entries: calendar.Month(friends, year, month), Unread: calendar.Unreadable(friends)}
	var keys []string
	kinds := map[string]int{}
	for _, e := range v.Entries {
		keys = append(keys, e.Key)
		kinds[e.Kind]++
	}
	for _, u := range v.Unread {
		keys = append(keys, u.Key)
	}
	v.People = a.people(byKey, keys)
	if a.lookOnly {
		return v, nil
	}
	// Counts and times only, for test reports.
	log.Printf("calendar: opened in %d ms (%d friends, %d typed rezdays, %d not readable; this month %d yours, %d anniversaries, %d guesses; guesses %d ms%s: %d candidate lines, %d friends with one, %d with a guess)",
		time.Since(start).Milliseconds(), n.friends, n.typed, len(v.Unread), kinds[calendar.Yours], kinds[calendar.Anniversary], kinds[calendar.Guess],
		n.guessMs, map[bool]string{true: " (kept from before)"}[n.cached], n.candidates, n.searched, n.guesses)
	return v, nil
}

// RezdayBanner works out the opening banner for today (now is this
// computer's local time), for every avatar.
func (a *App) RezdayBanner(now time.Time) (BannerView, error) {
	s := a.Config().Settings
	v := BannerView{Banner: calendar.Banner{Rezdays: []calendar.BannerName{}}, People: map[string]CalendarPerson{}}
	if s.RezdayBannerOff || s.RezdayBannerNotToday == now.Format("2006-01-02") {
		return v, nil
	}
	friends, byKey, _, err := a.calendarFriends("", false)
	if err != nil {
		return v, err
	}
	v.Banner = calendar.MakeBanner(friends, now)
	v.Show = !v.Empty()
	var keys []string
	for _, r := range v.Rezdays {
		keys = append(keys, r.Key)
	}
	v.People = a.people(byKey, keys)
	log.Printf("rezday banner: %d rezdays, %d anniversaries this week", len(v.Rezdays), v.Anniversaries)
	return v, nil
}

// SetRezdayBanner turns the opening banner on or off (the Settings
// switch).
func (a *App) SetRezdayBanner(on bool) error {
	if a.Config().Settings.RezdayBannerOff == !on {
		return nil
	}
	return a.switchTo(func(c *Config) { c.Settings.RezdayBannerOff = !on })
}

// RezdayBannerNotToday hides the banner for the rest of today (now is
// this computer's local time).
func (a *App) RezdayBannerNotToday(now time.Time) error {
	day := now.Format("2006-01-02")
	if a.Config().Settings.RezdayBannerNotToday == day {
		return nil
	}
	return a.switchTo(func(c *Config) { c.Settings.RezdayBannerNotToday = day })
}
