package app

import (
	"log"
	"slices"
	"strings"
	"time"

	"keepsake/internal/index"
	"keepsake/internal/query"
	"keepsake/internal/sorting"
)

// This file serves the "Same chat?" box (v0.11.2; since v0.99.7 it asks
// by person and opens by itself when a possible match was never asked).
// The suggestions are worked out from the rows of every tab, read-only;
// only the user's answers are saved, each as an entry in the Inbox
// Archive (sorting.json), like every other sorting decision.

// Suggestions is what the bell and the "Same chat?" box show.
type Suggestions struct {
	// Groups are the main names, each with its possible matches (v0.99.7).
	// Fresh counts the matches the user was never asked about: the box
	// opens by itself only for those.
	Groups []sorting.MatchGroup `json:"groups"`
	Fresh  int                  `json:"fresh"`

	Cards      []sorting.Suggestion `json:"cards"`
	VeryLikely int                  `json:"veryLikely"` // cards that say "Very likely"
	Warn       string               `json:"warn,omitempty"`
}

// Suggestions works out the "Same chat?" matches for every avatar.
func (a *App) Suggestions() (Suggestions, error) {
	r, warn, err := a.Rules()
	if err != nil {
		return Suggestions{}, err
	}
	return a.suggestionsBy(r, warn)
}

func (a *App) suggestionsBy(r index.Rules, warn string) (Suggestions, error) {
	in, err := a.suggestRows(r)
	if err != nil {
		return Suggestions{}, err
	}
	s := Suggestions{Cards: sorting.Suggest(in, r.Engine, r.State), Warn: warn}
	if s.Cards == nil {
		s.Cards = []sorting.Suggestion{}
	}
	for _, c := range s.Cards {
		if c.Sure == sorting.VeryLikely {
			s.VeryLikely++
		}
	}
	s.Groups = sorting.Matches(s.Cards, r.Engine, r.State)
	asked := map[string]bool{}
	for _, id := range a.Config().Settings.SameAsked {
		asked[id] = true
	}
	byKey := map[string]sorting.SuggestRow{}
	for _, row := range in {
		byKey[row.Key] = row
	}
	for i := range s.Groups {
		g := &s.Groups[i]
		if row, ok := byKey[g.Main.Key]; ok {
			g.Main = row // with its lines and dates
		}
		for j := range g.Rows {
			if g.Rows[j].New = !asked[g.Rows[j].ID]; g.Rows[j].New {
				s.Fresh++
			}
		}
	}
	return s, nil
}

// suggestRows are every avatar's rows, as the suggestions see them.
func (a *App) suggestRows(r index.Rules) ([]sorting.SuggestRow, error) {
	rows, err := a.Index().Rows("", r)
	if err != nil {
		return nil, err
	}
	in := make([]sorting.SuggestRow, 0, len(rows))
	for _, p := range rows {
		if p.Type == "nearby" {
			continue // an avatar's own nearby chat is never a copy of another chat
		}
		in = append(in, sorting.SuggestRow{Key: p.Key, Name: p.Name, Place: p.Place, Type: p.Type, Lines: p.Lines, First: p.First, Last: p.Last, Names: index.RowKeys(p)[1:]})
	}
	return in, nil
}

// Answer is the user's answer to one card, or "yesall" for every card that
// says "Very likely".
type Answer struct {
	// "group" (v0.99.7) is the box's "Group the ticked ones": Yes and No
	// are the IDs of the ticked and the unticked matches. "later" is "Ask me
	// later": it decides nothing, and the box does not open again by itself
	// for the matches there are now.
	//
	// "yes", "no" and "yesall" answer whole cards; "alsoyes" and "alsono" a
	// people card's follow-up question (v0.11.3).
	Action string   `json:"action"`
	Yes    []string `json:"yes,omitempty"`
	No     []string `json:"no,omitempty"`
	ID     string   `json:"id"` // the card, for yes and no; "tail:<key>" for the follow-up
}

var (
	errNoCard   = &query.Error{Msg: "That suggestion is not there any more (the lists may have changed). Reload and look again."}
	errMatches  = &query.Error{Msg: "The lists changed while the box was open, so nothing was saved. Look at the names again, then press Group the ticked ones."}
	errNoAnswer = &query.Error{Msg: "Unknown answer."}
	errNoneSure = &query.Error{Msg: "There is nothing marked “Very likely” to say yes to."}
)

// maxAsked is how many matches are remembered as asked about; the oldest
// are forgotten first.
const maxAsked = 5000

// setAsked remembers that the user was asked about these matches, so the
// box does not open by itself for them again. It is how the page behaves,
// not a decision, so it is in this computer's settings: short codes, never
// a name.
func (a *App) setAsked(groups []sorting.MatchGroup) error {
	var fresh []string
	for _, g := range groups {
		for _, m := range g.Rows {
			if m.New {
				fresh = append(fresh, m.ID)
			}
		}
	}
	if len(fresh) == 0 {
		return nil
	}
	return a.switchTo(func(c *Config) {
		all := append(slices.Clone(c.Settings.SameAsked), fresh...)
		c.Settings.SameAsked = all[max(0, len(all)-maxAsked):]
	})
}

// group saves the box's answer: every match there is now must have been on
// screen, ticked or not, so nothing is decided that the user did not see.
func (a *App) group(ans Answer, now time.Time) ([]sorting.Entry, error) {
	r, warn, err := a.Rules()
	if err != nil {
		return nil, err
	}
	sug, err := a.suggestionsBy(r, warn)
	if err != nil {
		return nil, err
	}
	yes, no := map[string]bool{}, map[string]bool{}
	for _, id := range ans.Yes {
		yes[id] = true
	}
	for _, id := range ans.No {
		no[id] = true
	}
	n := 0
	for _, g := range sug.Groups {
		for _, m := range g.Rows {
			if yes[m.ID] == no[m.ID] {
				return nil, errMatches
			}
			n++
		}
	}
	if n == 0 || n != len(yes)+len(no) {
		return nil, errMatches
	}
	add := sorting.Grouping(sug.Groups, sug.Cards, yes, r.State)
	added, err := a.saveAnswer(add, now)
	if err != nil {
		return nil, err
	}
	// Answered now, so an Undo later does not open the box by itself. The
	// answer itself is saved: this failing would only ask once more.
	if err := a.setAsked(sug.Groups); err != nil {
		log.Printf("same chat: what was asked could not be remembered")
	}
	return added, nil
}

// Answer records an answer. "Ask me later" is not a decision: it is only
// remembered in this computer's settings. Every Yes and No is saved with
// AddStrict, so a damaged, recovered or unwritable sorting.json refuses
// the answer in plain words and no earlier choice is lost.
func (a *App) Answer(ans Answer, now time.Time) ([]sorting.Entry, error) {
	added, err := a.answer(ans, now)
	if len(added) > 0 {
		a.forgetCounts()
	}
	return added, err
}

func (a *App) answer(ans Answer, now time.Time) ([]sorting.Entry, error) {
	switch ans.Action {
	case "alsoyes", "alsono":
		return a.answerAlso(ans, now)
	case "group":
		return a.group(ans, now)
	}
	sug, err := a.Suggestions()
	if err != nil {
		return nil, err
	}
	var cards []sorting.Suggestion
	switch ans.Action {
	case "later":
		return []sorting.Entry{}, a.setAsked(sug.Groups)
	case "yes", "no":
		for _, c := range sug.Cards {
			if c.ID == ans.ID {
				cards = append(cards, c)
			}
		}
		if len(cards) == 0 {
			return nil, errNoCard
		}
	case "yesall":
		for _, c := range sug.Cards {
			if c.Sure == sorting.VeryLikely {
				cards = append(cards, c)
			}
		}
		if len(cards) == 0 {
			return nil, errNoneSure
		}
	default:
		return nil, errNoAnswer
	}
	yes := ans.Action != "no"
	var add []sorting.Entry
	for _, c := range cards {
		add = append(add, answerEntries(c, yes)...)
	}
	return a.saveAnswer(add, now)
}

// saveAnswer saves an answer's entries, each merge into the row its target
// ends in now.
func (a *App) saveAnswer(add []sorting.Entry, now time.Time) ([]sorting.Entry, error) {
	return a.sortingStore().AddStrict(now, func(st sorting.State) error {
		for i := range add {
			e := &add[i]
			if e.Kind == sorting.KindMerge {
				e.To = st.Final(e.To)
				if e.To == e.Key {
					return errSelfMerge
				}
				if cur, ok := st.Current(sorting.KindMerge, e.Key); ok {
					e.From = cur.To
				}
			}
		}
		return nil
	}, add...)
}

// answerAlso records the answer to a people card's follow-up. The card
// itself has gone once its Yes merged its rows, so the ending is looked up
// again in the rows as they are now. Yes makes it a copy-tail rule, just
// like a Yes on a tail card; No is remembered, so it is not asked again.
func (a *App) answerAlso(ans Answer, now time.Time) ([]sorting.Entry, error) {
	k, ok := strings.CutPrefix(ans.ID, "tail:")
	if !ok || k == "" {
		return nil, errNoCard
	}
	r, _, err := a.Rules()
	if err != nil {
		return nil, err
	}
	// The same answer given twice (a double click, or a second click while
	// the first was being saved) is already done: say so by changing
	// nothing, rather than "That suggestion is not there any more" when
	// the answer was in fact saved (v0.11.4).
	yes := ans.Action == "alsoyes"
	for _, c := range r.State.Computers {
		if yes && sorting.TailKey(c) == k {
			return []sorting.Entry{}, nil
		}
	}
	if !yes && r.State.NotTails[k] {
		return []sorting.Entry{}, nil
	}
	in, err := a.suggestRows(r)
	if err != nil {
		return nil, err
	}
	tail, rows, ok := sorting.Ending(in, r.Engine, r.State, k)
	if !ok {
		return nil, errNoCard
	}
	c := sorting.Suggestion{ID: ans.ID, Kind: "tail", Tail: tail, Rows: rows, Chats: len(rows)}
	return a.sortingStore().AddStrict(now, nil, answerEntries(c, yes)...)
}

// answerEntries are the Inbox Archive entries one answer makes.
func answerEntries(c sorting.Suggestion, yes bool) []sorting.Entry {
	var names, keys []string
	for _, r := range c.Rows {
		names = append(names, r.Name)
		keys = append(keys, r.Key)
	}
	switch {
	case c.Kind == "tail" && yes:
		// One of "My other computers": a user rule, so every row with
		// this tail joins its plain row, in later months too.
		return []sorting.Entry{{Kind: sorting.KindComputer, Key: sorting.TailKey(c.Tail), Name: c.Tail, To: c.Tail, Files: names, Via: "suggestion"}}
	case c.Kind == "tail":
		return []sorting.Entry{{Kind: sorting.KindNotSame, Key: c.ID, Name: c.Tail, Files: names, Via: "suggestion"}}
	case yes:
		var out []sorting.Entry
		for _, r := range c.Rows {
			if r.Key == c.Into.Key {
				continue
			}
			out = append(out, sorting.Entry{Kind: sorting.KindMerge, Key: r.Key, Name: r.Name, To: c.Into.Key, ToName: c.Into.Name, Via: "suggestion"})
		}
		return out
	default:
		return []sorting.Entry{{Kind: sorting.KindNotSame, Key: c.ID, Name: c.Into.Name, Files: names, Keys: keys, Via: "suggestion"}}
	}
}
