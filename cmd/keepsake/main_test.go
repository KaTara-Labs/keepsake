package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"keepsake/internal/settings"
)

// TestArchiveFolder checks how config picks the archive folder. All
// folders are made up, in the test's temporary folder.
func TestArchiveFolder(t *testing.T) {
	t.Run("new install gets the default", func(t *testing.T) {
		home, state := t.TempDir(), t.TempDir()
		cfg, err := config(nil, "", state, home)
		if err != nil {
			t.Fatal(err)
		}
		want := filepath.Join(home, "Documents", "Keepsake")
		if runtime.GOOS == "darwin" {
			want = filepath.Join(home, "Keepsake")
		}
		if cfg.DataDir != want || cfg.DefaultDataDir != want {
			t.Errorf("got %q (default %q), want %q", cfg.DataDir, cfg.DefaultDataDir, want)
		}
		if want := filepath.Join(home, "Keepsake"); cfg.LocalDataDir != want {
			t.Errorf("the folder outside Documents is %q, want %q", cfg.LocalDataDir, want)
		}
	})
	// An archive saved in the settings stays in use whatever its folder is
	// called: an upgrade never moves, renames or forgets it.
	t.Run("a saved archive wins and stays saved", func(t *testing.T) {
		for _, name := range []string{"My archive", "An older name for the archive"} {
			home, state := t.TempDir(), t.TempDir()
			saved := filepath.Join(home, "Documents", name)
			if err := (settings.Settings{DataDir: saved}).Save(state); err != nil {
				t.Fatal(err)
			}
			cfg, err := config(nil, "", state, home)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.DataDir != saved {
				t.Errorf("got %q, want %q", cfg.DataDir, saved)
			}
			if set, _ := settings.Load(state); set.DataDir != saved {
				t.Errorf("settings now hold %q, want %q", set.DataDir, saved)
			}
		}
	})
	t.Run("-data wins and is not saved", func(t *testing.T) {
		home, state := t.TempDir(), t.TempDir()
		cfg, err := config(nil, "/made/up/data", state, home)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.DataDir != "/made/up/data" {
			t.Errorf("got %q", cfg.DataDir)
		}
		if set, _ := settings.Load(state); set.DataDir != "" {
			t.Errorf("-data was saved: %q", set.DataDir)
		}
	})
}

// TestStateDir checks the settings folder's name.
func TestStateDir(t *testing.T) {
	if got := stateDir(t.TempDir(), folderName); filepath.Base(got) != "Keepsake" {
		t.Errorf("got %q", got)
	}
}

// TestStandardArchive: a Mac's new archive goes in the user's own folder,
// and one an older build made in Documents stays in use (v1.1.0).
func TestStandardArchive(t *testing.T) {
	home := t.TempDir()
	documents, own := filepath.Join(home, "Documents", "Keepsake"), filepath.Join(home, "Keepsake")
	check := func(what, goos string, fresh bool, want string) {
		t.Helper()
		if got := standardArchive(goos, home, fresh); got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	check("Windows, new", "windows", true, documents)
	check("Windows, used", "windows", false, documents)
	check("Mac, new", "darwin", true, own)
	check("Mac, used before v1.1.0", "darwin", false, documents)
	// Some other folder called Keepsake is not an archive.
	if err := os.Mkdir(own, 0o755); err != nil {
		t.Fatal(err)
	}
	check("Mac, used, another folder of that name", "darwin", false, documents)
	if err := os.Mkdir(filepath.Join(own, "notebooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	check("Mac, used, archive in the user's folder", "darwin", false, own)
	check("Windows never looks there", "windows", false, documents)
}

// TestMacFirestorm: Firestorm on a Mac keeps its chats in a folder called
// Firestorm; Firestorm_x64 is looked for too.
func TestMacFirestorm(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the Mac's folders")
	}
	home := t.TempDir()
	if got := defaultLogs(home); got != "" {
		t.Errorf("nothing there, got %q", got)
	}
	for _, name := range []string{"Firestorm", "Firestorm_x64"} {
		want := filepath.Join(home, "Library", "Application Support", name)
		if err := os.MkdirAll(want, 0o755); err != nil {
			t.Fatal(err)
		}
		if got := defaultLogs(home); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
