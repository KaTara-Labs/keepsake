package app

import (
	"os"
	"path/filepath"
	"testing"

	"keepsake/internal/settings"
)

// Viewer detection (v0.21.1): a confirmed folder is not asked about; a
// new one is asked about in the bell and never read until Add it; Add it
// adds it like Settings and its avatars then wait for the bell like any
// new avatar folder; a folder remembered is not added; a vanished folder is
// reported and the archive is left alone.
func TestViewersNewAndGone(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "base")
	fs := filepath.Join(base, "Firestorm_x64")
	avatarLogs(t, fs, map[string]string{"wren_holloway": "lantern"})
	avatarLogs(t, filepath.Join(base, "SecondLife"), map[string]string{"ivy_tamsin": "quince"})
	acc := filepath.Join(base, "Aurora", "AuroraViewer", "config", "accounts", "0a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d")
	if err := os.MkdirAll(acc, 0o755); err != nil {
		t.Fatal(err)
	}
	// Since v0.21.2 Aurora is read like Firestorm (Beta): an account with
	// a chat file is offered with Add it.
	if err := os.WriteFile(filepath.Join(acc, "Juno Brightwell-2026-12.txt"), []byte("[2026/12/03 10:00] Juno Brightwell: borealis\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := Open(Config{LogRoots: []string{fs}, DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state"),
		ViewerBases: []string{base}, Settings: settings.Settings{LogRoots: []string{fs}, LogRootsChosen: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.StartUpdate(true)
	wait(t, a)

	v := a.Viewers(false)
	if v.Found != 3 || v.Confirmed != 1 || !v.Looked || len(v.Gone) != 0 {
		t.Fatalf("viewers: %+v", v)
	}
	st, _ := a.Status()
	if len(st.NewViewers) != 2 || avHits(t, a, "quince", nil) != 0 {
		t.Fatalf("new viewers %+v; the new folder must not be read before Add it", st.NewViewers)
	}
	ids := map[string]NewViewer{}
	for _, nv := range st.NewViewers {
		ids[nv.ID] = nv
	}
	if ids["aurora"].Kind != "aurora" || !ids["aurora"].Beta || ids["aurora"].Avatars != 1 || ids["secondlife"].NoticeID != "viewer-secondlife" {
		t.Fatalf("%+v", ids)
	}

	// Not now's lasting form (seen) only remembers, for Aurora too.
	if err := a.SeenViewer("aurora"); err != nil {
		t.Fatal(err)
	}
	if roots := a.Config().LogRoots; len(roots) != 1 {
		t.Fatalf("Aurora was added to the chat log folders: %v", roots)
	}
	// Add it: the folder joins the chat log folders, and its avatar is new
	// (the bell asks), not read.
	res, err := a.AddViewer("secondlife")
	if err != nil || !res.Added || res.Avatars != 1 {
		t.Fatalf("add: %+v %v", res, err)
	}
	wait(t, a)
	st, _ = a.Status()
	if len(st.NewViewers) != 0 || len(a.Config().LogRoots) != 2 || len(st.NewAvatars) != 1 || st.NewAvatars[0].Name != "ivy_tamsin" || avHits(t, a, "quince", nil) != 0 {
		t.Fatalf("after Add it: viewers %+v, avatars %+v, roots %v", st.NewViewers, st.NewAvatars, a.Config().LogRoots)
	}
	if _, err := a.AddViewer("nothing-like-it"); err == nil {
		t.Fatal("an unknown viewer id was accepted")
	}
	// The answers are saved for the next run.
	saved, _ := settings.Load(filepath.Join(dir, "state"))
	if len(saved.ViewersSeen) != 2 {
		t.Fatalf("seen: %v", saved.ViewersSeen)
	}

	// A confirmed folder that disappears: the bell says so; the archive
	// keeps every line.
	if err := os.Rename(fs, filepath.Join(dir, "moved away")); err != nil {
		t.Fatal(err)
	}
	st, _ = a.Status()
	if len(st.GoneFolders) != 1 || st.GoneFolders[0].Name != "Firestorm_x64" || avHits(t, a, "lantern", nil) != 1 {
		t.Fatalf("gone: %+v", st.GoneFolders)
	}
	if id := st.GoneFolders[0].ID; len(id) > 40 || filepath.Base(id) != id {
		t.Fatalf("gone id %q is not a short word", id)
	}
}

// A run with no place to look (a -logs test run) never looks.
func TestViewersNoBase(t *testing.T) {
	dir := t.TempDir()
	a, err := Open(Config{DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state")})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if v := a.Viewers(true); v.Looked || v.Found != 0 {
		t.Fatalf("%+v", v)
	}
}
