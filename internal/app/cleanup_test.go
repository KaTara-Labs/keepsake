package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/health"
	"keepsake/internal/settings"
)

// tidied is a made-up archive after a backup and a tidy: merged-originals
// holds the small files a tidy set aside.
func tidied(t *testing.T) (a *App, logs, backup string) {
	t.Helper()
	a, logs = openLive(t, "off")
	smallChunks(t, a, logs, 25, "clean")
	backup = filepath.Join(t.TempDir(), "backup")
	if _, err := a.SetBackupFolder(backup, false); err != nil {
		t.Fatal(err)
	}
	if err := a.StartBackup(false); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, a); !r.OK {
		t.Fatalf("backup: %+v", r)
	}
	if err := a.StartTidy(TidyAsk{}); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, a); !r.OK || r.Tidy.Moved == 0 {
		t.Fatalf("tidy: %+v", r)
	}
	return a, logs, backup
}

func asideDir(a *App) string { return filepath.Join(a.nb.Dir(), archive.SetAsideDir) }

// healthy runs Check archive health and wants no damaged or missing file.
func healthy(t *testing.T, a *App) health.Report {
	t.Helper()
	if err := a.StartCheck(); err != nil {
		t.Fatal(err)
	}
	r := waitJob(t, a)
	if !r.OK || r.Check == nil || r.Check.Damaged+r.Check.Missing > 0 {
		t.Fatalf("health: %+v", r.Check)
	}
	return *r.Check
}

// The block in Settings, then Clean up: the small files go, the folder
// goes, the backup keeps its copies, search finds the same, Check archive
// health passes, the tidy still works and the block is gone.
func TestCleanSetAside(t *testing.T) {
	a, logs, backup := tidied(t)
	v := a.SetAside()
	if v.Files == 0 || v.Bytes == 0 || v.Tidied == nil || !v.Can || v.Why != "" || v.Path != asideDir(a) {
		t.Fatalf("view: %+v", v)
	}
	before := results(t, a)
	backupBefore := tree(t, backup)
	os.WriteFile(filepath.Join(asideDir(a), ".DS_Store"), []byte("finder"), 0o644) // Show me this folder on a Mac

	if err := a.StartCleanSetAside(); err != nil {
		t.Fatal(err)
	}
	r := waitJob(t, a)
	if !r.OK || r.Cleanup == nil || r.Cleanup.Deleted != v.Files+1 || !r.Cleanup.Gone || r.Cleanup.What != CleanSetAside {
		t.Fatalf("clean up: %+v %+v", r, r.Cleanup)
	}
	if _, err := os.Stat(asideDir(a)); !os.IsNotExist(err) {
		t.Fatalf("merged-originals still there: %v", err)
	}
	if v := a.SetAside(); v.Files != 0 {
		t.Fatalf("the block should hide: %+v", v)
	}
	if results(t, a) != before {
		t.Fatal("search results changed")
	}
	sameTree(t, "backup", backupBefore, tree(t, backup))
	healthy(t, a)
	if p := a.PreviewTidy(); p.Error != "" {
		t.Fatalf("tidy preview after clean up: %+v", p)
	}
	// A later tidy works as before.
	smallChunks(t, a, logs, 12, "again")
	a.switchTo(func(c *Config) {
		long := time.Now().Add(-48 * time.Hour)
		m, _ := archive.LoadMerged(c.DataDir, a.Computer.ID)
		m.LastTidy = long
		m.Save(c.DataDir)
	})
	now := time.Now()
	a.switchTo(func(c *Config) { c.Settings.LastBackup = &now })
	if err := a.StartTidy(TidyAsk{BackupOld: true, Older: true}); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, a); !r.OK {
		t.Fatalf("tidy after clean up: %+v", r)
	}
	healthy(t, a)
}

// Each refusal leaves merged-originals exactly as it was.
func TestCleanSetAsideRefusals(t *testing.T) {
	a, _, _ := tidied(t)
	nb := a.nb.Dir()
	dir := asideDir(a)
	merged := filepath.Join(nb, archive.MergedName)
	m, _ := archive.LoadMerged(a.Config().DataDir, a.Computer.ID)
	var into string
	for k := range m.Merges {
		into = k
	}
	keep := tree(t, dir)
	try := func(name, want string, spoil, mend func()) {
		t.Helper()
		spoil()
		err := a.StartCleanSetAside()
		if err == nil {
			// Some checks are made only inside the job.
			r := waitJob(t, a)
			if r.OK || r.Error == "" {
				t.Errorf("%s: cleaned up anyway: %+v", name, r.Cleanup)
			}
			err = refusal(r.Error)
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
		if v := a.SetAside(); v.Can && name != "damaged merged file" {
			t.Errorf("%s: the page would offer Clean up: %+v", name, v)
		}
		mend()
		sameTree(t, name, keep, tree(t, dir))
	}
	saved := func(p string) func() {
		b, _ := os.ReadFile(p)
		return func() { os.WriteFile(p, b, 0o644) }
	}

	// (a) Another job runs.
	try("job running", "busy", func() {
		a.mu.Lock()
		a.running, a.job = true, "backup"
		a.mu.Unlock()
	}, func() {
		a.mu.Lock()
		a.running, a.job = false, ""
		a.mu.Unlock()
	})
	// (b) merged.json missing, damaged, or a merge not checked.
	back := saved(merged)
	try("merged.json missing", "missing", func() { os.Remove(merged) }, back)
	try("merged.json damaged", "damaged", func() { os.WriteFile(merged, []byte("{"), 0o644) }, back)
	try("merge not checked", "did not finish", func() {
		m, _ := archive.LoadMerged(a.Config().DataDir, a.Computer.ID)
		mg := m.Merges[into]
		mg.Verified = time.Time{}
		m.Merges[into] = mg
		m.Save(a.Config().DataDir)
	}, back)
	// (c) A merged chunk missing, or changed with the same size (found
	// only by reading it in full, inside the job).
	chunk := filepath.Join(nb, into)
	mendChunk := saved(chunk)
	try("missing merged file", "missing", func() { os.Remove(chunk) }, mendChunk)
	try("damaged merged file", "did not pass its check", func() {
		b, _ := os.ReadFile(chunk)
		b[len(b)/2] ^= 0xff
		os.WriteFile(chunk, b, 0o644)
	}, mendChunk)
	// (e) Anything but files a tidy set aside.
	stray := filepath.Join(dir, "my notes.txt")
	try("a file of the user's", "did not put there", func() { os.WriteFile(stray, []byte("mine"), 0o644) }, func() { os.Remove(stray) })
	sub := filepath.Join(dir, "sub")
	try("a folder inside", "not an ordinary file", func() { os.Mkdir(sub, 0o755) }, func() { os.Remove(sub) })
	if runtime.GOOS != "windows" {
		link := filepath.Join(dir, "link")
		try("a link inside", "not an ordinary file", func() { os.Symlink(t.TempDir(), link) }, func() { os.Remove(link) })
		// (d) The folder itself a link to somewhere else.
		elsewhere := filepath.Join(t.TempDir(), "elsewhere")
		try("folder is a link", "link", func() {
			os.Rename(dir, elsewhere)
			os.Symlink(elsewhere, dir)
		}, func() {
			os.Remove(dir)
			os.Rename(elsewhere, dir)
		})
	}
	// Everything mended: Clean up works.
	if err := a.StartCleanSetAside(); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, a); !r.OK {
		t.Fatalf("after mending: %+v", r)
	}
	healthy(t, a)
}

// A move of the archive notes the old copy; Settings lists it; a wrong
// word deletes nothing; Delete deletes it and its record, and the archive
// in use is untouched.
func TestCleanOldCopy(t *testing.T) {
	a, _ := openLive(t, "off")
	from := a.Config().DataDir
	to := filepath.Join(t.TempDir(), "moved")
	before := results(t, a)
	if err := a.StartMove(MoveData, to, false); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, a); !r.OK || !r.OldKept {
		t.Fatalf("move: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(from, OldCopyMarker)); err != nil {
		t.Fatal("no marker in the old copy")
	}
	vs := a.OldCopies()
	if len(vs) != 1 || !vs[0].Can || vs[0].Files == 0 || vs[0].Bytes == 0 || !same(vs[0].Path, from) || vs[0].Why != "" {
		t.Fatalf("old copies: %+v", vs)
	}
	if p, ok := a.OldCopyFolder(vs[0].ID); !ok || !same(p, from) {
		t.Fatal("Show me this folder")
	}
	live := tree(t, to)
	if err := a.StartCleanOldCopy(vs[0].ID, "delete"); err == nil {
		t.Fatal("a wrong word must delete nothing")
	}
	if err := a.StartCleanOldCopy("nope", ConfirmWord); err == nil {
		t.Fatal("an unknown id must delete nothing")
	}
	if err := a.StartCleanOldCopy(vs[0].ID, ConfirmWord); err != nil {
		t.Fatal(err)
	}
	r := waitJob(t, a)
	if !r.OK || !r.Cleanup.Gone || r.Cleanup.Deleted != vs[0].Files || r.Cleanup.Bytes != vs[0].Bytes {
		t.Fatalf("clean up: %+v %+v", r, r.Cleanup)
	}
	if _, err := os.Stat(from); !os.IsNotExist(err) {
		t.Fatal("the old copy is still there")
	}
	if len(a.Config().Settings.OldArchives) != 0 || len(a.OldCopies()) != 0 {
		t.Fatal("the record should go with the folder")
	}
	sameTree(t, "archive in use", live, tree(t, to))
	if results(t, a) != before {
		t.Fatal("search results changed")
	}
	healthy(t, a)
}

// Every refusal for an old copy, with nothing deleted.
func TestCleanOldCopyRefusals(t *testing.T) {
	a, logs := openLive(t, "off")
	cfg := a.Config()
	backup := filepath.Join(t.TempDir(), "backup")
	if _, err := a.SetBackupFolder(backup, false); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(backup, 0o755)
	// A real old copy to spoil: a made-up archive folder with a matching
	// marker and record.
	old := filepath.Join(t.TempDir(), "old archive")
	if err := copyTree(cfg.DataDir, old); err != nil {
		t.Fatal(err)
	}
	moved := time.Now().UTC().Add(time.Minute).Truncate(time.Second) // after the copy's file times
	mark := func(dir, id string) {
		b, _ := json.Marshal(oldCopyMark{App: "Keepsake", ID: id, MovedAt: moved})
		os.WriteFile(filepath.Join(dir, OldCopyMarker), b, 0o644)
	}
	record := func(id, path string) {
		a.switchTo(func(c *Config) {
			c.Settings.OldArchives = append(c.Settings.OldArchives, settings.OldArchive{ID: id, Path: path, MovedAt: moved})
		})
	}
	mark(old, "good")
	record("good", old)
	keep := tree(t, old)
	try := func(name, want, id string) {
		t.Helper()
		err := a.StartCleanOldCopy(id, ConfirmWord)
		if err == nil {
			r := waitJob(t, a)
			t.Fatalf("%s: started: %+v", name, r)
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
		sameTree(t, name, keep, tree(t, old))
	}
	// The live archive, a backup folder and a chat log folder, each with a
	// marker that matches its record.
	for _, c := range []struct{ name, dir, want string }{
		{"the live archive", cfg.DataDir, "your archive now"},
		{"the backup folder", backup, "backup folder"},
		{"a chat log folder", logs, "chat log folder"},
		{"the settings folder", cfg.StateDir, "settings folder"},
	} {
		mark(c.dir, c.name)
		record(c.name, c.dir)
		before := tree(t, c.dir)
		if err := a.StartCleanOldCopy(c.name, ConfirmWord); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
		os.Remove(filepath.Join(c.dir, OldCopyMarker))
		delete(before, OldCopyMarker)
		sameTree(t, c.name, before, tree(t, c.dir))
	}
	// No marker, or another move's.
	os.Rename(filepath.Join(old, OldCopyMarker), filepath.Join(old, "..", "marker"))
	keep = tree(t, old)
	try("no marker", "cannot tell", "good")
	mark(old, "other")
	keep = tree(t, old)
	try("another move's marker", "cannot tell", "good")
	mark(old, "good")
	keep = tree(t, old)
	// Something not Keepsake's.
	mine := filepath.Join(old, "my notes.txt")
	os.WriteFile(mine, []byte("mine"), 0o644)
	keep = tree(t, old)
	try("a file of the user's", "did not make", "good")
	os.Remove(mine)
	if runtime.GOOS != "windows" {
		link := filepath.Join(old, archive.NotebooksDir, "link")
		os.Symlink(t.TempDir(), link)
		keep = tree(t, old)
		try("a link inside", "did not make", "good")
		os.Remove(link)
	}
	// A file changed after the move: another computer may still use it.
	keep = tree(t, old)
	var chunk string
	filepath.WalkDir(old, func(p string, d os.DirEntry, err error) error {
		if err == nil && archive.IsChunk(d.Name()) && chunk == "" {
			chunk = p
		}
		return nil
	})
	later := moved.Add(time.Hour)
	os.Chtimes(chunk, later, later)
	keep = tree(t, old)
	try("changed after the move", "changed after the move", "good")
	early := moved.Add(-time.Hour)
	os.Chtimes(chunk, early, early)
	// Another job runs.
	a.mu.Lock()
	a.running, a.job = true, "backup"
	a.mu.Unlock()
	keep = tree(t, old)
	try("job running", "busy", "good")
	if vs := a.OldCopies(); len(vs) == 0 || vs[0].Can {
		t.Errorf("busy: %+v", vs)
	}
	a.mu.Lock()
	a.running, a.job = false, ""
	a.mu.Unlock()
	// All mended: it goes.
	if err := a.StartCleanOldCopy("good", ConfirmWord); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, a); !r.OK || !r.Cleanup.Gone {
		t.Fatalf("after mending: %+v", r)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("the old copy should be gone")
	}
	if _, err := os.Stat(cfg.DataDir); err != nil {
		t.Fatal("the live archive must stay")
	}
}

// copyTree copies a folder's plain files, keeping their times.
func copyTree(from, to string) error {
	return filepath.WalkDir(from, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		out := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(out, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		info, _ := d.Info()
		if err := os.WriteFile(out, b, 0o644); err != nil {
			return err
		}
		return os.Chtimes(out, info.ModTime(), info.ModTime())
	})
}
