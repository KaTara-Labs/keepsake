package travel

import (
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"keepsake/internal/textnorm"
)

// "With" suggestions (v0.19.1): who may have been with the user on a
// trip, worked out from teleport offers in IM logs and labelled
// "guessing using logs" everywhere they are shown. An offer is evidence,
// not proof: the logs never say whether it was accepted.
//
// Both kinds of offer are written by "Second Life" into the friend's own
// IM file, so the friend is that file's chat name. The link in the line
// names the friend only by a number, and is not needed to find the name
// here. It works the other way round (v0.99.14): these lines are what tell
// Keepsake whose number it is, so that other lines with the same link show
// the name (see internal/agentlink and internal/index/agents.go).
//
//   - Outgoing: "Teleport offer sent to secondlife:///app/agent/<id>/about"
//     (or ".../completename"; the user offered them a teleport). Sent
//     while the user stays at a place, the friend "may have joined":
//     Medium. Sent in the first EarlyOffer of the stay, with at least
//     EarlyStay of it still to come, they were "likely with" the user:
//     High (amendments 2). Sent with TooShort or less left before the
//     next arrival, it is no guess for that place: the friend could not
//     have arrived and been there.
//   - Incoming: "secondlife:///app/agent/<id>/about has offered to
//     teleport you to their location (http://maps.secondlife.com/
//     secondlife/<Region>/<x>/<y>/<z>): <their message>" (the wording in
//     the user's real logs, checked 2026-12-06; "has offered you a
//     teleport to <place> (...)" is read too). The place is the link's
//     region and position. Followed within about 10 minutes by an
//     arrival in that region, the friend was "likely with" the user: High
//     when the arrival is near the offered spot, else Medium.
//
// The message text that follows an incoming offer is never kept: only
// the kind, the time, the friend and the place in the link are.

// Confidence of a guess.
const (
	High   = "high"
	Medium = "medium"
	Low    = "low"
)

// Kinds of evidence.
const (
	OfferIn  = "offer-in"  // they offered the user a teleport to this place
	OfferOut = "offer-out" // the user sent them a teleport offer while here
)

// Offer is one teleport offer line of an IM log, with nothing of the
// message. Day and Time are as the log wrote them (local time).
type Offer struct {
	Friend string
	Day    string
	Time   string
	In     bool   // they offered; false: the user sent the offer
	Region string // In only: where to
	Pos    [3]int
	HasPos bool
}

// OfferRead says what one "Second Life" line about a teleport was.
type OfferRead int

// What ParseOffer found.
const (
	NotOffer     OfferRead = iota // not a teleport offer line of a known shape
	OfferSent                     // the user sent an offer
	OfferGot                      // an offer to the user, with its place
	OfferNoWhere                  // an offer to the user with no map link: no place to match
)

var (
	// "Teleport offer sent to <link>"; "A teleport offer sent to" too, in
	// case a viewer version words it so.
	offerSentRe = regexp.MustCompile(`(?i)^(?:a\s+)?teleport\s+offer\s+sent\s+to\b`)
	// "has offered to teleport you" (the real wording) or "has offered
	// you a teleport".
	offerGotRe  = regexp.MustCompile(`(?i)\bhas\s+offered\s+(?:to\s+teleport\s+you|you\s+a\s+teleport)\b`)
	offerLinkRe = regexp.MustCompile(`\((https?://maps\.secondlife\.com/secondlife/[^)\s]+)\)`)
)

// OfferWord is a word every offer line holds, for finding them quickly.
const OfferWord = "teleport"

// ParseOffer reads the text of a "Second Life" line in an IM log. Only
// the first line is read; the message after an incoming offer is never
// looked at. For an incoming offer the place comes from its map link.
func ParseOffer(text string) (OfferRead, Origin) {
	first, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	first = strings.TrimSpace(first)
	if offerSentRe.MatchString(first) {
		return OfferSent, Origin{}
	}
	loc := offerGotRe.FindStringIndex(first)
	if loc == nil {
		return NotOffer, Origin{}
	}
	m := offerLinkRe.FindStringSubmatch(first[loc[1]:])
	if m == nil {
		return OfferNoWhere, Origin{}
	}
	o, ok := parseMapLink(m[1])
	if !ok {
		return OfferNoWhere, Origin{}
	}
	return OfferGot, o
}

// parseMapLink reads a maps.secondlife.com link: the region (decoded)
// and, when all three are there, the position in it.
func parseMapLink(link string) (Origin, bool) {
	u, err := url.Parse(link)
	if err != nil {
		return Origin{}, false
	}
	path := u.EscapedPath()
	i := strings.Index(path, "/secondlife/")
	if i < 0 {
		return Origin{}, false
	}
	parts := strings.Split(strings.Trim(path[i+len("/secondlife/"):], "/"), "/")
	region, err := url.PathUnescape(parts[0])
	if err != nil {
		region = parts[0]
	}
	region = cleanTitle(strings.ReplaceAll(region, "+", " "))
	if region == "" {
		return Origin{}, false
	}
	o := Origin{Region: region}
	if len(parts) >= 4 {
		ok := true
		for k := 0; k < 3; k++ {
			f, err := strconv.ParseFloat(parts[k+1], 64)
			if err != nil {
				ok = false
				break
			}
			o.Pos[k] = int(f)
		}
		o.HasPos = ok
		if !ok {
			o.Pos = [3]int{}
		}
	}
	return o, true
}

// Guess is one person who may have been with the user on a trip.
type Guess struct {
	Name     string     `json:"name"`
	Level    string     `json:"level"` // High, Medium (Low: nearby chat only)
	Why      string     `json:"why"`   // the reason, in plain words
	Evidence []Evidence `json:"evidence"`
	// For "also nearby" only (v0.24.0, see nearby.go): its group, the
	// minutes from the stay to the nearest private chat line (group 1:
	// negative before the arrival, 0 during), and the newest day of any
	// private chat with them. Never saved, never exported.
	Tier   string `json:"tier,omitempty"`
	Gap    *int   `json:"gap,omitempty"`
	LastIM string `json:"lastIM,omitempty"`
}

// Evidence is one log line behind a guess: its kind and time only, never
// its text.
type Evidence struct {
	Kind string `json:"kind"` // OfferIn, OfferOut, or "nearby"
	Day  string `json:"day"`  // as logged, local
	Time string `json:"time"`
	// Min is minutes from the arrival: negative before it.
	Min int `json:"min"`
	// Lines is how many nearby-chat lines (kind "nearby" only).
	Lines int `json:"lines,omitempty"`
	// OfferOut only (amendments 2). Early: sent in the stay's first
	// EarlyOffer with at least EarlyStay still to come (what makes it
	// High); Stayed is then the minutes of the stay after the offer.
	// Offers is how many offers the user sent that friend within
	// RepeatWindow of this one (2 or more, else 0). Wrote is the minutes
	// after the offer that the friend first wrote in IM during the stay
	// (nil: they did not, or it was not looked up). Times only, never
	// the text.
	Early  bool `json:"early,omitempty"`
	Stayed int  `json:"stayed,omitempty"`
	Offers int  `json:"offers,omitempty"`
	Wrote  *int `json:"wrote,omitempty"`
}

// The windows the rules use.
const (
	// InWindow is how long after an offer to them an arrival may come.
	InWindow = 10 * time.Minute
	// OutWindow is the longest a stay counts for an offer the user sent:
	// a "stay" that runs over a logout would otherwise catch offers sent
	// from somewhere else the next day.
	OutWindow = 3 * time.Hour
	// NearMetres is how close (across the ground) the arrival must be to
	// the offered spot for High.
	NearMetres = 24
	// EarlyOffer and EarlyStay (amendments 2): an offer the user sent at
	// most EarlyOffer after arriving (by the log's clock), at a place the
	// user then stayed at least EarlyStay more, is High.
	EarlyOffer = 5 * time.Minute
	EarlyStay  = 10 * time.Minute
	// TooShort: an offer the user sent with this long or less left before
	// the next arrival is no guess for that place. A log written to the
	// minute counts from the end of its minute, so an offer logged at
	// 09:30 is always too short for an arrival at 09:32.
	TooShort = 2 * time.Minute
	// RepeatWindow: offers to the same friend this close together are
	// one repeated offer ("offered twice" in Why?; never a higher level).
	RepeatWindow = 10 * time.Minute
)

// Replies finds the first IM line the friend wrote after an offer the
// user sent them (day and clock as logged), up to until: its day and
// time as logged. It reads only times, never the text. nil: not looked
// up.
type Replies func(friend, day, clock string, until time.Time) (rday, rclock string, ok bool)

// offerTimes are the moments an offer's local time can mean, and
// whether it was to the minute only.
func offerTimes(o Offer, loc *time.Location) ([]time.Time, bool) {
	return instants(o.Day, o.Time, loc)
}

func minutesBetween(from, to time.Time) int {
	d := to.Sub(from)
	if d < 0 {
		return -int((-d + 30*time.Second) / time.Minute)
	}
	return int((d + 30*time.Second) / time.Minute)
}

// GuessWith works out the guesses for one avatar's arrivals (oldest
// first) from that avatar's offers, read in loc. wrote, when not nil,
// says when the friend wrote back after an offer the user sent (for
// Why? only). The result maps a visit's index to its guesses, likeliest
// first.
func GuessWith(visits []Visit, offers []Offer, loc *time.Location, wrote Replies) map[int][]Guess {
	if loc == nil {
		loc = time.Local
	}
	type found struct {
		name  string
		level string
		ev    []Evidence
	}
	per := map[int]map[string]*found{}
	add := func(vi int, o Offer, level string, ev Evidence) {
		m := per[vi]
		if m == nil {
			m = map[string]*found{}
			per[vi] = m
		}
		k := nameKey(o.Friend)
		f := m[k]
		if f == nil {
			f = &found{name: o.Friend, level: level}
			m[k] = f
		}
		if level == High {
			f.level = High
		}
		for _, e := range f.ev {
			if e.Kind == ev.Kind && e.Day == ev.Day && e.Time == ev.Time {
				return // the same offer twice
			}
		}
		f.ev = append(f.ev, ev)
	}
	for _, o := range offers {
		if strings.TrimSpace(o.Friend) == "" {
			continue
		}
		ts, minute := offerTimes(o, loc)
		if o.In {
			want := RegionKey(o.Region)
			if want == "" {
				continue
			}
			// The first arrival in that region inside the window, for
			// any meaning of the offer's local time.
			best := -1
			for _, t := range ts {
				lo, hi := t.Add(-Slack), t.Add(InWindow)
				if minute {
					hi = hi.Add(time.Minute)
				}
				for vi := sort.Search(len(visits), func(i int) bool { return !visits[i].At.Before(lo) }); vi < len(visits) && !visits[vi].At.After(hi); vi++ {
					if RegionKey(visits[vi].Region()) == want {
						if best < 0 || vi < best {
							best = vi
						}
						break
					}
				}
			}
			if best < 0 {
				continue
			}
			level := Medium
			if o.HasPos {
				p := visits[best].Local()
				dx, dy := p[0]-o.Pos[0], p[1]-o.Pos[1]
				if dx*dx+dy*dy <= NearMetres*NearMetres {
					level = High
				}
			}
			add(best, o, level, Evidence{Kind: OfferIn, Day: o.Day, Time: o.Time, Min: minutesBetween(visits[best].At, ts[0])})
			continue
		}
		// Sent by the user: the stay it falls in.
		for _, t0 := range ts {
			t, late := t0, t0
			if minute {
				t, late = t0.Add(30*time.Second), t0.Add(time.Minute-time.Second)
			}
			vi := sort.Search(len(visits), func(i int) bool { return visits[i].At.After(t) }) - 1
			if vi < 0 {
				continue
			}
			end, next := stayEnd(visits, vi)
			if !t.Before(end) {
				continue
			}
			ev := Evidence{Kind: OfferOut, Day: o.Day, Time: o.Time, Min: max(0, minutesBetween(visits[vi].At, t0))}
			level := Medium
			if next {
				left := visits[vi+1].At.Sub(late)
				if left <= TooShort {
					break // too short to join: no guess for this place
				}
				if t0.Sub(visits[vi].At) <= EarlyOffer && left >= EarlyStay {
					level, ev.Early, ev.Stayed = High, true, minutesBetween(t0, visits[vi+1].At)
				}
			}
			add(vi, o, level, ev)
			break
		}
	}
	// Offers the user sent, per friend, for "offered twice".
	sent := map[string][]time.Time{}
	seen := map[string]bool{}
	for _, o := range offers {
		k := nameKey(o.Friend) + "\x00" + o.Day + " " + o.Time
		if o.In || seen[k] {
			continue
		}
		seen[k] = true
		if ts, _ := offerTimes(o, loc); len(ts) > 0 {
			sent[nameKey(o.Friend)] = append(sent[nameKey(o.Friend)], ts[0])
		}
	}
	for vi, m := range per {
		end, _ := stayEnd(visits, vi)
		for _, f := range m {
			f.ev = repeats(f.ev, sent[nameKey(f.name)], end, loc)
			if wrote == nil {
				continue
			}
			for i := range f.ev {
				e := &f.ev[i]
				if e.Kind != OfferOut {
					continue
				}
				ts, _ := instants(e.Day, e.Time, loc)
				if len(ts) == 0 {
					continue
				}
				if rd, rc, ok := wrote(f.name, e.Day, e.Time, end); ok {
					if rs, _ := instants(rd, rc, loc); len(rs) > 0 {
						m := max(0, minutesBetween(ts[0], rs[0]))
						e.Wrote = &m
					}
				}
			}
		}
	}
	out := map[int][]Guess{}
	for vi, m := range per {
		var gs []Guess
		for _, f := range m {
			sort.SliceStable(f.ev, func(i, j int) bool {
				if f.ev[i].Kind != f.ev[j].Kind {
					return f.ev[i].Kind == OfferIn
				}
				return abs(f.ev[i].Min) < abs(f.ev[j].Min)
			})
			gs = append(gs, Guess{Name: f.name, Level: f.level, Why: whyWords(f.ev), Evidence: f.ev})
		}
		sortGuesses(gs)
		out[vi] = gs
	}
	return out
}

// stayEnd is when the stay that starts at visits[vi] counts as over:
// the next arrival, but no more than OutWindow after this one; next is
// whether there is a next arrival at all.
func stayEnd(visits []Visit, vi int) (end time.Time, next bool) {
	end = visits[vi].At.Add(OutWindow)
	if vi+1 < len(visits) {
		next = true
		if visits[vi+1].At.Before(end) {
			end = visits[vi+1].At
		}
	}
	return end, next
}

// repeats marks the offers the user sent that are one repeated offer:
// each offer-out clue gets the number of offers sent to that friend
// within RepeatWindow of it (from before the stay, or in it up to end),
// and a clue already counted in an earlier one's group is dropped.
func repeats(ev []Evidence, sent []time.Time, end time.Time, loc *time.Location) []Evidence {
	var out []Evidence
	var counted []time.Time
	for _, e := range ev {
		if e.Kind != OfferOut {
			out = append(out, e)
			continue
		}
		ts, _ := instants(e.Day, e.Time, loc)
		if len(ts) == 0 {
			out = append(out, e)
			continue
		}
		t := ts[0]
		dup := false
		for _, c := range counted {
			if c.Equal(t) {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		n := 0
		for _, s := range sent {
			if d := s.Sub(t); d >= -RepeatWindow && d <= RepeatWindow && s.Before(end) {
				n++
				counted = append(counted, s)
			}
		}
		if n >= 2 {
			e.Offers = n
		}
		out = append(out, e)
	}
	return out
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func sortGuesses(gs []Guess) {
	rank := map[string]int{High: 0, Medium: 1, Low: 2}
	sort.SliceStable(gs, func(i, j int) bool {
		if rank[gs[i].Level] != rank[gs[j].Level] {
			return rank[gs[i].Level] < rank[gs[j].Level]
		}
		return strings.ToLower(gs[i].Name) < strings.ToLower(gs[j].Name)
	})
}

// minWords is "3 min", "about a minute", "1 h 5 min".
func minWords(m int) string {
	m = abs(m)
	switch {
	case m < 1:
		return "less than a minute"
	case m < 60:
		return strconv.Itoa(m) + " min"
	}
	h, mm := m/60, m%60
	if mm == 0 {
		return strconv.Itoa(h) + " h"
	}
	return strconv.Itoa(h) + " h " + strconv.Itoa(mm) + " min"
}

// laterWords is "1 min later", "less than a minute later".
func laterWords(m int) string {
	if m < 1 {
		return "less than a minute later"
	}
	return minWords(m) + " later"
}

// whyWords is the reason for a guess in plain words, from its best
// evidence (an offer to this place first).
func whyWords(ev []Evidence) string {
	if len(ev) == 0 {
		return ""
	}
	e := ev[0]
	var s string
	switch e.Kind {
	case OfferIn:
		s = "teleport offer from them to this place, "
		switch {
		case e.Min > 0:
			s += minWords(e.Min) + " after you arrived"
		case e.Min == 0:
			s += "as you arrived"
		default:
			s += minWords(e.Min) + " before you arrived"
		}
	case OfferOut:
		s = "you sent them a teleport offer "
		if e.Min <= 0 {
			s += "as you arrived"
		} else {
			s += minWords(e.Min) + " after you arrived"
		}
		switch {
		case e.Offers == 2:
			s += " (offered twice)"
		case e.Offers > 2:
			s += " (offered " + strconv.Itoa(e.Offers) + " times)"
		}
		if e.Early {
			s += " and stayed " + minWords(e.Stayed) + " more"
		}
		if e.Wrote != nil {
			s += "; they wrote to you " + laterWords(*e.Wrote)
		}
	case "nearby":
		s = "spoke in nearby chat while you were here"
	}
	if n := len(ev) - 1; n > 0 {
		if n == 1 {
			s += " (and 1 more offer)"
		} else {
			s += " (and " + strconv.Itoa(n) + " more offers)"
		}
	}
	return s
}

// SameName compares people's names as the user would: case, accents and
// spacing aside.
func SameName(a, b string) bool {
	return nameKey(a) == nameKey(b)
}

func hasName(list []string, name string) bool {
	for _, x := range list {
		if SameName(x, name) {
			return true
		}
	}
	return false
}

// keep leaves out the guesses the user already settled: people in the
// trip's With (the user's own entry wins) and people the user said were
// not there.
func keep(gs []Guess, with, notWith []string) []Guess {
	var out []Guess
	for _, g := range gs {
		if hasName(with, g.Name) || hasName(notWith, g.Name) {
			continue
		}
		out = append(out, g)
	}
	return out
}

// ApplyGuesses gives each trip its guesses (by trip key), leaving out
// what the user settled. Guesses are worked out from the logs every time;
// the user's choices are in travel.json and are never changed by them.
func ApplyGuesses(trips []Trip, guesses map[string][]Guess) {
	for i := range trips {
		t := &trips[i]
		t.guessAll = guesses[t.Key]
		t.Guess = keep(t.guessAll, t.Details.With, t.NotWith)
	}
}

// NearbySpeakers turns nearby-chat speakers (name -> lines) during a
// stay into "also nearby" guesses, Low, leaving out the avatar itself,
// the viewer's own notices, people in With or already guessed, and
// people the user said were not there.
func NearbySpeakers(t Trip, speakers map[string]int, isSelf func(string) bool) []Guess {
	var out []Guess
	for name, n := range speakers {
		name = strings.TrimSpace(name)
		if name == "" || name == OriginSpeaker || name == "Firestorm" || isSelf(name) {
			continue
		}
		if hasName(t.Details.With, name) || hasName(t.NotWith, name) {
			continue
		}
		dup := false
		for _, g := range t.Guess {
			if SameName(g.Name, name) {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		out = append(out, Guess{Name: name, Level: Low, Why: "spoke in nearby chat while you were here",
			Evidence: []Evidence{{Kind: "nearby", Day: t.Day, Lines: n}}})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Evidence[0].Lines != out[j].Evidence[0].Lines {
			return out[i].Evidence[0].Lines > out[j].Evidence[0].Lines
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// StayEnd is when a trip's stay counts as over for nearby chat: the next
// arrival, but no more than OutWindow after this one.
func StayEnd(t Trip) time.Time {
	end := t.at.Add(OutWindow)
	if t.StaySec >= 0 {
		if next := t.at.Add(time.Duration(t.StaySec) * time.Second); next.Before(end) {
			end = next
		}
	}
	return end
}

// Guessed reports whether the logs guess name for the trip, whether or
// not the user has settled it.
func (t Trip) Guessed(name string) bool {
	for _, g := range t.guessAll {
		if SameName(g.Name, name) {
			return true
		}
	}
	return false
}

// When is a trip's arrival time.
func (t Trip) When() time.Time { return t.at }

// nameKey folds a person's name: case, accents and spacing aside.
func nameKey(s string) string { return textnorm.Fold(strings.Join(strings.Fields(s), " ")) }
