package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"keepsake/internal/index"
	"keepsake/internal/sorting"
)

// splitRow finds the row holding a log name, in every avatar's view.
func splitRow(t *testing.T, a *App, raw string) (index.Person, index.LogName) {
	t.Helper()
	l, err := a.Lists("")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range l.Rows {
		for _, n := range p.Names {
			if n.Name == raw {
				return p, n
			}
		}
	}
	t.Fatalf("no row holds %q", raw)
	return index.Person{}, index.LogName{}
}

// TestSplitOffThroughTheApp: Split off from a Yes on a tail card and from
// the automatic user-name join; refusals for the main name, the last name
// and conferences; Undo and Redo from the Inbox Archive; a split pair is
// never suggested again; the chat logs are never touched.
func TestSplitOffThroughTheApp(t *testing.T) {
	a, logs := openSuggest(t)
	before := tree(t, logs)
	mustAnswer(t, a, Answer{Action: "yes", ID: tailCard})

	ada, copyName := splitRow(t, a, "Ada Quill-Attic Box")
	if copyName.Reason != index.ReasonCopy || !copyName.Learnt || !copyName.Split || len(ada.Names) != 2 {
		t.Fatalf("copy from a Yes: %+v", ada.Names)
	}
	// The main name stays.
	if _, err := a.Decide(Decision{Action: "split", Key: ada.Key, To: ada.Names[0].Key}, now); err == nil {
		t.Error("the main name was split off")
	}
	if _, err := a.Decide(Decision{Action: "split", Key: ada.Key, To: "no such name"}, now); err == nil {
		t.Error("an unknown name was split off")
	}
	mustDecide(t, a, Decision{Action: "split", Key: ada.Key, To: copyName.Key})
	e := lastEntry(t, a)
	if e.Kind != sorting.KindSplit || e.Key != copyName.Key || e.From != ada.Key || !e.Current {
		t.Errorf("Change History entry: %+v", e)
	}
	if p, ok := rowIn(t, a, sorting.Friends, "Ada Quill-Attic Box"); !ok || p.Lines != 1 || len(p.Names) != 1 {
		t.Errorf("split row: %+v", p)
	}
	// Its last name cannot go.
	solo, _ := rowIn(t, a, sorting.Friends, "Ada Quill-Attic Box")
	if _, err := a.Decide(Decision{Action: "split", Key: solo.Key, To: solo.Names[0].Key}, now); err == nil {
		t.Error("a row's last name was split off")
	}
	// Not suggested again, as a person or a tail.
	for id, c := range cardIDs(t, a) {
		for _, r := range c.Rows {
			if r.Key == copyName.Key {
				t.Errorf("split name suggested again in %s", id)
			}
		}
	}
	// New logs of the same name keep to the split.
	os.WriteFile(filepath.Join(logs, "wren_tester", "Ada Quill-Attic Box.txt"), []byte("[2026/03/01 10:00]  Ada Quill: copy\n[2026/12/01 10:00]  Ada Quill: newer\n"), 0o644)
	a.StartUpdate(true)
	wait(t, a)
	if p, ok := rowIn(t, a, sorting.Friends, "Ada Quill-Attic Box"); !ok || p.Lines != 2 {
		t.Errorf("new lines of a split name: %+v", p)
	}

	// Undo joins it again; Redo splits it again.
	mustDecide(t, a, Decision{Action: "undo", ID: e.ID})
	if p, _ := splitRow(t, a, "Ada Quill-Attic Box"); p.Key != ada.Key {
		t.Errorf("undo: in %q", p.Key)
	}
	mustDecide(t, a, Decision{Action: "redo", ID: e.ID})
	if p, _ := splitRow(t, a, "Ada Quill-Attic Box"); p.Key != copyName.Key {
		t.Errorf("redo: in %q", p.Key)
	}
	if _, err := a.Decide(Decision{Action: "edit", ID: e.ID, To: "x"}, now); err == nil {
		t.Error("a split was edited")
	}

	// The automatic user-name join.
	m, dotted := splitRow(t, a, "marlow.finch")
	if dotted.Reason != index.ReasonNames {
		t.Errorf("user-name join reason: %+v", dotted)
	}
	mustDecide(t, a, Decision{Action: "split", Key: m.Key, To: dotted.Key})
	if _, ok := rowIn(t, a, sorting.Friends, "marlow.finch"); !ok {
		t.Error("the dotted name is not its own row")
	}

	// The "Same chat?" Yes on a people card, then split one name off.
	mustAnswer(t, a, Answer{Action: "yes", ID: altaCard})
	alta, onyx := splitRow(t, a, "Alta.resident - computer mac onyx")
	if onyx.Reason != index.ReasonAnswered {
		t.Errorf("people card reason: %+v", alta.Names)
	}
	mustDecide(t, a, Decision{Action: "split", Key: alta.Key, To: onyx.Key})
	if _, ok := cardIDs(t, a)[altaCard]; ok {
		t.Error("the people card came back after a split")
	}
	sameTree(t, "chat logs after splits", before, func() map[string]string {
		got := tree(t, logs)
		got["wren_tester/Ada Quill-Attic Box.txt"] = before["wren_tester/Ada Quill-Attic Box.txt"]
		return got
	}())
}

// TestSplitRefusals: conferences have nothing to split off, and a damaged
// or newer sorting.json refuses a split and is left as it is.
func TestSplitRefusals(t *testing.T) {
	logs := copyLogs(t)
	a, err := Open(Config{LogRoots: []string{logs}, DataDir: t.TempDir(), StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.StartUpdate(true)
	wait(t, a)
	conf, ok := rowIn(t, a, sorting.Conferences, "Conference 4f1c9a2e")
	if !ok {
		t.Fatal("no conference row")
	}
	for _, n := range conf.Names {
		if n.Split {
			t.Errorf("conference offers Split off: %+v", n)
		}
	}
	if _, err := a.Decide(Decision{Action: "split", Key: conf.Key, To: conf.Names[0].Key}, now); err == nil {
		t.Error("a conference name was split off")
	}

	b, _ := openSuggest(t)
	mustAnswer(t, b, Answer{Action: "yes", ID: tailCard})
	mustAnswer(t, b, Answer{Action: "no", ID: ivoCard}) // now there is a .bak
	ada, n := splitRow(t, b, "Ada Quill-Attic Box")
	path := sorting.Path(b.Config().DataDir, b.Computer.ID)
	good, _ := os.ReadFile(path)
	var locked sorting.ErrLocked

	os.WriteFile(path, []byte("{ damaged"), 0o644)
	if _, err := b.Decide(Decision{Action: "split", Key: ada.Key, To: n.Key}, now); !errors.As(err, &locked) || locked.Why != errSplitRecovered {
		t.Errorf("damaged file: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "{ damaged" {
		t.Error("the damaged file was changed")
	}

	newer := `{"version": 99, "entries": []}`
	os.WriteFile(path, []byte(newer), 0o644)
	if _, err := b.Decide(Decision{Action: "split", Key: ada.Key, To: n.Key}, now); err == nil {
		t.Error("a split was written over a newer file")
	}
	if got, _ := os.ReadFile(path); string(got) != newer {
		t.Error("the newer file was changed")
	}
	os.WriteFile(path, good, 0o644)
	if _, err := b.Decide(Decision{Action: "split", Key: ada.Key, To: n.Key}, now); err != nil {
		t.Errorf("good file: %v", err)
	}
}

// TestFollowUpAlso: a Yes on a one-off people card asks about other chats
// with the same ending (a group copy here); Yes makes it a copy-tail rule
// exactly like a tail card, and No is remembered.
func TestFollowUpAlso(t *testing.T) {
	logs := t.TempDir()
	files := map[string]string{
		"Fia Lund.txt":                      "[2026/01/10 10:00]  Fia Lund: plain\n",
		"Fia Lund-Moon Pod.txt":             "[2026/02/10 10:00]  Fia Lund: a rare copy\n",
		"Lantern Club (group).txt":          "[2026/01/11 10:00]  Juno Brightwell: lantern\n",
		"Lantern Club (group)-Moon Pod.txt": "[2026/02/11 10:00]  Juno Brightwell: lantern copy\n",
		"Gus Hale.txt":                      "[2026/01/12 10:00]  Gus Hale: plain\n",
		"Gus Hale-Kite Den.txt":             "[2026/02/12 10:00]  Gus Hale: another rare copy\n",
		"Moth Guild (group)-Kite Den.txt":   "[2026/02/13 10:00]  Juno Brightwell: orphan group copy\n",
	}
	dir := filepath.Join(logs, "wren_tester")
	os.MkdirAll(dir, 0o755)
	for n, text := range files {
		os.WriteFile(filepath.Join(dir, n), []byte(text), 0o644)
	}
	a, err := Open(Config{LogRoots: []string{logs}, DataDir: t.TempDir(), StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.StartUpdate(true)
	wait(t, a)

	cards := cardIDs(t, a)
	// "-Moon Pod" is on two plain rows (a person and a group): a tail card,
	// Maybe. "-Kite Den" is on one: a people card with a follow-up.
	if c, ok := cards["tail:moonpod"]; !ok || c.Sure != sorting.Maybe || c.Chats != 2 {
		t.Errorf("2-chat tail card: %+v (cards %v)", c, keysOf(cards))
	}
	gus, ok := cards["people:gus hale|gus hale-kite den"]
	if !ok || len(gus.Also) != 1 || gus.Also[0].ID != "tail:kiteden" || gus.Also[0].Chats != 1 {
		t.Fatalf("people card follow-up: %+v (cards %v)", gus, keysOf(cards))
	}
	if _, err := a.Answer(Answer{Action: "yesall"}, now); err == nil {
		t.Error("Yes to all covered a Maybe")
	}
	mustAnswer(t, a, Answer{Action: "yes", ID: gus.ID})
	mustAnswer(t, a, Answer{Action: "alsoyes", ID: "tail:kiteden"})
	e := lastEntry(t, a)
	if e.Kind != sorting.KindComputer || e.To != "Kite Den" || e.Via != "suggestion" {
		t.Errorf("follow-up Yes: %+v", e)
	}
	if g, ok := rowIn(t, a, sorting.Groups, "Moth Guild"); !ok || g.Lines != 1 {
		t.Errorf("orphan group copy after the follow-up: %+v", g)
	}
	// The same Yes again (a double click) is already done: nothing is
	// added and nothing is refused (v0.11.4). A No after the Yes is
	// refused: the ending is no longer a question.
	if added, err := a.Answer(Answer{Action: "alsoyes", ID: "tail:kiteden"}, now); err != nil || len(added) != 0 || lastEntry(t, a).ID != e.ID {
		t.Errorf("a second Yes: %v %v", added, err)
	}
	if _, err := a.Answer(Answer{Action: "alsono", ID: "tail:kiteden"}, now); err == nil {
		t.Error("a No was saved after the Yes")
	}
	// A No to a follow-up is remembered; Undo asks again.
	mustAnswer(t, a, Answer{Action: "alsono", ID: "tail:moonpod"})
	no := lastEntry(t, a)
	if added, err := a.Answer(Answer{Action: "alsono", ID: "tail:moonpod"}, now); err != nil || len(added) != 0 || lastEntry(t, a).ID != no.ID {
		t.Errorf("a second No: %v %v", added, err)
	}
	if _, ok := cardIDs(t, a)["tail:moonpod"]; ok {
		t.Error("a No to the ending is not remembered")
	}
	mustDecide(t, a, Decision{Action: "undo", ID: lastEntry(t, a).ID})
	if _, ok := cardIDs(t, a)["tail:moonpod"]; !ok {
		t.Error("undo of the No does not ask again")
	}
}
