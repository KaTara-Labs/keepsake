package app

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/index"
	"keepsake/internal/reset"
	"keepsake/internal/settings"
)

// tree fingerprints every file under root, by path relative to it.
func tree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			h := sha256.Sum256(b)
			r, _ := filepath.Rel(root, p)
			out[filepath.ToSlash(r)] = hex.EncodeToString(h[:])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sameTree(t *testing.T, what string, before, after map[string]string) {
	t.Helper()
	if len(before) != len(after) {
		t.Errorf("%s: %d files before, %d after", what, len(before), len(after))
	}
	for k, v := range before {
		if after[k] != v {
			t.Errorf("%s: %s changed or went missing", what, k)
		}
	}
}

// openReset opens an app on a copy of the made-up logs with a backup made,
// another computer's notebook in the shared archive and some files of the
// user's own beside the archive. Defaults point at throwaway folders too.
func openReset(t *testing.T) (*App, string, string) {
	t.Helper()
	dir := t.TempDir()
	logs := copyLogs(t)
	a, err := Open(Config{
		LogRoots: []string{logs}, DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state"),
		DefaultDataDir: filepath.Join(dir, "default-archive"), DefaultLogRoots: []string{logs},
		Settings: settings.Settings{AutoUpdate: "off"},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.StartUpdate(true)
	wait(t, a)
	os.MkdirAll(filepath.Join(dir, "usb"), 0o755)
	if _, err := a.SetBackupFolder(filepath.Join(dir, "usb", "backup"), false); err != nil {
		t.Fatal(err)
	}
	if err := a.StartBackup(false); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, a); !r.OK {
		t.Fatalf("backup: %+v", r)
	}
	if err := a.SetPrefs(Prefs{TextSize: "large", Theme: "light", NoticeMB: 10, WarnMB: 20}); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "data", "notebooks", "willow-laptop-99887766")
	os.MkdirAll(other, 0o755)
	os.WriteFile(filepath.Join(other, "manifest.json"), []byte(`{"computer":"willow-laptop-99887766","name":"Willow laptop","files":{}}`), 0o644)
	os.MkdirAll(filepath.Join(dir, "data", "backup"), 0o755)
	os.WriteFile(filepath.Join(dir, "data", "backup", "old copy.txt"), []byte("a backup made by hand inside the archive folder"), 0o644)
	os.WriteFile(filepath.Join(a.nb.Dir(), "my notes.txt"), []byte("the user's own file"), 0o644)
	return a, dir, logs
}

// The confirmation box's list comes from Keepsake's own names, and the
// word must be typed exactly before anything happens.
func TestResetPreviewAndWord(t *testing.T) {
	a, _, _ := openReset(t)
	v, err := a.PreviewReset(reset.Everything)
	if err != nil || v.Refused != "" {
		t.Fatalf("preview: %v %q", err, v.Refused)
	}
	if v.Files == 0 || v.Backup == nil || v.BackupFolder == "" || len(v.LeftAlone) != 1 || v.Kept != 1 {
		t.Errorf("preview: %+v", v)
	}
	if _, err := a.PreviewReset("all"); err == nil {
		t.Error("unknown level accepted")
	}
	before := tree(t, a.Config().DataDir)
	for _, word := range []string{"", "delete", "DELETE", "Delete ", " Delete", "Deleted"} {
		if err := a.StartReset(reset.Everything, word); err == nil || !strings.Contains(err.Error(), "Nothing was deleted") {
			t.Errorf("word %q: %v", word, err)
		}
	}
	sameTree(t, "archive after wrong words", before, tree(t, a.Config().DataDir))
}

// Reset settings: the settings go back to their defaults, except where
// the archive, index and computer ID are. The archive and index stay.
func TestResetSettings(t *testing.T) {
	a, dir, logs := openReset(t)
	a.SetBackupEvery("7d")
	a.SetPinnedFolded(true)                                        // Travel's Pinned group folded (v0.19.0)
	a.SetSettingsOpen([]string{"sec-backup"})                      // a Settings section left open (v0.23.3)
	a.switchTo(func(c *Config) { c.Settings.DataDir = c.DataDir }) // as if chosen in Settings
	data := tree(t, filepath.Join(dir, "data"))
	lines := hits(t, a, "lighthouse")

	if v, _ := a.PreviewReset(reset.Settings); v.Files != 1 || !v.KeepPlaces {
		t.Fatalf("preview: %+v", v)
	}
	if err := a.StartReset(reset.Settings, ConfirmWord); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, a); !r.OK || r.Reset == nil || r.Reset.Deleted != 1 {
		t.Fatalf("reset: %+v", r)
	}
	s, err := settings.Load(filepath.Join(dir, "state"))
	if err != nil {
		t.Fatal(err)
	}
	want := settings.Settings{DataDir: a.Config().DataDir}
	if s.DataDir != want.DataDir || s.Theme != "" || s.BackupDir != "" || s.BackupEvery != "" || s.NoticeMB != 0 || s.TravelPinnedFolded || len(s.SettingsOpen) != 0 {
		t.Errorf("saved settings after reset: %+v", s)
	}
	cfg := a.Config()
	if a.Page().PinnedFolded {
		t.Error("Travel's Pinned group still folded after reset")
	}
	if len(a.Page().SettingsOpen) != 0 {
		t.Error("Settings sections still kept open after reset")
	}
	if cfg.Settings.Look() != "katara" || cfg.Settings.BackupDir != "" || len(cfg.LogRoots) != 1 || cfg.LogRoots[0] != logs {
		t.Errorf("settings in use after reset: %+v %v", cfg.Settings, cfg.LogRoots)
	}
	sameTree(t, "archive", data, tree(t, filepath.Join(dir, "data")))
	if got := hits(t, a, "lighthouse"); got != lines {
		t.Errorf("search after reset: %d, want %d", got, lines)
	}
}

// With every folder in its default place, Reset settings still keeps what
// else it promises to (v1.2.2): the old copies Clean up lists. With nothing
// to keep, the settings file goes.
func TestResetKeepsWithoutPlaces(t *testing.T) {
	for _, old := range []bool{true, false} {
		a, dir, _ := openReset(t)
		if old {
			rec := settings.OldArchive{ID: "oc1", Path: filepath.Join(dir, "old archive"), MovedAt: time.Now()}
			if err := a.switchTo(func(c *Config) { c.Settings.OldArchives = []settings.OldArchive{rec} }); err != nil {
				t.Fatal(err)
			}
		}
		if v, _ := a.PreviewReset(reset.Settings); v.Files != 1 || v.KeepPlaces {
			t.Fatalf("old copy %v: preview: %+v", old, v)
		}
		if err := a.StartReset(reset.Settings, ConfirmWord); err != nil {
			t.Fatal(err)
		}
		if r := waitJob(t, a); !r.OK || r.Reset == nil || r.Reset.Deleted != 1 {
			t.Fatalf("old copy %v: reset: %+v", old, r)
		}
		_, err := os.Stat(filepath.Join(dir, "state", settings.FileName))
		if old != (err == nil) {
			t.Fatalf("old copy %v: settings file after reset: %v", old, err)
		}
		s := reopen(t, a).Config().Settings
		if (len(s.OldArchives) == 1) != old || s.Theme != "" || s.BackupDir != "" {
			t.Fatalf("old copy %v: the next start has %+v", old, s)
		}
	}
}

// Delete search index: only the index goes; it is built again from the
// archive, with the same results.
func TestDeleteSearchIndex(t *testing.T) {
	a, dir, _ := openReset(t)
	before := results(t, a)
	data := tree(t, filepath.Join(dir, "data"))
	settingsBefore := tree(t, filepath.Join(dir, "state"))
	if err := a.StartReset(reset.Index, ConfirmWord); err != nil {
		t.Fatal(err)
	}
	r := waitJob(t, a)
	if !r.OK || r.Reset == nil || r.Reset.Deleted < 1 || !r.Reset.Rebuilding {
		t.Fatalf("delete index: %+v %+v", r, r.Reset)
	}
	if got := results(t, a); got != before {
		t.Error("search results differ after the index was rebuilt")
	}
	sameTree(t, "archive", data, tree(t, filepath.Join(dir, "data")))
	after := tree(t, filepath.Join(dir, "state"))
	for _, f := range []string{settings.FileName, identityFile} {
		if after[f] != settingsBefore[f] {
			t.Errorf("%s changed", f)
		}
	}
}

// Delete everything: this computer's archive, the index, the settings and
// the computer ID go; other computers' notebooks, the user's own files,
// the chat logs and the backup stay byte for byte. Keepsake is then as on
// a first launch, reads nothing until Check for new chats, and Check for new chats builds a
// correct archive again from the logs.
func TestDeleteEverything(t *testing.T) {
	a, dir, logs := openReset(t)
	before := results(t, a)
	oldID, oldNb := a.Computer.ID, a.nb.Dir()
	logsBefore := tree(t, logs)
	backupBefore := tree(t, filepath.Join(dir, "usb"))
	otherBefore := tree(t, filepath.Join(dir, "data", "notebooks", "willow-laptop-99887766"))
	handBefore := tree(t, filepath.Join(dir, "data", "backup"))

	if err := a.StartReset(reset.Everything, ConfirmWord); err != nil {
		t.Fatal(err)
	}
	r := waitJob(t, a)
	if !r.OK || r.Reset == nil || r.Reset.Deleted < 5 || r.Reset.Left != 0 {
		t.Fatalf("delete everything: %+v %+v", r, r.Reset)
	}
	sameTree(t, "chat logs", logsBefore, tree(t, logs))
	sameTree(t, "backup folder", backupBefore, tree(t, filepath.Join(dir, "usb")))
	sameTree(t, "other computer", otherBefore, tree(t, filepath.Join(dir, "data", "notebooks", "willow-laptop-99887766")))
	sameTree(t, "hand-made backup inside the archive folder", handBefore, tree(t, filepath.Join(dir, "data", "backup")))
	left := tree(t, oldNb)
	if len(left) != 1 || left["my notes.txt"] == "" {
		t.Errorf("old notebook folder should hold only the user's own file now: %v", left)
	}
	if _, err := os.Stat(filepath.Join(dir, "state", settings.FileName)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("settings file: %v", err)
	}

	// First-run state: new computer, default archive folder, empty index,
	// nothing read by itself.
	st, err := a.Status()
	if err != nil {
		t.Fatal(err)
	}
	cfg := a.Config()
	if a.Computer.ID == oldID || cfg.DataDir != filepath.Join(dir, "default-archive") || st.Stats.Lines != 0 || !st.Fresh || !st.AutoPaused {
		t.Errorf("after delete: id %s (old %s), data %s, lines %d, fresh %v, paused %v", a.Computer.ID, oldID, cfg.DataDir, st.Stats.Lines, st.Fresh, st.AutoPaused)
	}
	if cfg.Settings.BackupDir != "" || cfg.Settings.Look() != "katara" {
		t.Errorf("settings in use: %+v", cfg.Settings)
	}
	if a.startAuto(time.Now().AddDate(1, 0, 0)) {
		t.Error("an automatic update started after Delete everything")
	}

	// Check for new chats rebuilds a correct archive from the logs.
	a.StartUpdate(true)
	if st := wait(t, a); st.Fresh || st.Stats.Lines == 0 {
		t.Fatalf("after Check for new chats: %+v", st)
	}
	if got := results(t, a); got != before {
		t.Error("the archive rebuilt from the logs gives different search results")
	}
	chunks := 0
	entries, _ := os.ReadDir(a.nb.Dir())
	for _, e := range entries {
		if archive.IsChunk(e.Name()) {
			chunks++
		}
	}
	if chunks == 0 || !strings.HasPrefix(a.nb.Dir(), filepath.Join(dir, "default-archive")) {
		t.Errorf("new archive: %d chunks in %s", chunks, a.nb.Dir())
	}
	sameTree(t, "chat logs after Check for new chats", logsBefore, tree(t, logs))
}

// A folder given with -data stays the archive folder after Delete
// everything, and an index moved elsewhere comes back to the default place.
func TestDeleteEverythingKeepsLockedFolders(t *testing.T) {
	a, dir, _ := openReset(t)
	a.mu.Lock()
	a.cfg.Locked = map[string]string{"data": "-data"}
	a.mu.Unlock()
	moved := filepath.Join(dir, "index elsewhere")
	if err := a.StartMove(MoveIndex, moved, false); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, a); !r.OK {
		t.Fatalf("move: %+v", r)
	}
	if err := a.StartReset(reset.Everything, ConfirmWord); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, a); !r.OK {
		t.Fatalf("delete: %+v", r)
	}
	cfg := a.Config()
	if cfg.DataDir != filepath.Join(dir, "data") || a.Index().Path() != filepath.Join(dir, "state", index.FileName) {
		t.Errorf("data %s, index %s", cfg.DataDir, a.Index().Path())
	}
	if n := len(tree(t, moved)); n != 0 {
		t.Errorf("%d files left in the moved index folder", n)
	}
}

// TestChangesCountedDuringDelete: the page asks for the status all the time,
// also while Delete everything gives this computer a new ID. Run with -race,
// this fails if the count of changes reads the ID without the lock.
func TestChangesCountedDuringDelete(t *testing.T) {
	a, _, _ := openReset(t)
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-done:
				return
			default:
				a.SessionChanges()
			}
		}
	}()
	err := a.StartReset(reset.Everything, ConfirmWord)
	if err == nil {
		if r := waitJob(t, a); !r.OK {
			t.Errorf("delete: %+v", r)
		}
	}
	close(done)
	<-stopped
	if err != nil {
		t.Fatal(err)
	}
}

// A delete is refused while another job runs, and cannot be stopped
// halfway with Stop.
func TestResetRefusedWhileBusy(t *testing.T) {
	a, dir, _ := openReset(t)
	data := tree(t, filepath.Join(dir, "data"))
	stopped := pretendJob(a)
	for _, level := range reset.Levels {
		if err := a.StartReset(level, ConfirmWord); !errors.Is(err, ErrBusy) {
			t.Errorf("%s while busy: %v", level, err)
		}
	}
	if v, _ := a.PreviewReset(reset.Everything); v.Busy != "update" {
		t.Errorf("preview while busy: %q", v.Busy)
	}
	a.Stop()
	<-stopped
	sameTree(t, "archive", data, tree(t, filepath.Join(dir, "data")))

	a.mu.Lock()
	a.running, a.job = true, "reset"
	a.mu.Unlock()
	if a.Stop() {
		t.Error("Stop stopped a delete")
	}
	a.mu.Lock()
	a.running = false
	a.mu.Unlock()
}

// A backup folder inside the folder about to be emptied: refused, and
// nothing deleted.
func TestResetRefusesBackupInside(t *testing.T) {
	a, dir, _ := openReset(t)
	inside := filepath.Join(a.nb.Dir(), "my backup")
	os.MkdirAll(inside, 0o755)
	os.WriteFile(filepath.Join(inside, "copy.txt"), []byte("copy"), 0o644)
	a.switchTo(func(c *Config) { c.Settings.BackupDir = inside }) // the checks in SetBackupFolder would refuse this
	before := tree(t, dir)
	v, _ := a.PreviewReset(reset.Everything)
	if !strings.Contains(v.Refused, "backup folder") {
		t.Errorf("preview refusal: %q", v.Refused)
	}
	if err := a.StartReset(reset.Everything, ConfirmWord); err == nil || !strings.Contains(err.Error(), "nothing was deleted") {
		t.Fatalf("start: %v", err)
	}
	if st, _ := a.Status(); st.Running {
		t.Error("a refused delete left a job running")
	}
	sameTree(t, "everything", before, tree(t, dir))
}

// An error in the middle stops cleanly: it names the file, leaves the
// rest (settings and computer ID included), and Keepsake keeps working.
func TestResetErrorStopsCleanly(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder that refuses deletes (not as root, not on Windows)")
	}
	a, dir, _ := openReset(t)
	nb := a.nb.Dir()
	os.Chmod(nb, 0o555)
	t.Cleanup(func() { os.Chmod(nb, 0o755) })
	id := a.Computer.ID
	if err := a.StartReset(reset.Everything, ConfirmWord); err != nil {
		t.Fatal(err)
	}
	r := waitJob(t, a)
	if r.OK || r.Reset == nil || r.Reset.Failed == "" || !strings.Contains(r.Error, "stopped there") || r.Reset.Left == 0 {
		t.Fatalf("result: %+v %+v", r, r.Reset)
	}
	for _, f := range []string{settings.FileName, identityFile} {
		if _, err := os.Stat(filepath.Join(dir, "state", f)); err != nil {
			t.Errorf("%s must still be there: %v", f, err)
		}
	}
	if a.Computer.ID != id {
		t.Error("the computer ID changed after a delete that did not finish")
	}
	if _, err := a.Status(); err != nil {
		t.Errorf("status after the error: %v", err)
	}
	// Pressing it again once the folder allows it finishes the job.
	os.Chmod(nb, 0o755)
	if err := a.StartReset(reset.Everything, ConfirmWord); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, a); !r.OK {
		t.Fatalf("second try: %+v", r)
	}
}
