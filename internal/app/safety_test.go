package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/settings"
)

// The whole safety net on made-up logs: the update notes checksums, the
// check finds everything intact, the backup copies it all, and a second
// backup copies only what is new.
func TestCheckAndBackup(t *testing.T) {
	a, logs := openLive(t, "off")
	cfg := a.Config()
	if left, _ := a.nb.Unrecorded(); len(left) != 0 {
		t.Fatalf("new chunks should have checksums: %v", left)
	}

	if err := a.StartCheck(); err != nil {
		t.Fatal(err)
	}
	r := waitJob(t, a)
	if r == nil || r.Job != "check" || !r.OK || r.Check == nil || r.Check.Files == 0 || r.Check.Intact != r.Check.Files || len(r.Check.Problems) != 0 {
		t.Fatalf("check: %+v %+v", r, r.Check)
	}
	if v, _ := a.Settings(); v.LastCheck == nil || v.LastCheck.Files != r.Check.Files {
		t.Error("Settings should show the last check")
	}

	if st, _ := a.Status(); !st.Backup.Due || st.Backup.Folder != "" {
		t.Errorf("never backed up: the reminder is due: %+v", st.Backup)
	}
	if err := a.StartBackup(false); err == nil || !strings.Contains(err.Error(), "choose a backup folder") {
		t.Errorf("no folder yet: %v", err)
	}
	for _, bad := range []string{cfg.DataDir, filepath.Join(cfg.DataDir, "b"), logs, filepath.Join(logs, "b")} {
		if _, err := a.SetBackupFolder(bad, true); err == nil {
			t.Errorf("%s must be refused as a backup folder", bad)
		}
	}
	dst := filepath.Join(t.TempDir(), "Keepsake backup")
	if _, err := a.SetBackupFolder(dst, false); err != nil {
		t.Fatal(err)
	}
	if err := a.StartBackup(false); err != nil {
		t.Fatal(err)
	}
	r = waitJob(t, a)
	if r == nil || r.Job != "backup" || !r.OK || r.Backup.Copied == 0 || r.Backup.Copied != r.Backup.Files {
		t.Fatalf("first backup: %+v %+v", r, r.Backup)
	}
	st, _ := a.Status()
	if st.Backup.Due || st.Backup.Last == nil {
		t.Errorf("just backed up: %+v", st.Backup)
	}
	saved, _ := settings.Load(cfg.StateDir)
	if saved.BackupDir != dst || saved.LastBackupHere() == nil {
		t.Errorf("the backup folder and date are saved: %+v", saved)
	}
	first := r.Backup.Files

	// New chat lines: the second backup copies only the new chunk and the
	// two small files that changed.
	f, _ := os.OpenFile(filepath.Join(logs, "wren_holloway", "Maple Fairweather-2026-11.txt"), os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("[2026/11/30 21:05]  Maple Fairweather: one more lantern for the shelf\n")
	f.Close()
	a.StartUpdate(true)
	wait(t, a)
	if err := a.StartBackup(false); err != nil {
		t.Fatal(err)
	}
	r = waitJob(t, a)
	if !r.OK || r.Backup.Copied != 3 || r.Backup.Unchanged != first-2 || r.Backup.Files != first+1 {
		t.Fatalf("second backup should copy only the new chunk and the two changed files: %+v", r.Backup)
	}

	// The backup is a readable archive with every line.
	src, _ := archive.ListChunks(cfg.DataDir)
	got, _ := archive.ListChunks(dst)
	if len(got) != len(src) {
		t.Errorf("backup has %d chunks, archive %d", len(got), len(src))
	}
}

// An archive from v0.7.0 has no checksum list. The next update notes the
// checksums once, and the check then knows every chunk exactly.
func TestOlderArchiveGetsChecksums(t *testing.T) {
	a, _ := filled(t)
	cfg := a.Config()
	list := filepath.Join(cfg.DataDir, archive.NotebooksDir, a.Computer.ID, archive.ChecksumsName)
	if err := os.Remove(list); err != nil {
		t.Fatal(err)
	}
	a.StartUpdate(false)
	wait(t, a)
	if _, err := os.Stat(list); err != nil {
		t.Fatal("the update should write the checksum list again")
	}
	a.StartCheck()
	r := waitJob(t, a)
	if !r.OK || r.Check.Basic != 0 || r.Check.Intact != r.Check.Files {
		t.Errorf("every chunk should now be checked by its checksum: %+v", r.Check)
	}
}

func TestBackupReminder(t *testing.T) {
	a, _ := filled(t)
	now := time.Now()
	day := 24 * time.Hour
	for _, tc := range []struct {
		name    string
		dir     string
		last    time.Time
		lastDir string
		due     bool
	}{
		{"never", "/b", time.Time{}, "", true},
		{"yesterday", "/b", now.Add(-day), "/b", false},
		{"29 days", "/b", now.Add(-29 * day), "/b", false},
		{"31 days", "/b", now.Add(-31 * day), "/b", true},
		{"to another folder", "/b", now.Add(-day), "/old", true},
	} {
		a.mu.Lock()
		a.cfg.Settings.BackupDir, a.cfg.Settings.LastBackupDir = tc.dir, tc.lastDir
		a.cfg.Settings.LastBackup = nil
		if !tc.last.IsZero() {
			last := tc.last
			a.cfg.Settings.LastBackup = &last
		}
		got := a.backupState(now)
		a.mu.Unlock()
		if got.Due != tc.due {
			t.Errorf("%s: due %v, want %v", tc.name, got.Due, tc.due)
		}
	}
}

// Automatic backups run only when chosen, only when due, and a failed one
// waits a day before trying again.
func TestAutomaticBackup(t *testing.T) {
	a, _ := filled(t)
	now := time.Now()
	dst := filepath.Join(t.TempDir(), "auto")
	if _, err := a.SetBackupFolder(dst, false); err != nil {
		t.Fatal(err)
	}
	if a.startAutoBackup(now) {
		t.Fatal("automatic backups are off by default")
	}
	if err := a.SetBackupEvery("7d"); err != nil {
		t.Fatal(err)
	}
	if err := a.SetBackupEvery("daily"); err == nil {
		t.Error("an unknown choice must be refused")
	}
	if !a.startAutoBackup(now) {
		t.Fatal("never backed up and every 7 days: one is due")
	}
	if r := waitJob(t, a); !r.OK {
		t.Fatalf("automatic backup: %+v", r)
	}
	if a.startAutoBackup(time.Now().Add(6 * 24 * time.Hour)) {
		t.Error("not due again for 7 days")
	}
	// The drive is unplugged: the backup cannot start, and is not retried
	// every second.
	gone := filepath.Join(t.TempDir(), "usb", "Keepsake backup")
	a.switchTo(func(c *Config) { c.Settings.BackupDir = gone })
	if a.startAutoBackup(time.Now().Add(8 * 24 * time.Hour)) {
		t.Error("a backup to a missing drive cannot start")
	}
	if a.backupDue(time.Now().Add(8*24*time.Hour + time.Hour)) {
		t.Error("a failed automatic backup waits a day before trying again")
	}
}

func TestBackupFolderInCloudNeedsConfirm(t *testing.T) {
	a, _ := filled(t)
	to := filepath.Join(t.TempDir(), "Dropbox", "Keepsake backup")
	os.MkdirAll(filepath.Dir(to), 0o755)
	_, err := a.SetBackupFolder(to, false)
	var ce *CloudError
	if !errors.As(err, &ce) || ce.Service != "Dropbox" {
		t.Fatalf("want a Dropbox warning, got %v", err)
	}
	if a.Config().Settings.BackupDir != "" {
		t.Error("nothing is saved before the warning is accepted")
	}
	if _, err := a.SetBackupFolder(to, true); err != nil || a.Config().Settings.BackupDir != to {
		t.Errorf("accepted warning saves the folder: %v", err)
	}
	if st, _ := a.Status(); st.Backup.Cloud != "Dropbox" {
		t.Errorf("the status names the sync service: %+v", st.Backup)
	}
}

// Jobs run one at a time: a check or backup is refused while another job
// runs, and none may start once Keepsake is closing.
func TestSafetyJobsOneAtATime(t *testing.T) {
	a, _ := filled(t)
	a.SetBackupFolder(filepath.Join(t.TempDir(), "b"), false)
	a.mu.Lock()
	a.running = true
	a.mu.Unlock()
	if err := a.StartCheck(); !errors.Is(err, ErrBusy) {
		t.Errorf("check while busy: %v", err)
	}
	if err := a.StartBackup(false); !errors.Is(err, ErrBusy) {
		t.Errorf("backup while busy: %v", err)
	}
	a.mu.Lock()
	a.running, a.closing = false, true
	a.mu.Unlock()
	if err := a.StartCheck(); !errors.Is(err, ErrClosing) {
		t.Errorf("check while closing: %v", err)
	}
	if err := a.StartBackup(false); !errors.Is(err, ErrClosing) {
		t.Errorf("backup while closing: %v", err)
	}
}
