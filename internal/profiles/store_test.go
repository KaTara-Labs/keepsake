package profiles

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

func openTest(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	return Open(dir, "test-computer-1"), dir
}

func mustAdd(t *testing.T, s *Store, check func(State, []Entry) error, e ...Entry) []Entry {
	t.Helper()
	out, err := s.Add(now, check, e...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func state(t *testing.T, s *Store) State {
	t.Helper()
	entries, _, err := s.Entries()
	if err != nil {
		t.Fatal(err)
	}
	return Derive(entries)
}

// Save, change, remove, undo and redo: every one is a new entry, the old
// ones never change, and the state is worked out from them.
func TestSaveChangeUndoRedo(t *testing.T) {
	s, _ := openTest(t)
	first := mustAdd(t, s, nil, Entry{Kind: KindNotes, Key: "tamsin reed", Name: "Tamsin Reed", Notes: &Notes{Rezday: "Mar 5", Tags: []string{"Attic Box crew"}}})[0]
	second := mustAdd(t, s, nil, Entry{Kind: KindNotes, Key: "tamsin reed", Name: "Tamsin Reed", Notes: &Notes{Rezday: "Mar 6"}, From: KindNotes})[0]
	pic := mustAdd(t, s, nil, Entry{Kind: KindPicture, Key: "tamsin reed", Picture: strings.Repeat("a", 64) + ".png"})[0]
	if first.ID != 1 || second.ID != 2 || pic.ID != 3 || first.By != "you" {
		t.Fatalf("ids: %+v %+v %+v", first, second, pic)
	}
	st := state(t, s)
	if st.Notes["tamsin reed"].Rezday != "Mar 6" || st.Picture["tamsin reed"] == "" || !st.IsCurrent(second) || st.IsCurrent(first) {
		t.Fatalf("state: %+v", st)
	}
	// Undo the change: the first notes come back. Redo: the change again.
	mustAdd(t, s, func(st State, _ []Entry) error { return st.CheckUndo(second.ID) }, Entry{Kind: KindUndo, Ref: second.ID})
	if got := state(t, s).Notes["tamsin reed"]; got.Rezday != "Mar 5" || len(got.Tags) != 1 {
		t.Errorf("after undo: %+v", got)
	}
	if _, err := s.Add(now, func(st State, _ []Entry) error { return st.CheckUndo(second.ID) }, Entry{Kind: KindUndo, Ref: second.ID}); !errors.Is(err, ErrUndone) {
		t.Errorf("undo twice: %v", err)
	}
	mustAdd(t, s, func(st State, _ []Entry) error { return st.CheckRedo(second.ID) }, Entry{Kind: KindRedo, Ref: second.ID})
	if got := state(t, s).Notes["tamsin reed"]; got.Rezday != "Mar 6" {
		t.Errorf("after redo: %+v", got)
	}
	// Remove the picture, then undo the removal.
	rm := mustAdd(t, s, nil, Entry{Kind: KindPicture, Key: "tamsin reed", From: pic.Picture})[0]
	if _, ok := state(t, s).Picture["tamsin reed"]; ok {
		t.Error("picture still shown after removal")
	}
	mustAdd(t, s, nil, Entry{Kind: KindUndo, Ref: rm.ID})
	if state(t, s).Picture["tamsin reed"] != pic.Picture {
		t.Error("undoing the removal did not bring the picture back")
	}
	// Clearing every field is a save too, and shows nothing.
	mustAdd(t, s, nil, Entry{Kind: KindNotes, Key: "tamsin reed", Notes: &Notes{}, From: KindNotes})
	if _, ok := state(t, s).Notes["tamsin reed"]; ok {
		t.Error("cleared notes still shown")
	}
	// The history kept every entry as it was written.
	entries, _, _ := s.Entries()
	if len(entries) != 8 || entries[0].Notes.Rezday != "Mar 5" || entries[1].Notes.Rezday != "Mar 6" {
		t.Errorf("history changed: %+v", entries)
	}
	if got := Pictures(entries); len(got) != 1 || got[0] != pic.Picture {
		t.Errorf("pictures named: %v", got)
	}
	if saves, _ := Count(filepath.Dir(filepath.Dir(s.Dir())), "test-computer-1"); saves != 5 {
		t.Errorf("count %d", saves)
	}
}

// A damaged profiles.json refuses every new save and loses nothing: the
// file stays byte for byte, the last good copy is shown.
func TestDamagedRefusesSaves(t *testing.T) {
	s, _ := openTest(t)
	mustAdd(t, s, nil, Entry{Kind: KindNotes, Key: "tamsin reed", Notes: &Notes{Notes: "one"}})
	mustAdd(t, s, nil, Entry{Kind: KindNotes, Key: "tamsin reed", Notes: &Notes{Notes: "two"}, From: KindNotes})
	bad := []byte(`{"version":1,"entries":[{"id":1,`)
	os.WriteFile(s.path, bad, 0o644)
	st := state(t, s)
	if st.Notes["tamsin reed"].Notes != "one" {
		t.Errorf("last good copy not shown: %+v", st.Notes)
	}
	_, warn, _ := s.Entries()
	if !strings.Contains(warn, "damaged") {
		t.Errorf("warning: %q", warn)
	}
	_, err := s.Add(now, nil, Entry{Kind: KindNotes, Key: "tamsin reed", Notes: &Notes{Notes: "three"}})
	var locked ErrLocked
	if !errors.As(err, &locked) {
		t.Fatalf("a save went through on a damaged file: %v", err)
	}
	if b, _ := os.ReadFile(s.path); !bytes.Equal(b, bad) {
		t.Error("the damaged file was changed")
	}
	if _, err := os.Stat(s.path + ".damaged"); err == nil {
		t.Error("the damaged file was moved")
	}
	// With no good copy either: nothing shown, nothing saved.
	os.Remove(s.bak())
	s2 := Open(filepath.Dir(filepath.Dir(s.Dir())), "test-computer-1")
	if _, err := s2.Add(now, nil, Entry{Kind: KindNotes, Key: "x", Notes: &Notes{Notes: "y"}}); !errors.As(err, &locked) {
		t.Errorf("saved with no good copy: %v", err)
	}
	if b, _ := os.ReadFile(s.path); !bytes.Equal(b, bad) {
		t.Error("the damaged file was changed")
	}
}

// A file a newer Keepsake wrote is shown but never rewritten.
func TestNewerNeverRewritten(t *testing.T) {
	s, _ := openTest(t)
	os.MkdirAll(s.Dir(), 0o755)
	newer := []byte(`{"version":9,"entries":[{"id":1,"at":"2026-12-01T00:00:00Z","kind":"notes","key":"tamsin reed","notes":{"rezday":"Mar 5"},"mood":"new field","by":"you"}]}` + "\n")
	os.WriteFile(s.path, newer, 0o644)
	if st := state(t, s); st.Notes["tamsin reed"].Rezday != "Mar 5" {
		t.Errorf("not shown: %+v", st.Notes)
	}
	if _, err := s.Add(now, nil, Entry{Kind: KindNotes, Key: "tamsin reed", Notes: &Notes{Rezday: "Mar 6"}}); err == nil {
		t.Error("a newer Keepsake's file was rewritten")
	}
	if b, _ := os.ReadFile(s.path); !bytes.Equal(b, newer) {
		t.Error("the newer file changed")
	}
}

// A missing file with a last good copy shows that copy, and the next save
// carries it on, so nothing is lost.
func TestMissingUsesBak(t *testing.T) {
	s, _ := openTest(t)
	mustAdd(t, s, nil, Entry{Kind: KindNotes, Key: "a", Notes: &Notes{Notes: "one"}})
	mustAdd(t, s, nil, Entry{Kind: KindNotes, Key: "b", Notes: &Notes{Notes: "two"}})
	os.Remove(s.path)
	_, warn, _ := s.Entries()
	if !strings.Contains(warn, "missing") {
		t.Errorf("warning: %q", warn)
	}
	mustAdd(t, s, nil, Entry{Kind: KindNotes, Key: "c", Notes: &Notes{Notes: "three"}})
	st := state(t, s)
	if st.Notes["a"].Notes != "one" || st.Notes["c"].Notes != "three" {
		t.Errorf("state: %+v", st.Notes)
	}
}
