package app

import (
	"reflect"
	"strings"
	"testing"

	"keepsake/internal/index"
	"keepsake/internal/profiles"
	"keepsake/internal/sorting"
)

func previewUndo(t *testing.T, a *App, id int) UndoPreview {
	t.Helper()
	pv, err := a.UndoSorting(id)
	if err != nil {
		t.Fatal(err)
	}
	return pv
}

// TestUndoFirstMergeKeepsTheRest (v0.99.7): several names are merged into
// one row, then that row gets a nickname, notes, another tab and another
// merge, and a conference gets a name. Undoing the first merge takes out
// only that name: nothing else is lost, and what the box said beforehand
// is what happens.
func TestUndoFirstMergeKeepsTheRest(t *testing.T) {
	const conf = "Bram Oakes Conference hash02ada434-79f3-4c11-9e2a-0000000000aa"
	a, logs := openChats(t, "Ada Quill", "Adaline", "Addy Old", "Later Name", "Someone Else", conf)
	before := tree(t, logs)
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
	merge := func(from, into string) int {
		t.Helper()
		added, err := a.Decide(Decision{Action: "merge", Key: row(from).Key, To: row(into).Key}, now)
		if err != nil {
			t.Fatal(err)
		}
		return added[0].ID
	}
	// The name that will come out has a nickname of its own from before.
	mustDecide(t, a, Decision{Action: "nickname", Key: row("Adaline").Key, To: "Linnie"})

	first := merge("Adaline", "Ada Quill")
	merge("Addy Old", "Ada Quill")
	mustDecide(t, a, Decision{Action: "nickname", Key: row("Ada Quill").Key, To: "Quillfeather"})
	if _, err := a.SaveNotes(row("Ada Quill").Key, profiles.Notes{Met: "at the harbour"}, now); err != nil {
		t.Fatal(err)
	}
	mustDecide(t, a, Decision{Action: "nofirst", Key: row("Ada Quill").Key, To: "on"})
	mustDecide(t, a, Decision{Action: "rename", Key: row(conf).Key, To: "Market day"})
	merge("Later Name", "Ada Quill")
	mustDecide(t, a, Decision{Action: "move", Key: row("Ada Quill").Key, To: sorting.Groups})

	was := row("Ada Quill")
	if was.Lines != 4 || was.Place != sorting.Groups || len(was.Merged) != 3 {
		t.Fatalf("before: %+v", was)
	}
	entries := lastEntry(t, a).ID
	pv := previewUndo(t, a, first)
	if lastEntry(t, a).ID != entries || row("Ada Quill").Lines != 4 {
		t.Error("the preview changed something")
	}
	wantChanges := []string{"“Adaline” becomes a row of its own again, in Friends, with its 1 line and the nickname “Linnie”."}
	wantStays := []string{
		"“Ada Quill” stays in Groups, with its 3 lines.",
		"“Ada Quill” keeps the nickname “Quillfeather”, also if you gave it while they were together.",
		"“Ada Quill” still holds “Addy Old” and “Later Name”.",
		"“Ada Quill” keeps its notes.",
	}
	if !reflect.DeepEqual(pv.Changes, wantChanges) || !reflect.DeepEqual(pv.Stays, wantStays) || pv.Nothing {
		t.Errorf("preview:\n%s\n--\n%s", strings.Join(pv.Changes, "\n"), strings.Join(pv.Stays, "\n"))
	}

	mustDecide(t, a, Decision{Action: "undo", ID: first})
	out, ada := row("Adaline"), row("Ada Quill")
	if out.Place != sorting.Friends || out.Lines != 1 || !reflect.DeepEqual(out.Nicknames, []string{"Linnie"}) || out.NoFirst {
		t.Errorf("taken out: %+v", out)
	}
	if ada.Place != sorting.Groups || !ada.Chosen || ada.Lines != 3 || !reflect.DeepEqual(ada.Merged, []index.Joined{{Key: "addy old", Name: "Addy Old"}, {Key: "later name", Name: "Later Name"}}) {
		t.Errorf("the combined row: %+v", ada)
	}
	if p := row("Market day"); !p.Renamed || p.Place != sorting.Conferences {
		t.Errorf("the conference's name: %+v", p)
	}
	if p := row("Someone Else"); p.Lines != 1 || p.Place != sorting.Friends {
		t.Errorf("a row that had nothing to do with it: %+v", p)
	}
	// Back in Friends, the row shows its nickname, notes and switch.
	mustDecide(t, a, Decision{Action: "move", Key: ada.Key, To: sorting.Automatic})
	ada = row("Ada Quill")
	if !reflect.DeepEqual(ada.Nicknames, []string{"Quillfeather"}) || !ada.NoFirst {
		t.Errorf("nickname and switch: %+v", ada)
	}
	if m, err := a.mine(ada); err != nil || m.Notes.Met != "at the harbour" {
		t.Errorf("notes: %+v %v", m, err)
	}
	// Redo puts it back as it was.
	mustDecide(t, a, Decision{Action: "redo", ID: first})
	if p := row("Ada Quill"); p.Lines != 4 || len(p.Merged) != 3 {
		t.Errorf("redo: %+v", p)
	}
	if !reflect.DeepEqual(tree(t, logs), before) {
		t.Error("a chat log changed")
	}
}

// TestUndoPreviewWords: the box says what goes back for each kind of
// change, and says so when a later choice counts instead.
func TestUndoPreviewWords(t *testing.T) {
	a, _ := openChats(t, "Ada Quill", "Bram Oakes", "Cleo Marsh", "Cleo Marsh-Attic Box", "Dax Penn", "Dax Penn-Attic Box")
	do := func(d Decision) int {
		t.Helper()
		added, err := a.Decide(d, now)
		if err != nil {
			t.Fatal(err)
		}
		return added[len(added)-1].ID
	}
	want := func(id int, lines ...string) {
		t.Helper()
		if pv := previewUndo(t, a, id); !reflect.DeepEqual(pv.Changes, lines) {
			t.Errorf("got  %q\nwant %q", pv.Changes, lines)
		}
	}
	moved := do(Decision{Action: "move", Key: "ada quill", To: sorting.System})
	want(moved, "“Ada Quill” goes back to Friends.")
	hid := do(Decision{Action: "move", Key: "ada quill", To: sorting.Hidden})
	want(hid, "“Ada Quill” goes back to System.")
	want(moved, "Nothing you see changes now, because a later choice of yours counts instead. That later choice stays.")
	if !previewUndo(t, a, moved).Nothing {
		t.Error("nothing changes, but the box does not say so")
	}
	nick := do(Decision{Action: "nickname", Key: "bram oakes", To: "Brambles"})
	want(nick, "“Bram Oakes” no longer has the nickname “Brambles”.")
	gone := do(Decision{Action: "unnickname", Key: "bram oakes", To: "Brambles"})
	want(gone, "“Bram Oakes” has the nickname “Brambles” again.")
	copies := do(Decision{Action: "computer", To: "Attic Box"})
	want(copies, "New copies from the computer “Attic Box” are no longer joined by themselves.",
		"“Cleo Marsh-Attic Box” becomes a row of its own again, in Friends, with its 1 line.",
		"“Dax Penn-Attic Box” becomes a row of its own again, in Friends, with its 1 line.")
	cleo, _ := rowIn(t, a, sorting.Friends, "Cleo Marsh")
	split := do(Decision{Action: "split", Key: cleo.Key, To: "cleo marsh-attic box"})
	want(split, "“Cleo Marsh-Attic Box” goes into “Cleo Marsh”.")
	unmerged := do(Decision{Action: "merge", Key: "bram oakes", To: "dax penn"})
	want(unmerged, "“Bram Oakes” becomes a row of its own again, in Friends, with its 1 line.")
	rule := do(Decision{Action: "rule", Rule: &sorting.RuleSpec{Match: sorting.OpContains, Text: "Cleo", Do: sorting.DoMove, Place: sorting.Groups}})
	want(rule, "The rule “If the name contains “Cleo”, move it to Groups” goes away.",
		"“Cleo Marsh” goes back to Friends.", "“Cleo Marsh-Attic Box” goes back to Friends.")
	if _, err := a.UndoSorting(9999); err == nil {
		t.Error("an unknown change had a preview")
	}
}
