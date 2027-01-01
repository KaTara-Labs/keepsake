package sorting

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepsake/internal/archive"
)

var t0 = time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)

func newStore(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	return Open(dir, "test-pc-00000001"), dir
}

func add(t *testing.T, s *Store, es ...Entry) []Entry {
	t.Helper()
	out, err := s.Add(t0, nil, es...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func state(t *testing.T, s *Store) State {
	t.Helper()
	es, _, err := s.Entries()
	if err != nil {
		t.Fatal(err)
	}
	return Derive(es)
}

func TestMoveUndoRedoEdit(t *testing.T) {
	s, _ := newStore(t)
	e1 := add(t, s, Entry{Kind: KindMove, Key: "ada quill", To: Groups})[0]
	if p := state(t, s).Place["ada quill"]; p != Groups {
		t.Fatalf("place %q", p)
	}
	e2 := add(t, s, Entry{Kind: KindHide, Key: "ada quill", To: Hidden, Ref: e1.ID})[0] // an edit
	if p := state(t, s).Place["ada quill"]; p != Hidden {
		t.Fatalf("after edit %q", p)
	}
	add(t, s, Entry{Kind: KindUndo, Ref: e2.ID})
	if p := state(t, s).Place["ada quill"]; p != Groups {
		t.Fatalf("undo goes back to the earlier choice, got %q", p)
	}
	add(t, s, Entry{Kind: KindUndo, Ref: e1.ID})
	if _, ok := state(t, s).Place["ada quill"]; ok {
		t.Fatal("undo of the first goes back to automatic")
	}
	st := state(t, s)
	if err := st.CheckUndo(e1.ID); !errors.Is(err, ErrUndone) {
		t.Errorf("undo twice: %v", err)
	}
	if err := st.CheckRedo(e2.ID); err != nil {
		t.Errorf("redo: %v", err)
	}
	add(t, s, Entry{Kind: KindRedo, Ref: e2.ID})
	if p := state(t, s).Place["ada quill"]; p != Hidden {
		t.Fatalf("redo: %q", p)
	}
	// Back to automatic is an entry too.
	add(t, s, Entry{Kind: KindMove, Key: "ada quill", To: Automatic})
	if _, ok := state(t, s).Place["ada quill"]; ok {
		t.Fatal("back to automatic")
	}
	// Nothing was overwritten: every entry is still there, in order.
	es, _, _ := s.Entries()
	if len(es) != 6 {
		t.Fatalf("%d entries", len(es))
	}
	for i, e := range es {
		if e.ID != i+1 || e.By != "you" {
			t.Errorf("entry %d: %+v", i, e)
		}
	}
}

func TestMergeChainsAndLoops(t *testing.T) {
	s, _ := newStore(t)
	add(t, s, Entry{Kind: KindMerge, Key: "a", To: "b"})
	add(t, s, Entry{Kind: KindMerge, Key: "b", To: "c"})
	st := state(t, s)
	if st.Final("a") != "c" || st.Final("b") != "c" || st.Final("c") != "c" {
		t.Fatalf("chain: %v", st.Merge)
	}
	// A loop is left out rather than followed for ever.
	add(t, s, Entry{Kind: KindMerge, Key: "c", To: "a"})
	st = state(t, s)
	if _, ok := st.Merge["a"]; ok {
		t.Errorf("loop followed: %v", st.Merge)
	}
	// Unmerge.
	add(t, s, Entry{Kind: KindMerge, Key: "c", To: ""})
	add(t, s, Entry{Kind: KindMerge, Key: "a", To: ""})
	st = state(t, s)
	if st.Final("a") != "a" || st.Final("b") != "c" {
		t.Errorf("after unmerge: %v", st.Merge)
	}
}

func TestComputersAndRename(t *testing.T) {
	s, _ := newStore(t)
	c := add(t, s, Entry{Kind: KindComputer, Key: Loose("Studio9"), To: "Studio9"})[0]
	add(t, s, Entry{Kind: KindRename, Key: "conf", To: "Market day"})
	st := state(t, s)
	if len(st.Computers) != 1 || st.Names["conf"] != "Market day" {
		t.Fatalf("%v %v", st.Computers, st.Names)
	}
	add(t, s, Entry{Kind: KindUndo, Ref: c.ID})
	if len(state(t, s).Computers) != 0 {
		t.Error("removing a computer is an undo")
	}
}

// TestDamagedFallsBackToBak: a damaged sorting.json is never read as an
// empty history. The last good copy is used, the user is told, and the
// damaged file is kept beside it when the next decision is saved.
func TestDamagedFallsBackToBak(t *testing.T) {
	s, dir := newStore(t)
	add(t, s, Entry{Kind: KindMove, Key: "a", To: Groups})
	add(t, s, Entry{Kind: KindMove, Key: "b", To: Groups}) // the .bak now holds the first
	path := Path(dir, "test-pc-00000001")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	s2 := Open(dir, "test-pc-00000001")
	es, warn, err := s2.Entries()
	if err != nil || len(es) != 1 || !strings.Contains(warn, "damaged") {
		t.Fatalf("entries %d, warn %q, err %v", len(es), warn, err)
	}
	add(t, s2, Entry{Kind: KindMove, Key: "c", To: Friends})
	if b, _ := os.ReadFile(path + archive.SortingDamagedSuffix); string(b) != "{not json" {
		t.Errorf("damaged copy not kept: %q", b)
	}
	if es, _, _ := Open(dir, "test-pc-00000001").Entries(); len(es) != 2 {
		t.Errorf("after save: %d entries", len(es))
	}
}

func TestDamagedWithoutBakRefusesWrites(t *testing.T) {
	s, dir := newStore(t)
	path := Path(dir, "test-pc-00000001")
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte("garbage"), 0o644)
	es, warn, err := s.Entries()
	if err != nil || len(es) != 0 || warn == "" {
		t.Fatalf("%v %q %v", es, warn, err)
	}
	if _, err := s.Add(t0, nil, Entry{Kind: KindMove, Key: "a", To: Groups}); !errors.As(err, new(ErrLocked)) {
		t.Fatalf("write allowed over a damaged file with no copy: %v", err)
	}
	if b, _ := os.ReadFile(path); string(b) != "garbage" {
		t.Error("damaged file changed")
	}
}

func TestNewerVersionIsReadOnly(t *testing.T) {
	s, dir := newStore(t)
	path := Path(dir, "test-pc-00000001")
	os.MkdirAll(filepath.Dir(path), 0o755)
	body := `{"version": 99, "entries": [{"id": 1, "kind": "move", "key": "a", "to": "groups", "by": "you"}]}`
	os.WriteFile(path, []byte(body), 0o644)
	if st := state(t, s); st.Place["a"] != Groups {
		t.Errorf("not read: %v", st.Place)
	}
	if _, err := s.Add(t0, nil, Entry{Kind: KindMove, Key: "b", To: Groups}); err == nil {
		t.Fatal("a newer file was written")
	}
	if b, _ := os.ReadFile(path); string(b) != body {
		t.Error("newer file changed")
	}
}

func TestMissingFileIsEmptyAndWritesOnlyItsOwn(t *testing.T) {
	s, dir := newStore(t)
	if es, warn, err := s.Entries(); err != nil || len(es) != 0 || warn != "" {
		t.Fatalf("%v %q %v", es, warn, err)
	}
	add(t, s, Entry{Kind: KindMove, Key: "a", To: Groups})
	add(t, s, Entry{Kind: KindMove, Key: "a", To: Friends})
	got, _ := os.ReadDir(filepath.Join(dir, archive.NotebooksDir, "test-pc-00000001"))
	var names []string
	for _, e := range got {
		names = append(names, e.Name())
	}
	if strings.Join(names, ",") != "sorting.json,sorting.json.bak" {
		t.Errorf("files written: %v", names)
	}
	if n := Count(dir, "test-pc-00000001"); n != 2 {
		t.Errorf("Count = %d", n)
	}
}

// TestVersionTwo: this version writes format 2 and reads format 1 files
// as they are.
func TestVersionTwo(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, "studio-0001")
	os.MkdirAll(s.Dir(), 0o755)
	os.WriteFile(Path(dir, "studio-0001"), []byte(`{"version":1,"entries":[{"id":1,"kind":"hide","key":"ada","to":"hidden","by":"you"}]}`), 0o644)
	entries, warn, err := s.Entries()
	if err != nil || warn != "" || len(entries) != 1 {
		t.Fatalf("version 1: %v %q %d", err, warn, len(entries))
	}
	if _, err := s.Add(time.Now(), nil, Entry{Kind: KindNotSame, Key: "tail:studionine", Via: "suggestion"}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(Path(dir, "studio-0001"))
	if !strings.Contains(string(b), `"version": 2`) || !strings.Contains(string(b), `"via": "suggestion"`) {
		t.Errorf("written: %s", b)
	}
}

// TestVersionThreeOnlyWithASplit: the file stays format 2 (which v0.11.2
// writes as before) until it holds a split; then it is format 3, which
// v0.11.2 shows but never rewrites. A file from a newer Keepsake still
// refuses a split.
func TestVersionThreeOnlyWithASplit(t *testing.T) {
	s, dir := newStore(t)
	path := Path(dir, "test-pc-00000001")
	add(t, s, Entry{Kind: KindMove, Key: "a", To: Groups})
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), `"version": 2`) {
		t.Errorf("no split yet: %s", b)
	}
	out := add(t, s, Entry{Kind: KindSplit, Key: "ada-attic box", From: "ada", Keys: []string{"ada-attic box", "ada"}})
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), `"version": 3`) {
		t.Errorf("with a split: %s", b)
	}
	st := state(t, s)
	if !st.SplitOff("ada-attic box") || !st.NotPairs[Pair("ada", "ada-attic box")] {
		t.Errorf("split: %v %v", st.Split, st.NotPairs)
	}
	// Undo joins it again; the file stays format 3, since the entry stays.
	add(t, s, Entry{Kind: KindUndo, Ref: out[0].ID})
	st = state(t, s)
	if st.SplitOff("ada-attic box") || st.NotPairs[Pair("ada", "ada-attic box")] {
		t.Errorf("undone split: %v %v", st.Split, st.NotPairs)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), `"version": 3`) {
		t.Errorf("after undo: %s", b)
	}
	// Redo splits it again.
	add(t, s, Entry{Kind: KindRedo, Ref: out[0].ID})
	if !state(t, s).SplitOff("ada-attic box") {
		t.Error("redo")
	}

	newer, ndir := newStore(t)
	npath := Path(ndir, "test-pc-00000001")
	os.MkdirAll(filepath.Dir(npath), 0o755)
	body := `{"version": 99, "entries": []}`
	os.WriteFile(npath, []byte(body), 0o644)
	if _, err := newer.Add(t0, nil, Entry{Kind: KindSplit, Key: "x", From: "y"}); err == nil {
		t.Error("a split was written over a newer file")
	}
	if b, _ := os.ReadFile(npath); string(b) != body {
		t.Error("newer file changed")
	}
}

// TestVersionSixOnlyWithSystem (v0.99.7): a history that moves a row to
// System, by hand or by a rule, is written as format 6, which v0.99.6
// shows but never rewrites; without one it stays as before.
func TestVersionSixOnlyWithSystem(t *testing.T) {
	has := func(dir, v string) bool {
		b, _ := os.ReadFile(Path(dir, "test-pc-00000001"))
		return strings.Contains(string(b), `"version": `+v)
	}
	s, dir := newStore(t)
	add(t, s, Entry{Kind: KindRule, Key: "rule:1", Rule: &RuleSpec{Match: OpContains, Text: "club", Do: DoMove, Place: Groups}})
	if !has(dir, "5") {
		t.Error("before System: not version 5")
	}
	moved := add(t, s, Entry{Kind: KindMove, Key: "ada", To: System})
	if !has(dir, "6") || state(t, s).Place["ada"] != System {
		t.Error("a move to System: not version 6, or not in effect")
	}
	add(t, s, Entry{Kind: KindUndo, Ref: moved[0].ID})
	if !has(dir, "6") {
		t.Error("the entry is still there after Undo, so the version must stay")
	}
	r, rdir := newStore(t)
	add(t, r, Entry{Kind: KindRule, Key: "rule:1", Rule: &RuleSpec{Match: OpContains, Text: "bot", Do: DoMove, Place: System}})
	if !has(rdir, "6") {
		t.Error("a rule to System: not version 6")
	}
}

// TestVersionSevenOnlyWithName (v0.99.14): a history that names a person
// is written as format 7; without one it stays as before, so an older
// Keepsake on another computer can still write its own.
func TestVersionSevenOnlyWithName(t *testing.T) {
	const id = "0f3c1a2b-0000-4000-8000-00000000cafe"
	has := func(dir, v string) bool {
		b, _ := os.ReadFile(Path(dir, "test-pc-00000001"))
		return strings.Contains(string(b), `"version": `+v)
	}
	s, dir := newStore(t)
	add(t, s, Entry{Kind: KindMove, Key: "ada", To: System})
	if !has(dir, "6") {
		t.Error("before a name: not version 6")
	}
	named := add(t, s, Entry{Kind: KindAgentName, Key: id, To: "Juniper Vale"})
	if !has(dir, "7") || state(t, s).Agents[id] != "Juniper Vale" {
		t.Error("a name: not version 7, or not in effect")
	}
	add(t, s, Entry{Kind: KindUndo, Ref: named[0].ID})
	if !has(dir, "7") || state(t, s).Agents[id] != "" {
		t.Error("after Undo: the version must stay and the name must go")
	}
}

// TestVersionNineOnlyWithOwnName (v1.2.3): a history with a name the user's
// avatar had before is written as format 9; without one it stays as before.
// Each name stands on its own.
func TestVersionNineOnlyWithOwnName(t *testing.T) {
	has := func(dir, v string) bool {
		b, _ := os.ReadFile(Path(dir, "test-pc-00000001"))
		return strings.Contains(string(b), `"version": `+v+",")
	}
	s, dir := newStore(t)
	add(t, s, Entry{Kind: KindNickname, Key: "corin_ashlark", To: "Addy"})
	if !has(dir, "4") {
		t.Error("before a name: not version 4")
	}
	first := add(t, s, Entry{Kind: KindOwnName, Key: "corin_ashlark", To: "Corin Vesper"})
	add(t, s, Entry{Kind: KindOwnName, Key: "corin_ashlark", To: "Sunny"})
	if got := state(t, s).OwnNames["corin_ashlark"]; !has(dir, "9") || strings.Join(got, "|") != "Corin Vesper|Sunny" {
		t.Errorf("not version 9, or not in effect: %v", got)
	}
	if got := state(t, s).Nicknames["corin_ashlark"]; len(got) != 1 {
		t.Errorf("nicknames %v", got)
	}
	add(t, s, Entry{Kind: KindUndo, Ref: first[0].ID})
	add(t, s, Entry{Kind: KindOwnName, Key: "corin_ashlark", From: "Sunny"})
	if got := state(t, s).OwnNames["corin_ashlark"]; len(got) != 0 {
		t.Errorf("after an undo and a removal: %v", got)
	}
}

// TestMergeAfterSplit: merging a split name again by hand joins it; the
// split is then no longer in effect, and a later split wins again.
func TestMergeAfterSplit(t *testing.T) {
	st := Derive([]Entry{
		{ID: 1, Kind: KindMerge, Key: "ada two", To: "ada"},
		{ID: 2, Kind: KindSplit, Key: "ada two", From: "ada", Keys: []string{"ada two", "ada"}},
	})
	if !st.SplitOff("ada two") {
		t.Error("split after merge")
	}
	st = Derive([]Entry{
		{ID: 1, Kind: KindMerge, Key: "ada two", To: "ada"},
		{ID: 2, Kind: KindSplit, Key: "ada two", From: "ada", Keys: []string{"ada two", "ada"}},
		{ID: 3, Kind: KindMerge, Key: "ada two", To: "ada"},
	})
	if st.SplitOff("ada two") {
		t.Error("merge after split")
	}
	st = Derive([]Entry{
		{ID: 1, Kind: KindMerge, Key: "ada two", To: "ada"},
		{ID: 2, Kind: KindSplit, Key: "ada two", From: "ada", Keys: []string{"ada two", "ada"}},
		{ID: 3, Kind: KindMerge, Key: "ada two", To: "ada"},
		{ID: 4, Kind: KindSplit, Key: "ada two", From: "ada", Keys: []string{"ada two", "ada"}},
	})
	if !st.SplitOff("ada two") {
		t.Error("split after merge after split")
	}
}
