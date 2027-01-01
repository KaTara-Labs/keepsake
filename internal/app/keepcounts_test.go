package app

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"keepsake/internal/calendar"
	"keepsake/internal/index"
	"keepsake/internal/reset"
	"keepsake/internal/settings"
	"keepsake/internal/sorting"
)

// The counts kept in memory (v1.2.5), through the app: a check for new
// chats that finds nothing keeps them; every change of the user's drops
// them; and after each, the lists, profiles, ranks, Calendar and totals are
// what an index with nothing kept gives. All names are made up.

// countsShown is what the counts are behind.
type countsShown struct {
	Stats    index.Stats
	Lists    []Lists // every avatar, then each
	Profiles []index.Profile
	Friends  []calendar.Friend
}

func (a *App) countsShown(t *testing.T) countsShown {
	t.Helper()
	var s countsShown
	var err error
	if s.Stats, err = a.Index().Stats(); err != nil {
		t.Fatal(err)
	}
	for _, av := range append([]index.Avatar{{}}, s.Stats.Avatars...) {
		l, err := a.Lists(av.Name)
		if err != nil {
			t.Fatal(err)
		}
		s.Lists = append(s.Lists, l)
		for _, p := range l.Rows {
			if p.Place != sorting.Friends {
				continue
			}
			v, err := a.Index().Profile(l.Rows, p.Key, av.Name, "2026-12-31")
			if err != nil {
				t.Fatal(err)
			}
			v.Took = index.ProfileTook{}
			s.Profiles = append(s.Profiles, v)
		}
		f, _, _, err := a.calendarFriends(av.Name, true)
		if err != nil {
			t.Fatal(err)
		}
		s.Friends = append(s.Friends, f...)
	}
	return s
}

// rightCounts compares what is shown with an app that has nothing kept: a
// second one, looking only, on the same folders.
func rightCounts(t *testing.T, a *App, when string) countsShown {
	t.Helper()
	ix, err := index.OpenReadOnly(a.Index().Path(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer ix.CloseReadOnly()
	ix.CountFromLines()
	a.mu.Lock()
	cold := &App{cfg: a.cfg, Computer: a.Computer, ix: ix, nb: a.nb, lookOnly: true}
	a.mu.Unlock()
	got, want := a.countsShown(t), cold.countsShown(t)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: what is shown is not what is there: totals %v, lists %v, profiles %v, Calendar %v", when,
			reflect.DeepEqual(got.Stats, want.Stats), reflect.DeepEqual(got.Lists, want.Lists),
			reflect.DeepEqual(got.Profiles, want.Profiles), reflect.DeepEqual(got.Friends, want.Friends))
	}
	return got
}

const keepAccount = "7a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"

func openCounts(t *testing.T) (*App, string) {
	t.Helper()
	dir := t.TempDir()
	logs := filepath.Join(dir, "logs")
	for name, text := range map[string]string{
		"ivy_quillon/Marlow Finch.txt":        "[2026/11/01 10:00]  Marlow Finch: hello\n[2026/11/01 10:01]  Ivy Quillon: hello you\n[2026/11/02 10:00]  Marlow Finch: my rezday is 4 March 2012\n[2026/11/02 10:01]  Ivy Quillon: noted\n",
		"ivy_quillon/Marlow Attic.txt":        "[2026/11/03 10:00]  Marlow Attic: me again\n[2026/11/03 10:01]  Ivy Quillon: hi again\n",
		"ivy_quillon/Dov Ashcombe.txt":        "[2026/11/04 10:00]  Dov Ashcombe: hi\n[2026/11/04 10:01]  Ivy Quillon: hi Dov\n",
		"ivy_quillon/Conference 7a2b9c1d.txt": "[2026/11/05 10:00]  Juno Brightwell: quick conference\n",
		"orla_vale/Marlow Finch.txt":          "[2026/11/06 10:00]  Marlow Finch: hi Orla\n[2026/11/06 10:01]  Oriel Vale: hi, it was my old name\n",
		keepAccount + "/Tamsin Reed.txt":      "[2026/11/07 10:00]  Wren Ashdown: hello\n[2026/11/07 10:01]  Tamsin Reed: hello you\n",
	} {
		p := filepath.Join(logs, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a, err := Open(Config{LogRoots: []string{logs}, DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state"),
		Settings: settings.Settings{AutoUpdate: "off", LogRootsChosen: true, DeepLogRoots: []string{logs}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.StartUpdate(true)
	wait(t, a)
	return a, logs
}

// check is Check for new chats. It says whether the counts were kept.
func check(t *testing.T, a *App) bool {
	t.Helper()
	gen := a.Index().Gen()
	a.StartUpdate(true)
	if s := wait(t, a); s.Last.Error != "" || len(s.Last.Problems) > 0 {
		t.Fatalf("%+v", s.Last)
	}
	return a.Index().Gen() == gen
}

func TestEmptyCheckKeepsCounts(t *testing.T) {
	a, _ := openCounts(t)
	before := rightCounts(t, a, "at first")
	for range 3 {
		if !check(t, a) {
			t.Error("a check that found nothing dropped the counts")
		}
	}
	if !reflect.DeepEqual(rightCounts(t, a, "after empty checks"), before) {
		t.Error("the numbers changed")
	}
}

func TestEachChangeDropsCounts(t *testing.T) {
	a, logs := openCounts(t)
	last := 0
	decide := func(d Decision) func() {
		return func() {
			t.Helper()
			if d.Action == "undo" || d.Action == "redo" {
				d.ID = last
			}
			added, err := a.Decide(d, now)
			if err != nil || len(added) == 0 {
				t.Fatalf("%+v: %v, %v", d, added, err)
			}
			if d.Action != "undo" && d.Action != "redo" {
				last = added[len(added)-1].ID
			}
		}
	}
	conference := ""
	for _, p := range rightCounts(t, a, "at first").Lists[0].Rows {
		if p.Place == sorting.Conferences {
			conference = p.Key
		}
	}
	label := 0
	for _, s := range []struct {
		name string
		do   func()
		same bool // nothing shown here changes
	}{
		{"merge", decide(Decision{Action: "merge", Key: "marlow attic", To: "marlow finch"}), false},
		{"undo of the merge", decide(Decision{Action: "undo"}), false},
		{"redo of the merge", decide(Decision{Action: "redo"}), false},
		{"split off", decide(Decision{Action: "unmerge", Key: "marlow finch"}), false},
		{"move", decide(Decision{Action: "move", Key: "dov ashcombe", To: sorting.Groups}), false},
		{"hide", decide(Decision{Action: "move", Key: "dov ashcombe", To: sorting.Hidden}), false},
		{"undo of the hide", decide(Decision{Action: "undo"}), false},
		{"rename", func() { decide(Decision{Action: "rename", Key: conference, To: "Market day"})() }, false},
		{"nickname", decide(Decision{Action: "nickname", Key: "marlow finch", To: "Marly"}), false},
		{"a rule", decide(Decision{Action: "rule", Rule: &sorting.RuleSpec{Match: sorting.OpContains, Text: "Tamsin", Do: sorting.DoMove, Place: sorting.Groups}}), false},
		{"undo of the rule", decide(Decision{Action: "undo"}), false},
		{"Also known as", decide(Decision{Action: "ownname", Key: "orla_vale", To: "Oriel Vale"}), false},
		{"Also known as, taken off", decide(Decision{Action: "unownname", Key: "orla_vale", To: "Oriel Vale"}), false},
		{"an account named", func() {
			if _, err := a.SetAvatarLabel(keepAccount, "Wren Ashdown", "", now); err != nil {
				t.Fatal(err)
			}
			h := a.labelHistory()
			label = h[len(h)-1].ID
		}, false},
		{"undo of the name", func() {
			if _, err := a.UndoLabel(label, false, now); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"another avatar named", func() { // no talk number rests on it, but Travel's guesses may
			if _, err := a.SetAvatarLabel("orla_vale", "Orla", "", now); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"avatar turned off", func() {
			if c, err := a.UseAvatar("orla_vale", false, "", now); err != nil || !c.Changed {
				t.Fatalf("%+v %v", c, err)
			}
		}, false},
		{"avatar turned on", func() {
			if c, err := a.UseAvatar("orla_vale", true, "", now); err != nil || !c.Changed {
				t.Fatalf("%+v %v", c, err)
			}
			wait(t, a)
		}, false},
		{"new lines", func() {
			f, err := os.OpenFile(filepath.Join(logs, "ivy_quillon", "Dov Ashcombe.txt"), os.O_APPEND|os.O_WRONLY, 0o644)
			if err != nil {
				t.Fatal(err)
			}
			f.WriteString("[2026/11/30 10:00]  Dov Ashcombe: still there?\n")
			f.Close()
			check(t, a)
		}, false},
		{"an import", func() {
			from := filepath.Join(t.TempDir(), "old", "ivy_quillon")
			os.MkdirAll(from, 0o755)
			os.WriteFile(filepath.Join(from, "Fern Oakridge.txt"), []byte("[2025/01/02 10:00]  Fern Oakridge: long ago\n"), 0o644)
			if err := a.StartImport(filepath.Dir(from)); err != nil {
				t.Fatal(err)
			}
			if r := waitJob(t, a); !r.OK || r.Import.Added != 1 {
				t.Fatalf("%+v", r)
			}
		}, false},
		{"Rebuild search index", func() {
			if err := a.StartRebuild(); err != nil {
				t.Fatal(err)
			}
			wait(t, a)
		}, true},
		{"Delete search index", func() {
			if err := a.StartReset(reset.Index, ConfirmWord); err != nil {
				t.Fatal(err)
			}
			waitJob(t, a)
			wait(t, a)
		}, true},
	} {
		before := rightCounts(t, a, "before "+s.name)
		gen := a.Index().Gen()
		s.do()
		if a.Index().Gen() == gen {
			t.Errorf("%s: the counts were not dropped", s.name)
		}
		if got := rightCounts(t, a, "after "+s.name); reflect.DeepEqual(got, before) != s.same {
			t.Errorf("%s: what is shown stayed the same: %v, want %v", s.name, !s.same, s.same)
		}
		if !check(t, a) {
			t.Errorf("an empty check after %s dropped the counts", s.name)
		}
	}
}

// A name for an avatar reaches what Travel keeps, also where no talk number
// rests on it, and a name that came from another computer does at the next
// check.
func TestNamesDropWhatTravelKeeps(t *testing.T) {
	a, _ := openCounts(t)
	gen := a.Index().Gen()
	a.Index().SetOwnNames(a.ownNames())
	if a.Index().Gen() != gen {
		t.Error("the same names count as a change")
	}
	n := a.ownNames()
	n.Given = map[string]string{"orla_vale": "Orla"}
	a.Index().SetOwnNames(n)
	if a.Index().Gen() == gen {
		t.Error("another name does not count as a change")
	}
	if check(t, a) { // the app's own names again
		t.Error("the names told by a check do not count as a change")
	}
}
