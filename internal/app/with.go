package app

import (
	"log"
	"strings"
	"time"

	"keepsake/internal/index"
	"keepsake/internal/query"
	"keepsake/internal/sorting"
	"keepsake/internal/travel"
)

// "With" suggestions (v0.19.1, see travel/with.go): who may have been
// with the user on a trip, guessed from teleport offers in IM logs and,
// on request, from who spoke in nearby chat during the stay. Guesses are
// worked out from the index (a cache that can be rebuilt) and kept only
// in memory; they are never written to travel.json. What the user
// decides (accept a guess, say someone was not there, add a person) is
// saved in travel.json's history, with Undo and Redo, and a guess never
// changes it.
//
// Names come only from IM file names Keepsake already has (the chat's
// name), never from anything an offer's line says and never from the
// network. Logs say counts only.

// offerLines reads an avatar's teleport offers from the index, once per
// change of the index.
func (a *App) offerLines(avatar string) []travel.Offer {
	ix := a.Index()
	gen := ix.Gen()
	a.travMu.Lock()
	if a.trav.offers == nil {
		a.trav.offers = map[string]offersRead{}
	}
	o, ok := a.trav.offers[avatar]
	a.travMu.Unlock()
	if ok && o.gen == gen {
		return o.offers
	}
	start := time.Now()
	raw, err := ix.OfferLines(avatar, travel.OriginSpeaker, travel.OfferWord)
	if err != nil {
		return nil
	}
	o = offersRead{gen: gen}
	sent, got, nowhere, other := 0, 0, 0, 0
	for _, l := range raw {
		kind, where := travel.ParseOffer(l.Text)
		switch kind {
		case travel.OfferSent:
			sent++
			o.offers = append(o.offers, travel.Offer{Friend: l.Chat, Day: l.Day, Time: l.Time})
		case travel.OfferGot:
			got++
			o.offers = append(o.offers, travel.Offer{Friend: l.Chat, Day: l.Day, Time: l.Time, In: true,
				Region: where.Region, Pos: where.Pos, HasPos: where.HasPos})
		case travel.OfferNoWhere:
			nowhere++
		default:
			other++
		}
	}
	if len(raw) > 0 {
		// Counts and a time only: never names, places or text. "other"
		// are lines that mention a teleport in a shape not known as an
		// offer, so a new wording shows up here.
		log.Printf("travel: read %d teleport lines from IM logs: %d offers sent, %d offers to you, %d with no place, %d other, %d ms",
			len(raw), sent, got, nowhere, other, time.Since(start).Milliseconds())
	}
	a.travMu.Lock()
	a.trav.offers[avatar] = o
	a.travMu.Unlock()
	return o.offers
}

// withGuesses works out the guesses for the avatars' trips (by trip
// key), again only when the index or the trips changed.
func (a *App) withGuesses(seen map[string][]travel.Visit, avatars []string) map[string][]travel.Guess {
	gen := a.Index().Gen()
	out := map[string][]travel.Guess{}
	made, with, high, twice, wrote := 0, 0, 0, 0, 0
	start := time.Now()
	for _, av := range avatars {
		vs := seen[av]
		var last time.Time
		if n := len(vs); n > 0 {
			last = vs[n-1].At
		}
		a.travMu.Lock()
		if a.trav.guesses == nil {
			a.trav.guesses = map[string]guessesMade{}
		}
		g, ok := a.trav.guesses[av]
		a.travMu.Unlock()
		if !ok || g.gen != gen || g.visits != len(vs) || !g.last.Equal(last) {
			offers := a.offerLines(av)
			g = guessesMade{gen: gen, visits: len(vs), last: last, guesses: map[string][]travel.Guess{}}
			for i, gs := range travel.GuessWith(vs, offers, time.Local, a.replies(av)) {
				g.guesses[travel.TripKey(av, vs[i])] = gs
				with++
				made += len(gs)
				for _, x := range gs {
					for _, e := range x.Evidence {
						if e.Early {
							high++
						}
						if e.Offers > 1 {
							twice++
						}
						if e.Wrote != nil {
							wrote++
						}
					}
				}
			}
			a.travMu.Lock()
			a.trav.guesses[av] = g
			a.travMu.Unlock()
		}
		for k, gs := range g.guesses {
			out[k] = gs
		}
	}
	if made > 0 {
		// Counts only.
		log.Printf("travel: %d With guesses on %d trips (offers you sent: %d early, %d repeated, %d with a reply), %d ms",
			made, with, high, twice, wrote, time.Since(start).Milliseconds())
	}
	return out
}

// replies looks up, for Why?, when a friend first wrote in IM after an
// offer the user sent them (v0.19.1 amendments 2). Times only.
func (a *App) replies(avatar string) travel.Replies {
	ix := a.Index()
	isSelf := a.selfName(avatar)
	return func(friend, day, clock string, until time.Time) (string, string, bool) {
		d, c, ok, err := ix.ReplyTime(avatar, friend, travel.OriginSpeaker, day+" "+clock,
			until.In(time.Local).Format("2006-01-02 15:04:05"), isSelf)
		return d, c, ok && err == nil
	}
}

// selfName says whether a speaker's name is the avatar itself (or the
// viewer's "You"): the one rule of index/self.go, with the names the user
// gave their avatars.
func (a *App) selfName(avatar string) func(string) bool {
	return selfTest(a.ownNames().Self(avatar))
}

func selfTest(self index.Self) func(string) bool {
	return func(name string) bool { return sorting.Loose(name) == "" || self.Is(name) }
}

// MaxNotWith is how many people a trip may be marked "not with".
const MaxNotWith = 100

// cleanName tidies one typed or picked name: spaces made single, nothing
// over the field's limit.
func cleanName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return "", &query.Error{Msg: "Choose a name first."}
	}
	if c := len([]rune(name)); c > MaxNoteField {
		return "", tooLong("A name", c, MaxNoteField)
	}
	return name, nil
}

func withoutName(list []string, name string) []string {
	var out []string
	for _, x := range list {
		if !travel.SameName(x, name) {
			out = append(out, x)
		}
	}
	return out
}

func hasPerson(list []string, name string) bool {
	for _, x := range list {
		if travel.SameName(x, name) {
			return true
		}
	}
	return false
}

func sameList(a, b []string) bool { return strings.Join(a, "\x00") == strings.Join(b, "\x00") }

// notWithEntry is the entry that sets a trip's "not with" list, or nil
// when it would change nothing.
func notWithEntry(t travel.Trip, label string, next []string) (*travel.Entry, error) {
	if sameList(t.NotWith, next) {
		return nil, nil
	}
	if len(next) > MaxNotWith {
		return nil, &query.Error{Msg: "A trip can have at most " + num(MaxNotWith) + " people marked as not with you. Nothing was saved."}
	}
	e := &travel.Entry{Kind: travel.KindNotWith, Trip: t.Key, Name: label, Details: &travel.Details{With: next}}
	if len(t.NotWith) > 0 {
		e.From = num(len(t.NotWith))
	}
	return e, nil
}

// AcceptGuess adds a person to a trip's With (from a guess or picked),
// as the user's own entry: a later guess never changes it. If the user
// had said that person was not there, that is taken back in the same
// step.
func (a *App) AcceptGuess(key, name string, now time.Time) ([]travel.Entry, error) {
	name, err := cleanName(name)
	if err != nil {
		return nil, err
	}
	t, err := a.trip(key)
	if err != nil {
		return nil, err
	}
	label := tripLabel(t)
	var want []travel.Entry
	if !hasPerson(t.Details.With, name) {
		d := t.Details
		d.With = append(append([]string{}, d.With...), name)
		d, err = CleanTrip(d)
		if err != nil {
			return nil, err
		}
		x := travel.Entry{Kind: travel.KindTrip, Trip: t.Key, Name: label, Details: &d}
		if !t.Details.Empty() {
			x.From = "details"
		}
		want = append(want, x)
	}
	if e, err := notWithEntry(t, label, withoutName(t.NotWith, name)); err != nil {
		return nil, err
	} else if e != nil {
		want = append(want, *e)
	}
	if len(want) == 0 {
		return []travel.Entry{}, nil
	}
	out, err := a.travelStore().Add(now, nil, want...)
	if err == nil {
		log.Printf("travel: a With guess accepted (%d changes)", len(out))
	}
	return out, err
}

// DismissGuess says a person was not on a trip: their guess is not shown
// again, and if they were in the trip's With they are taken out.
func (a *App) DismissGuess(key, name string, now time.Time) ([]travel.Entry, error) {
	name, err := cleanName(name)
	if err != nil {
		return nil, err
	}
	t, err := a.trip(key)
	if err != nil {
		return nil, err
	}
	label := tripLabel(t)
	var want []travel.Entry
	if hasPerson(t.Details.With, name) {
		d := t.Details
		d.With = withoutName(d.With, name)
		x := travel.Entry{Kind: travel.KindTrip, Trip: t.Key, Name: label, Details: &d, From: "details"}
		want = append(want, x)
	}
	if !hasPerson(t.NotWith, name) {
		e, err := notWithEntry(t, label, append(append([]string{}, t.NotWith...), name))
		if err != nil {
			return nil, err
		}
		if e != nil {
			want = append(want, *e)
		}
	}
	if len(want) == 0 {
		return []travel.Entry{}, nil
	}
	out, err := a.travelStore().Add(now, nil, want...)
	if err == nil {
		log.Printf("travel: a With guess removed (%d changes)", len(out))
	}
	return out, err
}

// nextNotWith is a trip's "not with" list after an Edit dialog save:
// what the dialog sent (or what it was), plus the guessed people the user
// took out of With (so the guess does not come straight back), minus
// anyone now in With.
func nextNotWith(t travel.Trip, sent *[]string, with []string) ([]string, error) {
	var next []string
	if sent != nil {
		for _, n := range *sent {
			n = strings.Join(strings.Fields(n), " ")
			if n == "" || hasPerson(next, n) {
				continue
			}
			if c := len([]rune(n)); c > MaxNoteField {
				return nil, tooLong("A name", c, MaxNoteField)
			}
			next = append(next, n)
		}
	} else {
		next = append(next, t.NotWith...)
	}
	for _, old := range t.Details.With {
		if !hasPerson(with, old) && t.Guessed(old) && !hasPerson(next, old) {
			next = append(next, old)
		}
	}
	var out []string
	for _, n := range next {
		if !hasPerson(with, n) {
			out = append(out, n)
		}
	}
	return out, nil
}

// NearbyGuesses are the "also nearby" people of a trip: who spoke in the
// avatar's nearby chat during the stay (Low; never put in With by
// Keepsake). chat is false when no nearby chat at all was saved for that
// time, so the page can say so. Since v0.24.0 each is in one of three
// groups, by the avatar's private chats with them (see nearby.go), and
// they come in the groups' order.
func (a *App) NearbyGuesses(key string) (out []travel.Guess, chat bool, err error) {
	t, err := a.trip(key)
	if err != nil {
		return nil, false, err
	}
	from := t.When().In(time.Local).Format("2006-01-02 15:04")
	to := travel.StayEnd(t).In(time.Local).Format("2006-01-02 15:04:05")
	speakers, err := a.Index().NearbySpeakers(t.Avatar, from, to)
	if err != nil {
		return nil, false, err
	}
	out, err = a.tierNearby(t, travel.NearbySpeakers(t, speakers, a.selfName(t.Avatar)))
	if err != nil {
		return nil, false, err
	}
	if out == nil {
		out = []travel.Guess{}
	}
	return out, len(speakers) > 0, nil
}
