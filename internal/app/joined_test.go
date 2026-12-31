package app

import (
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/profiles"
	"keepsake/internal/settings"
	"keepsake/internal/sorting"
	"keepsake/internal/travel"
)

// twoComputers opens one archive on two made-up computers, each with its
// own settings folder and ID; the second has no chat logs of its own.
func twoComputers(t *testing.T) (a, b *App) {
	t.Helper()
	a, dir := openProfileApp(t)
	b, err := Open(Config{DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "stateB"),
		Settings: settings.Settings{AutoUpdate: "off"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	b.StartUpdate(false)
	wait(t, b)
	return a, b
}

func tabOf(t *testing.T, a *App, key string) string {
	t.Helper()
	l, err := a.Lists("")
	if err != nil {
		t.Fatal(err)
	}
	row, ok := findRow(l.Rows, key)
	if !ok {
		t.Fatalf("no row %q", key)
	}
	return row.Place
}

func historyOf(t *testing.T, a *App, kind string) HistoryEntry {
	t.Helper()
	h, err := a.SortingHistory()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range h.Entries {
		if e.Kind == kind {
			return e
		}
	}
	t.Fatalf("no %s in Change History", kind)
	return HistoryEntry{}
}

// TestSortingJoined: a decision made on one computer shows on the other,
// the other can undo it, each file is written only by its own computer,
// and the newest wins even when one clock runs ahead.
func TestSortingJoined(t *testing.T) {
	a, b := twoComputers(t)
	pathA, pathB := sorting.Path(a.cfg.DataDir, a.Computer.ID), sorting.Path(b.cfg.DataDir, b.Computer.ID)
	ahead := now.Add(48 * time.Hour) // computer A's clock is two days ahead
	if _, err := a.Decide(Decision{Action: "move", Key: "bryn hale", To: sorting.Hidden}, ahead); err != nil {
		t.Fatal(err)
	}
	if got := tabOf(t, b, "bryn hale"); got != sorting.Hidden {
		t.Fatalf("B shows Bryn in %q", got)
	}
	he := historyOf(t, b, sorting.KindHide)
	if he.Where == "" || !he.Current {
		t.Errorf("Change History on B: %+v", he)
	}
	fileA, _ := os.ReadFile(pathA)
	if strings.Contains(string(fileA), "where") || strings.Contains(string(fileA), "refIn") {
		t.Errorf("A's own entry says more than it should: %s", fileA)
	}
	if _, err := b.Decide(Decision{Action: "undo", ID: he.ID}, now); err != nil {
		t.Fatal(err)
	}
	fileB, _ := os.ReadFile(pathB)
	if !strings.Contains(string(fileB), `"version": 8`) || !strings.Contains(string(fileB), `"refIn"`) {
		t.Errorf("B's undo: %s", fileB)
	}
	for _, x := range []*App{a, b} {
		if got := tabOf(t, x, "bryn hale"); got != sorting.Friends {
			t.Errorf("after B's undo: %q", got)
		}
	}
	// B moves it, with its clock two days behind A's newest entry.
	if _, err := b.Decide(Decision{Action: "move", Key: "bryn hale", To: sorting.Groups}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Decide(Decision{Action: "redo", ID: historyOf(t, a, sorting.KindHide).ID}, ahead); err != nil {
		t.Fatal(err)
	}
	for _, x := range []*App{a, b} {
		if got := tabOf(t, x, "bryn hale"); got != sorting.Groups {
			t.Errorf("the newest move does not count: %q", got)
		}
	}
	if again, _ := os.ReadFile(pathA); strings.Contains(string(again), `"by": "you",\n   "order"`) {
		t.Error("A did not need an order")
	}
	if a.SessionChanges() != 2 || b.SessionChanges() != 2 {
		t.Errorf("counted %d and %d changes made here", a.SessionChanges(), b.SessionChanges())
	}
}

// TestRulesJoined: each computer numbers its rules from its own file, so
// two rules with one number stay two rules, and either computer can change,
// switch off and put in order both.
func TestRulesJoined(t *testing.T) {
	a, b := twoComputers(t)
	ruleOf := func(x *App, text string) {
		t.Helper()
		spec := sorting.RuleSpec{Match: sorting.OpContains, Text: text, Do: sorting.DoHide}
		if _, err := x.Decide(Decision{Action: "rule", Rule: &spec}, now); err != nil {
			t.Fatal(err)
		}
	}
	ruleOf(a, "alder")
	ruleOf(b, "birch")
	rules := func(x *App) []sorting.UserRule {
		r, _, err := x.Rules()
		if err != nil {
			t.Fatal(err)
		}
		return r.State.Rules
	}
	ra, rb := rules(a), rules(b)
	if len(ra) != 2 || len(rb) != 2 || ra[0].Spec.Text != rb[0].Spec.Text {
		t.Fatalf("rules: %+v and %+v", ra, rb)
	}
	var other string
	for _, r := range rb {
		if r.Spec.Text == "alder" {
			other = r.ID
		}
	}
	if !strings.HasSuffix(other, "@"+a.Computer.ID) {
		t.Fatalf("A's rule on B is %q", other)
	}
	if _, err := b.Decide(Decision{Action: "ruleoff", Key: other, To: "off"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Decide(Decision{Action: "ruleorder", Keys: []string{rb[1].ID, rb[0].ID}}, now); err != nil {
		t.Fatal(err)
	}
	for _, x := range []*App{a, b} {
		got := rules(x)
		if got[0].Spec.Text != rb[1].Spec.Text {
			t.Errorf("order: %+v", got)
		}
		for _, r := range got {
			if r.On != (r.Spec.Text == "birch") {
				t.Errorf("switch of %s: %v", r.Spec.Text, r.On)
			}
		}
	}
}

// TestNotesJoined: notes written on the other computer are the card's when
// this one has none, and changing them there replaces them everywhere;
// notes written on both without seeing each other are both shown.
func TestNotesJoined(t *testing.T) {
	a, b := twoComputers(t)
	const who = "tamsin reed"
	mustSave(t, a, who, profiles.Notes{Notes: "from A"})
	if m := mine(t, b, who); m.Notes.Notes != "from A" || len(m.Joined) != 0 {
		t.Fatalf("B's card: %+v", m)
	}
	mustSave(t, b, who, profiles.Notes{Notes: "from A, more from B"})
	for _, x := range []*App{a, b} {
		if m := mine(t, x, who); m.Notes.Notes != "from A, more from B" || len(m.Joined) != 0 {
			t.Fatalf("after B changed A's: %+v", m)
		}
	}
	// A adds to what it sees: that replaces B's too.
	mustSave(t, a, who, profiles.Notes{Notes: "A again"})
	if m := mine(t, b, who); m.Notes.Notes != "A again" || len(m.Joined) != 0 {
		t.Fatalf("after A changed B's: %+v", m)
	}

	// Both write without seeing the other: B's notebook is out of A's
	// sight while A writes.
	const both = "bryn hale"
	hide := profiles.Path(b.cfg.DataDir, b.Computer.ID)
	mustSave(t, b, both, profiles.Notes{Notes: "B's words", Rezday: "May 4"})
	if err := os.Rename(hide, hide+"x"); err != nil {
		t.Fatal(err)
	}
	mustSave(t, a, both, profiles.Notes{Notes: "A's words"})
	if err := os.Rename(hide+"x", hide); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		app         *App
		card, other string
	}{{a, "A's words", "B's words"}, {b, "B's words", "A's words"}} {
		m := mine(t, c.app, both)
		if m.Notes.Notes != c.card || len(m.Joined) != 1 || m.Joined[0].Notes.Notes != c.other ||
			m.Joined[0].How != howComputer || m.Joined[0].Where == "" {
			t.Errorf("both: %+v", m)
		}
	}
	// Saving one leaves the other; clearing one leaves only the other.
	mustSave(t, a, both, profiles.Notes{Notes: "A's words, more"})
	if m := mine(t, a, both); len(m.Joined) != 1 {
		t.Errorf("a save hid the other computer's notes: %+v", m)
	}
	mustSave(t, b, both, profiles.Notes{})
	for _, x := range []*App{a, b} {
		if m := mine(t, x, both); m.Notes.Notes != "A's words, more" || len(m.Joined) != 0 {
			t.Errorf("after B cleared its own: %+v", m)
		}
	}
}

// TestPicturesTripsAndNamesJoined: a friend's picture, a trip's name, pin
// and pictures and an avatar's name show on the other computer; adding a
// picture to a trip that has one from the other computer keeps a copy of
// both, so the health check finds nothing missing.
func TestPicturesTripsAndNamesJoined(t *testing.T) {
	a, b := twoComputers(t)
	red, blue := madeUpPNG(t, color.NRGBA{200, 10, 10, 255}), madeUpPNG(t, color.NRGBA{10, 10, 200, 255})
	if _, err := a.SetPicture("tamsin reed", red, now); err != nil {
		t.Fatal(err)
	}
	v := travel.Visit{At: time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC), Title: "Madeup Cove (128, 128, 20)"}
	if _, err := a.travelStore().Merge("ivo_lark", []travel.Visit{v}); err != nil {
		t.Fatal(err)
	}
	key := travel.TripKey("ivo_lark", v)
	yes := true
	if _, err := a.SaveTrip(TripEdit{Key: key, Details: travel.Details{Name: "lantern night"}, Pinned: &yes}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := a.AddTripPicture(key, red, now); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetAvatarLabel("ivo_lark", "Ivo", "", now); err != nil {
		t.Fatal(err)
	}

	m := mine(t, b, "tamsin reed")
	if m.Picture == "" || b.PictureFile(m.Picture) == "" {
		t.Errorf("the friend's picture: %+v", m)
	}
	tr, err := b.trip(key)
	if err != nil || tr.Details.Name != "lantern night" || !tr.Pinned || len(tr.Pictures) != 1 {
		t.Fatalf("the trip: %+v %v", tr, err)
	}
	if _, err := b.AddTripPicture(key, blue, now); err != nil {
		t.Fatal(err)
	}
	if tr, _ := a.trip(key); len(tr.Pictures) != 2 {
		t.Errorf("A sees %d pictures", len(tr.Pictures))
	}
	if files, _ := os.ReadDir(b.profilesStore().PicturesDir()); len(files) != 2 {
		t.Errorf("B's notebook holds %d pictures, want both its trip names", len(files))
	}

	if got := b.labeler().label("ivo_lark"); got != "Ivo" {
		t.Errorf("the avatar's name on B: %q", got)
	}
	if _, err := b.SetAvatarLabel("ivo_lark", "Captain", "", now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := a.labeler().label("ivo_lark"); got != "Captain" {
		t.Errorf("the newest name on A: %q", got)
	}
	if _, err := b.SetAvatarLabel("ivo_lark", "", "", now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := a.labeler().label("ivo_lark"); got != "ivo_lark" {
		t.Errorf("after B put it back: %q", got)
	}

	if err := a.StartCheck(); err != nil {
		t.Fatal(err)
	}
	r := waitJob(t, a)
	if r == nil || r.Check == nil || len(r.Check.Problems)+len(r.Check.Notes)+len(r.Check.Others) != 0 {
		t.Errorf("health: %+v", r.Check)
	}
}

// TestDamagedOtherNotebook: another computer's file that cannot be read
// never stops this one: its last good copy counts, and nothing is written
// into its folder.
func TestDamagedOtherNotebook(t *testing.T) {
	a, b := twoComputers(t)
	for _, to := range []string{sorting.Hidden, sorting.Groups} {
		if _, err := a.Decide(Decision{Action: "move", Key: "bryn hale", To: to}, now); err != nil {
			t.Fatal(err)
		}
	}
	p := sorting.Path(a.cfg.DataDir, a.Computer.ID)
	if err := os.WriteFile(p, []byte(`{"version": 7, "entr`), 0o644); err != nil {
		t.Fatal(err)
	}
	before := tree(t, filepath.Dir(p))
	if got := tabOf(t, b, "bryn hale"); got != sorting.Hidden {
		t.Errorf("from the last good copy: %q", got)
	}
	if _, err := b.Decide(Decision{Action: "move", Key: "tamsin reed", To: sorting.Hidden}, now); err != nil {
		t.Fatal(err)
	}
	after := tree(t, filepath.Dir(p))
	if len(before) != len(after) {
		t.Error("A's folder changed")
	}
	for k, v := range before {
		if after[k] != v {
			t.Errorf("%s changed", k)
		}
	}
	if archive.IsList(archive.NamesName) != true {
		t.Error("the names file is not known")
	}
}
