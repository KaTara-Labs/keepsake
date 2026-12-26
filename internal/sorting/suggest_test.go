package sorting

import (
	"strings"
	"testing"
)

// Made-up rows in the shapes seen in real archives (v0.11.2 brief).
func row(name, place, typ string, lines int, first, last string) SuggestRow {
	return SuggestRow{Key: NameKey(name), Name: name, Place: place, Type: typ, Lines: lines, First: first, Last: last}
}

func im(name string, first, last string) SuggestRow {
	return row(name, Friends, "im", 10, first, last)
}

func cardsOf(t *testing.T, rows []SuggestRow, st State) map[string]Suggestion {
	t.Helper()
	out := map[string]Suggestion{}
	for _, c := range Suggest(rows, NewEngine(nil, nil), st) {
		out[c.ID] = c
	}
	return out
}

func noState() State { return Derive(nil) }

// TestSuggestFourNames is the brief's own example: four rows of one
// person, one card, merged into the shortest name, only a "Maybe".
func TestSuggestFourNames(t *testing.T) {
	rows := []SuggestRow{
		im("Alta - Computer1", "2026-01-01", "2026-03-01"),
		im("Alta", "2026-01-01", "2026-06-01"),
		im("Alta.resident", "2025-01-01", "2025-06-01"),
		im("Alta.resident - computer mac onyx", "2025-02-01", "2025-03-01"),
	}
	cards := Suggest(rows, NewEngine(nil, nil), noState())
	if len(cards) != 1 {
		t.Fatalf("want one card, got %d: %+v", len(cards), cards)
	}
	c := cards[0]
	if c.Kind != "people" || c.Chats != 4 || c.Into == nil || c.Into.Name != "Alta" || c.Sure != Maybe {
		t.Errorf("card: %+v", c)
	}
}

// TestSuggestTailBases: a tail on 3 plain rows is a "Maybe" tail card, as
// in v0.11.2; since v0.11.3 one on 2 is a tail card too, always "Maybe";
// one on a single plain row is a people card.
func TestSuggestTailBases(t *testing.T) {
	var rows []SuggestRow
	for _, n := range []string{"Ada Quill", "Bram Oakes", "Cleo Marsh"} {
		rows = append(rows, im(n, "2026-01-01", "2026-05-01"), im(n+"-Studio Nine", "2026-02-01", "2026-03-01"))
	}
	for _, n := range []string{"Dax Penn", "Eli Fern"} {
		rows = append(rows, im(n, "2026-01-01", "2026-05-01"), im(n+"-Attic Box", "2026-02-01", "2026-03-01"))
	}
	rows = append(rows, im("Fia Lund", "2026-01-01", "2026-05-01"), im("Fia Lund-Moon Pod", "2026-02-01", "2026-03-01"))
	cards := cardsOf(t, rows, noState())
	c, ok := cards["tail:studionine"]
	if !ok || c.Tail != "Studio Nine" || c.Chats != 3 || c.Bases != 3 || c.Sure != Maybe {
		t.Fatalf("tail on 3 bases: %+v (cards %v)", c, keys(cards))
	}
	for _, r := range c.Rows {
		if r.Base == "" {
			t.Errorf("row %q has no plain row", r.Name)
		}
	}
	c, ok = cards["tail:atticbox"]
	if !ok || c.Chats != 2 || c.Bases != 2 || c.Sure != Maybe {
		t.Errorf("a tail on 2 bases is a Maybe tail card: %+v (cards %v)", c, keys(cards))
	}
	// The "-Moon Pod" row is a one-off: a "Maybe" people card, never automatic.
	if c, ok := cards["people:fia lund|fia lund-moon pod"]; !ok || c.Sure != Maybe {
		t.Errorf("missing people card for a one-off (cards %v)", keys(cards))
	}
	if _, ok := cards["tail:moonpod"]; ok {
		t.Error("a tail on 1 base must not be a tail card")
	}
	// No people card for the rows a tail card covers.
	for id := range cards {
		if strings.HasPrefix(id, "people:") && (strings.Contains(id, "studio nine") || strings.Contains(id, "attic box")) {
			t.Errorf("people card for a tail row: %s", id)
		}
	}
}

// TestSuggestTwoBasesNeverVeryLikely: two plain rows are never enough for
// "Very likely", whatever the dates say, so "Yes to all" never covers it.
func TestSuggestTwoBasesNeverVeryLikely(t *testing.T) {
	var rows []SuggestRow
	for _, n := range []string{"Dax Penn", "Eli Fern"} {
		rows = append(rows, im(n, "2026-01-01", "2026-05-01"), im(n+"-Attic Box", "2026-02-01", "2026-03-01"))
	}
	for _, c := range Suggest(rows, NewEngine(nil, nil), noState()) {
		if c.Sure != Maybe {
			t.Errorf("2-base card: %+v", c)
		}
	}
}

// TestSuggestAlso: a Yes on a one-off people card asks about the other
// chats with the same ending: here a group copy and an orphan, in any tab
// but conferences.
func TestSuggestAlso(t *testing.T) {
	rows := []SuggestRow{
		im("Fia Lund", "2026-01-01", "2026-05-01"), im("Fia Lund-Moon Pod", "2026-02-01", "2026-03-01"),
		row("Lantern Club-Moon Pod", Groups, "group", 4, "", ""),
		im("Gus Hale-Moon Pod", "2026-02-01", "2026-03-01"), // no "Gus Hale" row: an orphan
		row("Bram Oakes Conference hasha1-Moon Pod", Conferences, "im", 3, "", ""),
	}
	cards := cardsOf(t, rows, noState())
	c, ok := cards["people:fia lund|fia lund-moon pod"]
	if !ok || len(c.Also) != 1 {
		t.Fatalf("people card with a follow-up: %+v (cards %v)", c, keys(cards))
	}
	a := c.Also[0]
	if a.ID != "tail:moonpod" || a.Tail != "Moon Pod" || a.Chats != 2 {
		t.Errorf("follow-up: %+v", a)
	}
	for _, r := range a.Rows {
		if r.Place == Conferences || r.Key == "fia lund-moon pod" {
			t.Errorf("follow-up row %q", r.Name)
		}
	}
	// After the Yes the card's rows are one; the follow-up is still a question.
	after := []SuggestRow{rows[0], rows[2], rows[3], rows[4]}
	tail, got, ok := Ending(after, NewEngine(nil, nil), noState(), "moonpod")
	if !ok || tail != "Moon Pod" || len(got) != 2 {
		t.Errorf("Ending after the Yes: %q %d %v", tail, len(got), ok)
	}
	// A No to it is remembered.
	st := Derive([]Entry{{ID: 1, Kind: KindNotSame, Key: "tail:moonpod", Name: "Moon Pod"}})
	if _, _, ok := Ending(after, NewEngine(nil, nil), st, "moonpod"); ok {
		t.Error("a No to a follow-up must not be asked again")
	}
	if c := cardsOf(t, rows, st)["people:fia lund|fia lund-moon pod"]; len(c.Also) != 0 {
		t.Errorf("follow-up after a No: %+v", c.Also)
	}
	// A "Resident" card has no ending, so no follow-up.
	if c := cardsOf(t, []SuggestRow{im("Ivo", "", ""), im("Ivo.resident", "", "")}, noState())["people:ivo|ivo.resident"]; len(c.Also) != 0 {
		t.Errorf("resident card follow-up: %+v", c.Also)
	}
}

// TestSuggestSplitPairNotOffered: a name split off its row is never
// suggested with that row again, as a tail or as a person; Undo of the
// split asks again.
func TestSuggestSplitPairNotOffered(t *testing.T) {
	rows := []SuggestRow{
		im("Dax Penn", "2026-01-01", "2026-05-01"), im("Dax Penn-Attic Box", "2026-02-01", "2026-03-01"),
		im("Eli Fern", "2026-01-01", "2026-05-01"), im("Eli Fern-Attic Box", "2026-02-01", "2026-03-01"),
		im("Fia Lund", "2026-01-01", "2026-05-01"), im("Fia Lund-Moon Pod", "2026-02-01", "2026-03-01"),
	}
	split := []Entry{
		{ID: 1, Kind: KindSplit, Key: "dax penn-attic box", From: "dax penn", Keys: []string{"dax penn-attic box", "dax penn"}},
		{ID: 2, Kind: KindSplit, Key: "fia lund-moon pod", From: "fia lund", Keys: []string{"fia lund-moon pod", "fia lund"}},
	}
	cards := cardsOf(t, rows, Derive(split))
	if _, ok := cards["tail:atticbox"]; ok {
		t.Errorf("a split pair counted as a copy tail: %v", keys(cards))
	}
	if _, ok := cards["people:fia lund|fia lund-moon pod"]; ok {
		t.Errorf("a split pair offered again: %v", keys(cards))
	}
	if _, ok := cards["people:eli fern|eli fern-attic box"]; !ok {
		t.Errorf("the other row is still a one-off card: %v", keys(cards))
	}
	undone := append(split, Entry{ID: 3, Kind: KindUndo, Ref: 1}, Entry{ID: 4, Kind: KindUndo, Ref: 2})
	cards = cardsOf(t, rows, Derive(undone))
	if _, ok := cards["tail:atticbox"]; !ok {
		t.Errorf("undoing the split asks again: %v", keys(cards))
	}
	if _, ok := cards["people:fia lund|fia lund-moon pod"]; !ok {
		t.Errorf("undoing the split asks again: %v", keys(cards))
	}
}

func TestSuggestCurlyApostropheAndStackedTails(t *testing.T) {
	var rows []SuggestRow
	tails := []string{"-Wren’s Laptop", "-Wren's Laptop", "-2026-01-Wren’s Laptop", "-Wren's Laptop-2"}
	for i, n := range []string{"Ada Quill", "Bram Oakes", "Cleo Marsh", "Dax Penn"} {
		rows = append(rows, im(n, "2026-01-01", "2026-05-01"), im(n+tails[i], "2026-02-01", "2026-03-01"))
	}
	cards := cardsOf(t, rows, noState())
	c, ok := cards["tail:wrenslaptop"]
	if !ok || c.Bases != 4 || c.Chats != 4 {
		t.Fatalf("curly and straight apostrophes, date and copy number: %+v (cards %v)", c, keys(cards))
	}
	if len(cards) != 1 {
		t.Errorf("only the tail card is wanted: %v", keys(cards))
	}
}

func TestSuggestVeryLikely(t *testing.T) {
	var rows []SuggestRow
	for _, n := range []string{"Ada Quill", "Bram Oakes", "Cleo Marsh", "Dax Penn", "Eli Fern"} {
		rows = append(rows, im(n, "2026-01-01", "2026-05-01"), im(n+"-Studio Nine", "2026-02-01", "2026-03-01"))
	}
	if c := cardsOf(t, rows, noState())["tail:studionine"]; c.Sure != VeryLikely {
		t.Errorf("5 bases with dates that interleave: %+v", c)
	}
	// Dates that never meet: still a suggestion, but only "Maybe".
	for i := range rows {
		if strings.HasSuffix(rows[i].Name, "-Studio Nine") {
			rows[i].First, rows[i].Last = "2020-01-01", "2020-02-01"
		}
	}
	if c := cardsOf(t, rows, noState())["tail:studionine"]; c.Sure != Maybe {
		t.Errorf("dates apart: %+v", c)
	}
}

func TestSuggestNeverVIPOrConferences(t *testing.T) {
	var rows []SuggestRow
	for _, n := range []string{"Moth Guild", "Lantern Club", "Fern Circle"} {
		rows = append(rows, row(n, Groups, "group", 5, "", ""), row(n+" - VIP", Groups, "group", 5, "", ""))
		rows = append(rows, row(n+" - Updates", Groups, "group", 5, "", ""))
	}
	for _, h := range []string{"a1", "b2", "c3"} {
		rows = append(rows, row("Bram Oakes Conference hash"+h, Conferences, "im", 3, "", ""),
			row("Bram Oakes Conference hash"+h+"-Studio Nine", Conferences, "im", 3, "", ""))
	}
	if cards := cardsOf(t, rows, noState()); len(cards) != 0 {
		t.Errorf("group-name parts and conferences must never be suggested: %v", keys(cards))
	}
}

func TestSuggestResidentOnlySuggested(t *testing.T) {
	rows := []SuggestRow{im("Ivo", "", ""), im("Ivo.resident", "", ""), im("Juno Resident", "", ""), im("juno", "", "")}
	cards := cardsOf(t, rows, noState())
	if _, ok := cards["people:ivo|ivo.resident"]; !ok {
		t.Errorf("resident form: %v", keys(cards))
	}
	if _, ok := cards["people:juno|juno resident"]; !ok {
		t.Errorf("resident with a space: %v", keys(cards))
	}
}

func TestSuggestAnswersAreRemembered(t *testing.T) {
	var rows []SuggestRow
	for _, n := range []string{"Ada Quill", "Bram Oakes", "Cleo Marsh"} {
		rows = append(rows, im(n, "", ""), im(n+"-Studio Nine", "", ""))
	}
	rows = append(rows, im("Ivo", "", ""), im("Ivo.resident", "", ""))
	st := Derive([]Entry{
		{ID: 1, Kind: KindNotSame, Key: "tail:studionine", Name: "Studio Nine"},
		{ID: 2, Kind: KindNotSame, Key: "people:ivo|ivo.resident", Keys: []string{"ivo", "ivo.resident"}},
	})
	if cards := cardsOf(t, rows, st); len(cards) != 0 {
		t.Errorf("a No is never asked again: %v", keys(cards))
	}
	// Undo of the No asks again.
	st = Derive([]Entry{
		{ID: 1, Kind: KindNotSame, Key: "tail:studionine", Name: "Studio Nine"},
		{ID: 2, Kind: KindUndo, Ref: 1},
	})
	if _, ok := cardsOf(t, rows, st)["tail:studionine"]; !ok {
		t.Error("undoing a No must ask again")
	}
	// A Yes (a computer name) makes the tail a known one: no card.
	st = Derive([]Entry{{ID: 1, Kind: KindComputer, Key: "studionine", To: "Studio Nine"}})
	if _, ok := cardsOf(t, rows, st)["tail:studionine"]; ok {
		t.Error("a tail already in My other computers must not be asked")
	}
}

// TestComputerRulesAreUserRules: tails learnt from answers are user rules,
// ahead of the built-in rules, and the precedence is unchanged.
func TestComputerRulesAreUserRules(t *testing.T) {
	e := NewEngine(ComputerRules([]string{"Studio Nine", "studio-nine"}), []string{"Wren’s Laptop"})
	rules := e.Rules()
	if rules[0].Source != User || rules[0].ID != "computer:studionine" || len(ComputerRules([]string{"Studio Nine", "studio-nine"})) != 1 {
		t.Fatalf("first rule: %+v", rules[0])
	}
	for _, r := range rules[1:] {
		if r.Source != Builtin {
			t.Fatalf("user rule after a built-in one: %+v", r)
		}
	}
	if got := e.Apply("im", "Ada Quill-Studio Nine-2").Clean; got != "Ada Quill" {
		t.Errorf("user tail: %q", got)
	}
	if got := e.Apply("im", "Ada Quill-Wren's Laptop").Clean; got != "Ada Quill" {
		t.Errorf("notebook computer: %q", got)
	}
}

func keys(m map[string]Suggestion) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}
