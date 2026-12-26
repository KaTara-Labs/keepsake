package main

import (
	"path/filepath"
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
		if want := filepath.Join(home, "Documents", "Keepsake"); cfg.DataDir != want || cfg.DefaultDataDir != want {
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
