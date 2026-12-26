package sorting

import (
	"reflect"
	"testing"
)

// The computers of the made-up archive. One is written with a curly
// apostrophe, as some systems name computers.
var testComputers = []string{"Wren’s Laptop", "Studio9", "pixelbox"}

// TestEngineShapes runs the rules on made-up names with the same shapes as
// names seen in real archives: stacked tails in any order, doubled group
// markers with one or two spaces, both conference shapes, and decorated
// names that must stay as they are.
func TestEngineShapes(t *testing.T) {
	e := NewEngine(nil, testComputers)
	cases := []struct {
		typ, name   string
		clean       string
		place       string
		stripped    int // how many tails came off
		description string
	}{
		{"im", "Ada Quill", "Ada Quill", Friends, 0, "plain person"},
		{"im", "Ada Quill-Wren's Laptop", "Ada Quill", Friends, 1, "computer tail, straight apostrophe"},
		{"im", "Ada Quill-Wren’s Laptop", "Ada Quill", Friends, 1, "computer tail, curly apostrophe"},
		{"im", "Ada Quill-Wrens-Laptop-2", "Ada Quill", Friends, 1, "host-name form with a copy number"},
		{"im", "Ada Quill-Studio9-3", "Ada Quill", Friends, 1, "another computer with a copy number"},
		{"im", "Ada Quill-2025-07 (conflicted)", "Ada Quill", Friends, 2, "conflicted after a date"},
		{"im", "Ada Quill [conflicted]", "Ada Quill", Friends, 1, "square-bracket conflicted"},
		{"im", "Ada Quill [conflicted 2]", "Ada Quill", Friends, 1, "numbered conflicted"},
		{"im", "Ada Quill-2026-01-15-Studio9", "Ada Quill", Friends, 2, "day tag then computer"},
		{"im", "Ada Quill-Unknownbox", "Ada Quill-Unknownbox", Friends, 0, "not a known computer: left alone"},
		{"im", "Ada Quill-PC", "Ada Quill-PC", Friends, 0, "too short to be a computer tail"},
		{"im", "Lantern Club (group) (group)-2026-01-Studio9", "Lantern Club", Groups, 3, "doubled group marker, typed im"},
		{"im", "_ Moth Guild _  (group)", "_ Moth Guild _", Groups, 1, "two spaces before the marker"},
		{"im", "Lantern Club (group)-2025-06 (conflicted)", "Lantern Club", Groups, 3, "tails in mixed order"},
		{"group", "Moth Guild - VIP", "Moth Guild - VIP", Groups, 0, "a dash in a real group name survives"},
		{"group", "Moth Guild - Update Group", "Moth Guild - Update Group", Groups, 0, "another dashed group name"},
		{"im", "___Wren___", "___Wren___", Friends, 0, "underscore decoration stays a person"},
		{"group", "^_^Ivy^_^", "^_^Ivy^_^", Groups, 0, "decorated group stays a group"},
		{"im", "Bram Oakes Conference hash02ada434-79f3-4c11-9e2a-0000000000aa", "Bram Oakes Conference hash02ada434-79f3-4c11-9e2a-0000000000aa", Conferences, 0, "conference shape"},
		{"im", "Fern-Moss chat hash1a2b3c4d-0000-4000-8000-0000000000bb", "Fern-Moss chat hash1a2b3c4d-0000-4000-8000-0000000000bb", Conferences, 0, "chat-hash shape"},
		{"conference", "Conference 1234", "Conference 1234", Conferences, 0, "typed conference"},
		{"im", "(___)_(___)", "(___)_(___)", Friends, 0, "symbols only: a name alone never decides"},
		{"im", "Q123Z", "Q123Z", Friends, 0, "code-like name: a name alone never decides"},
		{"im", "Q1234Z", "Q1234Z", Friends, 0, "not quite the code shape"},
		{"nearby", "Nearby chat", "Nearby chat", Nearby, 0, "nearby chat"},
		{"conversations", "Conversation list", "Conversation list", System, 0, "conversation list"},
	}
	for _, c := range cases {
		r := e.Apply(c.typ, c.name)
		if r.Clean != c.clean || r.Place != c.place || len(r.Tails) != c.stripped {
			t.Errorf("%s: Apply(%q, %q) = %q %s tails %q; want %q %s %d tails", c.description, c.typ, c.name, r.Clean, r.Place, r.Tails, c.clean, c.place, c.stripped)
		}
	}
}

// TestNoticesGoToSystem (v0.99.7): the System rules go by what a chat
// holds. The name alone never decides, groups and conferences stay in
// their tabs, and a rule of the user's comes first.
func TestNoticesGoToSystem(t *testing.T) {
	all, one := Holds{Notices: true, OneSided: true}, Holds{OneSided: true}
	for _, c := range []struct {
		typ, name string
		holds     Holds
		place, by string
	}{
		{"im", "Second Life", all, System, "only-notices"},
		{"im", "Message from Second Life", all, System, "only-notices"},
		{"im", "Ada Quill", all, System, "only-notices"},
		{"im", "Second Life", Holds{}, Friends, "person"},
		{"im", "Second Life", one, Friends, "person"},
		{"im", "(___)_(___)", one, System, "symbols-only"},
		{"im", "(___)_(___)", Holds{}, Friends, "person"},
		{"im", "Q123Z", one, System, "code-name"},
		{"im", "Q123Z", Holds{}, Friends, "person"},
		{"im", "Lantern Club (group)", all, Groups, "group-name"},
		{"group", "Moth Guild", all, Groups, "group-type"},
		{"conference", "Conference 1234", all, Conferences, "conference-type"},
	} {
		if r := NewEngine(nil, nil).ApplyHolding(c.typ, c.name, c.holds); r.Place != c.place || r.PlaceBy != c.by {
			t.Errorf("%s %q %+v = %s by %s, want %s by %s", c.typ, c.name, c.holds, r.Place, r.PlaceBy, c.place, c.by)
		}
	}
	mine := RuleSpec{Match: OpEquals, Text: "Second Life", Do: DoMove, Place: Groups}
	if r := NewEngine([]Rule{mine.Rule("rule:1")}, nil).ApplyHolding("im", "Second Life", all); r.Place != Groups {
		t.Errorf("a rule of the user's did not come first: %+v", r)
	}
	toSystem := RuleSpec{Match: OpContains, Text: "bot", Do: DoMove, Place: System}
	if err := toSystem.Check(); err != nil || toSystem.Action() != "move it to System" {
		t.Errorf("a rule to System: %v, %q", err, toSystem.Action())
	}
}

// TestNoComputerNamesBuiltIn: without computer names, computer tails stay.
func TestNoComputerNamesBuiltIn(t *testing.T) {
	if got := NewEngine(nil, nil).Apply("im", "Ada Quill-Studio9").Clean; got != "Ada Quill-Studio9" {
		t.Errorf("got %q", got)
	}
	for _, r := range BuiltinRules() {
		if r.Source != Builtin {
			t.Errorf("rule %s has source %q", r.ID, r.Source)
		}
		if r.Op == OpComputer {
			t.Errorf("a computer rule is built in: %s", r.ID)
		}
	}
}

// TestUserRulesBeatBuiltin: a user rule comes before the built-in ones.
func TestUserRulesBeatBuiltin(t *testing.T) {
	user := []Rule{
		{ID: "u1", Op: OpStartsWith, Value: "lantern", Do: DoMove, Place: Friends},
		{ID: "u2", Op: OpEndsWith, Value: "’s shop", Do: DoShowAs, To: "A shop"},
		{ID: "u3", Op: OpContains, Value: "quill", Types: []string{"im"}, Do: DoMerge, To: "Ada Quill"},
		{ID: "u4", Op: OpEquals, Value: "MOTH", Do: DoHide},
	}
	e := NewEngine(user, nil)
	if p := e.Apply("group", "Lantern Club").Place; p != Friends {
		t.Errorf("user move: %s", p)
	}
	if s := e.Apply("im", "Wren's Shop").ShowAs; s != "A shop" {
		t.Errorf("show as with straight apostrophe against a curly one: %q", s)
	}
	if m := e.Apply("im", "Ada Quills").Merge; m != "ada quill" {
		t.Errorf("merge: %q", m)
	}
	if m := e.Apply("group", "Ada Quills").Merge; m != "" {
		t.Errorf("merge must respect the type: %q", m)
	}
	if p := e.Apply("im", "moth").Place; p != Hidden {
		t.Errorf("hide: %s", p)
	}
	if rules := e.Rules(); rules[0].Source != User || rules[len(rules)-1].Source != Builtin {
		t.Errorf("order: first %s, last %s", rules[0].Source, rules[len(rules)-1].Source)
	}
}

func TestHashTailAndKeys(t *testing.T) {
	if h := HashTail("Bram Conference hash02ADA434-79f3"); h != "02ada4" {
		t.Errorf("HashTail = %q", h)
	}
	if a, b := NameKey("  Zoë   Quill "), NameKey("zoe quill"); a != b {
		t.Errorf("NameKey %q != %q", a, b)
	}
	if NameKey("__Wren__") == NameKey("Wren") {
		t.Error("underscores must count")
	}
	if !reflect.DeepEqual(AutoPlace("im", "Lantern (group)"), Groups) {
		t.Error("AutoPlace")
	}
}
