package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"keepsake/internal/settings"
)

// freshSetup is a made-up computer for the guide: a base folder with
// Firestorm holding avatars, an empty state folder, and a default archive
// folder that does not exist yet.
func freshSetup(t *testing.T, avatars map[string]string) (dir, base string, a *App) {
	t.Helper()
	dir = t.TempDir()
	base = filepath.Join(dir, "base")
	avatarLogs(t, filepath.Join(base, "Firestorm_x64"), avatars)
	data := filepath.Join(dir, "Documents", "Keepsake")
	a, err := Open(Config{DataDir: data, DefaultDataDir: data, StateDir: filepath.Join(dir, "state"),
		ViewerBases: []string{base}, Welcome: true, Locked: map[string]string{}})
	if err != nil {
		t.Fatal(err)
	}
	// A test can end right after a Start or a Run setup again, whose
	// check for new chats is still writing the search index in the state
	// folder: wait for it, or the temporary folder's clean-up races it
	// ("directory not empty", v0.23.6).
	t.Cleanup(func() { wait(t, a); a.Close() })
	return dir, base, a
}

// A first setup: the guide is open and nothing is read; unticked avatars
// are saved OFF with no Change History entry; a chosen archive folder is
// used and the empty one made a moment ago is removed again; the guide is
// closed afterwards and the archive built.
func TestWelcomeFirstSetup(t *testing.T) {
	dir, _, a := freshSetup(t, map[string]string{"wren_holloway": "lantern", "orla_penhallow": "teapot"})
	w := a.Welcome()
	if !w.Show || !w.Fresh || w.DataFixed {
		t.Fatalf("welcome: %+v", w)
	}
	st, _ := a.Status()
	if !st.Welcome || !st.WelcomeFresh || len(st.NewViewers) != 0 {
		t.Fatalf("status: %+v", st)
	}
	// setupPending is saved at once, so closing before Start brings the
	// guide back.
	if s, _ := settings.Load(filepath.Join(dir, "state")); !s.SetupPending {
		t.Fatal("setupPending was not saved")
	}
	if a.autoDue(time.Now().Add(time.Hour)) {
		t.Fatal("an automatic update would run while the guide is open")
	}
	if err := a.CloseWelcome(); err == nil {
		t.Fatal("a first setup was closed without Start")
	}
	v := a.Viewers(true)
	if v.Found != 1 || len(v.Viewers[0].Avatars) != 2 {
		t.Fatalf("viewers: %+v", v)
	}
	newData := filepath.Join(dir, "My archive")
	res, err := a.FinishSetup(SetupChoices{Viewers: []string{"firestorm_x64"}, Off: []string{"orla_penhallow"}, DataDir: newData, Theme: "plum"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Folders != 1 || res.On != 1 || res.Off != 1 || !res.Reading {
		t.Fatalf("start: %+v", res)
	}
	wait(t, a)
	if avHits(t, a, "lantern", nil) != 1 || avHits(t, a, "teapot", a.HiddenAvatars()) != 0 {
		t.Fatal("the ticked avatar was not read, or the unticked one was")
	}
	h, _ := a.avatarHistory()
	if len(h) != 0 {
		t.Fatalf("the starting list made Change History entries: %+v", h)
	}
	if hidden := a.HiddenAvatars(); len(hidden) != 1 || hidden[0] != "orla_penhallow" {
		t.Fatalf("hidden: %v", hidden)
	}
	cfg := a.Config()
	if cfg.DataDir != newData || cfg.Settings.Theme != "plum" || !cfg.Settings.LogRootsChosen || cfg.Settings.SetupPending || len(cfg.Settings.ViewersSeen) != 1 {
		t.Fatalf("settings: %+v", cfg.Settings)
	}
	if _, err := os.Stat(filepath.Join(dir, "Documents", "Keepsake")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the empty default archive folder was left behind")
	}
	if w := a.Welcome(); w.Show || w.Fresh {
		t.Fatalf("still open: %+v", w)
	}
	if s, _ := settings.Load(filepath.Join(dir, "state")); s.SetupPending || s.DataDir != newData {
		t.Fatalf("saved: %+v", s)
	}
}

// An archive already in the chosen folder is asked about first, and only
// used on Yes.
func TestWelcomeExistingArchive(t *testing.T) {
	dir, _, a := freshSetup(t, map[string]string{"wren_holloway": "lantern"})
	other := filepath.Join(dir, "Shared", "Keepsake")
	nb := filepath.Join(other, "notebooks", "attic-box-0001")
	os.MkdirAll(nb, 0o755)
	os.WriteFile(filepath.Join(nb, "manifest.json"), []byte(`{"name":"attic-box"}`), 0o644)
	if chk, err := a.CheckArchiveFolder(other); err != nil || !chk.Archive {
		t.Fatalf("check: %+v %v", chk, err)
	}
	if _, err := a.FinishSetup(SetupChoices{Viewers: []string{"firestorm_x64"}, DataDir: other}); !errors.Is(err, ErrExistingArchive) {
		t.Fatalf("not asked first: %v", err)
	}
	if a.Config().DataDir == other || !a.Welcome().Show {
		t.Fatal("the existing archive was used before Yes")
	}
	before, _ := os.ReadFile(filepath.Join(nb, "manifest.json"))
	if _, err := a.FinishSetup(SetupChoices{Viewers: []string{"firestorm_x64"}, DataDir: other, UseExisting: true}); err != nil {
		t.Fatal(err)
	}
	wait(t, a)
	after, _ := os.ReadFile(filepath.Join(nb, "manifest.json"))
	if a.Config().DataDir != other || string(before) != string(after) {
		t.Fatal("the existing archive was not used, or the other computer's notebook was changed")
	}
}

// Skipping every step keeps the defaults: every readable viewer folder and
// every avatar, the default archive folder.
func TestWelcomeSkipEverything(t *testing.T) {
	_, _, a := freshSetup(t, map[string]string{"wren_holloway": "lantern", "orla_penhallow": "teapot"})
	data := a.Config().DataDir
	if _, err := a.FinishSetup(SetupChoices{Viewers: []string{"firestorm_x64"}}); err != nil {
		t.Fatal(err)
	}
	wait(t, a)
	if a.Config().DataDir != data || avHits(t, a, "lantern", nil) != 1 || avHits(t, a, "teapot", nil) != 1 {
		t.Fatal("defaults not kept")
	}
	if _, err := a.FinishSetup(SetupChoices{Viewers: []string{"nothing-like-it"}}); err == nil {
		t.Fatal("an unknown viewer was accepted")
	}
}

// Every avatar unticked is refused: Keepsake needs one to read.
func TestWelcomeNotEveryAvatarOff(t *testing.T) {
	_, _, a := freshSetup(t, map[string]string{"wren_holloway": "lantern"})
	if _, err := a.FinishSetup(SetupChoices{Viewers: []string{"firestorm_x64"}, Off: []string{"wren_holloway"}, Theme: "plum"}); err == nil {
		t.Fatal("every avatar off was accepted")
	}
	// Refused before anything was saved: still a setup to finish, no list.
	if c := a.Config(); !c.Settings.SetupPending || c.Settings.Theme == "plum" || c.Settings.LogRootsChosen {
		t.Fatalf("saved before refusing: %+v", c.Settings)
	}
	if !a.Welcome().Show || a.loadAvatars().have {
		t.Fatal("the guide closed or the avatar list was made")
	}
}

// An existing install never sees the guide; Run setup again opens it with
// the current choices, can be left, and switches avatars as Settings does
// (one Change History entry each).
func TestWelcomeRunAgain(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "base")
	fs := filepath.Join(base, "Firestorm_x64")
	avatarLogs(t, fs, map[string]string{"wren_holloway": "lantern", "orla_penhallow": "teapot"})
	a, err := Open(Config{LogRoots: []string{fs}, DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state"),
		ViewerBases: []string{base}, Settings: settings.Settings{LogRoots: []string{fs}, LogRootsChosen: true}, Locked: map[string]string{}})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if a.Welcome().Show {
		t.Fatal("an existing install saw the guide")
	}
	a.StartUpdate(true)
	wait(t, a)
	a.OpenWelcome()
	w := a.Welcome()
	if !w.Show || w.Fresh || !w.DataFixed || len(w.LogRoots) != 1 {
		t.Fatalf("run again: %+v", w)
	}
	if err := a.CloseWelcome(); err != nil || a.Welcome().Show {
		t.Fatal("could not leave")
	}
	a.OpenWelcome()
	if _, err := a.FinishSetup(SetupChoices{Viewers: []string{"firestorm_x64"}, DataDir: filepath.Join(dir, "elsewhere")}); err == nil {
		t.Fatal("an archive in use was switched without a move")
	}
	if _, err := a.FinishSetup(SetupChoices{Viewers: []string{"firestorm_x64"}, Off: []string{"orla_penhallow"}}); err != nil {
		t.Fatal(err)
	}
	wait(t, a)
	h, _ := a.avatarHistory()
	if len(h) != 1 || h[0].Name != "orla_penhallow" || h[0].To != "off" {
		t.Fatalf("history: %+v", h)
	}
}

// -welcome forces the guide on an existing install, which is then not a
// first setup.
func TestWelcomeForced(t *testing.T) {
	dir := t.TempDir()
	a, err := Open(Config{DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state"), ForceWelcome: true})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if w := a.Welcome(); !w.Show || w.Fresh {
		t.Fatalf("%+v", w)
	}
	if _, err := os.Stat(filepath.Join(dir, "state", settings.FileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("-welcome wrote the settings before Start")
	}
}

// The new keys round-trip, and a Keepsake from before v0.21.1 reads a file
// that has them: settings.Load uses plain json.Unmarshal, which skips keys
// it does not know, and avatars.json's startOff is skipped the same way.
func TestNewKeysRoundTripAndOlder(t *testing.T) {
	dir := t.TempDir()
	in := settings.Settings{ViewersSeen: []string{"/made/up/Firestorm_x64"}, SetupPending: true, Theme: "plum"}
	if err := in.Save(dir); err != nil {
		t.Fatal(err)
	}
	out, err := settings.Load(dir)
	if err != nil || len(out.ViewersSeen) != 1 || !out.SetupPending || out.Theme != "plum" {
		t.Fatalf("%+v %v", out, err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, settings.FileName))
	// What v0.21.0 knew of these: the fields it had, and none of the new.
	var older struct {
		Theme    string   `json:"theme"`
		LogRoots []string `json:"logRoots"`
	}
	if err := json.Unmarshal(b, &older); err != nil || older.Theme != "plum" {
		t.Fatalf("an older Keepsake could not read it: %v", err)
	}
	var olderAvatars struct {
		Version int               `json:"version"`
		Start   map[string]string `json:"start"`
		Entries []avatarEntry     `json:"entries"`
	}
	f := avatarsFile{Version: 1, Start: map[string]string{"wren_holloway": "wren_holloway"}, StartOff: map[string]string{"orla_penhallow": "orla_penhallow"}}
	ab, _ := json.Marshal(f)
	if err := json.Unmarshal(ab, &olderAvatars); err != nil || len(olderAvatars.Start) != 1 {
		t.Fatalf("an older Keepsake could not read avatars.json: %v", err)
	}
	// To the new one, startOff is OFF; to the old one it is simply new
	// (not on its list), so its bell asks before reading it.
	st := deriveAvatars(f)
	if !st.isOff("orla_penhallow") || !st.isOn("wren_holloway") {
		t.Fatalf("%+v", st)
	}
}

// A backup folder that can't be used is refused after the avatars are
// saved, so the unticked avatar is never read by the first check.
func TestWelcomeBadBackupKeepsAvatarsOff(t *testing.T) {
	_, _, a := freshSetup(t, map[string]string{"wren_holloway": "lantern", "orla_penhallow": "teapot"})
	a.Viewers(true)
	if _, err := a.FinishSetup(SetupChoices{Viewers: []string{"firestorm_x64"}, Off: []string{"orla_penhallow"}, BackupDir: "not a whole path"}); err == nil {
		t.Fatal("a relative backup folder was accepted")
	}
	a.StartUpdate(true)
	wait(t, a)
	if avHits(t, a, "teapot", nil) != 0 || avHits(t, a, "lantern", nil) != 1 {
		t.Fatal("the unticked avatar was read after the backup folder was refused")
	}
}

// The guide's extra folders (v0.22.1) come from Find my chat logs myself,
// so they are read with their subfolders: an account folder whose chats
// are only in chat_logs\<grid> is found and its avatar ticked. A chat log
// folder already read flat stays flat when Run setup again lists it.
func TestWelcomeExtraFolderReadDeep(t *testing.T) {
	dir, _, a := freshSetup(t, map[string]string{"wren_holloway": "lantern"})
	key := "4b5c6d7e-8f90-4a1b-9c2d-3e4f5a6b7c8d"
	p := filepath.Join(dir, "elsewhere", key, "chat_logs", "secondlife", "Juno Brightwell.txt")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("[2026/12/03 10:00] Juno Brightwell: deep-extra harbour\n"), 0o644)
	extra := filepath.Join(dir, "elsewhere")
	if fa, err := a.LookInFolder(extra); err != nil || len(fa.Avatars) != 1 || fa.Avatars[0].Files != 1 {
		t.Fatalf("look: %+v %v", fa, err)
	}
	if _, err := a.FinishSetup(SetupChoices{Viewers: []string{"firestorm_x64"}, Extra: []string{extra}}); err != nil {
		t.Fatal(err)
	}
	wait(t, a)
	cfg := a.Config()
	fs := cfg.LogRoots[0]
	if !cfg.deep(extra) || cfg.deep(fs) || len(cfg.Settings.DeepLogRoots) != 1 {
		t.Fatalf("deep: %v %v %v", cfg.deep(extra), cfg.deep(fs), cfg.Settings.DeepLogRoots)
	}
	if st := wait(t, a); st.Stats.Lines != 2 {
		t.Fatalf("want both avatars' lines read, got %d", st.Stats.Lines)
	}
	// Run setup again with the Firestorm folder listed as an extra folder:
	// it stays flat.
	a.OpenWelcome()
	if _, err := a.FinishSetup(SetupChoices{Extra: []string{fs, extra}}); err != nil {
		t.Fatal(err)
	}
	if cfg := a.Config(); cfg.deep(fs) || !cfg.deep(extra) {
		t.Fatalf("after Run setup again: %v", cfg.Settings.DeepLogRoots)
	}
}
