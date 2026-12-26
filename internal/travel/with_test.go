package travel

import (
	"strings"
	"testing"
	"time"
)

func TestParseOffer(t *testing.T) {
	const agent = "secondlife:///app/agent/0f3c1a2b-0000-4000-8000-00000000abcd/about"
	cases := []struct {
		text   string
		want   OfferRead
		region string
		pos    [3]int
		hasPos bool
	}{
		{"Teleport offer sent to " + agent, OfferSent, "", [3]int{}, false},
		// The link in real outgoing lines ends in /completename (amendments 2).
		{"Teleport offer sent to secondlife:///app/agent/0f3c1a2b-0000-4000-8000-00000000abcd/completename", OfferSent, "", [3]int{}, false},
		{"A teleport offer sent to " + agent, OfferSent, "", [3]int{}, false},
		// The real wording (real logs, 2026-12-06): no place name before the link.
		{agent + " has offered to teleport you to their location (http://maps.secondlife.com/secondlife/%C3%96lm%C3%BChle/120/64/22): come see the mill",
			OfferGot, "Ölmühle", [3]int{120, 64, 22}, true},
		{agent + " Has Offered To Teleport You to their location (http://maps.secondlife.com/secondlife/Tidewater%20Reach/3/4/5):",
			OfferGot, "Tidewater Reach", [3]int{3, 4, 5}, true},
		{agent + " has offered to teleport you to their location:", OfferNoWhere, "", [3]int{}, false},
		// The older wording is still read.
		{agent + " has offered you a teleport to Ölmühle (http://maps.secondlife.com/secondlife/%C3%96lm%C3%BChle/120/64/22): come see the mill",
			OfferGot, "Ölmühle", [3]int{120, 64, 22}, true},
		{agent + " has offered to teleport you to their location (http://maps.secondlife.com/secondlife/Lantern%20Isle/12/30/5):\nsecond line (lantern) (http://maps.secondlife.com/secondlife/Elsewhere/1/1/1)",
			OfferGot, "Lantern Isle", [3]int{12, 30, 5}, true},
		{agent + " has offered you a teleport to somewhere:", OfferNoWhere, "", [3]int{}, false},
		{"Teleport completed from http://maps.secondlife.com/secondlife/Gale%20Point/1/2/3", NotOffer, "", [3]int{}, false},
		{"we should teleport offer sent to someone", NotOffer, "", [3]int{}, false},
	}
	for _, c := range cases {
		kind, o := ParseOffer(c.text)
		if kind != c.want || o.Region != c.region || o.Pos != c.pos || o.HasPos != c.hasPos {
			t.Errorf("%.40q: got %v %+v, want %v %s %v", c.text, kind, o, c.want, c.region, c.pos)
		}
	}
}

// at is a local wall time in loc as a log writes it, and the UTC moment.
func logTime(loc *time.Location, s string) (day, clock string, utc time.Time) {
	t, err := time.ParseInLocation("2006-01-02 15:04:05", s, loc)
	if err != nil {
		panic(err)
	}
	return t.Format("2006-01-02"), t.Format("15:04:05"), t.UTC()
}

func TestGuessWith(t *testing.T) {
	loc := time.FixedZone("Here", -5*3600)
	_, _, a1 := logTime(loc, "2026-06-01 20:00:00")
	_, _, a2 := logTime(loc, "2026-06-01 21:00:00")
	_, _, a3 := logTime(loc, "2026-06-02 09:00:00")
	_, _, a4 := logTime(loc, "2026-06-03 09:00:00")
	visits := []Visit{
		{At: a1, Pos: [3]float64{256*4 + 120, 256*2 + 64, 22}, Title: "Mill, Ölmühle"},
		{At: a2, Pos: [3]float64{256*9 + 10, 256*9 + 10, 30}, Title: "Steps, Lantern Isle"},
		{At: a3, Pos: [3]float64{256*1 + 128, 256*1 + 128, 30}, Title: "Quay, Tidewater Reach"},
		{At: a4, Pos: [3]float64{256*1 + 10, 256*1 + 10, 30}, Title: "Quay, Tidewater Reach"},
	}
	off := func(friend, at string, in bool, region string, x, y int, hasPos bool) Offer {
		d, c, _ := logTime(loc, at)
		return Offer{Friend: friend, Day: d, Time: c, In: in, Region: region, Pos: [3]int{x, y, 20}, HasPos: hasPos}
	}
	offers := []Offer{
		// High: to this region, 3 min before, at the spot (accents and case aside).
		off("Zoë Ashgrove", "2026-06-01 19:57:00", true, "ölmühle", 118, 60, true),
		// The same offer twice: one piece of evidence.
		off("Zoë Ashgrove", "2026-06-01 19:57:00", true, "Ölmühle", 118, 60, true),
		// Medium: to this region but far from where the user landed.
		off("Cobalt Quill", "2026-06-01 20:55:00", true, "Lantern Isle", 200, 200, true),
		// None: long before the arrival.
		off("Bram Oakes", "2026-06-01 19:00:00", true, "Ölmühle", 120, 64, true),
		// None: to a different region.
		off("Juno Brightwell", "2026-06-01 20:58:00", true, "Copperfield", 10, 10, true),
		// Medium: sent while the user stayed at the quay.
		off("Maple Fairweather", "2026-06-02 09:20:00", false, "", 0, 0, false),
		// None: sent more than OutWindow after the last arrival.
		off("Rowan Ellery", "2026-06-03 13:30:00", false, "", 0, 0, false),
		// None: sent before any arrival.
		off("Rowan Ellery", "2026-05-01 10:00:00", false, "", 0, 0, false),
	}
	g := GuessWith(visits, offers, loc, nil)
	names := func(i int) string {
		var out []string
		for _, x := range g[i] {
			out = append(out, x.Name+"="+x.Level)
		}
		return strings.Join(out, ",")
	}
	if got := names(0); got != "Zoë Ashgrove=high" {
		t.Errorf("arrival 1: %s", got)
	}
	if n := len(g[0][0].Evidence); n != 1 || g[0][0].Evidence[0].Min != -3 || g[0][0].Why != "teleport offer from them to this place, 3 min before you arrived" {
		t.Errorf("arrival 1 evidence: %+v %q", g[0][0].Evidence, g[0][0].Why)
	}
	if got := names(1); got != "Cobalt Quill=medium" {
		t.Errorf("arrival 2: %s", got)
	}
	if got := names(2); got != "Maple Fairweather=medium" || g[2][0].Why != "you sent them a teleport offer 20 min after you arrived" {
		t.Errorf("arrival 3: %s %q", got, g[2][0].Why)
	}
	if got := names(3); got != "" {
		t.Errorf("arrival 4: %s", got)
	}
	for _, gs := range g {
		for _, x := range gs {
			if strings.Contains(x.Name, "secondlife") {
				t.Errorf("a name from a link: %s", x.Name)
			}
		}
	}
}

func TestGuessesSettledByTheUser(t *testing.T) {
	loc := time.FixedZone("Here", 3600)
	v := Visit{At: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC), Pos: [3]float64{300, 300, 20}, Title: "Quay, Lantern Isle"}
	key := TripKey("ivo_lark", v)
	day, clock := v.At.In(loc).Add(-2*time.Minute).Format("2006-01-02"), v.At.In(loc).Add(-2*time.Minute).Format("15:04")
	offers := []Offer{
		{Friend: "Zoë Ashgrove", Day: day, Time: clock, In: true, Region: "Lantern Isle", Pos: [3]int{44, 44, 20}, HasPos: true},
		{Friend: "Cobalt Quill", Day: day, Time: clock, In: true, Region: "Lantern Isle"},
		{Friend: "Bram Oakes", Day: day, Time: clock, In: true, Region: "Lantern Isle"},
	}
	raw := GuessWith([]Visit{v}, offers, loc, nil)
	if len(raw[0]) != 3 {
		t.Fatalf("guesses: %+v", raw[0])
	}
	entries := []Entry{
		{ID: 1, Kind: KindTrip, Trip: key, Details: &Details{With: []string{"zoe ashgrove"}}}, // the user's own entry, spelled their way
		{ID: 2, Kind: KindNotWith, Trip: key, Details: &Details{With: []string{"Bram Oakes"}}},
	}
	build := func(entries []Entry) Trip {
		trips, _ := Build(map[string][]Visit{"ivo_lark": {v}}, []string{"ivo_lark"}, Derive(entries), nil, loc)
		ApplyGuesses(trips, map[string][]Guess{key: raw[0]})
		return trips[0]
	}
	tr := build(entries)
	if len(tr.Guess) != 1 || tr.Guess[0].Name != "Cobalt Quill" || len(tr.Details.With) != 1 || tr.Details.With[0] != "zoe ashgrove" {
		t.Errorf("settled: guesses %+v, with %v", tr.Guess, tr.Details.With)
	}
	if !tr.Guessed("Bram  Oakes") || tr.Guessed("Nobody") {
		t.Error("Guessed should see every guess, settled ones too")
	}
	// Undo the "not with": the guess is back; the user's own entry stays.
	tr = build(append(entries, Entry{ID: 3, Kind: KindUndo, Ref: 2}))
	if len(tr.Guess) != 2 || tr.Details.With[0] != "zoe ashgrove" || len(tr.NotWith) != 0 {
		t.Errorf("after undo: guesses %+v, with %v, not with %v", tr.Guess, tr.Details.With, tr.NotWith)
	}
	if !IsDecision(KindNotWith) {
		t.Error("a not-with entry is a change Change History can undo")
	}
}

func TestStatsPeople(t *testing.T) {
	loc := time.UTC
	mk := func(day int, title string) Visit {
		return Visit{At: time.Date(2026, 6, day, 12, 0, 0, 0, time.UTC), Pos: [3]float64{300, 300, 20}, Title: title}
	}
	vs := []Visit{mk(1, "A, One"), mk(2, "B, Two"), mk(3, "C, Three"), mk(4, "D, Four")}
	st := Derive([]Entry{
		{ID: 1, Kind: KindTrip, Trip: TripKey("x", vs[0]), Details: &Details{With: []string{"Zoë Ashgrove"}}},
		{ID: 2, Kind: KindTrip, Trip: TripKey("x", vs[1]), Details: &Details{With: []string{"Zoe Ashgrove", "Cobalt Quill"}}},
		{ID: 3, Kind: KindHide, Trip: TripKey("x", vs[3]), On: true},
	})
	trips, _ := Build(map[string][]Visit{"x": vs}, []string{"x"}, st, nil, loc)
	ApplyGuesses(trips, map[string][]Guess{
		TripKey("x", vs[1]): {{Name: "Zoë Ashgrove", Level: High}},                                     // already the user's: not counted twice
		TripKey("x", vs[2]): {{Name: "Zoë Ashgrove", Level: Medium}, {Name: "Bram Oakes", Level: Low}}, // Low never counts
		TripKey("x", vs[3]): {{Name: "Cobalt Quill", Level: High}},                                     // hidden: not counted
	})
	s := MakeStats(trips, time.Date(2026, 6, 30, 0, 0, 0, 0, loc))
	if len(s.People) != 2 || s.People[0].Name != "Zoe Ashgrove" || s.People[0].Yours != 2 || s.People[0].Guessed != 1 ||
		s.People[1].Name != "Cobalt Quill" || s.People[1].Yours != 1 || s.People[1].Guessed != 0 || s.WithYours != 2 || s.WithGuess != 1 {
		t.Errorf("people: %+v, with yours %d, with a guess %d", s.People, s.WithYours, s.WithGuess)
	}
}

// TestGuessWithSentOffers is a real case (amendments 2, made-up names):
// an offer sent at the end of a 2-minute stay, then again 1 minute after
// arriving at a shop where the stay lasted 34 minutes, and the friend
// wrote back.
func TestGuessWithSentOffers(t *testing.T) {
	loc := time.FixedZone("Here", -8*3600)
	_, _, a0 := logTime(loc, "2026-12-05 09:00:00")
	_, _, a1 := logTime(loc, "2026-12-05 09:30:20") // the place before, 2 minutes
	_, _, a2 := logTime(loc, "2026-12-05 09:32:10") // the shop, 34 minutes
	_, _, a3 := logTime(loc, "2026-12-05 10:06:10")
	visits := []Visit{
		{At: a0, Pos: [3]float64{300, 300, 20}, Title: "Gate, Old Town"},
		{At: a1, Pos: [3]float64{300, 300, 20}, Title: "Corner, Brindle Cove"},
		{At: a2, Pos: [3]float64{300, 300, 20}, Title: "Shop, Tidewater Reach"},
		{At: a3, Pos: [3]float64{300, 300, 20}, Title: "Quay, Lantern Isle"},
	}
	offers := []Offer{
		{Friend: "Zoë Ashgrove", Day: "2026-12-05", Time: "09:30"},
		{Friend: "Zoë Ashgrove", Day: "2026-12-05", Time: "09:33"},
	}
	var asked []string
	wrote := func(friend, day, clock string, until time.Time) (string, string, bool) {
		asked = append(asked, friend+" "+clock+" until "+until.In(loc).Format("15:04:05"))
		return "2026-12-05", "09:34", true
	}
	g := GuessWith(visits, offers, loc, wrote)
	if len(g[1]) != 0 {
		t.Errorf("the 2-minute stay got a guess: %+v", g[1])
	}
	if len(g[2]) != 1 {
		t.Fatalf("the shop: %+v", g[2])
	}
	z := g[2][0]
	e := z.Evidence
	if z.Name != "Zoë Ashgrove" || z.Level != High || len(e) != 1 || e[0].Min != 1 || !e[0].Early || e[0].Stayed != 33 || e[0].Offers != 2 ||
		e[0].Wrote == nil || *e[0].Wrote != 1 {
		t.Errorf("the shop: %s %s %+v", z.Name, z.Level, e)
	}
	if want := "you sent them a teleport offer 1 min after you arrived (offered twice) and stayed 33 min more; they wrote to you 1 min later"; z.Why != want {
		t.Errorf("why: %q, want %q", z.Why, want)
	}
	if strings.Join(asked, ",") != "Zoë Ashgrove 09:33 until 10:06:10" {
		t.Errorf("replies asked: %q", asked)
	}
	// Without the replies look-up: the same guess, nothing about writing.
	if g := GuessWith(visits, offers, loc, nil); len(g[2]) != 1 || g[2][0].Level != High || strings.Contains(g[2][0].Why, "wrote") {
		t.Errorf("no replies: %+v", g[2])
	}
}

// TestGuessWithSentOfferEdges checks the edges of the sent-offer rules,
// to the second.
func TestGuessWithSentOfferEdges(t *testing.T) {
	loc := time.FixedZone("Here", 2*3600)
	_, _, base := logTime(loc, "2026-12-05 12:00:00")
	at := func(d time.Duration) (string, string) {
		x := base.Add(d).In(loc)
		return x.Format("2006-01-02"), x.Format("15:04:05")
	}
	// guess sends offers (times after the arrival) with the next arrival
	// stay later (0: there is none) and says the level and the Why.
	guess := func(stay time.Duration, sent ...time.Duration) (string, string, []Evidence) {
		visits := []Visit{{At: base, Pos: [3]float64{300, 300, 20}, Title: "Quay, Lantern Isle"}}
		if stay > 0 {
			visits = append(visits, Visit{At: base.Add(stay), Pos: [3]float64{300, 300, 20}, Title: "Steps, Copperfield"})
		}
		var offers []Offer
		for _, d := range sent {
			day, clock := at(d)
			offers = append(offers, Offer{Friend: "Juno Brightwell", Day: day, Time: clock})
		}
		g := GuessWith(visits, offers, loc, nil)[0]
		if len(g) == 0 {
			return "", "", nil
		}
		return g[0].Level, g[0].Why, g[0].Evidence
	}
	min := time.Minute
	cases := []struct {
		what  string
		stay  time.Duration
		sent  []time.Duration
		level string
		why   string
	}{
		{"exactly at the arrival", 34 * min, []time.Duration{0}, High, "you sent them a teleport offer as you arrived and stayed 34 min more"},
		{"at 5:00", 34 * min, []time.Duration{5 * min}, High, "you sent them a teleport offer 5 min after you arrived and stayed 29 min more"},
		{"at 5:01", 34 * min, []time.Duration{5*min + time.Second}, Medium, "you sent them a teleport offer 5 min after you arrived"},
		{"a stay of 9:59", 9*min + 59*time.Second, []time.Duration{0}, Medium, "you sent them a teleport offer as you arrived"},
		{"a stay of 10:00", 10 * min, []time.Duration{0}, High, "you sent them a teleport offer as you arrived and stayed 10 min more"},
		{"at 2:00 before the next arrival", 20 * min, []time.Duration{18 * min}, "", ""},
		{"at 2:01 before the next arrival", 20 * min, []time.Duration{18*min - time.Second}, Medium, "you sent them a teleport offer 18 min after you arrived"},
		{"the last arrival: the stay is not known", 0, []time.Duration{min}, Medium, "you sent them a teleport offer 1 min after you arrived"},
		{"later in the stay", 60 * min, []time.Duration{20 * min}, Medium, "you sent them a teleport offer 20 min after you arrived"},
		{"two offers 3 min apart", 34 * min, []time.Duration{min, 4 * min}, High, "you sent them a teleport offer 1 min after you arrived (offered twice) and stayed 33 min more"},
		{"three offers", 60 * min, []time.Duration{-5 * min, 2 * min, 9 * min}, High, "you sent them a teleport offer 2 min after you arrived (offered 3 times) and stayed 58 min more"},
		{"two offers far apart", 60 * min, []time.Duration{20 * min, 40 * min}, Medium, "you sent them a teleport offer 20 min after you arrived (and 1 more offer)"},
		{"twice, the first before the arrival", 34 * min, []time.Duration{-8 * min, 20 * min}, Medium, "you sent them a teleport offer 20 min after you arrived"},
		{"twice, the second after the stay", 10 * min, []time.Duration{2 * min, 11 * min}, Medium, "you sent them a teleport offer 2 min after you arrived"},
	}
	for _, c := range cases {
		level, why, _ := guess(c.stay, c.sent...)
		if level != c.level || why != c.why {
			t.Errorf("%s: %q %q, want %q %q", c.what, level, why, c.level, c.why)
		}
	}
	// Offered twice never raises the level by itself.
	if level, _, ev := guess(60*min, 20*min, 24*min); level != Medium || len(ev) != 1 || ev[0].Offers != 2 {
		t.Errorf("twice later in the stay: %s %+v", level, ev)
	}
}
