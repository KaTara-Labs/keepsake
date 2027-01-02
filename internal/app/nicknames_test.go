package app

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"keepsake/internal/index"
	"keepsake/internal/reset"
	"keepsake/internal/sorting"
)

// TestNicknameDecisions: add, refuse, remove and undo nicknames and the
// "Don't match first name" switch from a friend row; groups refuse them.
func TestNicknameDecisions(t *testing.T) {
	a, _, _ := openReset(t)
	cobalt, ok := rowIn(t, a, sorting.Friends, "Cobalt Quill")
	if !ok {
		t.Fatal("no Cobalt Quill")
	}
	if cobalt.FirstName != "Cobalt" {
		t.Errorf("first name %q", cobalt.FirstName)
	}
	mustDecide(t, a, Decision{Action: "nickname", Key: cobalt.Key, To: "  Coby  "})
	mustDecide(t, a, Decision{Action: "nickname", Key: cobalt.Key, To: "Blue Feather"})
	for _, bad := range []string{"Coby", " Coby ", "COBALT QUILL", "  ", "~*~"} {
		if _, err := a.Decide(Decision{Action: "nickname", Key: cobalt.Key, To: bad}, now); err == nil {
			t.Errorf("nickname %q was accepted", bad)
		}
	}
	p, _ := rowIn(t, a, sorting.Friends, "Cobalt Quill")
	if !reflect.DeepEqual(p.Nicknames, []string{"Coby", "Blue Feather"}) {
		t.Fatalf("nicknames %v", p.Nicknames)
	}
	_, groups, err := a.Mentions(p.Key)
	if err != nil || len(groups) != 3 || groups[0].Word != "Coby" || groups[2].Kind != index.MentionFirst {
		t.Fatalf("groups %+v %v", groups, err)
	}
	mustDecide(t, a, Decision{Action: "nofirst", Key: cobalt.Key, To: "on"})
	if _, groups, _ := a.Mentions(p.Key); len(groups) != 2 {
		t.Errorf("switch on: %+v", groups)
	}
	mustDecide(t, a, Decision{Action: "unnickname", Key: cobalt.Key, To: "coby"})
	p, _ = rowIn(t, a, sorting.Friends, "Cobalt Quill")
	if !reflect.DeepEqual(p.Nicknames, []string{"Blue Feather"}) || !p.NoFirst {
		t.Fatalf("after remove: %v %v", p.Nicknames, p.NoFirst)
	}
	if _, err := a.Decide(Decision{Action: "unnickname", Key: cobalt.Key, To: "coby"}, now); err == nil {
		t.Error("a missing nickname was removed")
	}

	// Every change is in the Inbox Archive; undoing the remove brings Coby back.
	h, err := a.SortingHistory()
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	var removeID int
	for _, e := range h.Entries {
		kinds[e.Kind]++
		if e.Kind == sorting.KindNickname && e.To == "" && removeID == 0 {
			removeID = e.ID
		}
	}
	if kinds[sorting.KindNickname] != 3 || kinds[sorting.KindNoFirst] != 1 {
		t.Errorf("inbox kinds %v", kinds)
	}
	mustDecide(t, a, Decision{Action: "undo", ID: removeID})
	p, _ = rowIn(t, a, sorting.Friends, "Cobalt Quill")
	if len(p.Nicknames) != 2 {
		t.Errorf("after undo: %v", p.Nicknames)
	}

	// Groups and conferences refuse.
	for _, place := range []string{sorting.Groups, sorting.Conferences} {
		l, _ := a.Lists("")
		for _, r := range l.Rows {
			if r.Place != place {
				continue
			}
			if _, err := a.Decide(Decision{Action: "nickname", Key: r.Key, To: "Shorty"}, now); err == nil {
				t.Errorf("%s row %q took a nickname", place, r.Name)
			}
			if _, err := a.Decide(Decision{Action: "nofirst", Key: r.Key, To: "on"}, now); err == nil {
				t.Errorf("%s row %q took the switch", place, r.Name)
			}
			break
		}
	}
}

// TestNicknamesSurviveResets: Reset settings and Delete search index keep
// nicknames and the switch; Delete everything removes them.
func TestNicknamesSurviveResets(t *testing.T) {
	a, _, _ := openReset(t)
	cobalt, _ := rowIn(t, a, sorting.Friends, "Cobalt Quill")
	mustDecide(t, a, Decision{Action: "nickname", Key: cobalt.Key, To: "Coby"})
	mustDecide(t, a, Decision{Action: "nofirst", Key: cobalt.Key, To: "on"})
	files := sortingFiles(t, a)
	check := func(when string, want bool) {
		t.Helper()
		p, ok := rowIn(t, a, sorting.Friends, "Cobalt Quill")
		if !ok {
			t.Fatalf("%s: no row", when)
		}
		if got := len(p.Nicknames) == 1 && p.NoFirst; got != want {
			t.Errorf("%s: nicknames %v, switch %v", when, p.Nicknames, p.NoFirst)
		}
	}
	for _, lvl := range []string{reset.Settings, reset.Index} {
		if err := a.StartReset(lvl, ConfirmWord); err != nil {
			t.Fatal(err)
		}
		waitJob(t, a)
		wait(t, a)
		sameTree(t, "sorting after reset", files, sortingFiles(t, a))
		check("after reset", true)
	}
	if err := a.StartReset(reset.Everything, ConfirmWord); err != nil {
		t.Fatal(err)
	}
	waitJob(t, a)
	a.StartUpdate(true)
	wait(t, a)
	check("after Delete everything", false)
}

// TestNicknameRefusedOnBadFile: a damaged or newer sorting.json refuses a
// nickname in plain words and is left as it is.
func TestNicknameRefusedOnBadFile(t *testing.T) {
	a, _, _ := openReset(t)
	cobalt, _ := rowIn(t, a, sorting.Friends, "Cobalt Quill")
	mustDecide(t, a, Decision{Action: "move", Key: cobalt.Key, To: sorting.Friends})
	mustDecide(t, a, Decision{Action: "move", Key: cobalt.Key, To: sorting.Friends}) // now there is a .bak
	path := sorting.Path(a.Config().DataDir, a.Computer.ID)
	var locked sorting.ErrLocked
	os.WriteFile(path, []byte("{ damaged"), 0o644)
	if _, err := a.Decide(Decision{Action: "nickname", Key: cobalt.Key, To: "Coby"}, now); !errors.As(err, &locked) || locked.Why != errNickRecovered {
		t.Errorf("damaged file: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "{ damaged" {
		t.Error("the damaged file was changed")
	}
	newer := `{"version": 99, "entries": []}`
	os.WriteFile(path, []byte(newer), 0o644)
	if _, err := a.Decide(Decision{Action: "nickname", Key: cobalt.Key, To: "Coby"}, now); !errors.As(err, &locked) || !strings.Contains(locked.Why, "newer Keepsake") {
		t.Errorf("newer file: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != newer {
		t.Error("the newer file was changed")
	}
}

// TestNicknameAsTyped (v0.12.0): a nickname is kept and shown exactly as
// typed; typing it again with other capitals or accents never adds a second
// one but shows the new spelling, on every key of a merged row, and
// undoing that brings the old spelling back. Matching stays folded.
func TestNicknameAsTyped(t *testing.T) {
	a, _, _ := openReset(t)
	cobalt, ok := rowIn(t, a, sorting.Friends, "Cobalt Quill")
	if !ok {
		t.Fatal("no Cobalt Quill")
	}
	mustDecide(t, a, Decision{Action: "nickname", Key: cobalt.Key, To: "Lowie"})
	p, _ := rowIn(t, a, sorting.Friends, "Cobalt Quill")
	if !reflect.DeepEqual(p.Nicknames, []string{"Lowie"}) {
		t.Fatalf("stored %v, want as typed", p.Nicknames)
	}
	_, groups, _ := a.Mentions(p.Key)
	if len(groups) == 0 || groups[0].Word != "Lowie" || groups[0].Fold != "lowie" {
		t.Fatalf("group %+v: want word as typed, fold for matching", groups)
	}
	// The same word with other capitals or an accent: one nickname, new spelling.
	for _, again := range []string{"lowie", "LÖWIE", "Lowie"} {
		mustDecide(t, a, Decision{Action: "nickname", Key: cobalt.Key, To: again})
		p, _ = rowIn(t, a, sorting.Friends, "Cobalt Quill")
		if !reflect.DeepEqual(p.Nicknames, []string{again}) {
			t.Fatalf("after %q: %v, want one nickname spelled as typed", again, p.Nicknames)
		}
	}
	if _, err := a.Decide(Decision{Action: "nickname", Key: cobalt.Key, To: "Lowie"}, now); err == nil {
		t.Error("the exact same nickname was taken twice")
	}
	mustDecide(t, a, Decision{Action: "nickname", Key: cobalt.Key, To: "lowie"})
	p, _ = rowIn(t, a, sorting.Friends, "Cobalt Quill")
	if !reflect.DeepEqual(p.Nicknames, []string{"lowie"}) {
		t.Fatalf("respelled %v", p.Nicknames)
	}
	// Undo the last respelling: the spelling before it comes back.
	h, err := a.SortingHistory()
	if err != nil {
		t.Fatal(err)
	}
	last := h.Entries[0]
	for _, e := range h.Entries {
		if e.ID > last.ID {
			last = e
		}
	}
	if last.Kind != sorting.KindNickname || last.From != "Lowie" || last.To != "lowie" {
		t.Fatalf("last entry %+v", last)
	}
	mustDecide(t, a, Decision{Action: "undo", ID: last.ID})
	p, _ = rowIn(t, a, sorting.Friends, "Cobalt Quill")
	if !reflect.DeepEqual(p.Nicknames, []string{"Lowie"}) {
		t.Fatalf("after undo %v", p.Nicknames)
	}
	// Removing by any spelling still works.
	mustDecide(t, a, Decision{Action: "unnickname", Key: cobalt.Key, To: "LOWIE"})
	p, _ = rowIn(t, a, sorting.Friends, "Cobalt Quill")
	if len(p.Nicknames) != 0 {
		t.Fatalf("after remove %v", p.Nicknames)
	}

	// A merged row: the nickname was given to Maple before Maple joined
	// Cobalt. A new spelling replaces it on Maple's key too, so the row
	// shows one nickname, as last typed.
	maple, ok := rowIn(t, a, sorting.Friends, "Maple Fairweather")
	if !ok {
		t.Fatal("no Maple Fairweather")
	}
	mustDecide(t, a, Decision{Action: "nickname", Key: maple.Key, To: "pip"})
	mustDecide(t, a, Decision{Action: "merge", Key: maple.Key, To: cobalt.Key, ToName: "Cobalt Quill"})
	mustDecide(t, a, Decision{Action: "nickname", Key: cobalt.Key, To: "Pip"})
	p, _ = rowIn(t, a, sorting.Friends, "Cobalt Quill")
	if !reflect.DeepEqual(p.Nicknames, []string{"Pip"}) {
		t.Fatalf("merged row %v", p.Nicknames)
	}
	mustDecide(t, a, Decision{Action: "unmerge", Key: cobalt.Key})
	maple, _ = rowIn(t, a, sorting.Friends, "Maple Fairweather")
	if !reflect.DeepEqual(maple.Nicknames, []string{"Pip"}) {
		t.Fatalf("after unmerge %v", maple.Nicknames)
	}
}

// openPlain is an archive of made-up friends: one whose display name has
// letters with no plain spelling, one in letters that have one, two who are
// called the same by the user, a long name and one in square brackets.
func openPlain(t *testing.T) (a *App, logs string) {
	t.Helper()
	dir := t.TempDir()
	logs = filepath.Join(dir, "logs")
	at := func(day, who string) string { return "[2026/" + day + " 10:00]  " + who + ": hello\n" }
	for name, text := range map[string]string{
		"lrl.moss.txt":            at("03/01", "L·ΛRΛ (lrl.moss)") + at("03/02", "L·ΛRΛ (lrl.moss)"),
		"ivy.fen.txt":             at("03/03", "ɪᴠʏ (ivy.fen)"),
		"nicholas.reed.txt":       at("03/04", "Nicholas (nicholas.reed)"),
		"nicola.vale.txt":         at("03/05", "Nicola (nicola.vale)"),
		"evermoreling.txt":        at("03/06", strings.Repeat("𝓜", 20)+" (evermoreling)"),
		"cleo.marsh.txt":          at("03/07", "[Cleo] (cleo.marsh)"),
		"Kite Makers (group).txt": at("04/01", "L·ΛRΛ (lrl.moss)") + at("04/02", "Nicholas (nicholas.reed)"),
	} {
		p := filepath.Join(logs, "wren_holloway", name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a, err := Open(Config{LogRoots: []string{logs}, DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.StartUpdate(true)
	wait(t, a)
	return a, logs
}

// TestAlsoCalledFinds: a name given in "Also called…" finds the friend in
// the lists, in the name finder and with from:, until it is removed. It is
// for finding only: nobody is joined, and the chats stay as they are.
func TestAlsoCalledFinds(t *testing.T) {
	a, logs := openPlain(t)
	found := func(typed string) string {
		t.Helper()
		l, _, err := a.FindNames("", typed)
		if err != nil {
			t.Fatal(err)
		}
		var keys []string
		for _, p := range l.Rows {
			keys = append(keys, p.Key)
		}
		slices.Sort(keys)
		return strings.Join(keys, " ")
	}
	said := func(typed string) int {
		t.Helper()
		pg, _, err := a.Index().Search(context.Background(), `from:"`+typed+`"`, index.Filters{Called: a.Called}, 0, 50)
		if err != nil {
			t.Fatal(err)
		}
		return len(pg.Lines)
	}
	expect := func(when, typed, rows string, lines int) {
		t.Helper()
		if r, n := found(typed), said(typed); r != rows || n != lines {
			t.Errorf("%s: %q finds rows %q and %d lines, want %q and %d", when, typed, r, n, rows, lines)
		}
	}
	line := func(key string) (plain string, offer bool) {
		t.Helper()
		l, err := a.Lists("")
		if err != nil {
			t.Fatal(err)
		}
		p, ok := findRow(l.Rows, key)
		if !ok {
			t.Fatalf("no row %q", key)
		}
		return p.Plain, p.NoPlain
	}
	rows := func() int { l, _ := a.Lists(""); return len(l.Rows) }
	chats := func() map[string]string { // the archive but for the decisions
		out := tree(t, a.cfg.DataDir)
		maps.DeleteFunc(out, func(k, _ string) bool { return !strings.Contains(k, "chunk") })
		return out
	}
	archived, original, before := chats(), tree(t, logs), rows()

	expect("at first", "lara", "", 0)
	expect("at first", "ivy", "ivy.fen", 1)
	for key, want := range map[string]struct {
		plain string
		offer bool
	}{"lrl.moss": {"", true}, "ivy.fen": {"ivy", false}, "nicola.vale": {"", false}, "cleo.marsh": {"", false}, "evermoreling": {strings.Repeat("m", 20), false}} {
		if plain, offer := line(key); plain != want.plain || offer != want.offer {
			t.Errorf("%s: the gray line %q, a name offered %v; want %q, %v", key, plain, offer, want.plain, want.offer)
		}
	}

	mustDecide(t, a, Decision{Action: "nickname", Key: "lrl.moss", To: "lara"})
	mustDecide(t, a, Decision{Action: "nickname", Key: "nicholas.reed", To: "Nicky"})
	mustDecide(t, a, Decision{Action: "nickname", Key: "nicola.vale", To: "nicky"})
	mustDecide(t, a, Decision{Action: "nickname", Key: "ivy.fen", To: "Iv"}) // too short for mentions, and allowed
	given := func(when string) {
		t.Helper()
		expect(when, "lara", "lrl.moss", 3)
		expect(when, "LARA", "lrl.moss", 3)
		expect(when, "nicky", "nicholas.reed nicola.vale", 3)
		if plain, offer := line("lrl.moss"); plain != "lara" || offer {
			t.Errorf("%s: the gray line is %q, a name still offered %v", when, plain, offer)
		}
		if n := rows(); n != before {
			t.Errorf("%s: %d rows, was %d: somebody was joined", when, n, before)
		}
	}
	given("with the names")
	if p, groups, err := a.Mentions("ivy.fen"); err != nil || len(p.Nicknames) != 1 || slices.ContainsFunc(groups, func(g index.MentionGroup) bool { return g.Word == "Iv" }) {
		t.Errorf("a name of two letters: %v, looked for in what was said: %+v (%v)", p.Nicknames, groups, err)
	}

	// The names are the user's own decisions: a new index has them too.
	if err := a.StartReset(reset.Index, ConfirmWord); err != nil {
		t.Fatal(err)
	}
	waitJob(t, a)
	wait(t, a)
	given("after the index was built again")

	mustDecide(t, a, Decision{Action: "unnickname", Key: "lrl.moss", To: "lara"})
	expect("after Remove", "lara", "", 0)
	if plain, offer := line("lrl.moss"); plain != "" || !offer {
		t.Errorf("after Remove: the gray line is %q, a name offered %v", plain, offer)
	}
	sameTree(t, "the archive", archived, chats())
	sameTree(t, "the chat logs", original, tree(t, logs))
}

// TestSuggestNames: the box offers only the friend's own names, and none
// that is there already or finds them anyway.
func TestSuggestNames(t *testing.T) {
	a, _ := openPlain(t)
	offers := func(key string) []string {
		t.Helper()
		p, _, err := a.Mentions(key)
		if err != nil {
			t.Fatal(err)
		}
		s, err := a.SuggestNames(p)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	mustDecide(t, a, Decision{Action: "nickname", Key: "nicola.vale", To: "Nicky"})
	for key, want := range map[string][]string{
		"lrl.moss":      {"lrl", "L·ΛRΛ"},
		"ivy.fen":       {"ivy", "ɪᴠʏ"},
		"nicholas.reed": {"nicholas"},
		"nicola.vale":   {"nicola"},
		"cleo.marsh":    {"cleo"},
	} {
		if got := offers(key); !slices.EqualFunc(got, want, strings.EqualFold) {
			t.Errorf("%s: offers %q, want %q", key, got, want)
		}
	}
	mustDecide(t, a, Decision{Action: "nickname", Key: "ivy.fen", To: "ivy"})
	if got := offers("ivy.fen"); slices.Contains(got, "ivy") {
		t.Errorf("offers a name that is there: %q", got)
	}
}

// TestNameMenuOnLongNames: names the reader before v1.2.10 could not read
// open their friend's menu like any other.
func TestNameMenuOnLongNames(t *testing.T) {
	a, _ := openPlain(t)
	for typed, key := range map[string]string{"evermoreling": "evermoreling", "cleo.marsh": "cleo.marsh"} {
		pg, _, err := a.Index().Search(context.Background(), "from:"+typed, index.Filters{HideSystem: true}, 0, 9)
		if err != nil || len(pg.Lines) != 1 || pg.Lines[0].Speaker == "" {
			t.Fatalf("%s: %+v (%v)", typed, pg.Lines, err)
		}
		if w, err := a.WhoIs(pg.Lines[0].Speaker, ""); err != nil || w.Row == nil || w.Row.Key != key {
			t.Errorf("%q is %+v (%v)", pg.Lines[0].Speaker, w.Row, err)
		}
	}
}
