package sorting

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func userEngine(specs ...RuleSpec) Engine {
	var rules []Rule
	for i, s := range specs {
		rules = append(rules, s.Rule("rule:"+string(rune('1'+i))))
	}
	return NewEngine(rules, testComputers)
}

func fired(res Result, id string) bool {
	for _, f := range res.Fired {
		if f == id {
			return true
		}
	}
	return false
}

// TestAlIntoAllieBothOrders is the main example: rules run top to bottom, each
// on what the rules above it left. With "Al into Allie" first, a rule
// below it that looks for "Al" finds nothing, since it sees "Allie";
// dragged above it, that rule takes "Al" first and the other finds
// nothing.
func TestAlIntoAllieBothOrders(t *testing.T) {
	intoAllie := RuleSpec{Match: OpEquals, Text: "Al", Do: DoMerge, Into: "allie", IntoName: "Allie"}
	intoBea := RuleSpec{Match: OpEquals, Text: "al", Do: DoMerge, Into: "bea", IntoName: "Bea"}

	res := userEngine(intoAllie, intoBea).Apply("im", "Al")
	if res.Merge != "allie" || res.Clean != "Allie" || !fired(res, "rule:1") || fired(res, "rule:2") {
		t.Errorf("Allie rule first: %+v", res)
	}
	res = userEngine(intoBea, intoAllie).Apply("im", "Al")
	if res.Merge != "bea" || res.Clean != "Bea" || !fired(res, "rule:1") || fired(res, "rule:2") {
		t.Errorf("Bea rule first: %+v", res)
	}
	// A rule that looks for the name the first one left does find it.
	allieToGroups := RuleSpec{Match: OpEquals, Text: "Allie", Do: DoMove, Place: Groups}
	res = userEngine(intoAllie, allieToGroups).Apply("im", "Al")
	if res.Place != Groups || res.PlaceBy != "rule:2" {
		t.Errorf("a rule on what the first left: %+v", res)
	}
	// Other names are left alone.
	if res := userEngine(intoAllie).Apply("im", "Alba"); res.Merge != "" || res.Clean != "Alba" || res.Place != Friends {
		t.Errorf("Alba: %+v", res)
	}
}

// TestHigherRuleWins: two rules want different tabs for one chat; the
// higher one wins. The user's rules beat the built-in ones.
func TestHigherRuleWins(t *testing.T) {
	toGroups := RuleSpec{Match: OpContains, Text: "club", Do: DoMove, Place: Groups}
	toConf := RuleSpec{Match: OpStartsWith, Text: "lantern", Do: DoMove, Place: Conferences}
	if res := userEngine(toGroups, toConf).Apply("im", "Lantern Club"); res.Place != Groups || res.PlaceBy != "rule:1" {
		t.Errorf("groups first: %+v", res)
	}
	if res := userEngine(toConf, toGroups).Apply("im", "Lantern Club"); res.Place != Conferences || res.PlaceBy != "rule:1" {
		t.Errorf("conferences first: %+v", res)
	}
	// Beats the built-in "(group)" rule.
	friend := RuleSpec{Match: OpEndsWith, Text: "(group)", Do: DoMove, Place: Friends}
	if res := userEngine(friend).Apply("group", "Moth Guild (group)"); res.Place != Friends || res.PlaceBy != "rule:1" {
		t.Errorf("user over built-in: %+v", res)
	}
	// A chat type alone.
	hideNearby := RuleSpec{Type: "group", Do: DoHide}
	if res := userEngine(hideNearby).Apply("group", "Moth Guild"); res.Place != Hidden {
		t.Errorf("type only: %+v", res)
	}
	if res := userEngine(hideNearby).Apply("im", "Moth Guild"); res.Place != Friends {
		t.Errorf("type only, other type: %+v", res)
	}
}

// TestSameNameRules: "merge it into the chat with the same name" takes the
// text off, and a rule fits the name with Keepsake's own tails taken off
// too. Folding: case, accents and curly apostrophes.
func TestSameNameRules(t *testing.T) {
	ends := RuleSpec{Match: OpEndsWith, Text: "-Attic Box", Do: DoMerge}
	cases := []struct {
		spec       RuleSpec
		name, want string
	}{
		{ends, "Ada Quill-Attic Box", "Ada Quill"},
		{ends, "Ada Quill-attic box-2026-01", "Ada Quill"},
		{ends, "Ada Quill-2026-01-Attic Box", "Ada Quill"},
		{ends, "Attic Box", "Attic Box"}, // nothing would be left
		{RuleSpec{Match: OpStartsWith, Text: "[Old] ", Do: DoMerge}, "[old] Ada Quill", "Ada Quill"},
		{RuleSpec{Match: OpContains, Text: "(copy)", Do: DoMerge}, "Ada (Copy) Quill (copy)", "Ada Quill"},
		{RuleSpec{Match: OpContains, Text: "Wren's", Do: DoMerge}, "Ada Wren’s Quill", "Ada Quill"},
		{RuleSpec{Match: OpEndsWith, Text: "-Café", Do: DoMerge}, "Ada Quill-CAFE", "Ada Quill"},
	}
	for _, c := range cases {
		if got := userEngine(c.spec).Apply("im", c.name).Clean; got != c.want {
			t.Errorf("%s on %q: %q, want %q", c.spec.Sentence(), c.name, got, c.want)
		}
	}
	// A type on a tail rule is kept to.
	groupOnly := RuleSpec{Match: OpEndsWith, Text: "-Attic Box", Type: "group", Do: DoMerge}
	if got := userEngine(groupOnly).Apply("im", "Ada Quill-Attic Box").Clean; got != "Ada Quill-Attic Box" {
		t.Errorf("type on a tail rule: %q", got)
	}
	// Conferences are never merged.
	into := RuleSpec{Match: OpContains, Text: "Ada", Do: DoMerge, Into: "ada quill", IntoName: "Ada Quill"}
	if res := userEngine(into).Apply("im", "Ada Quill Conference hash02ada434-79f3-4c11-9e2a-0000000000aa"); res.Merge != "" {
		t.Errorf("conference merged: %+v", res)
	}
}

// TestSwitchedOffRules: a switched-off rule of the user's never fits; a
// built-in rule turned off is left out.
func TestSwitchedOffRules(t *testing.T) {
	r := RuleSpec{Match: OpContains, Text: "club", Do: DoMove, Place: Groups}.Rule("rule:1")
	r.Off = true
	if res := NewEngine([]Rule{r}, nil).Apply("im", "Lantern Club"); res.Place != Friends || fired(res, "rule:1") {
		t.Errorf("off rule fitted: %+v", res)
	}
	e := NewEngine(nil, nil).TurnOff(map[string]bool{"symbols-only": true})
	if res := e.ApplyHolding("im", "(___)_(___)", Holds{OneSided: true}); res.Place != Friends {
		t.Errorf("symbols-only off: %+v", res)
	}
	if res := NewEngine(nil, nil).ApplyHolding("im", "(___)_(___)", Holds{OneSided: true}); res.Place != System || res.PlaceBy != "symbols-only" {
		t.Errorf("symbols-only on: %+v", res)
	}
}

// TestNoUserRulesSameAsBefore: copy-tail rules work exactly as v0.12.1's
// tail rules did, stacked with built-in tails in any order.
func TestNoUserRulesSameAsBefore(t *testing.T) {
	old := NewEngine(ComputerRules([]string{"Attic Box", "Moon Pod"}), testComputers)
	st := Derive([]Entry{
		{ID: 1, Kind: KindComputer, Key: "moonpod", To: "Moon Pod"},
		{ID: 2, Kind: KindComputer, Key: "atticbox", To: "Attic Box", Via: "suggestion"},
	})
	now := NewEngine(st.UserRules(), testComputers).TurnOff(st.BuiltinOffIDs())
	for _, name := range []string{"Ada Quill-Attic Box", "Ada-Moon Pod-Attic Box", "Ada-Attic Box-2026-01 (conflicted)", "Lantern Club (group)-Moon Pod-2",
		"Ada Quill-Wren’s Laptop-Attic Box", "Attic Box", "Ada Quill", "(___)_(___)"} {
		for _, typ := range []string{"im", "group"} {
			if a, b := old.Apply(typ, name), now.Apply(typ, name); a.Clean != b.Clean || a.Place != b.Place || !reflect.DeepEqual(a.Tails, b.Tails) || !reflect.DeepEqual(a.Fired, b.Fired) {
				t.Errorf("%s %q: before %+v, now %+v", typ, name, a, b)
			}
		}
	}
}

// TestDeriveRules: the user's rules come from the history: copy-tail
// rules first, then the others as they were made, until a drag sets the
// order; a rule made after a drag goes to the bottom; switching off,
// editing, deleting and undoing each are entries.
func TestDeriveRules(t *testing.T) {
	a := RuleSpec{Match: OpEquals, Text: "Al", Do: DoMerge, Into: "allie", IntoName: "Allie"}
	b := RuleSpec{Match: OpContains, Text: "club", Do: DoMove, Place: Groups}
	c := RuleSpec{Type: "nearby", Do: DoHide}
	h := []Entry{
		{ID: 1, Kind: KindRule, Key: "rule:1", Rule: &a},
		{ID: 2, Kind: KindComputer, Key: "atticbox", To: "Attic Box", Via: "suggestion"},
		{ID: 3, Kind: KindRule, Key: "rule:3", Rule: &b},
	}
	ids := func(h []Entry) string { return strings.Join(Derive(h).RuleIDs(), " ") }
	if got := ids(h); got != "computer:atticbox rule:1 rule:3" {
		t.Errorf("first order: %s", got)
	}
	h = append(h, Entry{ID: 4, Kind: KindRuleOrder, Key: OrderKey, Keys: []string{"rule:3", "computer:atticbox", "rule:1"}})
	h = append(h, Entry{ID: 5, Kind: KindRule, Key: "rule:5", Rule: &c})
	if got := ids(h); got != "rule:3 computer:atticbox rule:1 rule:5" {
		t.Errorf("after the drag: %s", got)
	}
	// Undo the drag: back to the first order.
	if got := ids(append(h, Entry{ID: 6, Kind: KindUndo, Ref: 4})); got != "computer:atticbox rule:1 rule:3 rule:5" {
		t.Errorf("drag undone: %s", got)
	}
	// Off, then on again.
	h = append(h, Entry{ID: 6, Kind: KindRuleOff, Key: "rule:3", To: "off"}, Entry{ID: 7, Kind: KindRuleOff, Key: "builtin:symbols-only", To: "off"})
	st := Derive(h)
	if u, _ := st.RuleByID("rule:3"); u.On || st.BuiltinOff["symbols-only"] != 7 {
		t.Errorf("off: %+v %v", u, st.BuiltinOff)
	}
	if !UserRulesOff(st.UserRules(), "rule:3") {
		t.Error("the engine runs an off rule")
	}
	if st := Derive(append(h, Entry{ID: 8, Kind: KindUndo, Ref: 7})); len(st.BuiltinOff) != 0 {
		t.Errorf("undo of a built-in off: %v", st.BuiltinOff)
	}
	// Edit, then Undo the edit: the rule as it was.
	b2 := b
	b2.Place = Conferences
	h = append(h, Entry{ID: 8, Kind: KindRule, Key: "rule:3", Rule: &b2, Ref: 3})
	if u, _ := Derive(h).RuleByID("rule:3"); u.Spec.Place != Conferences || u.Entry != 8 {
		t.Errorf("edited: %+v", u)
	}
	if u, _ := Derive(append(h, Entry{ID: 9, Kind: KindUndo, Ref: 8})).RuleByID("rule:3"); u.Spec.Place != Groups {
		t.Errorf("edit undone: %+v", u)
	}
	// Delete, then Undo the delete.
	del := append(h, Entry{ID: 9, Kind: KindRule, Key: "rule:1", Ref: 1})
	if _, n := Derive(del).RuleByID("rule:1"); n != 0 {
		t.Error("deleted rule still there")
	}
	if _, n := Derive(append(del, Entry{ID: 10, Kind: KindUndo, Ref: 9})).RuleByID("rule:1"); n == 0 {
		t.Error("undone delete")
	}
	// A copy-tail rule edited on the Rules page; deleting it is an Undo of
	// its computer entry.
	ed := RuleSpec{Match: OpEndsWith, Text: "-Attic", Do: DoMerge}
	h = append(h, Entry{ID: 9, Kind: KindRule, Key: "computer:atticbox", Rule: &ed, Ref: 2})
	if u, _ := Derive(h).RuleByID("computer:atticbox"); !u.Copy || !u.Edited || u.Spec.Text != "-Attic" || u.Computer != 2 {
		t.Errorf("edited copy rule: %+v", u)
	}
	if _, n := Derive(append(h, Entry{ID: 10, Kind: KindUndo, Ref: 2})).RuleByID("computer:atticbox"); n != 0 {
		t.Error("copy rule left after its computer was removed")
	}
}

// UserRulesOff reports whether the engine rule with the ID is off.
func UserRulesOff(rules []Rule, id string) bool {
	for _, r := range rules {
		if r.ID == id {
			return r.Off
		}
	}
	return false
}

// TestRuleSentences: the page's plain words.
func TestRuleSentences(t *testing.T) {
	cases := map[string]RuleSpec{
		"If the name ends with “-Attic Box”, merge it into the chat with the same name": CopySpec("Attic Box"),
		"If the name contains “(group)” and it is an IM, move it to Groups":             {Match: OpContains, Text: "(group)", Type: "im", Do: DoMove, Place: Groups},
		"If it is nearby chat, hide it":                                                 {Type: "nearby", Do: DoHide},
		"If the name is exactly “Al”, merge it into “Allie”":                            {Match: OpEquals, Text: "Al", Do: DoMerge, Into: "allie", IntoName: "Allie"},
	}
	for want, s := range cases {
		if got := s.Sentence(); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
	if got := (RuleSpec{Match: OpEndsWith, Text: "(group)", Type: "group"}).What(); got != "names ending with “(group)” in group chats" {
		t.Errorf("what: %q", got)
	}
	// v0.13.2: only the built-in rules a rule of the user's can do
	// exactly offer a copy (TestBuiltinCopiesAreExact in internal/index
	// checks the rows).
	copies := map[string]bool{"group-name": true, "conference-type": true, "group-type": true}
	for _, r := range NewEngine(nil, testComputers).BuiltinList() {
		w := BuiltinWords(r)
		if w.Sentence == "" || w.Why == "" || w.Sentence == r.Note {
			t.Errorf("built-in %s has no words: %+v", r.ID, w)
		}
		if (w.Copy != nil) != copies[r.ID] {
			t.Errorf("built-in %s: copy %+v", r.ID, w.Copy)
		}
	}
}

// TestRuleChecks: rules that cannot work are refused in plain words.
func TestRuleChecks(t *testing.T) {
	bad := map[error]RuleSpec{
		ErrRuleNothing:  {Do: DoHide},
		ErrRuleText:     {Match: OpContains, Text: "  ", Do: DoHide},
		ErrRulePlace:    {Match: OpContains, Text: "x", Do: DoMove, Place: Hidden},
		ErrRuleSameName: {Match: OpEquals, Text: "x", Do: DoMerge},
		ErrRuleType:     {Type: "telepathy", Do: DoHide},
		ErrRuleDo:       {Match: OpContains, Text: "x", Do: "delete"},
		ErrRuleLong:     {Match: OpContains, Text: strings.Repeat("x", 101), Do: DoHide},
	}
	for want, s := range bad {
		if err := s.Tidy().Check(); err != want {
			t.Errorf("%+v: %v, want %v", s, err, want)
		}
	}
	if err := (RuleSpec{Match: OpEndsWith, Text: "-x", Do: DoMerge}).Check(); err != nil {
		t.Error(err)
	}
}

// TestVersionFiveOnlyWithARule: a history with rules is written as format
// 5, so v0.12.1 shows it but never rewrites it; without one it stays as
// before. A newer file is never written.
func TestVersionFiveOnlyWithARule(t *testing.T) {
	s, dir := newStore(t)
	path := Path(dir, "test-pc-00000001")
	add(t, s, Entry{Kind: KindNickname, Key: "ada", To: "Addy"})
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), `"version": 4`) {
		t.Fatalf("before a rule: %s", b)
	}
	spec := RuleSpec{Match: OpContains, Text: "club", Do: DoMove, Place: Groups}
	add(t, s, Entry{Kind: KindRule, Key: "rule:2", Rule: &spec})
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), `"version": 5`) || !strings.Contains(string(b), `"rule": {`) {
		t.Fatalf("with a rule: %s", b)
	}
	if u, n := state(t, s).RuleByID("rule:2"); n != 1 || u.Spec != spec {
		t.Errorf("read back: %+v", u)
	}
	newer, ndir := newStore(t)
	npath := Path(ndir, "test-pc-00000001")
	os.MkdirAll(filepath.Dir(npath), 0o755)
	body := `{"version": 99, "entries": []}`
	os.WriteFile(npath, []byte(body), 0o644)
	if _, err := newer.Add(t0, nil, Entry{Kind: KindRule, Key: "rule:1", Rule: &spec}); err == nil {
		t.Error("a rule was written over a newer file")
	}
	if b, _ := os.ReadFile(npath); string(b) != body {
		t.Error("newer file changed")
	}
}

// TestNextRuleName (v0.13.1): a new rule starts as "Rule 1", "Rule 2",
// the first number no rule of the user's is already called; unnamed
// rules (such as copy-tail rules) take no number.
func TestNextRuleName(t *testing.T) {
	for _, c := range []struct {
		names []string
		want  string
	}{
		{nil, "Rule 1"},
		{[]string{"", ""}, "Rule 1"},
		{[]string{"Rule 1"}, "Rule 2"},
		{[]string{"Rule 1", "Rule 3"}, "Rule 2"},
		{[]string{"rule  1", "RULE 2"}, "Rule 3"},
		{[]string{"Attic copies", "Rule 1"}, "Rule 2"},
		{[]string{"Rule 10"}, "Rule 1"},
	} {
		if got := NextRuleName(c.names); got != c.want {
			t.Errorf("NextRuleName(%q) = %q, want %q", c.names, got, c.want)
		}
	}
}
