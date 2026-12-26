package app

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"keepsake/internal/index"
	"keepsake/internal/sorting"
)

// rulesLogs are made-up logs for the Rules page: the "Al" and "Allie",
// a third person, a club typed as an IM, a group, a system notice, a user
// name and legacy name of one person, and copies from another computer
// on three people ("-Attic Box"), so the copy-tail rule a Yes makes has
// something to join.
func openRules(t *testing.T) (*App, string) {
	t.Helper()
	logs := t.TempDir()
	files := map[string]string{
		"Al.txt":                 "[2026/01/10 10:00]  Al: hello\n",
		"Allie.txt":              "[2026/01/11 10:00]  Allie: hi\n[2026/01/12 10:00]  Allie: hi again\n",
		"Bea.txt":                "[2026/02/10 10:00]  Bea: hey\n",
		"Lantern Club.txt":       "[2026/03/10 10:00]  Juno Brightwell: a club chat in an IM file\n",
		"Moth Guild (group).txt": "[2026/03/11 10:00]  Juno Brightwell: a group line\n",
		"(___)_(___).txt":        "[2026/03/12 10:00]  (___)_(___): a system notice\n",
		"marlow.finch.txt":       "[2026/04/01 10:00]  Marlow Finch: dotted\n",
		"Marlow Finch.txt":       "[2026/04/02 10:00]  Marlow Finch: spaced\n",
	}
	for _, n := range []string{"Ada Quill", "Bram Oakes", "Cleo Marsh"} {
		files[n+".txt"] = "[2026/01/01 10:00]  " + n + ": one\n[2026/06/01 10:00]  " + n + ": two\n"
		files[n+"-Attic Box.txt"] = "[2026/03/01 10:00]  " + n + ": copy\n"
	}
	dir := filepath.Join(logs, "wren_tester")
	os.MkdirAll(dir, 0o755)
	for n, text := range files {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a, err := Open(Config{LogRoots: []string{logs}, DataDir: t.TempDir(), StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.StartUpdate(true)
	wait(t, a)
	return a, logs
}

// rowOf finds the row holding a log name.
func rowOf(t *testing.T, a *App, raw string) index.Person {
	t.Helper()
	p, _ := splitRow(t, a, raw)
	return p
}

func addRule(t *testing.T, a *App, s sorting.RuleSpec) string {
	t.Helper()
	added, err := a.Decide(Decision{Action: "rule", Rule: &s}, now)
	if err != nil || len(added) != 1 {
		t.Fatalf("add %s: %v", s.Sentence(), err)
	}
	return added[0].Key
}

func rulesPage(t *testing.T, a *App) RulesPage {
	t.Helper()
	p, err := a.RulesList()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// placesOf is where every log name is: its row and tab.
func placesOf(t *testing.T, a *App) map[string]string {
	t.Helper()
	l, err := a.Lists("")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, p := range l.Rows {
		for _, n := range p.Names {
			out[n.Name] = p.Place + " / " + p.Name
		}
	}
	return out
}

// TestRulesAlIntoAllie is the main example through the app, in both orders:
// with "Al into Allie" on top, the rule below it that looks for "Al"
// catches nothing and says rule 1 took it; dragged above, it takes "Al"
// and the other catches nothing. The Rules page and "Why is this here?"
// say so in words. The chat logs are never touched.
func TestRulesAlIntoAllie(t *testing.T) {
	a, logs := openRules(t)
	before := tree(t, logs)
	allie, bea := rowOf(t, a, "Allie"), rowOf(t, a, "Bea")
	r1 := addRule(t, a, sorting.RuleSpec{Match: sorting.OpEquals, Text: "Al", Do: sorting.DoMerge, Into: allie.Key})
	r2 := addRule(t, a, sorting.RuleSpec{Match: sorting.OpEquals, Text: "al", Do: sorting.DoMerge, Into: bea.Key})

	if got := placesOf(t, a)["Al"]; got != "friends / Allie" {
		t.Errorf("Al with the Allie rule on top: %s", got)
	}
	page := rulesPage(t, a)
	if len(page.User) != 2 || page.User[0].ID != r1 || page.User[0].Chats != 1 || page.User[1].Chats != 0 ||
		page.User[1].Note != "Catches nothing: rule 1 already took these." {
		t.Fatalf("page: %+v", page.User)
	}
	if page.User[0].Sentence != "If the name is exactly “Al”, merge it into “Allie”" {
		t.Errorf("sentence: %q", page.User[0].Sentence)
	}
	why, err := a.WhyHere(allie.Key, "")
	if err != nil || !reflect.DeepEqual(why.Joined, []string{"Your rule 1 merged “Al” into it."}) {
		t.Errorf("why Allie: %+v %v", why, err)
	}
	if n := nameNamed(rowOf(t, a, "Al"), "Al"); n.Reason != index.ReasonRule || n.Rule != r1 || !n.Split {
		t.Errorf("Al in Names in this row: %+v", n)
	}

	// Drag rule 2 to the top.
	mustDecide(t, a, Decision{Action: "ruleorder", Keys: []string{r2, r1}})
	if got := placesOf(t, a)["Al"]; got != "friends / Bea" {
		t.Errorf("Al with the Bea rule on top: %s", got)
	}
	page = rulesPage(t, a)
	if page.User[0].ID != r2 || page.User[0].Chats != 1 || page.User[1].Note != "Catches nothing: rule 1 already took these." {
		t.Errorf("page after the drag: %+v", page.User)
	}
	// A wrong order is refused.
	if _, err := a.Decide(Decision{Action: "ruleorder", Keys: []string{r1}}, now); err == nil {
		t.Error("an order missing a rule was saved")
	}
	// Undo the drag from the Inbox Archive: Allie again.
	mustDecide(t, a, Decision{Action: "undo", ID: lastEntry(t, a).ID})
	if got := placesOf(t, a)["Al"]; got != "friends / Allie" {
		t.Errorf("after undoing the drag: %s", got)
	}
	sameTree(t, "chat logs", before, tree(t, logs))
}

func nameNamed(p index.Person, raw string) index.LogName {
	for _, n := range p.Names {
		if n.Name == raw {
			return n
		}
	}
	return index.LogName{}
}

// TestRulePreviewEqualsResult: for new and changed rules of every kind,
// what the preview lists is exactly what saving then does to the lists.
func TestRulePreviewEqualsResult(t *testing.T) {
	a, _ := openRules(t)
	allie := rowOf(t, a, "Allie")
	steps := []Decision{
		{Action: "rule", Rule: &sorting.RuleSpec{Match: sorting.OpContains, Text: "club", Do: sorting.DoMove, Place: sorting.Groups}},
		{Action: "rule", Rule: &sorting.RuleSpec{Match: sorting.OpEndsWith, Text: "-Attic Box", Do: sorting.DoMerge}},
		{Action: "rule", Rule: &sorting.RuleSpec{Match: sorting.OpEquals, Text: "Al", Do: sorting.DoMerge, Into: allie.Key}},
		{Action: "rule", Rule: &sorting.RuleSpec{Type: "group", Do: sorting.DoHide}},
		{Action: "rule", Rule: &sorting.RuleSpec{Match: sorting.OpStartsWith, Text: "Allie", Do: sorting.DoMove, Place: sorting.Conferences}},
	}
	for i, d := range steps {
		pv, err := a.Preview(d)
		if err != nil {
			t.Fatalf("step %d preview: %v", i, err)
		}
		was := placesOf(t, a)
		key := ""
		if added, err := a.Decide(d, now); err != nil {
			t.Fatalf("step %d save: %v", i, err)
		} else {
			key = added[0].Key
		}
		is := placesOf(t, a)
		var changed []string
		for n, w := range is {
			if was[n] != w {
				changed = append(changed, n)
			}
		}
		var listed []string
		for _, it := range pv.Items {
			listed = append(listed, it.Name)
			to := strings.SplitN(is[it.Name], " / ", 2)
			if to[0] != it.To || (it.Into != "" && to[1] != it.Into) {
				t.Errorf("step %d: preview says %s goes to %s %q, saving put it in %s", i, it.Name, it.To, it.Into, is[it.Name])
			}
		}
		sort.Strings(changed)
		sort.Strings(listed)
		if !reflect.DeepEqual(changed, listed) || pv.Chats != len(changed) {
			t.Errorf("step %d (%s): preview %v (%d), saving changed %v", i, d.Rule.Sentence(), listed, pv.Chats, changed)
		}
		if len(changed) == 0 {
			t.Errorf("step %d changed nothing, so it tests nothing", i)
		}
		// Editing the rule previews the same way: back to Friends.
		if i == 0 {
			edit := Decision{Action: "rule", Key: key, Rule: &sorting.RuleSpec{Match: sorting.OpContains, Text: "club", Do: sorting.DoMove, Place: sorting.Conferences}}
			pv, err := a.Preview(edit)
			if err != nil || pv.Chats != 1 || pv.Items[0].From != sorting.Groups || pv.Items[0].To != sorting.Conferences {
				t.Errorf("edit preview: %+v %v", pv, err)
			}
			if _, err := a.Preview(Decision{Action: "rule", Key: key, Rule: steps[0].Rule}); err == nil {
				t.Error("an unchanged rule was previewed as a change")
			}
		}
	}
	// A preview saves nothing.
	h, _ := a.SortingHistory()
	n := len(h.Entries)
	a.Preview(Decision{Action: "rule", Rule: &sorting.RuleSpec{Match: sorting.OpContains, Text: "Bea", Do: sorting.DoHide}})
	if h, _ := a.SortingHistory(); len(h.Entries) != n {
		t.Error("the preview saved something")
	}
	// A rule the rules above take says so.
	pv, err := a.Preview(Decision{Action: "rule", Rule: &sorting.RuleSpec{Match: sorting.OpEquals, Text: "Al", Do: sorting.DoHide}})
	if err != nil || pv.Chats != 0 || pv.Note != "It would catch nothing: rules 3 and 5 already took these." {
		t.Errorf("shadowed rule preview: %+v %v", pv, err)
	}
}

// TestRulesUndoRedoAndManual: a rule, its edit and its deletion are each
// an Inbox Archive entry with Undo and Redo; a manual Move to... beats it.
func TestRulesUndoRedoAndManual(t *testing.T) {
	a, _ := openRules(t)
	tab := func() string { return strings.SplitN(placesOf(t, a)["Lantern Club"], " / ", 2)[0] }
	id := addRule(t, a, sorting.RuleSpec{Match: sorting.OpContains, Text: "club", Do: sorting.DoMove, Place: sorting.Groups})
	if tab() != sorting.Groups {
		t.Fatalf("rule: %s", tab())
	}
	made := lastEntry(t, a)
	if made.Kind != sorting.KindRule || !made.Current {
		t.Errorf("entry: %+v", made)
	}
	mustDecide(t, a, Decision{Action: "undo", ID: made.ID})
	if tab() != sorting.Friends || len(rulesPage(t, a).User) != 0 {
		t.Errorf("undone: %s", tab())
	}
	mustDecide(t, a, Decision{Action: "redo", ID: made.ID})
	if tab() != sorting.Groups {
		t.Errorf("redone: %s", tab())
	}
	mustDecide(t, a, Decision{Action: "rule", Key: id, Rule: &sorting.RuleSpec{Match: sorting.OpContains, Text: "club", Do: sorting.DoMove, Place: sorting.Conferences}})
	edit := lastEntry(t, a)
	if tab() != sorting.Conferences || edit.Ref != made.ID {
		t.Errorf("edited: %s %+v", tab(), edit)
	}
	mustDecide(t, a, Decision{Action: "undo", ID: edit.ID})
	if tab() != sorting.Groups {
		t.Errorf("edit undone: %s", tab())
	}
	// Off and on.
	mustDecide(t, a, Decision{Action: "ruleoff", Key: id, To: "off"})
	if tab() != sorting.Friends || rulesPage(t, a).User[0].Note != "Switched off." {
		t.Errorf("off: %s", tab())
	}
	mustDecide(t, a, Decision{Action: "ruleoff", Key: id, To: ""})
	if tab() != sorting.Groups {
		t.Errorf("on: %s", tab())
	}
	// A manual move beats it.
	club := rowOf(t, a, "Lantern Club")
	mustDecide(t, a, Decision{Action: "move", Key: club.Key, To: sorting.Friends})
	if tab() != sorting.Friends {
		t.Errorf("manual over rule: %s", tab())
	}
	if w, _ := a.WhyHere(club.Key, ""); w.Tab != "You moved it here." {
		t.Errorf("why: %+v", w)
	}
	mustDecide(t, a, Decision{Action: "move", Key: club.Key, To: sorting.Automatic})
	if w, _ := a.WhyHere(club.Key, ""); w.Tab != "Your rule 1: names containing “club”." {
		t.Errorf("why: %+v", w)
	}
	// Delete, and Undo the delete.
	mustDecide(t, a, Decision{Action: "ruledelete", Key: id})
	if tab() != sorting.Friends || len(rulesPage(t, a).User) != 0 {
		t.Errorf("deleted: %s", tab())
	}
	mustDecide(t, a, Decision{Action: "undo", ID: lastEntry(t, a).ID})
	if tab() != sorting.Groups {
		t.Errorf("delete undone: %s", tab())
	}
}

// TestBuiltinOffAndCopy: a built-in rule can be turned off (an Inbox
// Archive entry with Undo) or copied as a rule of the user's; it is never
// changed itself.
func TestBuiltinOffAndCopy(t *testing.T) {
	a, _ := openRules(t)
	notice := func() string { return strings.SplitN(placesOf(t, a)["(___)_(___)"], " / ", 2)[0] }
	if notice() != sorting.System {
		t.Fatalf("notice: %s", notice())
	}
	page := rulesPage(t, a)
	var symbols, groupType RuleLine
	for _, b := range page.Builtin {
		switch b.ID {
		case "builtin:symbols-only":
			symbols = b
		case "builtin:group-type":
			groupType = b
		}
	}
	if !symbols.On || symbols.Chats != 1 || groupType.CopySpec == nil || symbols.CopySpec != nil {
		t.Fatalf("built-in lines: %+v %+v", symbols, groupType)
	}
	w, _ := a.WhyHere(rowOf(t, a, "(___)_(___)").Key, "")
	if w.Tab != "Built-in: its name has no letter or digit, and nobody ever talked with it." {
		t.Errorf("why: %+v", w)
	}
	mustDecide(t, a, Decision{Action: "ruleoff", Key: symbols.ID, To: "off"})
	off := lastEntry(t, a)
	if notice() != sorting.Friends || off.Kind != sorting.KindRuleOff || off.Name == "" {
		t.Errorf("turned off: %s %+v", notice(), off)
	}
	for _, b := range rulesPage(t, a).Builtin {
		if b.ID == symbols.ID && (b.On || b.Chats != 0) {
			t.Errorf("still on: %+v", b)
		}
	}
	mustDecide(t, a, Decision{Action: "undo", ID: off.ID})
	if notice() != sorting.System {
		t.Errorf("undo: %s", notice())
	}
	if _, err := a.Decide(Decision{Action: "ruleoff", Key: "builtin:no-such-rule", To: "off"}, now); err == nil {
		t.Error("an unknown built-in rule was turned off")
	}

	// Copy "group chats are groups" as a rule of the user's: it changes
	// nothing, and says why; the built-in rule stays as it is.
	pv, err := a.Preview(Decision{Action: "rule", Rule: groupType.CopySpec})
	if err != nil || pv.Chats != 0 || pv.Note != "The chats it fits are already where it would put them." {
		t.Errorf("copy preview: %+v %v", pv, err)
	}
	addRule(t, a, *groupType.CopySpec)
	page = rulesPage(t, a)
	if len(page.User) != 1 || page.User[0].Sentence != "If it is a group chat, move it to Groups" || page.User[0].Chats != 1 {
		t.Errorf("copy: %+v", page.User)
	}
	if w, _ := a.WhyHere(rowOf(t, a, "Moth Guild").Key, ""); w.Tab != "Your rule 1: group chats." {
		t.Errorf("why the copy: %+v", w)
	}
	for _, b := range page.Builtin {
		if b.ID == "builtin:group-type" && !b.On {
			t.Error("copying turned the built-in rule off")
		}
	}
}

// TestCopyTailRulesOnTheRulesPage: a Yes to a copy-tail card is a rule on
// the page: it can be switched off, edited and deleted there, and every
// change is undoable.
func TestCopyTailRulesOnTheRulesPage(t *testing.T) {
	a, _ := openRules(t)
	plain := placesOf(t, a)
	mustDecide(t, a, Decision{Action: "computer", To: "Attic Box"})
	joined := func() bool { return placesOf(t, a)["Ada Quill-Attic Box"] == "friends / Ada Quill" }
	if !joined() {
		t.Fatal("the copy-tail rule did not join the copy")
	}
	page := rulesPage(t, a)
	if len(page.User) != 1 || !page.User[0].Copy || page.User[0].Chats != 3 ||
		page.User[0].Sentence != "If the name ends with “-Attic Box”, merge it into the chat with the same name" {
		t.Fatalf("page: %+v", page.User)
	}
	id := page.User[0].ID
	if w, _ := a.WhyHere(rowOf(t, a, "Ada Quill").Key, ""); !reflect.DeepEqual(w.Joined, []string{"Joined by your copy-tail rule (a Yes, or My other computers): “Ada Quill-Attic Box”."}) {
		t.Errorf("why: %+v", w)
	}
	mustDecide(t, a, Decision{Action: "ruleoff", Key: id, To: "off"})
	if joined() {
		t.Error("switched off, but the copy is still joined")
	}
	mustDecide(t, a, Decision{Action: "undo", ID: lastEntry(t, a).ID})
	if !joined() {
		t.Error("switched on again, but the copy is apart")
	}
	// Edit: only group chats now, so the copies stay apart; Undo restores.
	mustDecide(t, a, Decision{Action: "rule", Key: id, Rule: &sorting.RuleSpec{Match: sorting.OpEndsWith, Text: "-Attic Box", Type: "group", Do: sorting.DoMerge}})
	if joined() || !rulesPage(t, a).User[0].Copy {
		t.Error("edited copy-tail rule")
	}
	mustDecide(t, a, Decision{Action: "undo", ID: lastEntry(t, a).ID})
	if !joined() {
		t.Error("edit undone")
	}
	// Delete is Remove in My other computers: an Undo of that entry.
	mustDecide(t, a, Decision{Action: "ruledelete", Key: id})
	if joined() || len(rulesPage(t, a).User) != 0 {
		t.Error("deleted copy-tail rule")
	}
	if h, _ := a.SortingHistory(); len(h.Computers) != 0 {
		t.Errorf("still in My other computers: %+v", h.Computers)
	}
	if got := placesOf(t, a); !reflect.DeepEqual(got, plain) {
		t.Errorf("rows after deleting the only rule differ from before it:\n%v\n%v", got, plain)
	}
}

// TestNewRuleName (v0.13.1): the Rules page offers a plain name for a
// new rule ("Rule 1", then the next number not used). A copy-tail rule
// from a "Same chat?" Yes or My other computers keeps its own naming
// (none: the page shows its sentence) and takes no number.
func TestNewRuleName(t *testing.T) {
	a, _ := openRules(t)
	if got := rulesPage(t, a).NextName; got != "Rule 1" {
		t.Fatalf("empty page offers %q", got)
	}
	mustDecide(t, a, Decision{Action: "computer", To: "Attic Box"})
	page := rulesPage(t, a)
	if page.NextName != "Rule 1" || len(page.User) != 1 || page.User[0].Name != "" {
		t.Fatalf("after a copy-tail rule: next %q, rules %+v", page.NextName, page.User)
	}
	addRule(t, a, sorting.RuleSpec{Name: page.NextName, Match: sorting.OpContains, Text: "Club", Do: sorting.DoMove, Place: sorting.Groups})
	page = rulesPage(t, a)
	if page.NextName != "Rule 2" || page.User[1].Name != "Rule 1" {
		t.Fatalf("after Rule 1: next %q, rules %+v", page.NextName, page.User)
	}
}

// TestNoRulesSameRows: with every rule undone, turned back on or deleted,
// the rows are exactly what they were before any rule (the golden file in
// internal/index proves those are v0.12.1's).
func TestNoRulesSameRows(t *testing.T) {
	a, _ := openRules(t)
	before, err := a.Lists("")
	if err != nil {
		t.Fatal(err)
	}
	id := addRule(t, a, sorting.RuleSpec{Match: sorting.OpContains, Text: "a", Do: sorting.DoHide})
	mustDecide(t, a, Decision{Action: "ruleoff", Key: "builtin:person", To: "off"})
	mustDecide(t, a, Decision{Action: "ruleoff", Key: "builtin:person", To: ""})
	mustDecide(t, a, Decision{Action: "ruledelete", Key: id})
	after, err := a.Lists("")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before.Rows, after.Rows) {
		t.Error("rows differ once the rules are gone")
	}
}

// TestWhyIsThisHere: the plain sentence for each way a row gets its tab
// and its names.
func TestWhyIsThisHere(t *testing.T) {
	a, _ := openRules(t)
	cases := map[string]string{
		"Moth Guild": "Built-in: group chats are groups.",
		"Bea":        "Built-in: IMs are friends.",
	}
	for raw, want := range cases {
		if w, err := a.WhyHere(rowOf(t, a, raw).Key, ""); err != nil || w.Tab != want {
			t.Errorf("%s: %+v %v", raw, w, err)
		}
	}
	marlow := rowOf(t, a, "Marlow Finch")
	if w, _ := a.WhyHere(marlow.Key, ""); len(w.Joined) != 1 || !strings.HasPrefix(w.Joined[0], "Joined automatically: ") || !strings.HasSuffix(w.Joined[0], " are the same friend.") {
		t.Errorf("user name join: %+v", w)
	}
	bea := rowOf(t, a, "Bea")
	mustDecide(t, a, Decision{Action: "merge", Key: rowOf(t, a, "Al").Key, To: bea.Key})
	if w, _ := a.WhyHere(bea.Key, ""); !reflect.DeepEqual(w.Joined, []string{"Merged by you: “Al”."}) {
		t.Errorf("merged by you: %+v", w)
	}
	mustDecide(t, a, Decision{Action: "move", Key: bea.Key, To: sorting.Hidden})
	if w, _ := a.WhyHere(bea.Key, ""); w.Tab != "You hid it from the lists." {
		t.Errorf("hidden by you: %+v", w)
	}
	if _, err := a.WhyHere("no such row", ""); err == nil {
		t.Error("an unknown row")
	}
}
