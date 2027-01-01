package app

import (
	"errors"
	"os"
	"reflect"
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
	for _, bad := range []string{"Co", "Coby", " Coby ", "COBALT QUILL", "  "} {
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
