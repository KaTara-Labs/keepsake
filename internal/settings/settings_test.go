package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMissingFileGivesDefaults(t *testing.T) {
	s, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if s.DataDir != "" || s.Notice() != 1<<30 || s.Warn() != 5<<30 || s.Text() != "normal" || s.Look() != "katara" {
		t.Errorf("defaults wrong: %+v", s)
	}
}

// v0.13.5: KaTara Labs is the look Keepsake starts in, and a theme picked
// on purpose is read back exactly as saved.
func TestSavedThemeKept(t *testing.T) {
	for _, theme := range []string{"plum", "light", "system", "katara"} {
		home := t.TempDir()
		if err := (Settings{Theme: theme}).Save(home); err != nil {
			t.Fatal(err)
		}
		s, err := Load(home)
		if err != nil {
			t.Fatal(err)
		}
		if s.Theme != theme || s.Look() != theme {
			t.Errorf("saved %q, read back %q (look %q)", theme, s.Theme, s.Look())
		}
	}
}

func TestSaveAndLoad(t *testing.T) {
	home := filepath.Join(t.TempDir(), "new")
	in := Settings{LogRoots: []string{"/logs/a"}, LogRootsChosen: true, DataDir: "/data", IndexDir: "/idx", NoticeMB: 10, WarnMB: 20, TextSize: "large", Theme: "light"}
	if err := in.Save(home); err != nil {
		t.Fatal(err)
	}
	out, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if out.DataDir != "/data" || out.IndexDir != "/idx" || !out.LogRootsChosen || len(out.LogRoots) != 1 || out.Notice() != 10<<20 || out.Text() != "large" || out.Look() != "light" {
		t.Errorf("round trip lost something: %+v", out)
	}
	entries, _ := os.ReadDir(home)
	if len(entries) != 1 {
		t.Errorf("only the settings file should be left, got %d files", len(entries))
	}
}

func TestDamagedFileIsAnError(t *testing.T) {
	home := t.TempDir()
	os.WriteFile(filepath.Join(home, FileName), []byte("{not json"), 0o644)
	if _, err := Load(home); err == nil {
		t.Error("a damaged settings file should be reported, not silently replaced")
	}
}

func TestUnknownChoicesFallBack(t *testing.T) {
	s := Settings{TextSize: "huge", Theme: "neon"}
	if s.Text() != "normal" || s.Look() != "katara" {
		t.Errorf("got %q %q", s.Text(), s.Look())
	}
	// v0.13.4: the KaTara Labs look is kept as "katara".
	if k := (Settings{Theme: "katara"}).Look(); k != "katara" {
		t.Errorf("KaTara Labs read back as %q", k)
	}
}

// Updating by itself while open is on by default, every 30 seconds.
func TestAutoUpdateChoices(t *testing.T) {
	for in, want := range map[string]time.Duration{"": 30 * time.Second, "30s": 30 * time.Second, "1m": time.Minute, "5m": 5 * time.Minute, "off": 0, "10s": 30 * time.Second} {
		if got := (Settings{AutoUpdate: in}).Every(); got != want {
			t.Errorf("AutoUpdate %q: every %v, want %v", in, got, want)
		}
	}
	if (Settings{}).Auto() != "30s" {
		t.Error("the default choice should be 30s")
	}
}

func TestTab(t *testing.T) {
	for in, want := range map[string]string{"": "chats", "look": "look", "troubleshooting": "troubleshooting", "nope": "chats"} {
		if got := (Settings{SettingsTab: in}).Tab(); got != want {
			t.Errorf("Tab(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBackupChoices(t *testing.T) {
	for in, want := range map[string]time.Duration{"": 0, "off": 0, "7d": 7 * 24 * time.Hour, "14d": 14 * 24 * time.Hour, "30d": 30 * 24 * time.Hour, "daily": 0} {
		if got := (Settings{BackupEvery: in}).BackupInterval(); got != want {
			t.Errorf("BackupEvery %q: every %v, want %v", in, got, want)
		}
	}
	when := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	s := Settings{BackupDir: "/b", LastBackup: &when, LastBackupDir: "/b/"}
	if s.LastBackupHere() == nil {
		t.Error("a backup to the chosen folder counts")
	}
	s.BackupDir = "/other"
	if s.LastBackupHere() != nil {
		t.Error("a backup to another folder does not count for the reminder")
	}
}

// TestOldFiltersKeyIgnored: v0.18.0 wrote "searchFiltersClosed" while the
// filters were folded. Since v0.18.1 they start folded and only
// "searchFiltersOpen" counts, so the old key reads as folded and is gone
// after the next save.
func TestOldFiltersKeyIgnored(t *testing.T) {
	dir := t.TempDir()
	for _, old := range []string{`{"searchFiltersClosed": true}`, `{"searchFiltersClosed": false}`} {
		if err := os.WriteFile(filepath.Join(dir, FileName), []byte(old), 0o600); err != nil {
			t.Fatal(err)
		}
		s, err := Load(dir)
		if err != nil {
			t.Fatal(err)
		}
		if s.SearchFiltersOpen {
			t.Errorf("%s: filters open", old)
		}
		if err := s.Save(dir); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(filepath.Join(dir, FileName))
		if strings.Contains(string(b), "searchFilters") {
			t.Errorf("%s: saved again as %s", old, b)
		}
	}
	s := Settings{SearchFiltersOpen: true}
	if err := s.Save(dir); err != nil {
		t.Fatal(err)
	}
	if got, _ := Load(dir); !got.SearchFiltersOpen {
		t.Error("opened filters not kept")
	}
}

// TestTravelPinnedFoldedKey: the Travel page's Pinned group starts open,
// so the key is only in the file while it is folded.
func TestTravelPinnedFoldedKey(t *testing.T) {
	dir := t.TempDir()
	if err := (Settings{}).Save(dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, FileName)); strings.Contains(string(b), "travelPinned") {
		t.Errorf("default written: %s", b)
	}
	if err := (Settings{TravelPinnedFolded: true}).Save(dir); err != nil {
		t.Fatal(err)
	}
	if got, _ := Load(dir); !got.TravelPinnedFolded {
		t.Error("folded not kept")
	}
}
