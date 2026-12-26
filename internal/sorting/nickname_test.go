package sorting

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestNicknamesAddRemoveUndo: each nickname of a row is its own decision,
// removing one is an entry of its own, and Undo and Redo work on both.
func TestNicknamesAddRemoveUndo(t *testing.T) {
	s, dir := newStore(t)
	path := Path(dir, "test-pc-00000001")
	a := add(t, s, Entry{Kind: KindNickname, Key: "marlow finch", To: "Lolo"})
	add(t, s, Entry{Kind: KindNickname, Key: "marlow finch", To: "Lowie"})
	add(t, s, Entry{Kind: KindNickname, Key: "ada quill", To: "Q"})
	if got := state(t, s).Nicknames["marlow finch"]; !reflect.DeepEqual(got, []string{"Lolo", "Lowie"}) {
		t.Fatalf("nicknames: %v", got)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), `"version": 4`) {
		t.Errorf("a nickname needs format 4: %s", b)
	}
	// Remove "Lolo": the other stays.
	rm := add(t, s, Entry{Kind: KindNickname, Key: "marlow finch", From: "Lolo"})
	st := state(t, s)
	if got := st.Nicknames["marlow finch"]; !reflect.DeepEqual(got, []string{"Lowie"}) {
		t.Fatalf("after remove: %v", got)
	}
	if st.IsCurrent(a[0]) || !st.IsCurrent(rm[0]) {
		t.Error("current after remove")
	}
	// Undo the remove brings it back; undo the add takes it away again.
	add(t, s, Entry{Kind: KindUndo, Ref: rm[0].ID})
	if got := state(t, s).Nicknames["marlow finch"]; !reflect.DeepEqual(got, []string{"Lolo", "Lowie"}) {
		t.Fatalf("undo remove: %v", got)
	}
	add(t, s, Entry{Kind: KindUndo, Ref: a[0].ID})
	if got := state(t, s).Nicknames["marlow finch"]; !reflect.DeepEqual(got, []string{"Lowie"}) {
		t.Fatalf("undo add: %v", got)
	}
	add(t, s, Entry{Kind: KindRedo, Ref: a[0].ID})
	if got := state(t, s).Nicknames["marlow finch"]; len(got) != 2 {
		t.Fatalf("redo add: %v", got)
	}
}

// TestNoFirstSwitch: the switch is one decision per row with Undo.
func TestNoFirstSwitch(t *testing.T) {
	s, _ := newStore(t)
	on := add(t, s, Entry{Kind: KindNoFirst, Key: "rose bell", To: "on"})
	if !state(t, s).NoFirst["rose bell"] {
		t.Fatal("switch on")
	}
	add(t, s, Entry{Kind: KindNoFirst, Key: "rose bell"})
	if state(t, s).NoFirst["rose bell"] {
		t.Fatal("switch off")
	}
	add(t, s, Entry{Kind: KindUndo, Ref: on[0].ID + 1})
	if !state(t, s).NoFirst["rose bell"] {
		t.Fatal("undo of off")
	}
}

// TestVersionFourIsReadOnlyForOlder: an older format file stays readable
// and is only raised to 4 by a nickname; a newer file is never written.
func TestVersionFourOnlyWithANickname(t *testing.T) {
	s, dir := newStore(t)
	path := Path(dir, "test-pc-00000001")
	os.MkdirAll(filepath.Dir(path), 0o755)
	v3 := `{"version": 3, "entries": [{"id": 1, "kind": "split", "key": "ada-attic box", "from": "ada", "keys": ["ada-attic box", "ada"], "by": "you"}]}`
	os.WriteFile(path, []byte(v3), 0o644)
	if !state(t, s).SplitOff("ada-attic box") {
		t.Fatal("format 3 not read")
	}
	add(t, s, Entry{Kind: KindMove, Key: "x", To: Groups})
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), `"version": 3`) {
		t.Errorf("a move raised the format: %s", b)
	}
	add(t, s, Entry{Kind: KindNoFirst, Key: "x", To: "on"})
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), `"version": 4`) {
		t.Errorf("the switch did not raise the format: %s", b)
	}
}
