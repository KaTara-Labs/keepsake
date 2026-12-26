package sorting

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"sort"
)

// The "Same chat?" box (v0.99.7) asks by person: a main name, and each
// possible match under it with a tick box of its own. The matches are the
// cards of Suggest, put together by the row they would join.

// MatchGroup is one main name with its possible matches.
type MatchGroup struct {
	Main SuggestRow `json:"main"`
	Rows []Match    `json:"rows"`
}

// Match is one row that may belong to a group's main row.
type Match struct {
	SuggestRow
	// ID is a short code for this pair of names, so an answer names what it
	// answers, and what was asked is remembered without keeping any name.
	ID string `json:"id"`
	// Tail is the ending that makes it look like a copy, "" for another
	// way of writing the name ("Resident").
	Tail string `json:"tail,omitempty"`
	// Clear is true for a clear computer copy: its box starts ticked.
	Clear bool `json:"clear"`
	// New is true until the user was asked about it once (see app).
	New bool `json:"new,omitempty"`
}

// MatchID is the code of a pair of rows.
func MatchID(main, row string) string {
	p := Pair(main, row)
	h := sha256.Sum256([]byte(p[0] + "\x00" + p[1]))
	return hex.EncodeToString(h[:6])
}

// computerWord is a word computers' names have and people's do not.
var computerWord = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:desktop|laptop|macbook|imac|mac|pc|computer|workstation|notebook|thinkpad)(?:[^\p{L}]|$)`)

// clearCopy reports whether an ending is clearly a computer's: it says so
// itself, or it is on enough people's names, with copies written in the
// same months as the plain chats.
func clearCopy(tail string, card *Suggestion) bool {
	if computerWord.MatchString(tail) {
		return true
	}
	return card != nil && card.fits && card.Bases >= sureTailBases
}

// Matches puts the cards of Suggest together by main row. Pairs the user
// already said are not the same are left out.
func Matches(cards []Suggestion, e Engine, st State) []MatchGroup {
	groups := map[string]*MatchGroup{}
	into := map[string]string{} // match -> its main row
	add := func(main, r SuggestRow, tail string, clear bool) {
		if main.Key == r.Key || into[r.Key] != "" || st.NotPairs[Pair(main.Key, r.Key)] {
			return
		}
		// A main row that is itself a match goes with its own main row.
		for m, ok := into[main.Key]; ok; m, ok = into[main.Key] {
			if m == r.Key {
				return
			}
			main = groups[m].Main
		}
		if st.NotPairs[Pair(main.Key, r.Key)] {
			return
		}
		g := groups[main.Key]
		if g == nil {
			g = &MatchGroup{Main: main}
			groups[main.Key] = g
		}
		into[r.Key] = main.Key
		g.Rows = append(g.Rows, Match{SuggestRow: r, ID: MatchID(main.Key, r.Key), Tail: tail, Clear: clear})
		if own := groups[r.Key]; own != nil { // r had matches of its own: they follow it
			delete(groups, r.Key)
			for _, m := range own.Rows {
				into[m.Key] = main.Key
				if !st.NotPairs[Pair(main.Key, m.Key)] {
					m.ID = MatchID(main.Key, m.Key)
					g.Rows = append(g.Rows, m)
				}
			}
		}
	}
	for i := range cards {
		c := &cards[i]
		if c.Kind == "tail" {
			for _, r := range c.Rows {
				if r.baseKey != "" {
					add(SuggestRow{Key: r.baseKey, Name: r.Base, Place: r.Place}, r, c.Tail, clearCopy(c.Tail, c))
				}
			}
			continue
		}
		in := map[string]bool{}
		for _, r := range c.Rows {
			in[r.Key] = true
		}
		for _, r := range c.Rows {
			tail := ""
			for _, s := range splits(e, r) {
				if in[s.base] || PersonKey(s.base) == PersonKey(c.Into.Key) {
					tail = s.tail
					break
				}
			}
			add(*c.Into, r, tail, tail != "" && clearCopy(tail, nil))
		}
	}
	out := make([]MatchGroup, 0, len(groups))
	for _, g := range groups {
		sort.SliceStable(g.Rows, func(i, j int) bool {
			a, b := g.Rows[i], g.Rows[j]
			if a.Clear != b.Clear {
				return a.Clear
			}
			return a.Key < b.Key
		})
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool {
		if ci, cj := out[i].Rows[0].Clear, out[j].Rows[0].Clear; ci != cj {
			return ci
		}
		return out[i].Main.Key < out[j].Main.Key
	})
	return out
}

// Grouping are the history entries for one press of "Group the ticked
// ones": yes holds the IDs of the ticked matches, and every other match of
// groups was left unticked.
//
// An ending ticked on every chat it was offered on becomes one of "My
// other computers", as a Yes always did, so later copies from that
// computer join by themselves. Otherwise each ticked row is merged by
// itself. The unticked ones of a group are remembered as not the same.
func Grouping(groups []MatchGroup, cards []Suggestion, yes map[string]bool, st State) []Entry {
	ticked, offered := map[string][]Match{}, map[string]int{} // by TailKey
	for _, g := range groups {
		for _, m := range g.Rows {
			if m.Tail == "" {
				continue
			}
			k := TailKey(m.Tail)
			offered[k]++
			if yes[m.ID] {
				ticked[k] = append(ticked[k], m)
			}
		}
	}
	rule := map[string]bool{}
	var out []Entry
	for i := range cards {
		c := &cards[i]
		k := TailKey(c.Tail)
		if c.Kind != "tail" || c.refused || offered[k] == 0 || len(ticked[k]) != offered[k] {
			continue
		}
		rule[k] = true
		var names []string
		for _, r := range c.Rows {
			names = append(names, r.Name)
		}
		out = append(out, Entry{Kind: KindComputer, Key: k, Name: c.Tail, To: c.Tail, Files: names, Via: "suggestion"})
	}
	for _, g := range groups {
		keys, names := []string{g.Main.Key}, []string{g.Main.Name}
		for _, m := range g.Rows {
			switch {
			case !yes[m.ID]:
				keys, names = append(keys, m.Key), append(names, m.Name)
			case m.Tail != "" && rule[TailKey(m.Tail)] && !st.Decided(m.Key):
				// Joined by the rule. A row the user sorted by hand keeps
				// its own row whatever the rules say, so it is merged.
			default:
				out = append(out, Entry{Kind: KindMerge, Key: m.Key, Name: m.Name, To: g.Main.Key, ToName: g.Main.Name, Via: "suggestion"})
			}
		}
		if len(keys) > 1 {
			sort.Strings(keys[1:])
			id := "people:"
			for i, k := range keys {
				if i > 0 {
					id += "|"
				}
				id += k
			}
			out = append(out, Entry{Kind: KindNotSame, Key: id, Name: g.Main.Name, Files: names, Keys: keys, Via: "suggestion"})
		}
	}
	return out
}
