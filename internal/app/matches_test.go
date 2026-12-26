package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"keepsake/internal/sorting"
)

// writeChats writes made-up logs, one line each, for the avatar
// wren_tester, and gives them an old time so they are read at once.
func writeChats(t *testing.T, logs string, names ...string) {
	t.Helper()
	for i, n := range names {
		p := filepath.Join(logs, "wren_tester", n+".txt")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		who, _, _ := strings.Cut(n, "-")
		line := fmt.Sprintf("[2026/11/1%d 20:00]  %s: from %s\n", i%10, who, n)
		if err := os.WriteFile(p, []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, now.AddDate(0, 0, -1), now.AddDate(0, 0, -1)); err != nil {
			t.Fatal(err)
		}
	}
}

func openChats(t *testing.T, names ...string) (*App, string) {
	t.Helper()
	logs := t.TempDir()
	writeChats(t, logs, names...)
	a, err := Open(Config{LogRoots: []string{logs}, DataDir: t.TempDir(), StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.StartUpdate(true)
	wait(t, a)
	return a, logs
}

// matches lists the "Same chat?" box: "main < match" -> the match.
func matches(t *testing.T, a *App) (map[string]sorting.Match, int) {
	t.Helper()
	s, err := a.Suggestions()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]sorting.Match{}
	for _, g := range s.Groups {
		for _, m := range g.Rows {
			out[g.Main.Name+" < "+m.Name] = m
		}
	}
	return out, s.Fresh
}

// press is "Group the ticked ones" with these matches ticked.
func press(t *testing.T, a *App, tick ...string) []sorting.Entry {
	t.Helper()
	ms, _ := matches(t, a)
	ans := Answer{Action: "group"}
	for k, m := range ms {
		on := false
		for _, w := range tick {
			on = on || w == k
		}
		if on {
			ans.Yes = append(ans.Yes, m.ID)
		} else {
			ans.No = append(ans.No, m.ID)
		}
	}
	if len(ans.Yes) != len(tick) {
		t.Fatalf("not all offered: %v of %v", tick, ms)
	}
	added, err := a.Answer(ans, now)
	if err != nil {
		t.Fatal(err)
	}
	return added
}

// TestCopiesOfJoinedNames (v0.99.7): a copy made by file syncing is found
// for a name that is itself in another row: written with a dot or an
// underscore, or merged by the user. Those copies used to stay friends of
// their own without a question.
func TestCopiesOfJoinedNames(t *testing.T) {
	a, _ := openChats(t, "Marlow Finch", "marlow.finch", "marlow.finch-Attic Box",
		"Hazel Lund", "hazel_lund-Attic Box", "Old Name", "New Name", "Old Name-Attic Box")
	old, _ := rowIn(t, a, sorting.Friends, "Old Name")
	into, _ := rowIn(t, a, sorting.Friends, "New Name")
	mustDecide(t, a, Decision{Action: "merge", Key: old.Key, To: into.Key})
	ms, fresh := matches(t, a)
	for _, want := range []string{"Marlow Finch < marlow.finch-Attic Box", "Hazel Lund < hazel_lund-Attic Box", "New Name < Old Name-Attic Box"} {
		if _, ok := ms[want]; !ok {
			t.Errorf("not offered: %s (%v)", want, ms)
		}
	}
	if len(ms) != 3 || fresh != 3 {
		t.Errorf("%d matches, %d fresh", len(ms), fresh)
	}
	// All of them ticked: the ending becomes a rule and every copy joins.
	added := press(t, a, "Marlow Finch < marlow.finch-Attic Box", "Hazel Lund < hazel_lund-Attic Box", "New Name < Old Name-Attic Box")
	if len(added) != 1 || added[0].Kind != sorting.KindComputer {
		t.Errorf("entries: %+v", added)
	}
	l, _ := a.Lists("")
	if l.Counts[sorting.Friends] != 3 {
		t.Errorf("friends: %d", l.Counts[sorting.Friends])
	}
}

// TestGroupTheTicked: clear computer copies start ticked and doubtful ones
// do not; what is left unticked is never asked again, also when the same
// ending turns up on a new chat; "Ask me later" decides nothing; Undo
// takes each answer back.
func TestGroupTheTicked(t *testing.T) {
	a, logs := openChats(t, "Ada Quill", "Ada Quill-Wrens-Laptop", "Bram Oakes", "Bram Oakes-Wrens-Laptop",
		"Alta", "Alta-Attic", "Alta.resident")
	before := tree(t, logs)
	ms, fresh := matches(t, a)
	for k, clear := range map[string]bool{"Ada Quill < Ada Quill-Wrens-Laptop": true, "Bram Oakes < Bram Oakes-Wrens-Laptop": true,
		"Alta < Alta-Attic": false, "Alta < Alta.resident": false} {
		if m, ok := ms[k]; !ok || m.Clear != clear {
			t.Errorf("%s: offered %v, ticked %v", k, ok, m.Clear)
		}
	}
	if len(ms) != 4 || fresh != 4 {
		t.Fatalf("%d matches, %d fresh: %v", len(ms), fresh, ms)
	}

	// Ask me later: still there for the bell, but not new; nothing decided.
	mustAnswer(t, a, Answer{Action: "later"})
	if ms, fresh = matches(t, a); len(ms) != 4 || fresh != 0 {
		t.Errorf("after Ask me later: %d matches, %d fresh", len(ms), fresh)
	}
	if h, _ := a.SortingHistory(); len(h.Entries) != 0 {
		t.Errorf("Ask me later is in Change History: %+v", h.Entries)
	}
	for _, id := range a.Config().Settings.SameAsked {
		if len(id) != 12 {
			t.Errorf("not a short code: %q", id)
		}
	}

	// An answer that leaves out a match is refused: the user did not see it.
	if _, err := a.Answer(Answer{Action: "group", Yes: []string{ms["Alta < Alta-Attic"].ID}}, now); err == nil {
		t.Error("an answer for one of four matches was accepted")
	}

	added := press(t, a, "Ada Quill < Ada Quill-Wrens-Laptop", "Alta < Alta-Attic")
	if ms, _ := matches(t, a); len(ms) != 0 {
		t.Errorf("asked again: %v", ms)
	}
	ada, _ := rowIn(t, a, sorting.Friends, "Ada Quill")
	alta, _ := rowIn(t, a, sorting.Friends, "Alta")
	if ada.Lines != 2 || alta.Lines != 2 {
		t.Errorf("ticked ones were not grouped: %+v %+v", ada, alta)
	}
	for _, apart := range []string{"Bram Oakes-Wrens-Laptop", "Alta.resident"} {
		if _, ok := rowIn(t, a, sorting.Friends, apart); !ok {
			t.Errorf("%s was left unticked but is gone", apart)
		}
	}

	// A new copy with the same ending: only that one is asked about, and
	// ticking it does not bring back the one said to be somebody else.
	writeChats(t, logs, "Cleo Marsh", "Cleo Marsh-Wrens-Laptop", "Dax Penn", "Dax Penn-Wrens-Laptop")
	a.StartUpdate(true)
	wait(t, a)
	if ms, fresh = matches(t, a); len(ms) != 2 || fresh != 2 {
		t.Fatalf("new copies: %d matches, %d fresh: %v", len(ms), fresh, ms)
	}
	press(t, a, "Cleo Marsh < Cleo Marsh-Wrens-Laptop", "Dax Penn < Dax Penn-Wrens-Laptop")
	if _, ok := rowIn(t, a, sorting.Friends, "Bram Oakes-Wrens-Laptop"); !ok {
		t.Error("a match the user left unticked was joined by a later answer")
	}
	if dax, _ := rowIn(t, a, sorting.Friends, "Dax Penn"); dax.Lines != 2 {
		t.Errorf("Dax: %+v", dax)
	}

	// Undo of the first answer's entries: apart again, and in the box, but
	// the box does not open by itself for them.
	for _, e := range added {
		mustDecide(t, a, Decision{Action: "undo", ID: e.ID})
	}
	if ms, fresh = matches(t, a); fresh != 0 || len(ms) != 4 {
		t.Errorf("after Undo: %d matches, %d fresh: %v", len(ms), fresh, ms)
	}
	for k, v := range before {
		if tree(t, logs)[k] != v {
			t.Errorf("a chat log changed: %s", k)
		}
	}
}
