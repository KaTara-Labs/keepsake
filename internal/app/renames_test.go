package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"keepsake/internal/settings"
)

// renameApp opens an app on two made-up Firestorm avatars, read.
func renameApp(t *testing.T) (*App, Config) {
	t.Helper()
	dir := t.TempDir()
	logs := filepath.Join(dir, "logs")
	for av, text := range map[string]string{
		"bubba_jones343": "[2026/12/05 10:00] Bubba Jones: quokka hello\r\n",
		"wren_holloway":  "[2026/12/05 11:00] Pell Avery: quokka yes\r\n",
	} {
		os.MkdirAll(filepath.Join(logs, av), 0o755)
		os.WriteFile(filepath.Join(logs, av, "Pell Avery.txt"), []byte(text), 0o644)
	}
	cfg := Config{LogRoots: []string{logs}, DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state"), ViewerBases: []string{filepath.Join(dir, "none")},
		Settings: settings.Settings{AutoUpdate: "off", LogRoots: []string{logs}, LogRootsChosen: true}}
	a, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	a.StartUpdate(true)
	wait(t, a)
	return a, cfg
}

// TestRenameAnyAvatar: an avatar that is not an Aurora account can be
// given a name Keepsake shows (v0.23.2), worded by its own name in Change
// History; the rules refuse another avatar's own name and shown name;
// typing its own name goes back to it.
func TestRenameAnyAvatar(t *testing.T) {
	a, _ := renameApp(t)
	defer a.Close()
	now := time.Now()
	ch, err := a.SetAvatarLabel("bubba_jones343", "Pretty Princess", "chip", now)
	if err != nil || ch.Label != "Pretty Princess" || !ch.Changed {
		t.Fatalf("%+v %v", ch, err)
	}
	if l := a.labeler(); l.label("bubba_jones343") != "Pretty Princess" || l.label("wren_holloway") != "wren_holloway" {
		t.Fatalf("%q %q", l.label("bubba_jones343"), l.label("wren_holloway"))
	}
	for _, bad := range []string{"bubba_jones343", "pretty princess", "Aurora account 3", "<i>x</i>"} {
		if _, err := a.SetAvatarLabel("wren_holloway", bad, "", now); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	if _, err := a.SetAvatarLabel("nobody_here", "Someone", "", now); err == nil {
		t.Error("an avatar Keepsake does not know was named")
	}
	if ch, err := a.SetAvatarLabel("bubba_jones343", "BUBBA_JONES343", "", now.Add(time.Second)); err != nil || ch.Own != "" || ch.Label != "bubba_jones343" {
		t.Fatalf("own name typed: %+v %v", ch, err)
	}
	h, err := a.SortingHistory()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range h.Entries {
		if e.Store == "names" {
			n++
			if e.Name != "bubba_jones343" {
				t.Errorf("worded as %q", e.Name)
			}
		}
	}
	if n != 2 {
		t.Fatalf("%d name entries", n)
	}
}

// TestSessionChanges: the Change History button's number counts entries
// made since Keepsake opened, Undo and Redo too; reading Change History
// does not clear it; a new start begins again at 0.
func TestSessionChanges(t *testing.T) {
	a, cfg := renameApp(t)
	if a.SessionChanges() != 0 {
		t.Fatalf("%d at start", a.SessionChanges())
	}
	now := time.Now()
	if _, err := a.SetAvatarLabel("wren_holloway", "Wren at Sea", "", now); err != nil {
		t.Fatal(err)
	}
	h, _ := a.SortingHistory()
	id := 0
	for _, e := range h.Entries {
		if e.Store == "names" {
			id = e.ID
		}
	}
	if _, err := a.UndoLabel(id, false, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.UndoLabel(id, true, now.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	h, _ = a.SortingHistory()
	h, _ = a.SortingHistory()
	if a.SessionChanges() != 3 || h.Changes != 3 {
		t.Fatalf("%d / %d, want 3", a.SessionChanges(), h.Changes)
	}
	a.Close()
	b, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if b.SessionChanges() != 0 {
		t.Fatalf("%d after a restart", b.SessionChanges())
	}
}
