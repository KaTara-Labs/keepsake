package app

import (
	"fmt"
	"log"
	"strings"
	"time"

	"keepsake/internal/index"
	"keepsake/internal/sorting"
	"keepsake/internal/travel"
)

// "Who was really with me?" (v0.24.0, see travel/nearby.go): the people
// who spoke in nearby chat during a stay, split by whether the trip's
// avatar had a private chat (IM) with them around then, at another time,
// or never. Worked out when the fold is opened, only read, never saved.
//
// Matching a nearby-chat name to a private chat is the hard part: nearby
// chat writes "Display Name (user.name)", "First Last" or "user.name",
// while an IM log is named by legacy name ("Marlow Finch"), user name
// ("marlow.finch") or, in the official viewer, "marlow_finch". Both sides
// are brought to one person key, the Friends list's own (index.PersonKey:
// dots and inner underscores read as spaces, case and accents aside, a
// "Resident" last name left off), and only an exact key counts:
//
//   - "Display Name (user.name)" is matched by the user name in brackets
//     only, never by the display name, which anyone can choose;
//   - any other nearby name is matched as a whole;
//   - an IM log's name is matched with sync and computer tails taken off
//     (as the Friends list shows it), never by a name the user gave the
//     row, a nickname or a first name;
//   - a key that fits more than one Friends row is not matched.
//
// Anything not matched for certain goes to "others who spoke nearby". The
// known holes: a nearby name written only as a display name (Firestorm's
// "display names only" setting), and a log saved under a display name.

// nearbyRows is the trip avatar's private chats as the Friends list sees
// them, by person key and by chat, worked out once per state of the
// index and of the lists' sorting (merges, splits, rules).
type nearbyRows struct {
	stamp  string
	byKey  map[string][]int // person key -> rows (more than one: not matched)
	byChat map[string]int   // an IM chat's key (index.Who.Key) -> its row
	last   []string         // each row's newest day with a line for this avatar
}

// personKey is a name's person key, the form both sides are compared in.
func personKey(name string) string { return index.FriendKey(name) }

// speakerKey is the person key of a name as nearby chat writes it.
func speakerKey(name string) string {
	if _, user := index.SplitSpeaker(name); user != "" {
		return personKey(user)
	}
	return personKey(name)
}

// imRows reads the trip avatar's private chats from the Friends list's
// rows, again only when the index or the sorting changed.
func (a *App) imRows(avatar string) (*nearbyRows, error) {
	entries, _, err := a.sortingStore().Entries()
	if err != nil {
		return nil, err
	}
	r := a.rulesOf(entries)
	// Another computer's name may come with no new line (see rulesOf).
	stamp := fmt.Sprintf("%d\x00%s\x00%d\x00%q\x00%q", a.Index().Gen(), avatar, len(entries), r.Hidden, a.computerNames())
	a.travMu.Lock()
	c := a.trav.imRows[avatar]
	a.travMu.Unlock()
	if c != nil && c.stamp == stamp {
		return c, nil
	}
	rows, err := a.Index().Rows(avatar, r)
	if err != nil {
		return nil, err
	}
	c = &nearbyRows{stamp: stamp, byKey: map[string][]int{}, byChat: map[string]int{}}
	plain := sorting.NewEngine(nil, nil)
	for _, p := range rows {
		if p.Place == sorting.Groups || p.Place == sorting.Conferences || p.Lines == 0 || !hasAvatar(p.Avatars, avatar) {
			continue
		}
		i := len(c.last)
		keys := map[string]bool{}
		for _, w := range p.Members {
			if w.Type != "im" {
				continue
			}
			c.byChat[w.Key] = i
			for _, n := range []string{w.Key, plain.Apply(w.Type, w.Key).Clean} {
				if k := personKey(n); k != "" {
					keys[k] = true
				}
			}
		}
		if len(keys) == 0 {
			continue
		}
		for k := range keys {
			c.byKey[k] = append(c.byKey[k], i)
		}
		c.last = append(c.last, p.Last)
	}
	a.travMu.Lock()
	if a.trav.imRows == nil {
		a.trav.imRows = map[string]*nearbyRows{}
	}
	a.trav.imRows[avatar] = c
	a.travMu.Unlock()
	return c, nil
}

func hasAvatar(list []string, avatar string) bool {
	for _, x := range list {
		if strings.EqualFold(x, avatar) {
			return true
		}
	}
	return false
}

// row is the one Friends row a nearby name is, or -1.
func (c *nearbyRows) row(name string) int {
	k := speakerKey(name)
	if k == "" || len(c.byKey[k]) != 1 {
		return -1
	}
	return c.byKey[k][0]
}

// tierNearby puts a stay's "also nearby" people in their groups. With the
// trip's avatar turned off nothing of its chats is read: all are others.
func (a *App) tierNearby(t travel.Trip, gs []travel.Guess) ([]travel.Guess, error) {
	if len(gs) == 0 || hasAvatar(a.HiddenAvatars(), t.Avatar) {
		return travel.TierNearby(gs, func(string) (travel.Contact, bool) { return travel.Contact{}, false }), nil
	}
	c, err := a.imRows(t.Avatar)
	if err != nil {
		return nil, err
	}
	arrive, leave := t.When(), travel.StayEnd(t)
	near := map[int]int{} // row -> minutes from the stay
	ims, err := a.Index().IMsNear(t.Avatar,
		travel.Clock(arrive.Add(-travel.TalkedBefore), time.Local, true), travel.Clock(arrive, time.Local, true),
		travel.Clock(leave, time.Local, false), travel.Clock(leave.Add(travel.TalkedAfter), time.Local, false))
	if err != nil {
		return nil, err
	}
	for _, im := range ims {
		i, ok := c.byChat[im.Key]
		if !ok {
			continue
		}
		gap, ok := travel.GapTo(im.Before, im.During, im.After, arrive, leave, time.Local)
		if !ok {
			continue
		}
		if old, seen := near[i]; !seen || abs(gap) < abs(old) {
			near[i] = gap
		}
	}
	return travel.TierNearby(gs, func(name string) (travel.Contact, bool) {
		i := c.row(name)
		if i < 0 {
			return travel.Contact{}, false
		}
		gap, ok := near[i]
		return travel.Contact{Near: ok, Gap: gap, Last: c.last[i]}, true
	}), nil
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// NearbyLine is one line of "Show nearby chat": its time, who and what,
// and a plain mark for the user's own lines and the people of the first
// two groups.
type NearbyLine struct {
	Day     string `json:"day"`
	Time    string `json:"time"`
	Speaker string `json:"speaker"`
	Kind    string `json:"kind"`
	Text    string `json:"text"`
	Mark    string `json:"mark,omitempty"` // "you", travel.TierTalked or travel.TierKnown
	Mine    bool   `json:"mine,omitempty"` // the user's own line, by any of their avatars (v0.24.1)
	// NoName is index.Line's, for "Who is this?" (v0.99.14).
	NoName []string `json:"noName,omitempty"`
}

// NearbyChat is a stay's nearby chat for "Show nearby chat" (v0.24.0):
// from travel.ShowBefore before the arrival to travel.ShowAfter after the
// stay ended, oldest first, at most travel.ShowMax lines. Total counts
// them all; Rest, when there are more, is the first line not shown, which
// the page opens in the normal reader. It only reads.
type NearbyChat struct {
	Lines []NearbyLine `json:"lines"`
	Total int          `json:"total"`
	Rest  *index.Line  `json:"rest,omitempty"`
}

// NearbyChatOf reads a trip's nearby chat for the window.
func (a *App) NearbyChatOf(key string) (NearbyChat, error) {
	start := time.Now()
	t, err := a.trip(key)
	if err != nil {
		return NearbyChat{}, err
	}
	from := travel.Clock(t.When().Add(-travel.ShowBefore), time.Local, true)
	to := travel.Clock(travel.StayEnd(t).Add(travel.ShowAfter), time.Local, false)
	lines, total, err := a.Index().NearbyLines(t.Avatar, from, to, travel.ShowMax+1)
	if err != nil {
		return NearbyChat{}, err
	}
	out := NearbyChat{Lines: []NearbyLine{}, Total: total}
	if len(lines) > travel.ShowMax {
		rest := lines[travel.ShowMax]
		out.Rest, lines = &rest, lines[:travel.ShowMax]
	}
	// The marks: the same groups as the fold.
	marks := map[string]string{}
	if gs, _, err := a.NearbyGuesses(key); err == nil {
		for _, g := range gs {
			if g.Tier == travel.TierTalked || g.Tier == travel.TierKnown {
				marks[sorting.NameKey(g.Name)] = g.Tier
			}
		}
	}
	self := a.selfName(t.Avatar)
	mine := a.Mine()
	for _, l := range lines {
		nl := NearbyLine{Day: l.Day, Time: l.Time, Speaker: l.Speaker, Kind: l.Kind, Text: l.Text, NoName: l.NoName}
		// Another of the user's own avatars nearby is "you" too (v0.24.1).
		nl.Mine = mine(t.Avatar, l.Speaker, l.Kind)
		if l.Kind != "system" && self(l.Speaker) || nl.Mine {
			nl.Mark = "you"
			nl.Mine = true
		} else {
			nl.Mark = marks[sorting.NameKey(l.Speaker)]
		}
		out.Lines = append(out.Lines, nl)
	}
	// Counts and a time only.
	log.Printf("travel: nearby chat shown for a stay: %d of %d lines, %d ms", len(out.Lines), total, time.Since(start).Milliseconds())
	return out, nil
}
