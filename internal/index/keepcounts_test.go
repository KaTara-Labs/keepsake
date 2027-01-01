package index

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/parser"
	"keepsake/internal/sorting"
	"keepsake/internal/tidy"
	"keepsake/internal/update"
)

// The counts kept in memory (v1.2.5): a Sync that found nothing keeps them,
// anything that wrote to the index drops them, and what is shown is always
// what an index opened afresh, with nothing kept, works out. All made up.

// countsArchive is an archive that can grow.
type countsArchive struct {
	t          *testing.T
	ix         *Index
	logs, data string
}

func newCounts(t *testing.T, files map[string]string) *countsArchive {
	t.Helper()
	ix, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ix.Close() })
	c := &countsArchive{t, ix, t.TempDir(), t.TempDir()}
	c.archive(files)
	c.sync()
	return c
}

// archive adds log files, or lines to them, and archives what is new.
func (c *countsArchive) archive(files map[string]string) {
	c.t.Helper()
	for name, text := range files {
		p := filepath.Join(c.logs, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			c.t.Fatal(err)
		}
		was, _ := os.ReadFile(p)
		if err := os.WriteFile(p, append(was, text...), 0o644); err != nil {
			c.t.Fatal(err)
		}
	}
	nb, _ := archive.OpenNotebook(c.data, "studio-0001")
	ms, _ := archive.LoadManifests(c.data, "studio-0001", "Studio")
	if res, err := update.Run(context.Background(), []string{c.logs}, nb, ms, c.ix, nil); err != nil || len(res.Problems) > 0 {
		c.t.Fatalf("update: %v %v", err, res.Problems)
	}
}

func (c *countsArchive) sync() SyncResult {
	c.t.Helper()
	r, err := c.ix.Sync(context.Background(), c.data, nil)
	if err != nil {
		c.t.Fatal(err)
	}
	return r
}

// shown is everything worked out from the kept counts.
type shown struct {
	Stats    Stats
	Rows     []Person
	Profiles []Profile
	Self     []SelfTotal
}

func showAll(t *testing.T, ix *Index) shown {
	t.Helper()
	var s shown
	var err error
	if s.Stats, err = ix.Stats(); err != nil {
		t.Fatal(err)
	}
	if s.Rows, err = ix.Rows("", plainRules); err != nil {
		t.Fatal(err)
	}
	for _, p := range s.Rows {
		if p.Place != sorting.Friends {
			continue
		}
		pr, err := ix.Profile(s.Rows, p.Key, "", "2026-12-31")
		if err != nil {
			t.Fatal(err)
		}
		pr.Took = ProfileTook{}
		s.Profiles = append(s.Profiles, pr)
	}
	if s.Self, err = ix.SelfTotals(nil); err != nil {
		t.Fatal(err)
	}
	if _, err = ix.confSpeakers(); err != nil {
		t.Fatal(err)
	}
	return s
}

// right compares what is shown with an index that has nothing kept.
func (c *countsArchive) right(when string) shown {
	c.t.Helper()
	cold, err := OpenReadOnly(c.ix.path, true)
	if err != nil {
		c.t.Fatal(err)
	}
	defer cold.CloseReadOnly()
	cold.CountFromLines()
	got, want := showAll(c.t, c.ix), showAll(c.t, cold)
	if !reflect.DeepEqual(got, want) {
		c.t.Errorf("%s: what is shown is not what is there: totals %v, rows %v, profiles %v, own lines %v", when,
			reflect.DeepEqual(got.Stats, want.Stats), reflect.DeepEqual(got.Rows, want.Rows),
			reflect.DeepEqual(got.Profiles, want.Profiles), reflect.DeepEqual(got.Self, want.Self))
	}
	// And with what the index keeps written down, as at the next launch.
	next, err := OpenReadOnly(c.ix.path, true)
	if err != nil {
		c.t.Fatal(err)
	}
	defer next.CloseReadOnly()
	if _, ok, err := next.loadCounts(); !ok || err != nil {
		c.t.Errorf("%s: the index has no counts written down: %v", when, err)
	}
	if !reflect.DeepEqual(showAll(c.t, next), want) {
		c.t.Errorf("%s: the counts written down are not what is there", when)
	}
	return got
}

// kept says which of the counts in memory would be used again.
func (ix *Index) kept() (stats, totals, speakers, talk bool) {
	ix.statsMu.Lock()
	defer ix.statsMu.Unlock()
	return ix.stats != nil && !ix.dirty, ix.totals != nil && ix.totalsGen == ix.gen,
		ix.confSpk != nil && ix.confGen == ix.gen, ix.talkData != nil && ix.talkGen == ix.gen
}

func (c *countsArchive) wantKept(when string, want bool) {
	c.t.Helper()
	if a, b, s, d := c.ix.kept(); a != want || b != want || s != want || d != want {
		c.t.Errorf("%s: kept: totals %v, lines per chat %v, speakers %v, talking days %v; want all %v", when, a, b, s, d, want)
	}
}

func TestEmptySyncKeepsCounts(t *testing.T) {
	c := newCounts(t, peopleLogs)
	before := c.right("at first")
	gen := c.ix.Gen()
	stats, totals, talk := c.ix.stats, &c.ix.totals[0], c.ix.talkData
	for range 3 {
		c.archive(nil)
		if r := c.sync(); r.Chunks != 0 || r.Lines != 0 {
			t.Fatalf("something was new: %+v", r)
		}
		c.wantKept("after a Sync that found nothing", true)
	}
	if c.ix.Gen() != gen {
		t.Error("what the app keeps by Gen was dropped")
	}
	if got := c.right("after three empty Syncs"); !reflect.DeepEqual(got, before) {
		t.Error("the numbers changed")
	}
	if c.ix.stats != stats || &c.ix.totals[0] != totals || c.ix.talkData != talk {
		t.Error("something was counted again")
	}

	// Opened again, as at the next launch: the same.
	path := c.ix.path
	c.ix.Close()
	ix, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	c.ix = ix
	c.sync()
	c.right("opened again")
	c.sync()
	c.wantKept("opened again, after an empty Sync", true)
}

// Whatever changes the lines or the talking days drops the counts, and the
// next numbers are right at once.
func TestChangesDropCounts(t *testing.T) {
	files := linkLogs()
	for k, v := range peopleLogs {
		files[k] += v
	}
	const account = "7a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"
	files[account+"/Tamsin Reed.txt"] = "[2026/11/05 10:00]  Wren Ashdown: hello\n[2026/11/05 10:01]  Tamsin Reed: hello you\n"
	files["orla_vale/Moss Fenn.txt"] = "[03/04/2026 10:01]  Moss Fenn: hi\n[03/04/2026 10:02]  Orla Vale: hi Moss\n" +
		"[03/04/2026 10:03]  Moss Fenn: tea?\n[03/04/2026 10:04]  Orla Vale: yes\n"
	c := newCounts(t, files)
	ctx := context.Background()
	lines := c.right("at first").Stats.Lines

	for _, s := range []struct {
		name string
		do   func()
		rows bool // what is shown changes too
	}{
		{"new lines", func() {
			c.archive(map[string]string{"ivy_quillon/Dov Ashcombe.txt": "[2026/11/30 10:00]  Ivy Quillon: hi Dov\n"})
			if r := c.sync(); r.Lines != 1 {
				t.Errorf("%+v", r)
			}
		}, true},
		{"another computer's lines", func() { // as an import or a parcel brings
			nb, _ := archive.OpenNotebook(c.data, "willow-0002")
			ms, _ := archive.LoadManifests(c.data, "willow-0002", "Willow")
			logs := t.TempDir()
			os.MkdirAll(filepath.Join(logs, "ivy_quillon"), 0o755)
			os.WriteFile(filepath.Join(logs, "ivy_quillon", "New Friend.txt"), []byte("[2026/12/01 10:00]  New Friend: hello\n"), 0o644)
			if _, err := update.Run(ctx, []string{logs}, nb, ms, c.ix, nil); err != nil {
				t.Fatal(err)
			}
			c.sync()
		}, true},
		{"the answer to a date question", func() {
			c.ix.SetDateReading(DateReading{Region: parser.OrderDMY})
			c.ix.WantRedate()
			c.sync()
		}, true},
		{"a name for an account", func() {
			c.ix.SetOwnNames(Names{Given: map[string]string{key(account): "Wren Ashdown"}})
			if done, err := c.ix.ApplyOwnNames(time.Second); !done || err != nil {
				t.Errorf("%v %v", done, err)
			}
		}, true},
		{"a name taken back, seen by the next Sync", func() {
			c.ix.SetOwnNames(Names{})
			c.sync()
		}, true},
		{"who a link is", func() {
			c.ix.SetAgentNames(map[string]string{mossID: "Moss Fenn"})
			if done, err := c.ix.NameAgents(); !done || err != nil {
				t.Errorf("%v %v", done, err)
			}
		}, false},
		{"who a link is, seen by the next Sync", func() {
			c.ix.SetAgentNames(map[string]string{mossID: "Moss Ferrow"})
			c.sync()
		}, false},
		{"talking days left from a run cut short", func() {
			if _, err := c.ix.db.Exec(`INSERT INTO talkdirty(chat) SELECT id FROM chats WHERE type = 'im' LIMIT 1`); err != nil {
				t.Fatal(err)
			}
			c.sync()
		}, false},
		{"a Sync that failed", func() {
			ctx, stop := context.WithCancel(ctx)
			defer stop()
			if _, err := c.ix.db.Exec(`ALTER TABLE talkdirty RENAME TO away`); err != nil {
				t.Fatal(err)
			}
			if _, err := c.ix.Sync(ctx, c.data, nil); err == nil {
				t.Error("no error")
			}
			if _, err := c.ix.db.Exec(`ALTER TABLE away RENAME TO talkdirty`); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"Rebuild", func() {
			if err := c.ix.Rebuild(); err != nil {
				t.Fatal(err)
			}
			if st, err := c.ix.Stats(); err != nil || st.Lines != 0 {
				t.Errorf("an empty index shows %d lines, %v", st.Lines, err)
			}
			c.sync()
		}, false},
	} {
		before := c.right("before " + s.name)
		c.wantKept("before "+s.name, true)
		gen := c.ix.Gen()
		s.do()
		c.wantKept("after "+s.name, false)
		if c.ix.Gen() == gen {
			t.Errorf("%s: what the app keeps by Gen was not dropped", s.name)
		}
		if got := c.right("after " + s.name); reflect.DeepEqual(got, before) == s.rows {
			t.Errorf("%s: what is shown changed: %v, want %v", s.name, !s.rows, s.rows)
		}
		c.sync()
		c.wantKept("an empty Sync after "+s.name, true)
	}
	if got := c.right("at the end").Stats.Lines; got != lines+2 {
		t.Errorf("%d lines, want %d", got, lines+2)
	}
}

// A change that moves rows about writes nothing to the index: Forget drops
// what was counted per chat, and only the count of all lines stays.
func TestForget(t *testing.T) {
	c := newCounts(t, peopleLogs)
	before := c.right("at first")
	c.ix.Forget()
	if stats, totals, speakers, talk := c.ix.kept(); !stats || totals || speakers || talk {
		t.Errorf("kept: %v %v %v %v", stats, totals, speakers, talk)
	}
	if !reflect.DeepEqual(c.right("after Forget"), before) {
		t.Error("the numbers changed")
	}
}

// Tidy archive moves lines to merged chunks: counted again, the same.
func TestTidyDropsCounts(t *testing.T) {
	from := newCounts(t, peopleLogs)
	data := liveArchive(t, from.data, "studio-0001", 2)
	c := &countsArchive{t: t, ix: openIndex(t, data), data: data}
	before := c.right("before")
	nb, err := archive.OpenNotebook(data, "studio-0001")
	if err != nil {
		t.Fatal(err)
	}
	if res, err := tidy.Run(context.Background(), nb, time.Now(), nil); err != nil || res.Merged == 0 {
		t.Fatalf("%+v %v", res, err)
	}
	c.sync()
	c.wantKept("after Tidy archive", false)
	if !reflect.DeepEqual(c.right("after Tidy archive"), before) {
		t.Error("the numbers changed")
	}
	c.sync()
	c.wantKept("an empty Sync after Tidy archive", true)
}

// While lines arrive the lists may be a second old. Once the change is
// finished they may not, even when a count that began before it ends after
// it: no later check would put that right any more.
func TestLateCountIsNotKept(t *testing.T) {
	c := newCounts(t, peopleLogs)
	c.right("at first")
	old, gen := slices.Clone(c.ix.totals), c.ix.gen
	c.archive(map[string]string{"ivy_quillon/Dov Ashcombe.txt": "[2026/11/30 10:00]  Ivy Quillon: hi Dov\n"})
	c.sync()
	// The count begun before the change ends now.
	c.ix.statsMu.Lock()
	c.ix.totals, c.ix.totalsGen, c.ix.totalsAt = old, gen, time.Now()
	c.ix.statsMu.Unlock()
	c.right("a late count")

	// During a change, an answer up to a second old is still fine.
	c.ix.changed()
	c.ix.totals[0].lines += 1000
	if got, err := c.ix.chatTotals(); err != nil || got[0].lines < 1000 {
		t.Errorf("counted again at once while lines arrive: %d, %v", got[0].lines, err)
	}
	c.ix.settled()
	c.right("after the change")
}

// What one index counted is never taken for another's.
func TestGenIsNeverShared(t *testing.T) {
	a, b := newCounts(t, peopleLogs), newCounts(t, peopleLogs)
	ro, err := OpenReadOnly(a.ix.path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.CloseReadOnly()
	empty, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer empty.Close()
	seen := map[int64]bool{}
	for _, ix := range []*Index{a.ix, b.ix, ro, empty} {
		if seen[ix.Gen()] {
			t.Errorf("number %d twice", ix.Gen())
		}
		seen[ix.Gen()] = true
	}
}
