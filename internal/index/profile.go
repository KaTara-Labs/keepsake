package index

import (
	"errors"
	"slices"
	"sort"
	"time"

	"keepsake/internal/sorting"
)

// This file serves Show profile (v0.14.0): the numbers for one friend row,
// worked out from the talk rows of its IM chats (see talk.go), and the
// lines behind the Ask buttons. It only reads the index.
//
// The numbers follow the row: every IM chat in it counts (copies from
// other computers, merged rows, user-name and legacy-name forms), and a
// name split off takes its lines with it. Groups, conferences and nearby
// chat never count.
//
// A talking day is a calendar day on which both sides said something in
// the row's IMs, to one avatar: an offline message nobody answered, or a
// "hi" with no reply, is a one-sided day. With every avatar on screen, a
// day counts once however many avatars talked with them that day.

// TalkStats are the numbers about talking with one friend.
type TalkStats struct {
	TalkingDays int `json:"talkingDays"`
	// FirstMessage is the oldest day with a message from either side,
	// answered or not; Who says whose ("you", "them" or "both").
	FirstMessage string `json:"firstMessage"`
	FirstWho     string `json:"firstWho"`
	FirstTalk    string `json:"firstTalk"` // oldest talking day
	LastTalk     string `json:"lastTalk"`  // newest talking day

	ByYear  []YearCount `json:"byYear"`  // talking days per year, oldest first
	Longest Streak      `json:"longest"` // the longest run of talking days in a row
	Current Streak      `json:"current"` // the run that reaches today or yesterday, if any
	Quiet   *Quiet      `json:"quiet"`   // the longest stretch between two talking days

	// FirstSpeaker counts, over the talking days, who said something
	// first: you, them, both in the same minute, or (NoTime) not known
	// because a side's lines had no time.
	FirstSpeaker struct {
		You    int `json:"you"`
		Them   int `json:"them"`
		Same   int `json:"same"`
		NoTime int `json:"noTime"`
	} `json:"firstSpeaker"`

	// Lines (messages and emotes) from each side on every dated day, and
	// how many of them were emotes.
	YouLines   int `json:"youLines"`
	ThemLines  int `json:"themLines"`
	YouEmotes  int `json:"youEmotes"`
	ThemEmotes int `json:"themEmotes"`

	// Lines per talking day: the middle value, and the busiest day.
	TypicalDay  int    `json:"typicalDay"`
	BusiestDay  string `json:"busiestDay"`
	BusiestDayN int    `json:"busiestDayLines"`

	Weekdays [7]int  `json:"weekdays"` // talking days per weekday, Sunday first
	Hours    [24]int `json:"hours"`    // dated messages and emotes per hour of the day

	Online      int     `json:"online"`      // "is Online" notices the logs saw
	OnlineHours [24]int `json:"onlineHours"` // the same per hour of the day

	OnlyThemDays int `json:"onlyThemDays"` // days with lines from them and none from you
	OnlyYouDays  int `json:"onlyYouDays"`  // days with lines from you and none from them

	// For the profile's charts (v0.14.1), worked out from the same talking
	// days: nothing new is kept in the index.
	Months   []MonthCount `json:"months"`   // talking days per month, the ChartMonths months up to the last talking day
	Calendar Calendar     `json:"calendar"` // every day of the CalendarWeeks weeks up to the last talking day
}

// ChartMonths is how many months the "month by month" chart shows, and
// CalendarWeeks how many weeks the calendar strip shows (v0.14.1).
const (
	ChartMonths   = 18
	CalendarWeeks = 30
)

// MonthCount is the talking days of one month ("YYYY-MM").
type MonthCount struct {
	Month string `json:"month"`
	Days  int    `json:"days"`
}

// Calendar is the calendar strip: one square per day from From (a Sunday)
// up to and including the last talking day, a week per column. Lines holds
// each day's lines when it was a talking day and 0 for any other day (no
// talking day, or no logs at all: the logs cannot tell those apart).
type Calendar struct {
	From  string `json:"from,omitempty"`
	Lines []int  `json:"lines"`
}

// YearCount is the talking days of one year.
type YearCount struct {
	Year string `json:"year"`
	Days int    `json:"days"`
}

// Streak is a run of talking days in a row, first and last day included.
type Streak struct {
	Days int    `json:"days"`
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
}

// Quiet is a stretch of days with no talking day, between two that had
// one: From is the last talking day before it, To the day talking began
// again.
type Quiet struct {
	Days int    `json:"days"`
	From string `json:"from"`
	To   string `json:"to"`
}

// Coverage says how much of a friend's IM lines Keepsake could use. Every
// line is in exactly one of TalkLines, OneSidedLines, System, NoStamp,
// TimeOnly, MonthOnly and Unreadable, so those add up to Lines.
type Coverage struct {
	Lines int `json:"lines"`

	TalkLines     int `json:"talkLines"`     // put on a day that is a talking day
	OneSidedLines int `json:"oneSidedLines"` // put on a day only one side spoke
	Untimed       int `json:"untimed"`       // of those two, lines with a day but no time

	System     int `json:"system"`     // viewer notices, left out on purpose
	NoStamp    int `json:"noStamp"`    // in a log file with no timestamps at all
	TimeOnly   int `json:"timeOnly"`   // a time but no date
	MonthOnly  int `json:"monthOnly"`  // only a month
	Unreadable int `json:"unreadable"` // could not be read as a message

	// Placed is TalkLines plus OneSidedLines; Usable is Lines less System.
	// Percent is Placed of Usable, rounded down (-1 when Usable is 0).
	Placed  int `json:"placed"`
	Usable  int `json:"usable"`
	Percent int `json:"percent"`

	OneSidedDays int    `json:"oneSidedDays"`
	FirstDay     string `json:"firstDay"` // oldest day with any line
	LastDay      string `json:"lastDay"`  // newest day with any line
	Gaps         []Gap  `json:"gaps"`     // stretches of GapDays or more with no line at all
}

// GapDays is the shortest stretch with no line at all that Coverage
// lists, so a missing log is not mistaken for silence.
const GapDays = 30

// Gap is a stretch of days with no line at all, first and last included.
type Gap struct {
	From string `json:"from"`
	To   string `json:"to"`
	Days int    `json:"days"`
}

// add adds another coverage's counts (not its days or gaps).
func (c *Coverage) add(o Coverage) {
	c.Lines += o.Lines
	c.TalkLines += o.TalkLines
	c.OneSidedLines += o.OneSidedLines
	c.Untimed += o.Untimed
	c.System += o.System
	c.NoStamp += o.NoStamp
	c.TimeOnly += o.TimeOnly
	c.MonthOnly += o.MonthOnly
	c.Unreadable += o.Unreadable
	c.OneSidedDays += o.OneSidedDays
	c.finish()
}

// finish works out the totals from the counts.
func (c *Coverage) finish() {
	c.Placed = c.TalkLines + c.OneSidedLines
	c.Usable = c.Lines - c.System
	c.Percent = -1
	if c.Usable > 0 {
		c.Percent = c.Placed * 100 / c.Usable
	}
}

// Rank compares a friend's talking days with the other friends'.
type Rank struct {
	Others  int `json:"others"`  // other friends with at least one talking day
	Fewer   int `json:"fewer"`   // of those, how many have fewer talking days
	Percent int `json:"percent"` // Fewer of Others, rounded down
}

// Profile is everything Show profile shows that comes from the index.
type Profile struct {
	Talk  TalkStats `json:"talk"`
	Cover Coverage  `json:"cover"`
	Self  SelfInfo  `json:"self"` // how the user's own lines were told (v1.2.3)
	Rank  *Rank     `json:"rank"` // nil when nobody else has a talking day, or they have none
	// All is the coverage of every friend together, counts only.
	All Coverage `json:"all"`
	// Friends is how many Friends rows there are; Talked how many have a
	// talking day.
	Friends int `json:"friends"`
	Talked  int `json:"talked"`

	Took ProfileTook `json:"-"` // for the debug report (v1.2.4)
}

// ErrNotFriend means a profile was asked for a row that is not in Friends.
var ErrNotFriend = errors.New("Show profile is only for rows in Friends")

// Profile works out the numbers for one row of Friends. rows are every row
// of the lists for the avatar on screen ("" for all), as Rows gives them;
// today is "YYYY-MM-DD", for the current streak.
func (ix *Index) Profile(rows []Person, rowKey, avatar, today string) (Profile, error) {
	var out Profile
	start := time.Now()
	t, err := ix.talk()
	if err != nil {
		return out, err
	}
	out.Took.Talk = time.Since(start)
	start = time.Now()
	totals, err := ix.chatTotals()
	if err != nil {
		return out, err
	}
	out.Took.Totals = time.Since(start)
	start = time.Now()
	// The IM chats of every key, for the avatar on screen.
	ak := key(avatar)
	chatsOf := map[string][]chatRef{}
	for _, c := range totals {
		if c.typ != "im" || (avatar != "" && c.avatarKey != ak) {
			continue
		}
		chatsOf[c.key] = append(chatsOf[c.key], chatRef{c.id, c.avatarKey})
	}
	now, _ := dayNumber(today)
	friends, refs := friendChats(rows, chatsOf)
	at := slices.IndexFunc(friends, func(p Person) bool { return p.Key == rowKey })
	if at < 0 {
		return Profile{}, ErrNotFriend
	}
	one := time.Now()
	out.Talk, out.Cover = rowTalk(t, refs[at], now)
	out.Self = t.selfInfo(refs[at], t.knownSelf(totals))
	out.Took.Own = time.Since(one)
	mine := out.Talk.TalkingDays
	var others []int
	out.Friends = len(friends)
	for i, s := range t.shorts(refs) {
		if s.days > 0 {
			out.Talked++
			if i != at {
				others = append(others, s.days)
			}
		}
		out.All.add(s.cover)
	}
	out.Took.Others = time.Since(start) - out.Took.Own
	if mine > 0 && len(others) > 0 {
		r := &Rank{Others: len(others)}
		for _, n := range others {
			if n < mine {
				r.Fewer++
			}
		}
		r.Percent = r.Fewer * 100 / r.Others
		out.Rank = r
	}
	return out, nil
}

// friendChats are the Friends rows of rows, and the IM chats of each.
func friendChats(rows []Person, chatsOf map[string][]chatRef) ([]Person, [][]chatRef) {
	var friends []Person
	var refs [][]chatRef
	for _, p := range rows {
		if p.Place != sorting.Friends {
			continue
		}
		var its []chatRef
		for _, w := range p.Members {
			if w.Type == "im" {
				its = append(its, chatsOf[w.Key]...)
			}
		}
		friends, refs = append(friends, p), append(refs, its)
	}
	return friends, refs
}

// chatRef is one IM chat of a row and the avatar it belongs to.
type chatRef struct {
	id     int64
	avatar string
}

// rowTalk works out a row's numbers from its chats' talk rows. now is
// today's day number.
func rowTalk(t *talkData, refs []chatRef, now int) (TalkStats, Coverage) {
	ts := TalkStats{ByYear: []YearCount{}, Months: []MonthCount{}, Calendar: Calendar{Lines: []int{}}}
	cv := Coverage{Gaps: []Gap{}}

	// One record per avatar and day, then the days.
	type avDay struct {
		avatar, day string
	}
	perAv := map[avDay]*talkDay{}
	seen := map[int64]bool{}
	for _, r := range refs {
		if seen[r.id] {
			continue
		}
		seen[r.id] = true
		for _, d := range t.days[r.id] {
			k := avDay{r.avatar, d.day}
			a := perAv[k]
			if a == nil {
				a = &talkDay{}
				perAv[k] = a
			}
			a.you += d.you
			a.them += d.them
			a.youEmote += d.youEmote
			a.themEmote += d.themEmote
			a.youFirst = earlier(a.youFirst, d.youFirst)
			a.themFirst = earlier(a.themFirst, d.themFirst)
			a.untimed += d.untimed
			a.system += d.system
			a.online += d.online
		}
		for i, n := range t.hours[r.id]["talk"] {
			ts.Hours[i] += n
		}
		for i, n := range t.hours[r.id]["online"] {
			ts.OnlineHours[i] += n
		}
		c := t.cover[r.id]
		cv.System += c[CoverSystem]
		cv.NoStamp += c[CoverNoStamp]
		cv.TimeOnly += c[CoverTimeOnly]
		cv.MonthOnly += c[CoverMonthOnly]
		cv.Unreadable += c[CoverUnreadable]
	}

	type dayTotal struct {
		talkDay
		talking             bool
		talkYou, talkThem   string // earliest times on the avatars that talked that day
		youSeen, themSeen   bool
		lines, emotes, msgs int
	}
	days := map[string]*dayTotal{}
	for k, a := range perAv {
		d := days[k.day]
		if d == nil {
			d = &dayTotal{}
			days[k.day] = d
		}
		d.you += a.you
		d.them += a.them
		d.youEmote += a.youEmote
		d.themEmote += a.themEmote
		d.untimed += a.untimed
		d.system += a.system
		d.online += a.online
		if a.you > 0 && a.them > 0 {
			if !d.talking {
				d.talkYou, d.talkThem = a.youFirst, a.themFirst
			} else {
				d.talkYou, d.talkThem = earlier(d.talkYou, a.youFirst), earlier(d.talkThem, a.themFirst)
			}
			d.talking = true
		}
	}
	order := make([]string, 0, len(days))
	for day := range days {
		order = append(order, day)
	}
	sort.Strings(order)

	var talking []int // day numbers of the talking days
	var perDay []int
	linesOn := map[int]int{} // lines of each talking day, by day number
	years := map[string]int{}
	var anyDays []int
	for _, day := range order {
		d := days[day]
		n, ok := dayNumber(day)
		if !ok {
			continue
		}
		anyDays = append(anyDays, n)
		cv.Lines += d.you + d.them + d.system
		cv.System += d.system
		cv.Untimed += d.untimed
		ts.YouLines += d.you
		ts.ThemLines += d.them
		ts.YouEmotes += d.youEmote
		ts.ThemEmotes += d.themEmote
		ts.Online += d.online
		if d.you+d.them > 0 && ts.FirstMessage == "" {
			ts.FirstMessage = day
			switch {
			case d.you > 0 && d.them > 0:
				ts.FirstWho = "both"
			case d.you > 0:
				ts.FirstWho = "you"
			default:
				ts.FirstWho = "them"
			}
		}
		if !d.talking {
			cv.OneSidedLines += d.you + d.them
			switch {
			case d.you > 0 && d.them == 0:
				ts.OnlyYouDays++
				cv.OneSidedDays++
			case d.them > 0 && d.you == 0:
				ts.OnlyThemDays++
				cv.OneSidedDays++
			case d.you > 0 && d.them > 0:
				// Both sides, but each to a different avatar of yours.
				cv.OneSidedDays++
			}
			continue
		}
		cv.TalkLines += d.you + d.them
		talking = append(talking, n)
		perDay = append(perDay, d.you+d.them)
		linesOn[n] = d.you + d.them
		years[day[:4]]++
		ts.Weekdays[weekday(day)]++
		if d.you+d.them > ts.BusiestDayN {
			ts.BusiestDay, ts.BusiestDayN = day, d.you+d.them
		}
		switch {
		case d.talkYou == "" || d.talkThem == "":
			ts.FirstSpeaker.NoTime++
		case sameMinute(d.talkYou, d.talkThem):
			ts.FirstSpeaker.Same++
		case d.talkYou < d.talkThem:
			ts.FirstSpeaker.You++
		default:
			ts.FirstSpeaker.Them++
		}
	}
	// Lines that were never put on a day.
	cv.Lines += cv.NoStamp + cv.TimeOnly + cv.MonthOnly + cv.Unreadable
	// Undated notices were added to System above but not to Lines.
	cv.Lines += systemUndated(t, refs)
	cv.finish()

	ts.TalkingDays = len(talking)
	if len(talking) > 0 {
		ts.FirstTalk = dayFromNumber(talking[0])
		ts.LastTalk = dayFromNumber(talking[len(talking)-1])
		ys := make([]string, 0, len(years))
		for y := range years {
			ys = append(ys, y)
		}
		sort.Strings(ys)
		for _, y := range ys {
			ts.ByYear = append(ts.ByYear, YearCount{y, years[y]})
		}
		sort.Ints(perDay)
		ts.TypicalDay = perDay[(len(perDay)-1)/2]
		ts.Longest, ts.Current = streaks(talking, now)
		ts.Quiet = longestQuiet(talking)
		ts.Months = byMonth(talking)
		ts.Calendar = calendar(linesOn, talking[len(talking)-1])
	}
	if len(anyDays) > 0 {
		cv.FirstDay = dayFromNumber(anyDays[0])
		cv.LastDay = dayFromNumber(anyDays[len(anyDays)-1])
		for i := 1; i < len(anyDays); i++ {
			if gap := anyDays[i] - anyDays[i-1] - 1; gap >= GapDays {
				cv.Gaps = append(cv.Gaps, Gap{From: dayFromNumber(anyDays[i-1] + 1), To: dayFromNumber(anyDays[i] - 1), Days: gap})
			}
		}
	}
	return ts, cv
}

// byMonth counts sorted talking days per month, for the ChartMonths months
// that end with the last one's month, months with none included.
func byMonth(days []int) []MonthCount {
	last := dayFromNumber(days[len(days)-1])
	y, m := atoiDay(last[:4]), atoiDay(last[5:7])
	out := make([]MonthCount, ChartMonths)
	at := map[string]int{}
	for i := ChartMonths - 1; i >= 0; i-- {
		out[i].Month = time.Date(y, time.Month(m), 1, 0, 0, 0, 0, time.UTC).Format("2006-01")
		at[out[i].Month] = i
		if m--; m == 0 {
			y, m = y-1, 12
		}
	}
	for _, n := range days {
		if i, ok := at[dayFromNumber(n)[:7]]; ok {
			out[i].Days++
		}
	}
	return out
}

// calendar is the CalendarWeeks weeks, Sunday first, whose last week holds
// the last talking day, up to that day.
func calendar(linesOn map[int]int, last int) Calendar {
	from := last - weekday(dayFromNumber(last)) - 7*(CalendarWeeks-1)
	c := Calendar{From: dayFromNumber(from), Lines: make([]int, last-from+1)}
	for i := range c.Lines {
		c.Lines[i] = linesOn[from+i]
	}
	return c
}

// atoiDay reads the digits of a part of a "YYYY-MM-DD" day.
func atoiDay(s string) int {
	n := 0
	for _, r := range s {
		n = n*10 + int(r-'0')
	}
	return n
}

// systemUndated counts the undated notices of a row's chats.
func systemUndated(t *talkData, refs []chatRef) int {
	n := 0
	seen := map[int64]bool{}
	for _, r := range refs {
		if !seen[r.id] {
			seen[r.id] = true
			n += t.cover[r.id][CoverSystem]
		}
	}
	return n
}

// streaks finds the longest run of days in a row in sorted day numbers,
// and the run that ends today or yesterday (none when the last talking day
// is older). On a tie the earlier run is the longest.
func streaks(days []int, now int) (longest, current Streak) {
	start := 0
	for i := 1; i <= len(days); i++ {
		if i < len(days) && days[i] == days[i-1]+1 {
			continue
		}
		run := Streak{Days: i - start, From: dayFromNumber(days[start]), To: dayFromNumber(days[i-1])}
		if run.Days > longest.Days {
			longest = run
		}
		if i == len(days) && now > 0 && days[i-1] >= now-1 && days[i-1] <= now {
			current = run
		}
		start = i
	}
	return longest, current
}

// longestQuiet finds the longest stretch between two talking days (the
// earlier one on a tie), or nil when every talking day follows the one
// before.
func longestQuiet(days []int) *Quiet {
	var q *Quiet
	for i := 1; i < len(days); i++ {
		gap := days[i] - days[i-1] - 1
		if gap > 0 && (q == nil || gap > q.Days) {
			q = &Quiet{Days: gap, From: dayFromNumber(days[i-1]), To: dayFromNumber(days[i])}
		}
	}
	return q
}

// sameMinute reports whether two "HH:MM[:SS]" times are in the same
// minute when only one has seconds; with seconds on both they must be
// equal.
func sameMinute(a, b string) bool {
	if len(a) == len(b) {
		return a == b
	}
	return len(a) >= 5 && len(b) >= 5 && a[:5] == b[:5]
}

// weekday of "YYYY-MM-DD", Sunday 0.
func weekday(day string) int {
	t, err := time.Parse("2006-01-02", day)
	if err != nil {
		return 0
	}
	return int(t.Weekday())
}

// imOnly keeps the IM chats of a pick.
func imOnly(p Pick) Pick {
	var out Pick
	for _, w := range p {
		if w.Type == "im" {
			out = append(out, w)
		}
	}
	return out
}

// DayLines are the first n messages and emotes of a row's IMs on one day,
// oldest first, for the "First time we talked" and "Last time we talked"
// cards.
func (ix *Index) DayLines(p Pick, avatar, day string, n int) ([]Line, error) {
	im := imOnly(p)
	if len(im) == 0 {
		return []Line{}, nil
	}
	if err := checkPick(im); err != nil {
		return nil, err
	}
	cond, args := whoScope(im, avatar)
	rows, err := ix.db.Query(`SELECT `+lineCols+` FROM `+lineFrom+` WHERE `+cond+
		` AND l.sortkey >= ? AND l.sortkey < ? AND l.kind IN ('message', 'emote') ORDER BY `+convOrder+` LIMIT ?`,
		append(args, day, day+"~", n)...)
	if err != nil {
		return nil, err
	}
	lines, err := scanLines(rows)
	if lines == nil {
		lines = []Line{}
	}
	return lines, err
}

// Oldest is the oldest dated line a search finds (with no words to look
// for, just its filters), or nil when it finds none: "First time anyone
// mentioned them" asks it of Everywhere and of each "maybe" group. Lines
// with no date are left out: nobody can say when they were.
func (ix *Index) Oldest(f Filters) (*Line, error) {
	p, err := ix.compile("", f)
	if err != nil {
		return nil, err
	}
	rows, err := ix.db.Query(`SELECT `+lineCols+` FROM `+lineFrom+` WHERE `+p.cond+
		` AND l.sortkey >= '0001' ORDER BY l.sortkey, f.name, l.line, l.id LIMIT 1`, p.args...)
	if err != nil {
		return nil, err
	}
	lines, err := scanLines(rows)
	if err != nil || len(lines) == 0 {
		return nil, err
	}
	l := lines[0]
	if f.With != nil {
		l.Where = Where(l, f.With)
	}
	return &l, nil
}

// Find returns up to n lines a search finds, newest first, with no
// counting and no paging: for the Rezday button, which reads them all.
func (ix *Index) Find(q string, f Filters, n int) ([]Line, error) {
	p, err := ix.compile(q, f)
	if err != nil {
		return nil, err
	}
	rows, err := ix.db.Query(`SELECT `+lineCols+` FROM `+lineFrom+` WHERE `+p.cond+` ORDER BY `+newestFirst+` LIMIT ?`,
		append(p.args, n)...)
	if err != nil {
		return nil, err
	}
	lines, err := scanLines(rows)
	if lines == nil {
		lines = []Line{}
	}
	for i := range lines {
		if f.With != nil {
			lines[i].Where = Where(lines[i], f.With)
		}
	}
	return lines, err
}

// FirstTalks is the first talking day of every Friends row, by row key,
// worked out exactly as Profile works out "First time we talked", for the
// Calendar's anniversaries (v0.16.0). Rows with no talking day are left
// out. rows and avatar are as for Profile. It only reads.
func (ix *Index) FirstTalks(rows []Person, avatar string) (map[string]string, error) {
	t, err := ix.talk()
	if err != nil {
		return nil, err
	}
	totals, err := ix.chatTotals()
	if err != nil {
		return nil, err
	}
	ak := key(avatar)
	chatsOf := map[string][]chatRef{}
	for _, c := range totals {
		if c.typ != "im" || (avatar != "" && c.avatarKey != ak) {
			continue
		}
		chatsOf[c.key] = append(chatsOf[c.key], chatRef{c.id, c.avatarKey})
	}
	out := map[string]string{}
	friends, refs := friendChats(rows, chatsOf)
	for i, s := range t.shorts(refs) {
		if s.first != "" {
			out[friends[i].Key] = s.first
		}
	}
	return out, nil
}
