package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"keepsake/internal/settings"
)

// cloudSetup is a fresh install whose Documents is in OneDrive.
func cloudSetup(t *testing.T) (dir string, a *App) {
	t.Helper()
	dir = t.TempDir()
	base := filepath.Join(dir, "base")
	avatarLogs(t, filepath.Join(base, "Firestorm_x64"), map[string]string{"wren_holloway": "lantern"})
	data := filepath.Join(dir, "OneDrive", "Documents", "Keepsake")
	a, err := Open(Config{DataDir: data, DefaultDataDir: data, LocalDataDir: filepath.Join(dir, "Keepsake"), StateDir: filepath.Join(dir, "state"),
		ViewerBases: []string{base}, Welcome: true, Locked: map[string]string{}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { wait(t, a); a.Close() })
	return dir, a
}

// TestNewUserOfferedLocalFolder (v0.99.14): a new user whose standard
// archive folder is in a cloud folder is offered one on this computer, and
// taking it leaves nothing behind in the cloud folder.
func TestNewUserOfferedLocalFolder(t *testing.T) {
	dir, a := cloudSetup(t)
	w := a.Welcome()
	local := filepath.Join(dir, "Keepsake")
	if w.DataCloud != "OneDrive" || w.LocalDir != local {
		t.Fatalf("offered %q (cloud %q)", w.LocalDir, w.DataCloud)
	}
	if _, err := a.FinishSetup(SetupChoices{Viewers: []string{"firestorm_x64"}, DataDir: w.LocalDir}); err != nil {
		t.Fatal(err)
	}
	if got := a.Config().DataDir; got != local {
		t.Errorf("the archive is in %q", got)
	}
	if _, err := os.Stat(w.DataDir); !errors.Is(err, os.ErrNotExist) {
		t.Error("the empty folder in the cloud folder was left")
	}
	if a.Welcome().LocalDir != "" {
		t.Error("offered again after the setup")
	}
}

// TestCloudFolderNeedsYesInSetup: Start refuses a cloud folder for the
// archive or the backups until the user has said yes, and saves nothing.
func TestCloudFolderNeedsYesInSetup(t *testing.T) {
	dir, a := cloudSetup(t)
	backup := filepath.Join(dir, "Dropbox", "backup")
	os.MkdirAll(filepath.Dir(backup), 0o755)
	var ce *CloudError
	for _, ch := range []SetupChoices{
		{Viewers: []string{"firestorm_x64"}},
		{Viewers: []string{"firestorm_x64"}, DataDir: filepath.Join(dir, "Keepsake"), BackupDir: backup},
	} {
		if _, err := a.FinishSetup(ch); !errors.As(err, &ce) {
			t.Errorf("want the cloud warning, got %v", err)
		}
	}
	if s, _ := settings.Load(filepath.Join(dir, "state")); !s.SetupPending || s.DataDir != "" || s.BackupDir != "" {
		t.Errorf("a refused Start saved something: %+v", s)
	}
	if _, err := a.FinishSetup(SetupChoices{Viewers: []string{"firestorm_x64"}, BackupDir: backup, CloudOK: true}); err != nil {
		t.Fatal(err)
	}
	if c := a.Config(); c.DataDir != filepath.Join(dir, "OneDrive", "Documents", "Keepsake") || c.Settings.BackupDir != backup {
		t.Errorf("archive %q, backup %q", c.DataDir, c.Settings.BackupDir)
	}
}

// TestExistingArchiveStaysInCloud: an archive in use is never offered
// another folder and never moved; Settings only marks it.
func TestExistingArchiveStaysInCloud(t *testing.T) {
	dir, a := cloudSetup(t)
	data := a.Config().DataDir
	if _, err := a.FinishSetup(SetupChoices{Viewers: []string{"firestorm_x64"}, CloudOK: true}); err != nil {
		t.Fatal(err)
	}
	wait(t, a)
	a.OpenWelcome()
	w := a.Welcome()
	if w.LocalDir != "" || !w.DataFixed || w.DataCloud != "OneDrive" {
		t.Errorf("%+v", w)
	}
	if _, err := a.FinishSetup(SetupChoices{Viewers: []string{"firestorm_x64"}}); err != nil {
		t.Errorf("Run setup again must not ask about the archive in use: %v", err)
	}
	v, err := a.Settings()
	if err != nil || a.Config().DataDir != data || v.Places[0].Cloud != "OneDrive" {
		t.Errorf("archive in %q, marked %q, %v", a.Config().DataDir, v.Places[0].Cloud, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "Keepsake")); !errors.Is(err, os.ErrNotExist) {
		t.Error("a local folder was made")
	}
}
