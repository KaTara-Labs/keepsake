package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/version"
)

// smallChunks adds n made-up lines, one update each, as live chat does,
// and makes every chunk of this computer look ten days old.
func smallChunks(t *testing.T, a *App, logs string, n int, tag string) {
	t.Helper()
	for i := 0; i < n; i++ {
		addLine(t, logs, fmt.Sprintf("%s lantern number %d", tag, i))
		a.StartUpdate(true)
		wait(t, a)
	}
	old := time.Now().Add(-10 * 24 * time.Hour)
	entries, _ := os.ReadDir(a.nb.Dir())
	for _, e := range entries {
		if archive.IsChunk(e.Name()) {
			os.Chtimes(filepath.Join(a.nb.Dir(), e.Name()), old, old)
		}
	}
	a.mu.Lock()
	a.tidyAt = time.Time{}
	a.mu.Unlock()
}

// The whole Tidy archive job on made-up logs: what it refuses, what it
// asks, and that a tidy changes no search result and leaves the archive
// intact.
func TestTidyArchive(t *testing.T) {
	a, logs := openLive(t, "off")
	smallChunks(t, a, logs, 25, "first")
	before := results(t, a) + fmt.Sprint(hits(t, a, "lantern number"))

	// This computer's manifest says which Keepsake wrote it.
	b, _ := os.ReadFile(filepath.Join(a.nb.Dir(), archive.ManifestName))
	var m archive.Manifest
	if json.Unmarshal(b, &m) != nil || m.App != version.Version {
		t.Errorf("manifest app %q, want %q", m.App, version.Version)
	}

	if st, _ := a.Status(); !st.Tidy.Due || st.Tidy.Last != nil {
		t.Errorf("never tidied, plenty to merge: the reminder is due: %+v", st.Tidy)
	}
	v := a.PreviewTidy()
	if !v.Work || v.Small < 25 || v.Into < 1 || !v.NoBackup {
		t.Fatalf("preview: %+v", v)
	}
	if err := a.StartTidy(TidyAsk{BackupOld: true, Older: true}); err == nil || !strings.Contains(err.Error(), "backup first") {
		t.Fatalf("no backup yet: %v", err)
	}

	// A backup, then an old one: a yes is needed.
	if _, err := a.SetBackupFolder(filepath.Join(t.TempDir(), "backup"), false); err != nil {
		t.Fatal(err)
	}
	if err := a.StartBackup(false); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, a); !r.OK {
		t.Fatalf("backup: %+v", r)
	}
	old := time.Now().Add(-8 * 24 * time.Hour)
	a.switchTo(func(c *Config) { c.Settings.LastBackup = &old })
	if v := a.PreviewTidy(); !v.BackupOld || v.NoBackup {
		t.Errorf("an 8-day-old backup: %+v", v)
	}
	if err := a.StartTidy(TidyAsk{}); err == nil || !strings.Contains(err.Error(), "7 days") {
		t.Errorf("old backup without a yes: %v", err)
	}
	now := time.Now()
	a.switchTo(func(c *Config) { c.Settings.LastBackup = &now })

	// Another computer that last ran an older Keepsake: a yes is needed.
	laptop := filepath.Join(a.Config().DataDir, archive.NotebooksDir, "laptop-0002")
	os.MkdirAll(laptop, 0o755)
	os.WriteFile(filepath.Join(laptop, archive.ManifestName), []byte(`{"computer":"laptop-0002","name":"Laptop","files":{}}`), 0o644)
	if v := a.PreviewTidy(); len(v.Older) != 1 || v.Older[0] != "Laptop" {
		t.Errorf("older computers: %+v", v.Older)
	}
	if err := a.StartTidy(TidyAsk{}); err == nil || !strings.Contains(err.Error(), "older Keepsake") {
		t.Errorf("older computer without a yes: %v", err)
	}

	if err := a.StartTidy(TidyAsk{Older: true}); err != nil {
		t.Fatal(err)
	}
	r := waitJob(t, a)
	if r == nil || r.Job != "tidy" || !r.OK || r.Tidy == nil || r.Tidy.Merged < 25 || r.Check == nil || r.Check.Damaged+r.Check.Missing != 0 {
		t.Fatalf("tidy: %+v %+v %+v", r, r.Tidy, r.Check)
	}
	if got := results(t, a) + fmt.Sprint(hits(t, a, "lantern number")); got != before {
		t.Error("search results changed after the tidy")
	}
	if st, _ := a.Status(); st.Tidy.Due || st.Tidy.Last == nil {
		t.Errorf("just tidied: %+v", st.Tidy)
	}
	if v, _ := a.Settings(); v.LastCheck == nil || v.LastCheck.SetAside != r.Tidy.Merged {
		t.Error("Settings should show the check made after the tidy")
	}

	// Once a day at most.
	smallChunks(t, a, logs, 15, "second")
	v = a.PreviewTidy()
	if !v.Work || v.Next == nil {
		t.Fatalf("a second tidy the same day: %+v", v)
	}
	if err := a.StartTidy(TidyAsk{Older: true}); err == nil || !strings.Contains(err.Error(), "less than a day") {
		t.Errorf("second tidy the same day: %v", err)
	}

	// A rebuilt index finds the same.
	after := results(t, a)
	if err := a.StartRebuild(); err != nil {
		t.Fatal(err)
	}
	wait(t, a)
	if results(t, a) != after {
		t.Error("a rebuilt index finds something else after a tidy")
	}
}

// A tidy refuses to start on a damaged archive, and changes nothing.
func TestTidyRefusesDamage(t *testing.T) {
	a, logs := openLive(t, "off")
	smallChunks(t, a, logs, 15, "first")
	if _, err := a.SetBackupFolder(filepath.Join(t.TempDir(), "backup"), false); err != nil {
		t.Fatal(err)
	}
	a.StartBackup(false)
	waitJob(t, a)
	// Flip one byte in the first chunk.
	path := filepath.Join(a.nb.Dir(), archive.ChunkFile(1))
	b, _ := os.ReadFile(path)
	b[len(b)/2] ^= 0xff
	os.WriteFile(path, b, 0o644)
	before, _ := os.ReadDir(a.nb.Dir())
	if err := a.StartTidy(TidyAsk{}); err != nil {
		t.Fatal(err)
	}
	r := waitJob(t, a)
	if r.OK || r.Tidy != nil || !strings.Contains(r.Error, "nothing was tidied") || r.Check == nil || r.Check.Damaged != 1 {
		t.Fatalf("tidy on a damaged archive: %+v", r)
	}
	after, _ := os.ReadDir(a.nb.Dir())
	if len(after) != len(before) {
		t.Error("files changed although the tidy refused")
	}
}

func TestAtLeast(t *testing.T) {
	for _, c := range []struct {
		v    string
		want bool
	}{{"0.9.0", true}, {"0.10.0", true}, {"1.0.0", true}, {"0.8.1", false}, {"", false}, {"x", false}, {"0.9.0-beta", true}} {
		if got := atLeast(c.v, "0.9.0"); got != c.want {
			t.Errorf("atLeast(%q) = %v", c.v, got)
		}
	}
}

// With the -no-update option a tidy does not read the chat logs either
// (found in the v0.9.0 Windows sandbox test), and the status line does
// not claim an update.
func TestTidyWithNoUpdateReadsNoLogs(t *testing.T) {
	a, logs := openLive(t, "off")
	smallChunks(t, a, logs, 25, "first")
	if _, err := a.SetBackupFolder(filepath.Join(t.TempDir(), "backup"), false); err != nil {
		t.Fatal(err)
	}
	if err := a.StartBackup(false); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, a); !r.OK {
		t.Fatalf("backup: %+v", r)
	}
	a.mu.Lock()
	a.cfg.NoAutoUpdate = true
	lastAt := a.lastAt
	a.mu.Unlock()
	addLine(t, logs, "quokka marker written after launch")
	if err := a.StartTidy(TidyAsk{Older: true}); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, a); !r.OK || r.Tidy == nil || r.Tidy.Merged == 0 {
		t.Fatalf("tidy: %+v", r)
	}
	if n := hits(t, a, "quokka"); n != 0 {
		t.Errorf("the tidy read the chat logs: %d new hits", n)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.lastAt.Equal(lastAt) {
		t.Error("the status line's last update time moved without reading the logs")
	}
}
