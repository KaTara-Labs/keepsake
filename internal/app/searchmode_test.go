package app

import (
	"testing"

	"keepsake/internal/reset"
	"keepsake/internal/settings"
)

// searchApp opens Keepsake on empty throwaway folders, as a start does.
func searchApp(t *testing.T, state string, s settings.Settings) *App {
	t.Helper()
	a, err := Open(Config{LogRoots: []string{t.TempDir()}, DataDir: t.TempDir(), StateDir: state, Settings: s, NoAutoUpdate: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	return a
}

// The way the search box starts while the user has not chosen, and that
// nothing is written down about it.
func TestSearchModeStart(t *testing.T) {
	for _, c := range []struct {
		lines int
		want  SearchMode
	}{
		{0, SearchMode{Mode: "type"}},
		{999_999, SearchMode{Mode: "type"}},
		{1_000_000, SearchMode{Mode: "type"}}, // only more than that is large
		{1_000_001, SearchMode{Mode: "enter", Recommend: true, Switched: true}},
	} {
		a := searchApp(t, t.TempDir(), settings.Settings{})
		if got := a.searchMode(c.lines); got != c.want {
			t.Errorf("%d lines: %+v, want %+v", c.lines, got, c.want)
		}
		if s := a.Config().Settings.SearchMode; s != "" {
			t.Errorf("%d lines: %q was saved as the user's choice", c.lines, s)
		}
	}
	// A value no version writes counts as not chosen.
	a := searchApp(t, t.TempDir(), settings.Settings{SearchMode: "both"})
	if got := a.searchMode(5); got.Mode != "type" {
		t.Errorf("an unknown value: %+v", got)
	}
}

// Growing past the line while Keepsake is open shows the tag at once, and
// changes how the box works only at the next start.
func TestSearchModeCrossing(t *testing.T) {
	state := t.TempDir()
	a := searchApp(t, state, settings.Settings{})
	a.searchMode(10)
	if got, want := a.searchMode(ManyLines), (SearchMode{Mode: "type"}); got != want {
		t.Errorf("at the line: %+v", got)
	}
	if got, want := a.searchMode(ManyLines+1), (SearchMode{Mode: "type", Recommend: true}); got != want {
		t.Errorf("over the line while open: %+v, want %+v", got, want)
	}
	// And the other way round: an archive emptied meanwhile keeps the way
	// it started, without the tag.
	b := searchApp(t, t.TempDir(), settings.Settings{})
	b.searchMode(ManyLines + 1)
	if got, want := b.searchMode(0), (SearchMode{Mode: "enter", Switched: true}); got != want {
		t.Errorf("back under the line while open: %+v, want %+v", got, want)
	}
	a.Close()
	next := searchApp(t, state, a.Config().Settings)
	if got, want := next.searchMode(ManyLines+1), (SearchMode{Mode: "enter", Recommend: true, Switched: true}); got != want {
		t.Errorf("at the next start: %+v, want %+v", got, want)
	}
}

// The user's own choice wins for good, whatever the size, and is read back
// at the next start; Reset settings forgets it.
func TestSearchModeChosen(t *testing.T) {
	state := t.TempDir()
	a := searchApp(t, state, settings.Settings{})
	a.searchMode(ManyLines + 1)
	if err := a.SetSearchMode("sometimes"); err == nil {
		t.Error("an unknown choice was taken")
	}
	// Clicking the one that is already on is a choice too: the note goes.
	if err := a.SetSearchMode("enter"); err != nil {
		t.Fatal(err)
	}
	if got, want := a.searchMode(ManyLines+1), (SearchMode{Mode: "enter", Recommend: true}); got != want {
		t.Errorf("Enter chosen: %+v, want %+v", got, want)
	}
	if err := a.SetSearchMode("type"); err != nil {
		t.Fatal(err)
	}
	a.Close()
	saved, err := settings.Load(state)
	if err != nil {
		t.Fatal(err)
	}
	b := searchApp(t, state, saved)
	for _, n := range []int{0, ManyLines + 1, 50 * ManyLines} {
		if got, want := b.searchMode(n), (SearchMode{Mode: "type", Recommend: n > ManyLines}); got != want {
			t.Errorf("typing chosen, %d lines: %+v, want %+v", n, got, want)
		}
	}
	b.mu.Lock()
	cfg := b.cfg
	b.mu.Unlock()
	plan, err := reset.Make(reset.Settings, b.where(cfg, b.Computer.ID))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.resetSettings(t.Context(), cfg, plan); err != nil {
		t.Fatal(err)
	}
	if s := b.Config().Settings.SearchMode; s != "" {
		t.Errorf("after Reset settings the choice is still %q", s)
	}
}
