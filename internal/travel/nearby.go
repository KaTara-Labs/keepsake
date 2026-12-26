package travel

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

// "Who was really with me?" (v0.24.0): years of trips each list many
// people who spoke in nearby chat, and nobody remembers which of them was
// a companion and which happened to be in the shop. A companion usually
// has a private chat (IM) with you shortly before or after, so "Also
// nearby" is split into three groups, each person in exactly one, their
// best:
//
//  1. TierTalked, "Talked to you around then": a private chat with the
//     trip's avatar has a message or emote from TalkedBefore before the
//     arrival to TalkedAfter after the stay ends.
//  2. TierKnown, "You have chatted with them before": a private chat with
//     the trip's avatar at any other time.
//  3. TierOther: everyone else, folded as "N others who spoke nearby".
//
// A name that cannot be matched to a private chat for certain goes to
// TierOther, never to 1 or 2 (the app's matching, see app/nearby.go).
// The groups are worked out when the fold is opened and never saved:
// nobody is added to With by them, and the user's With and "not with"
// lists are never touched.

// The tiers, as Guess.Tier.
const (
	TierTalked = "talked"
	TierKnown  = "known"
	TierOther  = "other"
)

// The windows.
const (
	// TalkedBefore and TalkedAfter: a private chat line this long before
	// the arrival, or after the stay ends, still counts as "around then".
	TalkedBefore = 2 * time.Hour
	TalkedAfter  = 2 * time.Hour
	// ShowBefore and ShowAfter: "Show nearby chat" shows the stay's
	// nearby chat from this long before the arrival to this long after
	// the stay ends.
	ShowBefore = 5 * time.Minute
	ShowAfter  = 5 * time.Minute
	// ShowMax is how many nearby-chat lines the window shows; the rest
	// are counted and open in the normal reader.
	ShowMax = 300
)

// Contact is what an avatar's private chats say about one person who
// spoke nearby: whether one has a line around the stay (Near) and how far
// from it (Gap, minutes: negative before the arrival, 0 during the stay,
// positive after it ended), and the newest day of any line with them
// (Last, "YYYY-MM-DD"; "" when not known).
type Contact struct {
	Near bool
	Gap  int
	Last string
}

// TierNearby puts each "also nearby" guess in its group, with the reason
// in plain words, and sorts them: the groups in order, then most lines
// in nearby chat, then name. contact says what is known for a name; false
// means no private chat with them could be matched for certain.
func TierNearby(gs []Guess, contact func(name string) (Contact, bool)) []Guess {
	for i := range gs {
		g := &gs[i]
		g.Tier = TierOther
		c, ok := contact(g.Name)
		if !ok {
			continue
		}
		switch {
		case c.Near:
			gap := c.Gap
			g.Tier, g.Gap, g.Why = TierTalked, &gap, TalkedWords(gap)
		default:
			g.Tier, g.Why = TierKnown, KnownWords(c.Last)
		}
		g.LastIM = c.Last
	}
	rank := map[string]int{TierTalked: 0, TierKnown: 1, TierOther: 2}
	sort.SliceStable(gs, func(i, j int) bool {
		a, b := gs[i], gs[j]
		if rank[a.Tier] != rank[b.Tier] {
			return rank[a.Tier] < rank[b.Tier]
		}
		if a.Evidence[0].Lines != b.Evidence[0].Lines {
			return a.Evidence[0].Lines > b.Evidence[0].Lines
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	return gs
}

// TalkedWords is a group 1 reason: "private chat with you 12 min after
// you left", "… 40 min before you arrived", "… during your stay".
func TalkedWords(gap int) string {
	switch {
	case gap < 0:
		return "private chat with you " + minWords(gap) + " before you arrived"
	case gap > 0:
		return "private chat with you " + minWords(gap) + " after you left"
	}
	return "private chat with you during your stay"
}

// KnownWords is a group 2 reason: "you have private chats with them
// (last: 2025-03-03)". The page writes the date the user's way.
func KnownWords(last string) string {
	if last == "" {
		return "you have private chats with them"
	}
	return "you have private chats with them (last: " + last + ")"
}

// GapTo is Contact's Gap from a private chat's lines around a stay
// (as "YYYY-MM-DD HH:MM[:SS]" in loc, "" for none): 0 with a line during
// the stay, else the nearer of the newest line before the arrival and
// the first after the stay ended, in whole minutes (at least 1). ok is
// false when no line is in the window from TalkedBefore before arrive to
// TalkedAfter after leave.
func GapTo(before, during, after string, arrive, leave time.Time, loc *time.Location) (gap int, ok bool) {
	if during != "" {
		return 0, true
	}
	at := func(key string) (time.Time, bool) {
		day, clock, _ := strings.Cut(key, " ")
		ts, _ := instants(day, clock, loc)
		if len(ts) == 0 {
			return time.Time{}, false
		}
		return ts[0], true
	}
	best := time.Duration(-1)
	if t, okb := at(before); okb && before != "" {
		if d := arrive.Sub(t); d >= 0 && d <= TalkedBefore {
			best, gap, ok = d, -max(1, minutesBetween(t, arrive)), true
		}
	}
	if t, oka := at(after); oka && after != "" {
		if d := t.Sub(leave); d >= 0 && d <= TalkedAfter && (best < 0 || d < best) {
			gap, ok = max(1, minutesBetween(leave, t)), true
		}
	}
	return gap, ok
}

// Clock is a time in loc as the index orders lines: "YYYY-MM-DD HH:MM"
// for a window's start (a line written to the minute in that minute is
// in), "YYYY-MM-DD HH:MM:SS" for its end.
func Clock(t time.Time, loc *time.Location, start bool) string {
	if start {
		return t.In(loc).Format("2006-01-02 15:04")
	}
	return t.In(loc).Format("2006-01-02 15:04:05")
}

// OthersWords is the fold of group 3: "12 others who spoke nearby".
func OthersWords(n int) string {
	if n == 1 {
		return "1 other who spoke nearby"
	}
	return strconv.Itoa(n) + " others who spoke nearby"
}
