package app

import (
	"errors"
	"log"
	"strings"
	"time"

	"keepsake/internal/index"
	"keepsake/internal/profile"
	"keepsake/internal/query"
)

// Show profile (v0.14.0): one friend's numbers and the Ask buttons. It only
// reads: nothing is saved, no file is made, and the Inbox Archive gets no
// entry. The user's own picture and notes on the same page (v0.15.0) are
// saved only by their own buttons; see notes.go. The numbers come from the index (see index.Profile), the Ask
// buttons from searches Keepsake already has.

// errNoProfile means the row is not a friend (or not in the lists any
// more).
var errNoProfile = &query.Error{Msg: "Show profile is for rows in Friends. Reload the list and try again."}

// ProfileView is what the profile page shows.
type ProfileView struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	FirstName string `json:"firstName"`
	// The newest display name with its account, how it is typed plainly,
	// and every display name the logs show, newest first (v1.2.9).
	Display string            `json:"display,omitempty"`
	User    string            `json:"user,omitempty"`
	Plain   string            `json:"plain,omitempty"`
	Known   []index.KnownName `json:"known"`
	index.Profile
	// Mine is the user's own picture and notes (v0.15.0).
	Mine Mine `json:"mine"`
}

// Profile works out the profile of the Friends row rowKey, for one avatar
// or every avatar (""). now gives today's date for the current streak.
func (a *App) Profile(rowKey, avatar string, now time.Time) (ProfileView, error) {
	start := time.Now()
	a.applyNamesIn(0) // a no-op unless a name or an avatar is new
	lists, err := a.Lists(avatar)
	if err != nil {
		return ProfileView{}, err
	}
	row, ok := findRow(lists.Rows, rowKey)
	if !ok {
		return ProfileView{}, errNoProfile
	}
	p, err := a.Index().Profile(lists.Rows, rowKey, avatar, now.Format("2006-01-02"))
	if errors.Is(err, index.ErrNotFriend) {
		return ProfileView{}, errNoProfile
	}
	if err != nil {
		return ProfileView{}, err
	}
	mine, err := a.mine(row)
	if err != nil {
		return ProfileView{}, err
	}
	known, err := a.Index().KnownNames(row.Members, avatar, a.HiddenAvatars())
	if err != nil {
		return ProfileView{}, err
	}
	if known == nil {
		known = []index.KnownName{}
	}
	typed := a.typedNames()
	for k, n := range p.Self.GivenIn {
		if typed[k] {
			p.Self.Typed += n
		}
	}
	// Counts and a time only, for test reports.
	log.Printf("show profile: opened in %d ms (%d friends, %d with a talking day)", time.Since(start).Milliseconds(), p.Friends, p.Talked)
	log.Printf("show profile: own lines found by a given name %d (typed when added %d), by the folder's name %d, by an old name %d, by You %d; %d by somebody not placed; %d chats can't be told",
		p.Self.Given, p.Self.Typed, p.Self.Folder, p.Self.Also, p.Self.Word, p.Self.Other, p.Self.Unsure)
	return ProfileView{Key: row.Key, Name: row.Name, FirstName: row.FirstName,
		Display: row.Display, User: row.User, Plain: row.Plain, Known: known, Profile: p, Mine: mine}, nil
}

// Answer cards for the Ask buttons. Each holds evidence, never a claimed
// fact: lines, who said them and when, to open in context.
type (
	// AskAnswer is one button's answer.
	AskAnswer struct {
		Button string    `json:"button"` // the button that answered (profile.Ask*), "" when the question was not understood
		Cards  []AskCard `json:"cards"`
		Empty  string    `json:"empty,omitempty"` // what to say when there are no cards
		More   bool      `json:"more,omitempty"`  // more lines were found than are shown
	}

	// AskCard is one piece of evidence.
	AskCard struct {
		Title string `json:"title"`          // "First talking day", "Possible rezday: Mar 5", ...
		Sure  bool   `json:"sure"`           // from the friend's own chat or full name; false for a first name or nickname
		Note  string `json:"note,omitempty"` // a short plain note under the title
		Day   string `json:"day,omitempty"`
		// For a possible rezday (v0.15.0): the dates the line names, as
		// shown in the title, for the card's "Use this".
		Rezdays []string `json:"rezdays,omitempty"`
		// Lines are the lines of the card, the one to open in context
		// first.
		Lines []index.Line `json:"lines"`
		// dates are the dates a possible rezday's line names, for the
		// Calendar's guess (v0.16.0).
		dates []profile.Guess
	}
)

// Lines each card shows.
const (
	dayCardLines = 6
	rezdayRead   = 400 // lines read per group for the Rezday button
	rezdayMax    = 60  // cards shown at most
)

// Ask answers one Ask button for a friend, or (button "") works out the
// button from a typed question first.
func (a *App) Ask(rowKey, avatar, button, question string, now time.Time) (AskAnswer, error) {
	if button == "" {
		button = profile.Pick(question)
		if button == "" {
			return AskAnswer{Cards: []AskCard{}, Empty: "I don't know how to answer that yet. Try one of the buttons."}, nil
		}
	}
	lists, err := a.Lists(avatar)
	if err != nil {
		return AskAnswer{}, err
	}
	row, ok := findRow(lists.Rows, rowKey)
	if !ok {
		return AskAnswer{}, errNoProfile
	}
	a.applyNamesIn(0)
	ix := a.Index()
	out := AskAnswer{Button: button, Cards: []AskCard{}}
	switch button {
	case profile.AskFirst, profile.AskLast:
		p, err := ix.Profile(lists.Rows, rowKey, avatar, now.Format("2006-01-02"))
		if errors.Is(err, index.ErrNotFriend) {
			return AskAnswer{}, errNoProfile
		}
		if err != nil {
			return AskAnswer{}, err
		}
		day, title := p.Talk.FirstTalk, "First talking day"
		if button == profile.AskLast {
			day, title = p.Talk.LastTalk, "Last talking day"
		}
		if day == "" && p.Self.Unsure > 0 {
			out.Empty = "Keepsake can't tell yet which lines are yours in your IMs with " + row.Name + ". Name your account first: the button is on this page."
			return out, nil
		}
		if day == "" {
			out.Empty = "Keepsake found no day on which you both said something in your IMs with " + row.Name + "."
			return out, nil
		}
		lines, err := ix.DayLines(row.Members, avatar, day, dayCardLines)
		if err != nil {
			return AskAnswer{}, err
		}
		out.Cards = append(out.Cards, AskCard{Title: title, Sure: true, Day: day, Lines: lines})
	case profile.AskMention:
		f := index.Filters{Avatar: avatar, With: row.Members, Everywhere: true}
		l, err := ix.Oldest(f)
		if err != nil {
			return AskAnswer{}, err
		}
		if l != nil {
			out.Cards = append(out.Cards, AskCard{Title: "Oldest line about " + row.Name, Sure: true, Note: whereNote(*l, row.Name), Day: l.Day, Lines: []index.Line{*l}})
		}
		for _, g := range index.MentionGroups(row, row.Nicknames, row.NoFirst) {
			f.Mention = &index.Mention{Fold: g.Fold, Skip: g.Skip}
			l, err := ix.Oldest(f)
			if err != nil {
				return AskAnswer{}, err
			}
			if l != nil {
				out.Cards = append(out.Cards, AskCard{Title: "Oldest line naming “" + g.Word + "”", Note: groupNote(g), Day: l.Day, Lines: []index.Line{*l}})
			}
		}
		if len(out.Cards) == 0 {
			out.Empty = "Keepsake found no dated line with or about " + row.Name + "."
		}
	case profile.AskRezday:
		cards, more, err := rezdayAnswer(ix, row, avatar)
		if err != nil {
			return AskAnswer{}, err
		}
		out.Cards, out.More = append(out.Cards, cards...), more
		if len(out.Cards) == 0 {
			out.Empty = "Keepsake found no line with or about " + row.Name + " that says rezday, rez day, res day, birthday, bday, born or joined."
		}
	default:
		return AskAnswer{}, &query.Error{Msg: "Unknown question."}
	}
	return out, nil
}

// rezdayAnswer is the Rezday button's cards for one friend: lines with or
// by them first (sure), then each "maybe" group, at most rezdayMax. The
// Calendar's "Guess from chat" (v0.16.0) is worked out from the same
// cards, so it never says anything the button would not show.
func rezdayAnswer(ix *index.Index, row index.Person, avatar string) ([]AskCard, bool, error) {
	f := index.Filters{Avatar: avatar, With: row.Members, Everywhere: true}
	out, more, err := rezdayCards(ix, f, true, "")
	if err != nil {
		return nil, false, err
	}
	for _, g := range index.MentionGroups(row, row.Nicknames, row.NoFirst) {
		f.Mention = &index.Mention{Fold: g.Fold, Skip: g.Skip}
		cards, m, err := rezdayCards(ix, f, false, groupNote(g))
		if err != nil {
			return nil, false, err
		}
		out, more = append(out, cards...), more || m
	}
	if len(out) > rezdayMax {
		out, more = out[:rezdayMax], true
	}
	return out, more, nil
}

// rezdayCards finds the lines of one search that hold a rezday or birthday
// word as a whole word, and the dates each one mentions.
func rezdayCards(ix *index.Index, f index.Filters, sure bool, note string) ([]AskCard, bool, error) {
	lines, err := ix.Find(profile.Query(), f, rezdayRead+1)
	if err != nil {
		return nil, false, err
	}
	cards, more := cardsOf(lines, sure, note)
	return cards, more, nil
}

// cardsOf makes the cards of one search's lines, newest first: at most
// rezdayRead lines are read (more says there were more).
func cardsOf(lines []index.Line, sure bool, note string) ([]AskCard, bool) {
	more := len(lines) > rezdayRead
	if more {
		lines = lines[:rezdayRead]
	}
	var out []AskCard
	for _, l := range lines {
		kind := profile.Kind(l.Text)
		if kind == "" {
			continue // the word was only part of a longer one ("stubborn")
		}
		what := "Possible " + kind
		title := what + ": no date in the line"
		dates := profile.Dates(l.Text)
		var labels []string
		for _, d := range dates {
			labels = append(labels, d.Label())
		}
		if len(labels) > 0 {
			title = what + ": " + strings.Join(labels, ", ")
		}
		c := AskCard{Title: title, Sure: sure, Note: note, Day: l.Day, Lines: []index.Line{l}}
		if kind == "rezday" {
			c.Rezdays = labels
			c.dates = dates
		}
		out = append(out, c)
	}
	return out, more
}

// whereNote says where a sure line was found.
func whereNote(l index.Line, name string) string {
	switch l.Where {
	case "chat":
		return "In your IMs with " + name
	case "said":
		return name + " said it in another chat"
	}
	return "A line that names " + name
}

// groupNote says why a "maybe" line was found.
func groupNote(g index.MentionGroup) string {
	if g.Kind == index.MentionNickname {
		return "Maybe: names their nickname “" + g.Word + "”, which other people can share"
	}
	return "Maybe: names their first name “" + g.Word + "”, which other people can share"
}
