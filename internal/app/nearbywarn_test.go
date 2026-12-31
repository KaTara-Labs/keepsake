package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"keepsake/internal/parcel"
	"keepsake/internal/reset"
	"keepsake/internal/settings"
	"keepsake/internal/update"
)

// twoFolders is an app reading two chat log folders that both hold ivo_lark:
// the old one with nearby chat last changed oldNear ago (0: none), the new
// one with IMs from an hour ago only.
func twoFolders(t *testing.T, oldNear time.Duration) (a *App, state, newer string) {
	t.Helper()
	dir := t.TempDir()
	write := func(root, name string, ago time.Duration) string {
		d := filepath.Join(dir, root, "ivo_lark")
		os.MkdirAll(d, 0o755)
		p := filepath.Join(d, name)
		if err := os.WriteFile(p, []byte("[2026/05/01 10:00]  Mira Quell: velvetlamp\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-ago)
		os.Chtimes(p, at, at)
		return d
	}
	write("usual", "Mira Quell.txt", 40*24*time.Hour)
	if oldNear > 0 {
		write("usual", "chat.txt", oldNear)
	}
	newer = write("moved", "Orrin Vale.txt", time.Hour)
	state = filepath.Join(dir, "state")
	a, err := Open(Config{LogRoots: []string{filepath.Join(dir, "moved"), filepath.Join(dir, "usual")}, DataDir: filepath.Join(dir, "archive"), StateDir: state,
		Settings: settings.Settings{AutoUpdate: "off"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.StartUpdate(true)
	wait(t, a)
	return a, state, newer
}

func gaps(t *testing.T, a *App) []NearbyGap {
	t.Helper()
	st, err := a.Status()
	if err != nil || st.Last == nil {
		t.Fatalf("status: %v", err)
	}
	return st.Last.NoNearby
}

// Nearby chat saved in any of an avatar's folders is saved.
func TestNearbyFoldersTogether(t *testing.T) {
	a, _, _ := twoFolders(t, 2*time.Hour)
	if g := gaps(t, a); len(g) != 0 {
		t.Fatalf("warned although nearby chat is saved in the other folder: %+v", g)
	}
	for _, near := range []time.Duration{0, 30 * 24 * time.Hour} {
		a, _, newer := twoFolders(t, near)
		g := gaps(t, a)
		if len(g) != 1 || g[0].Avatar != "ivo_lark" || g[0].Folder != newer {
			t.Fatalf("nearby chat missing everywhere: %+v", g)
		}
		if p, gone, ok := a.ChatFolder(g[0].Ref); !ok || gone || p != newer {
			t.Fatalf("Show folder: %q %v %v", p, gone, ok)
		}
	}
}

// An avatar with a folder that could not be read is not warned about.
func TestNearbyUnsure(t *testing.T) {
	now := time.Now()
	res := update.Result{Activity: []update.Activity{{Avatar: "Ivo_Lark", Dir: "x", IMs: 1, NewestIM: now}, {Avatar: "wren_holloway", Dir: "y", IMs: 1, NewestIM: now}}, Unlisted: []string{"ivo_lark"}}
	if g := nearbyGaps(res, now); len(g) != 1 || g[0].Avatar != "wren_holloway" {
		t.Fatalf("%+v", g)
	}
}

// Don't show again lasts past a restart, and Settings turns it back on.
func TestNearbyQuiet(t *testing.T) {
	a, state, _ := twoFolders(t, 0)
	if err := a.WarnNearby("Ivo_Lark", false); err != nil {
		t.Fatal(err)
	}
	if g := gaps(t, a); len(g) != 0 {
		t.Fatalf("still warned: %+v", g)
	}
	if s, _ := settings.Load(state); len(s.NearbyQuiet) != 1 {
		t.Fatalf("not saved: %v", s.NearbyQuiet)
	}
	if rows := a.Avatars().Avatars; len(rows) != 1 || !rows[0].NearbyQuiet {
		t.Fatalf("Settings does not say so: %+v", rows)
	}
	if a.WarnNearby("nobody_here", false) == nil {
		t.Fatal("an unknown avatar was accepted")
	}
	if err := a.WarnNearby("ivo_lark", true); err != nil || len(gaps(t, a)) != 1 {
		t.Fatalf("not warned again: %v", err)
	}
}

// The parcel drop's question: for someone who had Keepsake already, once.
func TestParcelQuestionOnce(t *testing.T) {
	a, _, _ := twoFolders(t, 0)
	asks := func(a *App) bool {
		t.Helper()
		st, err := a.Status()
		if err != nil {
			t.Fatal(err)
		}
		return st.AskParcels
	}
	if !asks(a) || !a.Welcome().AskParcels {
		t.Fatal("an existing user is not asked")
	}
	if err := a.ParcelsAsked(); err != nil || asks(a) || a.Welcome().AskParcels {
		t.Fatalf("asked again: %v", err)
	}
	// Reset settings does not bring it back, nor does the next launch, which
	// knows only what is on disk (v1.2.2: the archive is in its default
	// place here, and the settings file used to be deleted).
	if err := a.StartReset(reset.Settings, ConfirmWord); err != nil {
		t.Fatal(err)
	}
	wait(t, a)
	if asks(a) {
		t.Fatal("asked again after Reset settings")
	}
	b := reopen(t, a)
	if asks(b) || b.Welcome().AskParcels {
		t.Fatal("asked again at the next launch")
	}
}

// reopen closes a and opens it as a new start does: with the settings read
// from disk again, never the ones a had in memory.
func reopen(t *testing.T, a *App) *App {
	t.Helper()
	cfg := a.Config()
	a.Close()
	s, err := settings.Load(cfg.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Settings = s
	b, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	return b
}

// Someone with a drop-off folder is not asked, nor after turning it off.
func TestParcelQuestionNotWhenUsed(t *testing.T) {
	a, _, _ := twoFolders(t, 0)
	if _, err := a.SetParcelFolder(t.TempDir(), true); err != nil {
		t.Fatal(err)
	}
	if a.parcelQuestion() {
		t.Fatal("asked with a folder set")
	}
	if err := a.StopParcels(); err != nil || a.parcelQuestion() {
		t.Fatalf("asked after turning it off: %v", err)
	}
	// 1.2.0 kept no answer: its record of a drop is enough.
	b, _, _ := twoFolders(t, 0)
	now := time.Now()
	if err := b.parcels.rec.Update(func(s *parcel.State) { s.LastDrop = &now }); err != nil || b.parcelQuestion() {
		t.Fatalf("asked after a drop-off with 1.2.0: %v", err)
	}
}

// A new user is asked in the guide, never by the box in the same run; Do
// this later leaves the question for the next launch.
func TestParcelQuestionNewUser(t *testing.T) {
	for _, later := range []bool{false, true} {
		dir, _, a := freshSetup(t, map[string]string{"ivo_lark": "Mira Quell"})
		if st, _ := a.Status(); st.AskParcels || !a.Welcome().AskParcels {
			t.Fatal("not asked in the guide only")
		}
		if _, err := a.FinishSetup(SetupChoices{Later: later, ParcelAsked: !later}); err != nil {
			t.Fatal(err)
		}
		wait(t, a)
		if st, _ := a.Status(); st.AskParcels {
			t.Fatal("the box shows right after the guide")
		}
		if s, _ := settings.Load(filepath.Join(dir, "state")); s.ParcelAsked == later {
			t.Fatalf("later %v: saved as asked %v", later, s.ParcelAsked)
		}
	}
}

// The guide's folder setup (v1.2.2): the folder is only looked at until
// Start, which saves it, drops the first parcel off there and never asks
// again. A folder that can't be used, or a cloud folder not agreed to,
// leaves the setup unfinished with nothing saved.
func TestParcelFolderInGuide(t *testing.T) {
	dir, _, a := freshSetup(t, map[string]string{"ivo_lark": "Mira Quell"})
	state := filepath.Join(dir, "state")
	box, cloud := filepath.Join(dir, "drop-off"), filepath.Join(dir, "Dropbox", "drop-off")
	newData := filepath.Join(dir, "My archive")
	for _, d := range []string{box, cloud, newData} {
		os.MkdirAll(d, 0o755)
	}
	if c, err := a.CheckParcelFolder(filepath.Join(box, parcel.FolderName), "", ""); err != nil || c.Path != box || c.Cloud != "" {
		t.Fatalf("check: %+v %v", c, err)
	}
	if c, err := a.CheckParcelFolder(cloud, "", ""); err != nil || c.Cloud != "Dropbox" {
		t.Fatalf("a cloud folder: %+v %v", c, err)
	}
	for _, bad := range []string{newData, filepath.Join(dir, "not there"), "drop-off"} {
		if _, err := a.CheckParcelFolder(bad, newData, ""); err == nil {
			t.Fatalf("accepted %s", bad)
		}
		if _, err := a.FinishSetup(SetupChoices{Viewers: []string{"firestorm_x64"}, DataDir: newData, ParcelDir: bad, ParcelAsked: true}); err == nil {
			t.Fatalf("Start accepted %s", bad)
		}
	}
	var ce *CloudError
	if _, err := a.FinishSetup(SetupChoices{ParcelDir: cloud, ParcelAsked: true}); !errors.As(err, &ce) {
		t.Fatalf("a cloud folder saved without a yes: %v", err)
	}
	if s, _ := settings.Load(state); !s.SetupPending || s.ParcelDir != "" || s.ParcelAsked || s.DataDir != "" || len(tree(t, box)) != 0 {
		t.Fatalf("something was saved before Start worked: %+v", s)
	}

	a.Viewers(true)
	if _, err := a.FinishSetup(SetupChoices{Viewers: []string{"firestorm_x64"}, DataDir: newData, ParcelDir: box, ParcelAsked: true}); err != nil {
		t.Fatal(err)
	}
	wait(t, a)
	if s, _ := settings.Load(state); s.ParcelDir != box || !s.ParcelAsked || s.SetupPending {
		t.Fatalf("saved: %+v", s)
	}
	st, err := a.Status()
	if err != nil || st.AskParcels || st.Parcels == nil || st.Parcels.LastDrop == nil || st.Parcels.Problem != "" {
		t.Fatalf("after Start: %+v %v", st.Parcels, err)
	}
	if _, err := os.Stat(filepath.Join(box, parcel.FolderName, a.Computer.ID, "parcel.json")); err != nil {
		t.Fatalf("no first parcel: %v", err)
	}
}
