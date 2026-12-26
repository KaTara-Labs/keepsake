package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepsake/internal/index"
	"keepsake/internal/relocate"
	"keepsake/internal/settings"
)

// filled opens an app on the made-up logs in throwaway folders and runs a
// first update.
func filled(t *testing.T) (*App, string) {
	t.Helper()
	dir := t.TempDir()
	logs, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "logs"))
	a, err := Open(Config{LogRoots: []string{logs}, DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.StartUpdate(true)
	if st := wait(t, a); st.Stats.Lines == 0 {
		t.Fatal("nothing archived")
	}
	return a, dir
}

// waitJob waits for a move or rebuild and returns how it ended.
func waitJob(t *testing.T, a *App) *JobResult {
	t.Helper()
	wait(t, a)
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.result
}

// results is what a few searches find, to compare before and after.
func results(t *testing.T, a *App) string {
	t.Helper()
	var b strings.Builder
	for _, q := range []string{"the", "lighthouse", "from:Maple", "/b[o0]ots/"} {
		res, _, err := a.Index().Search(context.Background(), q, index.Filters{}, 0, 200)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range res.Lines {
			b.WriteString(l.Chat + "|" + l.Stamp + "|" + l.Text + "\n")
		}
	}
	return b.String()
}

func TestMoveData(t *testing.T) {
	a, dir := filled(t)
	want := results(t, a)
	old := a.Config().DataDir
	to := filepath.Join(dir, "elsewhere", "archive")
	os.Mkdir(filepath.Dir(to), 0o755)
	if err := a.StartMove(MoveData, to, false); err != nil {
		t.Fatal(err)
	}
	r := waitJob(t, a)
	if !r.OK || !r.OldKept {
		t.Fatalf("move failed: %+v", r)
	}
	if a.Config().DataDir != to {
		t.Fatal("not switched")
	}
	if _, err := os.Stat(filepath.Join(to, relocate.Marker)); err == nil {
		t.Error("marker left after a finished move")
	}
	if _, err := os.Stat(filepath.Join(old, "notebooks")); err != nil {
		t.Error("the old archive must be left in place")
	}
	s, _ := settings.Load(a.Config().StateDir)
	if s.DataDir != to {
		t.Error("the new folder was not saved")
	}
	if got := results(t, a); got != want {
		t.Error("results changed after moving the archive")
	}
	// New lines now go to the new place, and nothing is read twice.
	a.StartUpdate(true)
	if st := wait(t, a); st.Last.LinesAdded != 0 || st.Last.Error != "" {
		t.Errorf("after the move an update should find nothing new: %+v", st.Last)
	}
	if got := results(t, a); got != want {
		t.Error("results changed after updating from the new archive")
	}
}

func TestMoveIndexAndCancel(t *testing.T) {
	a, dir := filled(t)
	want := results(t, a)
	oldPath := a.Index().Path()

	// Cancel: pressed straight away, so the copy never finishes.
	to := filepath.Join(dir, "index here")
	if err := a.StartMove(MoveIndex, to, false); err != nil {
		t.Fatal(err)
	}
	a.Stop()
	r := waitJob(t, a)
	if r.OK && !r.Cancelled {
		// The made-up index is tiny and may finish before Stop; then it
		// must have moved properly, which the next part checks anyway.
		t.Log("copy finished before cancel")
	}
	if r.Cancelled {
		if a.Index().Path() != oldPath {
			t.Fatal("a cancelled move must keep the old index")
		}
		if _, err := os.Stat(to); !errors.Is(err, os.ErrNotExist) {
			t.Error("a cancelled move must remove what it wrote")
		}
		if got := results(t, a); got != want {
			t.Error("results changed after a cancelled move")
		}
		if err := a.StartMove(MoveIndex, to, false); err != nil {
			t.Fatal(err)
		}
		if r = waitJob(t, a); !r.OK {
			t.Fatalf("move failed: %+v", r)
		}
	}
	if a.Index().Path() != filepath.Join(to, index.FileName) {
		t.Fatalf("index not switched: %s", a.Index().Path())
	}
	if _, err := os.Stat(oldPath); !errors.Is(err, os.ErrNotExist) {
		t.Error("the old index files should be removed once the switch is saved")
	}
	if got := results(t, a); got != want {
		t.Error("results changed after moving the index")
	}
	if !a.Index().Built() {
		t.Error("the moved index should still count as built")
	}
	// And it survives a restart from the saved settings.
	cfg := a.Config()
	a.Close()
	s, _ := settings.Load(cfg.StateDir)
	b, err := Open(Config{LogRoots: cfg.LogRoots, DataDir: cfg.DataDir, StateDir: cfg.StateDir, IndexDir: s.IndexDir})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if got := results(t, b); got != want || b.Index().Created {
		t.Error("the moved index was not picked up after a restart")
	}
	a.ix = b.ix // so the cleanup closes something open
}

// The copy itself stops when cancelled, and removes its partial file.
func TestIndexCopyCancelled(t *testing.T) {
	a, dir := filled(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	dst := filepath.Join(dir, "copy.db")
	if err := a.Index().CopyTo(ctx, dst); err == nil {
		t.Fatal("a cancelled copy should fail")
	}
	if _, err := os.Stat(dst); !errors.Is(err, os.ErrNotExist) {
		t.Error("partial copy left behind")
	}
}

func TestCloudNeedsConfirmForIndex(t *testing.T) {
	a, dir := filled(t)
	to := filepath.Join(dir, "Dropbox", "Keepsake index")
	os.MkdirAll(filepath.Dir(to), 0o755)
	var ce *CloudError
	if err := a.StartMove(MoveIndex, to, false); !errors.As(err, &ce) || ce.Service != "Dropbox" {
		t.Fatalf("want a cloud warning, got %v", err)
	}
	if err := a.StartMove(MoveIdentity, to, false); !errors.As(err, &ce) {
		t.Fatalf("the identity needs the warning too, got %v", err)
	}
	// The archive should not sync either (v0.99.14), but may after a yes.
	from, data := a.Config().DataDir, filepath.Join(dir, "Dropbox", "Keepsake")
	if err := a.StartMove(MoveData, data, false); !errors.As(err, &ce) || a.Config().DataDir != from {
		t.Fatalf("the archive needs the warning too, got %v", err)
	}
	if err := a.StartMove(MoveData, data, true); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, a); !r.OK {
		t.Fatal(r.Error)
	}
	if err := a.StartMove(MoveIndex, to, true); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, a); !r.OK {
		t.Fatal(r.Error)
	}
}

func TestMoveIdentity(t *testing.T) {
	a, dir := filled(t)
	to := filepath.Join(dir, "id")
	if err := a.StartMove(MoveIdentity, to, false); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, a); !r.OK {
		t.Fatal(r.Error)
	}
	cfg := a.Config()
	if cfg.identityDir() != to {
		t.Fatal("not switched")
	}
	b, _ := os.ReadFile(filepath.Join(to, identityFile))
	if !strings.Contains(string(b), a.Computer.ID) {
		t.Error("identity not copied")
	}
	// Reopening from the new place keeps the same computer, so it keeps
	// writing its own notebook.
	a.Close()
	b2, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if b2.Computer.ID != a.Computer.ID {
		t.Error("moving the identity must not change the computer")
	}
	a.ix = b2.ix
}

func TestMoveRefusals(t *testing.T) {
	a, dir := filled(t)
	cfg := a.Config()
	if err := a.StartMove(MoveIndex, filepath.Join(cfg.DataDir, "idx"), false); err == nil {
		t.Error("the index must not go into the archive")
	}
	// The refusal names the settings folder, the one the Settings screen
	// shows, not the computer ID folder most people never moved (v0.5.0
	// Windows test, note 2). Repeated because the check walks a map.
	for range 20 {
		err := a.StartMove(MoveData, filepath.Join(cfg.StateDir, "data"), false)
		if err == nil || err.Error() != "keep it apart from the settings folder; one cannot be inside the other" {
			t.Fatalf("the archive must not go into the settings folder, and should say so plainly: %v", err)
		}
	}
	a.cfg.Locked = map[string]string{"data": "-data"}
	if err := a.StartMove(MoveData, filepath.Join(dir, "x"), false); err == nil || !strings.Contains(err.Error(), "-data") {
		t.Errorf("a folder fixed by an option should not move: %v", err)
	}
	a.StartUpdate(true)
	if err := a.StartMove(MoveIndex, filepath.Join(dir, "y"), false); !errors.Is(err, ErrBusy) && err != nil {
		t.Errorf("want busy or a finished update, got %v", err)
	}
	wait(t, a)
}

// The Settings button and -rebuild share Rebuild; the results must match.
func TestRebuildButton(t *testing.T) {
	a, _ := filled(t)
	want := results(t, a)
	if err := a.StartRebuild(); err != nil {
		t.Fatal(err)
	}
	r := waitJob(t, a)
	if r == nil || r.Job != "rebuild" || !r.OK {
		t.Fatalf("rebuild result: %+v", r)
	}
	if got := results(t, a); got != want {
		t.Error("results differ after a rebuild")
	}
	st, _ := a.Status()
	if st.Building || st.Last.Files != 0 {
		t.Errorf("rebuild should finish from the archive alone: %+v", st.Last)
	}
}

func TestLogFolders(t *testing.T) {
	a, dir := filled(t)
	// No folder was ever chosen: the one in use is the default, and the
	// page labels it so.
	if v, _ := a.Settings(); len(v.Logs) != 1 || !v.Logs[0].Default {
		t.Errorf("an unchosen folder should be marked as the default: %+v", v.Logs)
	}
	extra := filepath.Join(dir, "more logs")
	os.Mkdir(extra, 0o755)
	if _, err := a.AddLogFolder(extra, false); err != nil {
		t.Fatal(err)
	}
	if v, _ := a.Settings(); v.Logs[0].Default || v.Logs[1].Default {
		t.Errorf("once folders are chosen none is the default: %+v", v.Logs)
	}
	if _, err := a.AddLogFolder(extra, false); err == nil {
		t.Error("adding the same folder twice should be refused")
	}
	if _, err := a.AddLogFolder(filepath.Join(dir, "nope"), false); err == nil {
		t.Error("a missing folder should be refused")
	}
	if _, err := a.AddLogFolder(a.Config().DataDir, false); err == nil {
		t.Error("the archive is not a log folder")
	}
	s, _ := settings.Load(a.Config().StateDir)
	if !s.LogRootsChosen || len(s.LogRoots) != 2 {
		t.Errorf("not saved: %+v", s)
	}
	before, _ := a.Status()
	if err := a.RemoveLogFolder(a.Config().LogRoots[0]); err != nil {
		t.Fatal(err)
	}
	after, _ := a.Status()
	if after.Stats.Lines != before.Stats.Lines {
		t.Error("removing a log folder must keep everything already archived")
	}
	a.cfg.Locked = map[string]string{"logs": "-logs"}
	if _, err := a.AddLogFolder(extra, false); err == nil {
		t.Error("folders fixed by -logs should not change")
	}
}

func TestPrefsAndSizeWatch(t *testing.T) {
	a, _ := filled(t)
	if err := a.SetPrefs(Prefs{TextSize: "large", Theme: "light", NoticeMB: 5, WarnMB: 2}); err == nil {
		t.Error("warning below notice should be refused")
	}
	if err := a.SetPrefs(Prefs{TextSize: "large", Theme: "light", NoticeMB: 1, WarnMB: 2}); err != nil {
		t.Fatal(err)
	}
	st, _ := a.Status()
	if st.TextSize != "large" || st.Theme != "light" || st.Watch == nil || st.Watch.Bytes == 0 || st.Watch.Notice != 1<<20 {
		t.Errorf("status = %+v %+v", st, st.Watch)
	}
	if st.Watch.Level != "" {
		t.Error("a small local archive needs no warning")
	}
}

func TestSizeLevels(t *testing.T) {
	a, dir := filled(t)
	cfg := a.Config()
	cfg.DataDir = filepath.Join(dir, "OneDrive", "Keepsake")
	os.MkdirAll(cfg.DataDir, 0o755)
	os.WriteFile(filepath.Join(cfg.DataDir, "big"), make([]byte, 3<<20), 0o644)
	for _, c := range []struct {
		notice, warn int
		want         string
	}{{1, 2, "warning"}, {1, 10, "notice"}, {10, 20, ""}} {
		cfg.Settings.NoticeMB, cfg.Settings.WarnMB = c.notice, c.warn
		if w := a.checkSize(cfg); w.Level != c.want || w.Cloud != "OneDrive" {
			t.Errorf("levels %d/%d: got %q in %q", c.notice, c.warn, w.Level, w.Cloud)
		}
	}
	cfg.DataDir = filepath.Join(dir, "local")
	os.MkdirAll(cfg.DataDir, 0o755)
	os.WriteFile(filepath.Join(cfg.DataDir, "big"), make([]byte, 3<<20), 0o644)
	cfg.Settings.NoticeMB, cfg.Settings.WarnMB = 1, 2
	if w := a.checkSize(cfg); w.Level != "disk" {
		t.Errorf("a big local folder gets the soft note, got %q", w.Level)
	}
}

func TestGrowth(t *testing.T) {
	home := t.TempDir()
	day := time.Date(2026, 10, 1, 12, 0, 0, 0, time.Local)
	if g := recordSize(home, 100, day); g != nil {
		t.Error("no growth on the first day")
	}
	recordSize(home, 150, day.AddDate(0, 0, 10))
	if g := recordSize(home, 400, day.AddDate(0, 0, 20)); g == nil || g.Bytes != 300 || g.Days != 20 {
		t.Errorf("growth since the oldest day: %+v", g)
	}
	if g := recordSize(home, 1000, day.AddDate(0, 0, 45)); g == nil || g.Bytes != 850 || g.Days != 35 {
		t.Errorf("growth over about a month: %+v", g)
	}
}

// TestSettingsOpen: the Settings sections left open (v0.23.3) are kept in
// the settings file, sorted and once each; the Danger zone never is; a
// list that is not section ids, or too long, is refused and changes
// nothing; an empty list writes nothing.
func TestSettingsOpen(t *testing.T) {
	a := openSettingsApp(t)
	if err := a.SetSettingsOpen([]string{"sec-logs", "privacy", "sec-danger", "sec-logs"}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(a.Page().SettingsOpen, ","); got != "privacy,sec-logs" {
		t.Errorf("kept %q", got)
	}
	s, err := settings.Load(a.Config().StateDir)
	if err != nil || strings.Join(s.SettingsOpen, ",") != "privacy,sec-logs" {
		t.Errorf("settings file: %v %v", s.SettingsOpen, err)
	}
	for _, bad := range [][]string{{"../x"}, {"Sec-Logs"}, {"sec logs"}, {""}, make([]string, MaxOpenSections+1)} {
		if err := a.SetSettingsOpen(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if got := strings.Join(a.Page().SettingsOpen, ","); got != "privacy,sec-logs" {
		t.Errorf("a refused list changed it: %q", got)
	}
	if err := a.SetSettingsOpen([]string{"sec-danger"}); err != nil || a.Page().SettingsOpen == nil || len(a.Page().SettingsOpen) != 0 {
		t.Errorf("only the Danger zone: %v %v", a.Page().SettingsOpen, err)
	}
	s, _ = settings.Load(a.Config().StateDir)
	if s.SettingsOpen != nil {
		t.Errorf("an empty list was written: %v", s.SettingsOpen)
	}
}

// openSettingsApp opens an app on throwaway folders, reading nothing.
func openSettingsApp(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	a, err := Open(Config{DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state"),
		DefaultDataDir: filepath.Join(dir, "data"), Settings: settings.Settings{AutoUpdate: "off"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	return a
}
