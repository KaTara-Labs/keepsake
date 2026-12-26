package app

import (
	"os"
	"path/filepath"
	"testing"

	"keepsake/internal/index"
	"keepsake/internal/sorting"
)

// TestNearbyRowDecisions (v0.99.15): an avatar's nearby chat is hidden,
// brought back and merged like any row, no decision names the Nearby tab,
// and one from when nearby chat was one row can still be edited.
func TestNearbyRowDecisions(t *testing.T) {
	logs := t.TempDir()
	for _, av := range []string{"wren_holloway", "ivy_quillon"} {
		os.MkdirAll(filepath.Join(logs, av), 0o755)
		os.WriteFile(filepath.Join(logs, av, "chat.txt"), []byte("[2026/11/13 09:00]  Rowan Ellery: hello all\n"), 0o644)
		os.WriteFile(filepath.Join(logs, av, "Cobalt Quill.txt"), []byte("[2026/11/13 09:00]  Cobalt Quill: hello\n"), 0o644)
	}
	a, err := Open(Config{LogRoots: []string{logs}, DataDir: t.TempDir(), StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.StartUpdate(true)
	wait(t, a)

	row := func(name string) index.Person {
		t.Helper()
		l, err := a.Lists("")
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range l.Rows {
			if p.Name == name {
				return p
			}
		}
		t.Fatalf("no row %q", name)
		return index.Person{}
	}
	const wren, ivy = "Wren Holloway's nearby chat", "Ivy Quillon's nearby chat"
	places := func(what, w, i string) {
		t.Helper()
		if gw, gi := row(wren).Place, row(ivy).Place; gw != w || gi != i {
			t.Errorf("%s: %s and %s, want %s and %s", what, gw, gi, w, i)
		}
	}
	places("at first", sorting.Nearby, sorting.Nearby)
	if _, err := a.Decide(Decision{Action: "move", Key: row("Cobalt Quill").Key, To: sorting.Nearby}, now); err == nil {
		t.Error("a friend was moved to Nearby")
	}
	mustDecide(t, a, Decision{Action: "move", Key: row(wren).Key, To: sorting.Hidden})
	places("one hidden", sorting.Hidden, sorting.Nearby)
	mustDecide(t, a, Decision{Action: "move", Key: row(wren).Key, To: sorting.Automatic})
	places("back to automatic", sorting.Nearby, sorting.Nearby)

	mustDecide(t, a, Decision{Action: "merge", Key: row(ivy).Key, To: row("Cobalt Quill").Key})
	if p := row("Cobalt Quill"); p.Lines != 3 || p.Place != sorting.Friends {
		t.Errorf("merged: %d lines in %s", p.Lines, p.Place)
	}
	mustDecide(t, a, Decision{Action: "unmerge", Key: row("Cobalt Quill").Key})
	places("unmerged", sorting.Nearby, sorting.Nearby)

	// A choice from before, about the one row it was then.
	store := a.sortingStore()
	added, err := store.Add(now, nil, sorting.Entry{Kind: sorting.KindMove, Key: index.NearbyKey, Name: "Nearby chat", To: sorting.Groups})
	if err != nil {
		t.Fatal(err)
	}
	places("an older choice", sorting.Nearby, sorting.Groups) // wren's own choice, automatic, wins
	mustDecide(t, a, Decision{Action: "edit", ID: added[0].ID, To: sorting.Conferences})
	places("the older choice edited", sorting.Nearby, sorting.Conferences)
	if why, err := a.WhyHere(row(wren).Key, ""); err != nil || why.Tab != "Built-in: nearby chat has its own tab, one row for each of your avatars." {
		t.Errorf("why: %+v, %v", why, err)
	}
}
