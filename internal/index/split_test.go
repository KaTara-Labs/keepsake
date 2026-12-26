package index

import (
	"testing"

	"keepsake/internal/sorting"
)

// splitLogs add, to sortingLogs, a user name and legacy name pair, a copy
// with a tail the user said Yes to ("Studio Nine"), and a pair the user
// merged after a "Same chat?" Yes. All names are made up.
var splitLogs = map[string]string{
	"wren_tester/marlow.finch.txt":             "[2026/04/01 10:00]  Marlow Finch: dotted\n",
	"wren_tester/Marlow Finch.txt":             "[2026/04/02 10:00]  Marlow Finch: spaced\n[2026/04/03 10:00]  Marlow Finch: again\n",
	"wren_tester/Bram Oakes.txt":               "[2026/03/01 10:00]  Bram Oakes: plain\n",
	"wren_tester/Bram Oakes-Studio Nine.txt":   "[2026/02/01 10:00]  Bram Oakes: copy\n[2026/02/09 10:00]  Bram Oakes: copy two\n",
	"wren_tester/Cleo Marsh.txt":               "[2026/06/01 10:00]  Cleo Marsh: plain\n",
	"wren_tester/Cleo Marsh - Attic Box.txt":   "[2026/06/02 10:00]  Cleo Marsh: one-off\n",
	"other_avatar/Ada Quill-Wren’s Laptop.txt": "[2026/12/01 10:00]  Ada Quill: a new log of a split name\n",
}

func withSplitLogs() map[string]string {
	all := map[string]string{}
	for _, set := range []map[string]string{sortingLogs, splitLogs} {
		for k, v := range set {
			all[k] = v
		}
	}
	return all
}

func allRows(t *testing.T, ix *Index, r Rules) []Person {
	t.Helper()
	rows, err := ix.Rows("", r)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func rowWithKey(rows []Person, k string) (Person, bool) {
	for _, p := range rows {
		if p.Key == k {
			return p, true
		}
	}
	return Person{}, false
}

func nameIn(p Person, raw string) (LogName, bool) {
	for _, n := range p.Names {
		if n.Name == raw {
			return n, true
		}
	}
	return LogName{}, false
}

// splitBase are the decisions before any split: the Yes to the
// "Studio Nine" tail, a manual merge and a Yes on a people card.
func splitBase() []sorting.Entry {
	return []sorting.Entry{
		{ID: 1, Kind: sorting.KindComputer, Key: "studionine", To: "Studio Nine", Via: "suggestion"},
		{ID: 2, Kind: sorting.KindMerge, Key: "near miss-unknownbox", To: "near miss", ToName: "Near Miss"},
		{ID: 3, Kind: sorting.KindMerge, Key: "cleo marsh - attic box", To: "cleo marsh", ToName: "Cleo Marsh", Via: "suggestion"},
	}
}

func splitRules(entries []sorting.Entry) Rules {
	st := sorting.Derive(entries)
	return Rules{Engine: sorting.NewEngine(sorting.ComputerRules(st.Computers), testComputerNames), State: st}
}

// TestNamesInThisRow: every combined row lists its log names, with lines,
// dates and the reason each is there; single-name rows and conferences
// offer no Split off; the main name is never offered.
func TestNamesInThisRow(t *testing.T) {
	ix := buildPeople(t, withSplitLogs())
	rows := allRows(t, ix, splitRules(splitBase()))

	ada, _ := rowWithKey(rows, "ada quill")
	if len(ada.Names) != 3 || ada.Names[0].Name != "Ada Quill" || ada.Names[0].Reason != ReasonMain || ada.Names[0].Split {
		t.Fatalf("Ada's names: %+v", ada.Names)
	}
	lap, _ := nameIn(ada, "Ada Quill-Wren’s Laptop")
	if lap.Reason != ReasonCopy || lap.Learnt || !lap.Split || lap.Lines != 3 || lap.First != "2026-10-01" || lap.Last != "2026-12-01" {
		t.Errorf("built-in copy tail (two avatars): %+v", lap)
	}
	if c, _ := nameIn(ada, "Ada Quill-2025-07 (conflicted)"); c.Reason != ReasonCopy || c.Lines != 1 || c.First != "2025-07-04" || c.Last != "2025-07-04" {
		t.Errorf("conflicted copy: %+v", c)
	}
	sum := 0
	for _, n := range ada.Names {
		sum += n.Lines
	}
	if sum != ada.Lines {
		t.Errorf("name lines %d, row lines %d", sum, ada.Lines)
	}

	bram, _ := rowWithKey(rows, "bram oakes")
	if n, _ := nameIn(bram, "Bram Oakes-Studio Nine"); n.Reason != ReasonCopy || !n.Learnt || !n.Split {
		t.Errorf("copy tail from a Yes: %+v", bram.Names)
	}
	marlow, _ := rowWithKey(rows, "marlow finch")
	if n, _ := nameIn(marlow, "marlow.finch"); n.Reason != ReasonNames || !n.Split || len(marlow.Names) != 2 {
		t.Errorf("user name join: %+v", marlow.Names)
	}
	nm, _ := rowWithKey(rows, "near miss")
	if n, _ := nameIn(nm, "Near Miss-Unknownbox"); n.Reason != ReasonMerged || !n.Split {
		t.Errorf("manual merge: %+v", nm.Names)
	}
	cleo, _ := rowWithKey(rows, "cleo marsh")
	if n, _ := nameIn(cleo, "Cleo Marsh - Attic Box"); n.Reason != ReasonAnswered || !n.Split {
		t.Errorf("Yes on a people card: %+v", cleo.Names)
	}
	lantern, _ := rowWithKey(rows, "lantern club")
	if len(lantern.Names) != 2 || lantern.Place != sorting.Groups {
		t.Errorf("group copies: %+v", lantern)
	}
	for _, p := range rows {
		if len(p.Names) < 2 {
			for _, n := range p.Names {
				if n.Split {
					t.Errorf("single-name row %q offers Split off", p.Name)
				}
			}
		}
		if p.Place == sorting.Conferences {
			for _, n := range p.Names {
				if n.Split || len(p.Names) != 1 {
					t.Errorf("conference %q: %+v", p.Name, p.Names)
				}
			}
		}
	}
}

// TestSplitOff: Split off makes a name its own row whatever joined it,
// keeps its log name as the row's name and its type's tab, sticks for new
// logs of that name (another avatar's here) and is undone by Undo.
func TestSplitOff(t *testing.T) {
	ix := buildPeople(t, withSplitLogs())
	before := allRows(t, ix, splitRules(splitBase()))
	ada, _ := rowWithKey(before, "ada quill")
	lap, _ := nameIn(ada, "Ada Quill-Wren’s Laptop")
	lantern, _ := rowWithKey(before, "lantern club")
	var lanternCopy LogName
	for _, n := range lantern.Names {
		if n.Reason != ReasonMain {
			lanternCopy = n
		}
	}
	split := func(id int, name LogName, row Person) sorting.Entry {
		return sorting.Entry{ID: id, Kind: sorting.KindSplit, Key: name.Key, Name: name.Name, From: row.Key, Keys: []string{name.Key, row.Key}}
	}
	entries := append(splitBase(),
		split(10, lap, ada),
		split(11, lanternCopy, lantern),
		split(12, LogName{Name: "marlow.finch", Key: "marlow.finch"}, Person{Key: "marlow finch"}),
		split(13, LogName{Name: "Bram Oakes-Studio Nine", Key: "bram oakes-studio nine"}, Person{Key: "bram oakes"}),
		split(14, LogName{Name: "Near Miss-Unknownbox", Key: "near miss-unknownbox"}, Person{Key: "near miss"}),
		split(15, LogName{Name: "Cleo Marsh - Attic Box", Key: "cleo marsh - attic box"}, Person{Key: "cleo marsh"}),
	)
	rows := allRows(t, ix, splitRules(entries))
	if len(rows) != len(before)+6 {
		t.Errorf("%d rows, want %d", len(rows), len(before)+6)
	}
	want := map[string]struct {
		name, place string
		lines       int
	}{
		lap.Key:                  {"Ada Quill-Wren’s Laptop", sorting.Friends, 3},
		lanternCopy.Key:          {lanternCopy.Name, sorting.Groups, 2},
		"marlow.finch":           {"marlow.finch", sorting.Friends, 1},
		"bram oakes-studio nine": {"Bram Oakes-Studio Nine", sorting.Friends, 2},
		"near miss-unknownbox":   {"Near Miss-Unknownbox", sorting.Friends, 1},
		"cleo marsh - attic box": {"Cleo Marsh - Attic Box", sorting.Friends, 1},
	}
	for k, w := range want {
		p, ok := rowWithKey(rows, k)
		if !ok || p.Name != w.name || p.Place != w.place || p.Lines != w.lines || len(p.Names) != 1 {
			t.Errorf("split %q: %+v", k, p)
		}
	}
	if a, _ := rowWithKey(rows, "ada quill"); a.Lines != ada.Lines-3 || len(a.Names) != 2 {
		t.Errorf("Ada after the split: %+v", a)
	}

	// A move the user made on the row stays with the row.
	moved := append(entries, sorting.Entry{ID: 20, Kind: sorting.KindMove, Key: "ada quill", To: sorting.Groups})
	rows = allRows(t, ix, splitRules(moved))
	if a, _ := rowWithKey(rows, "ada quill"); a.Place != sorting.Groups {
		t.Errorf("move on the row: %+v", a.Place)
	}
	if p, _ := rowWithKey(rows, lap.Key); p.Place != sorting.Friends {
		t.Errorf("the split name took the row's move: %s", p.Place)
	}

	// Undo of every split brings the rows back as they were.
	undone := entries
	for id := 10; id <= 15; id++ {
		undone = append(undone, sorting.Entry{ID: id + 20, Kind: sorting.KindUndo, Ref: id})
	}
	after := allRows(t, ix, splitRules(undone))
	if names(after) != names(before) {
		t.Errorf("after undo:\n got %s\nwant %s", names(after), names(before))
	}
	if a, _ := rowWithKey(after, "ada quill"); a.Lines != ada.Lines {
		t.Errorf("Ada after undo: %d lines, want %d", a.Lines, ada.Lines)
	}
}

// TestSplitSurvivesRebuild: the split is a decision, not part of the
// index, so a fresh index built from the same logs shows it the same.
func TestSplitSurvivesRebuild(t *testing.T) {
	entries := append(splitBase(), sorting.Entry{ID: 10, Kind: sorting.KindSplit, Key: "marlow.finch", Name: "marlow.finch", From: "marlow finch", Keys: []string{"marlow.finch", "marlow finch"}})
	for i := 0; i < 2; i++ {
		ix := buildPeople(t, withSplitLogs())
		rows := allRows(t, ix, splitRules(entries))
		if p, ok := rowWithKey(rows, "marlow.finch"); !ok || p.Lines != 1 {
			t.Errorf("build %d: %+v", i, p)
		}
	}
}
