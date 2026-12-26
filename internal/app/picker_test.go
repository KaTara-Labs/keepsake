package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"keepsake/internal/query"
	"keepsake/internal/settings"
)

// An account's own folder and Second Life's grid folders start ticked;
// another grid's (OSgrid and the like) does not (v0.22.2).
func TestSuggestFolder(t *testing.T) {
	for rel, want := range map[string]bool{
		"chat_logs/secondlife": true, "chat_logs/Second Life": true, "chat_logs/agni": true, "chat_logs/aditi": true,
		"chat_logs/osgrid": false, "chat_logs/secondlife/old": true, "": true, "chat_logs": true,
	} {
		if got := suggestFolder(rel); got != want {
			t.Errorf("%q: got %v, want %v", rel, got, want)
		}
	}
	if folderRef("/a/b") != folderRef("/a/b") || folderRef("/a/b") == folderRef("/a/c") {
		t.Fatal("folder refs are not stable or not distinct")
	}
}

// Do this later on a fresh install reads nothing, not even the default
// folder guessed before anything was chosen, and closes the guide.
func TestPickerLaterReadsNothing(t *testing.T) {
	dir, _, a := freshSetup(t, map[string]string{"wren_holloway": "lantern"})
	a.PickerViewers(true)
	if _, err := a.FinishSetup(SetupChoices{Picks: []PickChoice{}, Later: true}); err != nil {
		t.Fatal(err)
	}
	wait(t, a)
	s, _ := settings.Load(filepath.Join(dir, "state"))
	if len(s.LogRoots) != 0 || !s.LogRootsChosen || s.SetupPending {
		t.Fatalf("settings after Do this later: roots %d, chosen %v, pending %v", len(s.LogRoots), s.LogRootsChosen, s.SetupPending)
	}
	if st, _ := a.Status(); st.Welcome || st.Stats.Lines != 0 || len(st.NewViewers) != 0 {
		t.Fatalf("status after Do this later: %+v", st)
	}
}

// The guide's picks: an unticked avatar stays off, the ticked one is
// read; a folder inside one already ticked is refused at Start.
func TestPickerStartPicks(t *testing.T) {
	_, base, a := freshSetup(t, map[string]string{"wren_holloway": "lantern", "orla_penhallow": "teapot"})
	a.PickerViewers(true)
	st, err := a.PickerLook(PickFirestorm, "")
	if err != nil || len(st.Rows) != 2 {
		t.Fatalf("look: %v, %d rows", err, len(st.Rows))
	}
	var on, off string
	for _, r := range st.Rows {
		if r.name == "wren_holloway" {
			on = r.Ref
		} else {
			off = r.Ref
		}
	}
	inner := filepath.Join(base, "Firestorm_x64", "wren_holloway")
	nested := []PickChoice{{Viewer: PickFirestorm, Ticked: []string{on}, Unticked: []string{off}}, {Viewer: PickOther, Path: inner, Ticked: []string{}}}
	if in, err := a.PickerLook(PickOther, inner); err == nil {
		nested[1].Ticked = []string{in.Rows[0].Ref}
	}
	var qe *query.Error
	if _, err := a.FinishSetup(SetupChoices{Picks: nested}); !errors.As(err, &qe) {
		t.Fatalf("a folder inside a ticked one: %v", err)
	}
	if _, err := a.FinishSetup(SetupChoices{Picks: nested[:1]}); err != nil {
		t.Fatal(err)
	}
	wait(t, a)
	if avHits(t, a, "lantern", nil) != 1 || avHits(t, a, "teapot", a.HiddenAvatars()) != 0 {
		t.Fatal("the ticked avatar was not read, or the unticked one was")
	}
}

// Keepsake's own folders are never a chat folder.
func TestCheckChatFolderRefusesOwn(t *testing.T) {
	dir, _, a := freshSetup(t, map[string]string{"wren_holloway": "lantern"})
	state := filepath.Join(dir, "state")
	os.MkdirAll(state, 0o755)
	if _, err := a.checkChatFolder(state); err == nil {
		t.Fatal("the settings folder was taken as a chat folder")
	}
	if _, err := a.checkChatFolder("relative/path"); err == nil {
		t.Fatal("a relative path was taken")
	}
}

// v0.23.1: the picker's Aurora step names accounts. A name typed for a
// ticked account is saved with Add the ticked ones; one typed for an
// account left unticked is not (nothing of it is read); a name another
// account has is refused before anything is added.
func TestPickerNamesAccounts(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "base")
	acc := auroraAccount(t, base)
	const key2 = "0a0b0c0d-1e2f-4a3b-8c4d-5e6f7a8b9c0d"
	os.MkdirAll(filepath.Join(acc, key2), 0o755)
	os.WriteFile(filepath.Join(acc, key2, "Pell Avery.txt"), []byte("[2026/12/04 10:00] Pell Avery: aurora two\r\n"), 0o644)
	a, err := Open(Config{DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state"), ViewerBases: []string{base},
		Settings: settings.Settings{LogRootsChosen: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.PickerViewers(true)
	st, err := a.PickerLook(PickAurora, "")
	if err != nil || !st.Found {
		t.Fatalf("look: %v %+v", err, st)
	}
	var tick, untick []string
	refs := map[string]string{}
	for _, r := range st.Rows {
		if !r.Account || r.KeyEnd == "" || r.Default == "" || r.Label != r.Default {
			t.Fatalf("row %+v", r)
		}
		refs[r.name] = r.Group
		if r.name == testKey {
			tick = append(tick, r.Ref)
		} else {
			untick = append(untick, r.Ref)
		}
	}
	if len(tick) == 0 || len(untick) == 0 {
		t.Fatalf("rows %+v", st.Rows)
	}
	beforeTree := map[string]bool{}
	filepath.Walk(acc, func(p string, _ os.FileInfo, _ error) error { beforeTree[p] = true; return nil })
	dup := PickChoice{Viewer: PickAurora, Ticked: append(append([]string{}, tick...), untick...),
		Names: map[string]string{refs[testKey]: "Juno", refs[key2]: "juno"}}
	if _, err := a.PickerAdd(dup); err == nil {
		t.Fatal("two accounts were given the same name")
	}
	if len(a.loadLabels()) != 0 {
		t.Fatal("a refused name was saved")
	}
	ch := PickChoice{Viewer: PickAurora, Ticked: tick, Unticked: untick,
		Names: map[string]string{refs[testKey]: "Juno", refs[key2]: "Pell"}}
	if _, err := a.PickerAdd(ch); err != nil {
		t.Fatal(err)
	}
	wait(t, a)
	l := a.labeler()
	if l.label(testKey) != "Juno" || l.own(key2) != "" {
		t.Fatalf("%q %q", l.label(testKey), l.own(key2))
	}
	if st, _ := a.Status(); st.AvatarLabels[testKey] != "Juno" {
		t.Fatalf("the Your avatar row shows %v", st.AvatarLabels)
	}
	h := a.labelHistory()
	if len(h) != 1 || h[0].Via != "picker" || h[0].To != "Juno" {
		t.Fatalf("%+v", h)
	}
	n := 0
	filepath.Walk(acc, func(p string, _ os.FileInfo, _ error) error {
		if !beforeTree[p] {
			t.Errorf("naming made a file in the account's folder")
		}
		n++
		return nil
	})
	if n != len(beforeTree) {
		t.Fatal("naming changed the account's folder")
	}
}
