package app

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepsake/internal/index"
	"keepsake/internal/travel"
)

// TestMineTest (v0.24.1): a line is the user's when its speaker is the
// log's own avatar (Travel's rule) or any other avatar the archive knows,
// turned off or not; never a system line or one with no speaker.
func TestMineTest(t *testing.T) {
	is := mineTest(map[string]bool{"wrenholloway": true, "orlapenhallow": true}, index.Names{})
	for _, c := range []struct {
		avatar, speaker, kind string
		want                  bool
	}{
		{"wren_holloway", "Wren Holloway", "message", true},
		{"wren_holloway", "Orla Penhallow", "message", true}, // another of the user's avatars
		{"wren_holloway", "orla.penhallow", "emote", true},
		{"wren_holloway", "You", "message", true},
		{"wren_holloway", "Maple Fairweather", "message", false},
		{"wren_holloway", "Wren Holloway", "system", false},
		{"wren_holloway", "", "message", false},
		{"orla_penhallow", "Juno Brightwell", "message", false},
	} {
		if got := is(c.avatar, c.speaker, c.kind); got != c.want {
			t.Errorf("%s / %q / %s: %v, want %v", c.avatar, c.speaker, c.kind, got, c.want)
		}
		// The second ask is the cached answer, the same.
		if got := is(c.avatar, c.speaker, c.kind); got != c.want {
			t.Errorf("cached %s / %q: %v", c.avatar, c.speaker, got)
		}
	}
}

// TestNotWithHistoryNames (v0.24.1): Change History names who a
// "not with" change was about, from the lists the entries always held;
// an entry whose list before cannot be told (its saved count does not
// match) keeps the general words (no names sent).
func TestNotWithHistoryNames(t *testing.T) {
	dir := t.TempDir()
	a, err := Open(Config{DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state")})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	add := func(key string, with []string, from string) {
		t.Helper()
		if _, err := a.travelStore().Add(time.Now(), nil, travel.Entry{Kind: travel.KindNotWith, Trip: key, Name: "Quay (2026-11-10)", Details: &travel.Details{With: with}, From: from}); err != nil {
			t.Fatal(err)
		}
	}
	k := "wren_holloway/quay"
	add(k, []string{"Juniper Vale"}, "")
	add(k, []string{"Juniper Vale", "Juno Brightwell", "Maple Fairweather"}, "1")
	add(k, []string{"Maple Fairweather"}, "3")
	add(k, []string{"Cobalt Quill"}, "1") // one in, one out: "changed"
	// An entry whose count does not match what came before.
	add("wren_holloway/mill", []string{"Zoë Ashgrove", "Ivo Lark"}, "1")
	h, _, err := a.travelHistory()
	if err != nil {
		t.Fatal(err)
	}
	if len(h) != 5 {
		t.Fatalf("%d entries", len(h))
	}
	j := func(l []string) string { return strings.Join(l, ",") }
	for i, want := range []struct{ to, not, back string }{
		{"added", "Juniper Vale", ""},
		{"added", "Juno Brightwell,Maple Fairweather", ""},
		{"removed", "", "Juniper Vale,Juno Brightwell"},
		{"changed", "Cobalt Quill", "Maple Fairweather"},
		{"added", "", ""},
	} {
		if h[i].To != want.to || j(h[i].WithAdded) != want.not || j(h[i].WithRemoved) != want.back {
			t.Errorf("entry %d: %s +%v -%v, want %s +%s -%s", i, h[i].To, h[i].WithAdded, h[i].WithRemoved, want.to, want.not, want.back)
		}
	}
}

// TestNotWithHistoryAfterUndo (v0.24.2): an undone "not with" change
// no longer sets the list the next change is compared with, so Change
// History names the right people after an Undo.
func TestNotWithHistoryAfterUndo(t *testing.T) {
	dir := t.TempDir()
	a, err := Open(Config{DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state")})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	add := func(key string, with []string, from string) int {
		t.Helper()
		if _, err := a.travelStore().Add(time.Now(), nil, travel.Entry{Kind: travel.KindNotWith, Trip: key, Name: "Quay (2026-11-10)", Details: &travel.Details{With: with}, From: from}); err != nil {
			t.Fatal(err)
		}
		f, _, err := a.travelStore().Read()
		if err != nil {
			t.Fatal(err)
		}
		return f.Entries[len(f.Entries)-1].ID
	}
	undo := func(id int) {
		t.Helper()
		if _, err := a.UndoTravel(id, false, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	// Not with Dara; changed to Esme; that undone (Dara again); then
	// Colm added.
	k := "wren_holloway/quay"
	add(k, []string{"Dara Finch"}, "")
	undo(add(k, []string{"Esme Tarn"}, "1"))
	add(k, []string{"Dara Finch", "Colm Reedy"}, "1")
	// A "not with" undone, then someone else marked not with.
	m := "wren_holloway/mill"
	undo(add(m, []string{"Ivo Lark"}, ""))
	add(m, []string{"Zoë Ashgrove"}, "")
	h, _, err := a.travelHistory()
	if err != nil {
		t.Fatal(err)
	}
	if len(h) != 5 {
		t.Fatalf("%d entries", len(h))
	}
	j := func(l []string) string { return strings.Join(l, ",") }
	for i, want := range []struct{ to, not, back string }{
		{"added", "Dara Finch", ""},
		{"changed", "Esme Tarn", "Dara Finch"},
		{"added", "Colm Reedy", ""},
		{"added", "Ivo Lark", ""},
		{"added", "Zoë Ashgrove", ""},
	} {
		if h[i].To != want.to || j(h[i].WithAdded) != want.not || j(h[i].WithRemoved) != want.back {
			t.Errorf("entry %d: %s +%v -%v, want %s +%s -%s", i, h[i].To, h[i].WithAdded, h[i].WithRemoved, want.to, want.not, want.back)
		}
	}
	if !h[1].Undone || !h[3].Undone {
		t.Error("the undone entries should show as undone")
	}
}
