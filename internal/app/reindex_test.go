package app

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/index"
)

// What an index says about who made it.
const (
	byV129  = `DELETE FROM meta WHERE key='reader'; UPDATE meta SET value='7' WHERE key='schema'`
	byOne   = `UPDATE meta SET value='1' WHERE key='reader'`
	byOld   = `DELETE FROM meta WHERE key='reader'; UPDATE meta SET value='5' WHERE key='schema'`
	byNewer = `UPDATE meta SET value='99' WHERE key='reader'`
)

// oldArchive is the archive of v0.4.2 (see testdata/oldarchives) with its
// logs, and a finished index that made then changes.
func oldArchive(t *testing.T, made string) Config {
	t.Helper()
	dir := t.TempDir()
	cfg := Config{LogRoots: []string{filepath.Join(dir, "logs")}, DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state")}
	for from, to := range map[string]string{"logs": cfg.LogRoots[0], "v0.4.2": cfg.DataDir} {
		if err := os.CopyFS(to, os.DirFS(filepath.Join("..", "..", "testdata", "oldarchives", from))); err != nil {
			t.Fatal(err)
		}
	}
	a := open(t, cfg)
	if q := a.AskIndex(); q != nil {
		t.Fatalf("no index yet, and it asks: %+v", q)
	}
	a.StartUpdate(true)
	if st := wait(t, a); st.Stats.Lines != 37 {
		t.Fatalf("%d lines, want 37", st.Stats.Lines)
	}
	a.Close()
	change(t, cfg, made)
	return cfg
}

func indexFile(cfg Config) string { return filepath.Join(cfg.StateDir, index.FileName) }

func change(t *testing.T, cfg Config, made string) {
	t.Helper()
	if made == "" {
		return
	}
	db, err := sql.Open("sqlite", indexFile(cfg))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(made); err != nil {
		t.Fatal(err)
	}
}

func open(t *testing.T, cfg Config) *App {
	t.Helper()
	a, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	return a
}

// asks waits until the question is measured.
func asks(t *testing.T, a *App) IndexAsk {
	t.Helper()
	for range 1000 {
		q := a.AskIndex()
		if q == nil {
			t.Fatal("it does not ask")
		}
		if q.State == "ask" && (q.Time != "" || q.Note != "") {
			return *q
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the question is never ready")
	return IndexAsk{}
}

// settled waits until the question is gone and the check after it is done.
func settled(t *testing.T, a *App) Status {
	t.Helper()
	for range 1000 {
		if q := a.AskIndex(); q == nil {
			time.Sleep(20 * time.Millisecond) // the check starts
			return wait(t, a)
		} else if q.Note != "" {
			t.Fatalf("it asks again: %s", q.Note)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the rebuild does not end")
	return Status{}
}

// archiveOf is every file of the archive's chunks with its contents, and the
// number of lines in them.
func archiveOf(t *testing.T, cfg Config) (map[string]string, int) {
	t.Helper()
	files, lines := map[string]string{}, 0
	chunks, err := archive.ListChunks(cfg.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range chunks {
		b, err := os.ReadFile(filepath.Join(cfg.DataDir, filepath.FromSlash(c.Path)))
		if err != nil {
			t.Fatal(err)
		}
		recs, err := archive.ReadRecords(cfg.DataDir, c)
		if err != nil {
			t.Fatal(err)
		}
		files[c.Path], lines = string(b), lines+len(recs)
	}
	return files, lines
}

// sides are the files beside the index that should not stay.
func sides(cfg Config) (out []string) {
	for _, p := range index.SideFiles(indexFile(cfg)) {
		if _, err := os.Stat(p); err == nil {
			out = append(out, filepath.Base(p))
		}
	}
	return out
}

// made is what the index file says now.
func made(t *testing.T, cfg Config) index.Made {
	t.Helper()
	m, err := index.LookAt(indexFile(cfg))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// Nothing to rebuild: an empty start, this version's own index, an old
// index with nothing in it, and an archive that is not there just now.
func TestIndexAsksNobody(t *testing.T) {
	cfg := oldArchive(t, "")
	a := open(t, cfg)
	if q := a.AskIndex(); q != nil {
		t.Errorf("the same version asks: %+v", q)
	}
	if !a.OpenCheck(true) {
		t.Error("the check at launch did not start")
	}
	if st := wait(t, a); st.Stats.Lines != 37 || st.OldIndex {
		t.Errorf("%d lines, old %v", st.Stats.Lines, st.OldIndex)
	}
	a.Close()

	change(t, cfg, byV129)
	away := cfg.DataDir + "-away"
	os.Rename(cfg.DataDir, away)
	a = open(t, cfg)
	if st, _ := a.Status(); st.Index != nil || st.Stats.Lines != 37 {
		t.Errorf("the archive is away: %+v, %d lines", st.Index, st.Stats.Lines)
	}
	a.Close()

	dir := t.TempDir()
	empty := Config{LogRoots: []string{filepath.Join(dir, "logs")}, DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state")}
	open(t, empty).Close()
	for _, m := range []string{byV129, byOld, byNewer} {
		change(t, empty, m)
		a := open(t, empty)
		if q := a.AskIndex(); q != nil {
			t.Errorf("an empty index asks: %+v", q)
		}
		a.Close()
	}
}

// An older index: Keepsake asks, and nothing at all runs until it has an
// answer. Rebuilt once, it never asks again.
func TestIndexRebuiltOnce(t *testing.T) {
	for name, m := range map[string]string{"v1.2.9": byV129, "an older reader": byOne, "tables too old": byOld} {
		t.Run(name, func(t *testing.T) {
			cfg := oldArchive(t, m)
			files, _ := archiveOf(t, cfg)
			a := open(t, cfg)
			q := asks(t, a)
			if q.Why != AskOlder || q.CanWait != (m != byOld) || q.Lines != 37 || q.Time != "under a minute" || q.NoSpace != "" || q.Gone != 0 {
				t.Errorf("the question: %+v", q)
			}
			started := a.OpenCheck(true) || a.CheckNew(true) || a.StartUpdate(false) || a.startAuto(time.Now().Add(time.Hour)) || a.startAutoBackup(time.Now().Add(time.Hour))
			if started {
				t.Error("something started before the answer")
			}
			for what, err := range map[string]error{"check": a.StartCheck(), "backup": a.StartBackup(false), "move": a.StartMove(MoveIndex, t.TempDir(), false), "debug": a.StartDebug()} {
				if !errors.Is(err, ErrAsk) {
					t.Errorf("%s before the answer: %v", what, err)
				}
			}
			if err := a.StartReindex(); err != nil {
				t.Fatal(err)
			}
			st := settled(t, a)
			if st.Stats.Lines != 37 || st.Building || st.OldIndex {
				t.Errorf("afterwards %d lines, building %v, old %v", st.Stats.Lines, st.Building, st.OldIndex)
			}
			if left := sides(cfg); left != nil {
				t.Errorf("left beside the index: %v", left)
			}
			if got, err := a.Index().Count(context.Background(), "from:marigold.evermore", index.Filters{HideSystem: true}); err != nil || got.Total != 9 {
				t.Errorf("%d lines of the friend with the long name, want 9 (%v)", got.Total, err)
			}
			a.Close()
			after, n := archiveOf(t, cfg)
			if n != 37 || len(after) != len(files) {
				t.Errorf("the archive has %d lines in %d files, want 37 in %d", n, len(after), len(files))
			}
			for p, b := range files {
				if after[p] != b {
					t.Error("an archive file changed")
				}
			}
			if got := made(t, cfg); got.Age != index.AgeCurrent || got.Reader != index.Reader {
				t.Errorf("the index says %+v", got)
			}
			b := open(t, cfg)
			if q := b.AskIndex(); q != nil {
				t.Errorf("it asks again: %+v", q)
			}
			if b.StartReindex() == nil {
				t.Error("a second rebuild started")
			}
		})
	}
}

// Not now: the old index works, new chats are archived and found once, and
// the next start asks again.
func TestIndexNotNow(t *testing.T) {
	cfg := oldArchive(t, byV129)
	a := open(t, cfg)
	asks(t, a)
	log, err := os.OpenFile(filepath.Join(cfg.LogRoots[0], "wren_holloway", "cleo.marsh.txt"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	log.WriteString("[2026/10/03 10:05]  [Cleo] ~ Night Shift ~ (cleo.marsh): one lantern more\n")
	log.Close()
	if err := a.KeepOldIndex(); err != nil {
		t.Fatal(err)
	}
	st := settled(t, a)
	if st.Stats.Lines != 38 || !st.OldIndex || st.Index != nil {
		t.Errorf("%d lines, want 38; old %v, asks %+v", st.Stats.Lines, st.OldIndex, st.Index)
	}
	if n, err := a.Index().Count(context.Background(), "lantern more", index.Filters{}); err != nil || n.Total != 1 {
		t.Errorf("the new line is found %d times (%v)", n.Total, err)
	}
	a.StartUpdate(true)
	wait(t, a)
	a.Close()
	if _, n := archiveOf(t, cfg); n != 38 {
		t.Errorf("%d lines in the archive, want 38", n)
	}
	if m := made(t, cfg); m.Age != index.AgeOlder || m.Reader != 1 {
		t.Errorf("the old index says %+v", m)
	}

	// Put off, then done from Settings; a Cancel there asks nothing.
	a = open(t, cfg)
	asks(t, a)
	a.KeepOldIndex()
	settled(t, a)
	stopAt(t, a, 1)
	if err := a.StartReindex(); err != nil {
		t.Fatal(err)
	}
	if st := wait(t, a); st.Index != nil || st.Stats.Lines != 38 || st.Job == nil || !st.Job.Cancelled {
		t.Errorf("after the Cancel: %+v, %d lines, %+v", st.Index, st.Stats.Lines, st.Job)
	}
	atStep = func(context.Context, int) {}
	if err := a.StartReindex(); err != nil {
		t.Fatal(err)
	}
	if st := settled(t, a); st.Stats.Lines != 38 || st.OldIndex {
		t.Errorf("after the rebuild: %d lines, old %v", st.Stats.Lines, st.OldIndex)
	}
}

// stopAt presses Cancel when a rebuild begins the step.
func stopAt(t *testing.T, a *App, step int) {
	t.Helper()
	was := atStep
	atStep = func(ctx context.Context, no int) {
		if no == step {
			a.Stop()
			<-ctx.Done()
		}
	}
	t.Cleanup(func() { atStep = was })
}

// Cancel at any step leaves the old index, and the question open.
func TestIndexCancel(t *testing.T) {
	for _, step := range []int{1, 3} {
		cfg := oldArchive(t, byV129)
		a := open(t, cfg)
		asks(t, a)
		stopAt(t, a, step)
		if err := a.StartReindex(); err != nil {
			t.Fatal(err)
		}
		q := asks(t, a)
		for q.Note == "" {
			q = asks(t, a)
		}
		if q.Failed || !q.CanWait || !strings.Contains(q.Note, "Nothing has been changed") {
			t.Errorf("step %d: %+v", step, q)
		}
		if st := wait(t, a); st.Stats.Lines != 37 || !st.OldIndex {
			t.Errorf("step %d: %d lines, old %v", step, st.Stats.Lines, st.OldIndex)
		}
		if left := sides(cfg); left != nil {
			t.Errorf("step %d left %v", step, left)
		}
		if err := a.KeepOldIndex(); err != nil {
			t.Error(err)
		}
		settled(t, a)
		a.Close()
	}
}

// Keepsake is closed in the middle: the next start says so, with the old
// index in use, and the rebuild can be done then.
func TestIndexInterrupted(t *testing.T) {
	cfg := oldArchive(t, byV129)
	a := open(t, cfg)
	asks(t, a)
	began := make(chan struct{})
	atStep = func(ctx context.Context, no int) {
		if no == 1 {
			close(began)
			<-ctx.Done()
		}
	}
	defer func() { atStep = func(context.Context, int) {} }()
	if err := a.StartReindex(); err != nil {
		t.Fatal(err)
	}
	<-began
	if q := a.AskIndex(); q == nil || q.State != "running" || q.Progress == nil {
		t.Errorf("while it runs: %+v", q)
	}
	// The old index answers meanwhile.
	if n, err := a.Index().Count(context.Background(), "morning", index.Filters{}); err != nil || n.Total != 2 {
		t.Errorf("a search meanwhile finds %d (%v)", n.Total, err)
	}
	if err := a.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	a.Close()
	if left := sides(cfg); !slices.Equal(left, []string{index.FileName + ".rebuilding"}) {
		t.Errorf("left beside the index: %v", left)
	}
	atStep = func(context.Context, int) {}
	b := open(t, cfg)
	if q := asks(t, b); q.Why != AskInterrupted || !q.CanWait {
		t.Errorf("the next start: %+v", q)
	}
	if err := b.StartReindex(); err != nil {
		t.Fatal(err)
	}
	if st := settled(t, b); st.Stats.Lines != 37 || st.OldIndex || sides(cfg) != nil {
		t.Errorf("%d lines, old %v, left %v", st.Stats.Lines, st.OldIndex, sides(cfg))
	}
}

// A newer Keepsake made the index: nothing is touched, and there is no Not
// now, until the user says rebuild.
func TestIndexNewer(t *testing.T) {
	cfg := oldArchive(t, byNewer)
	before, _ := os.ReadFile(indexFile(cfg))
	manifests := func() string {
		var all strings.Builder
		ms, _ := filepath.Glob(filepath.Join(cfg.DataDir, "notebooks", "*", "manifest.json"))
		for _, m := range ms {
			b, _ := os.ReadFile(m)
			all.Write(b)
		}
		return all.String()
	}
	notebook := manifests()
	a := open(t, cfg)
	if q := asks(t, a); q.Why != AskNewer || q.CanWait {
		t.Errorf("the question: %+v", q)
	}
	if a.OpenCheck(true) || a.KeepOldIndex() == nil {
		t.Error("it can be passed by")
	}
	if err := a.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	a.Close()
	if after, _ := os.ReadFile(indexFile(cfg)); !bytes.Equal(before, after) || sides(cfg) != nil || manifests() != notebook {
		t.Error("the newer version's data was changed")
	}
	a = open(t, cfg)
	asks(t, a)
	stand := a.ask.standIn
	if err := a.StartReindex(); err != nil {
		t.Fatal(err)
	}
	if st := settled(t, a); st.Stats.Lines != 37 {
		t.Errorf("%d lines", st.Stats.Lines)
	}
	if _, err := os.Stat(stand); err == nil {
		t.Error("the stand-in is still there")
	}
}

// -rebuild is an answer too, for every old or newer index.
func TestIndexRebuildOption(t *testing.T) {
	for _, m := range []string{byV129, byOld, byNewer} {
		cfg := oldArchive(t, m)
		a := open(t, cfg)
		if err := a.Rebuild(); err != nil {
			t.Fatal(err)
		}
		if !a.OpenCheck(false) {
			t.Error("the rebuild did not start")
		}
		if st := wait(t, a); st.Stats.Lines != 37 || st.Index != nil || st.OldIndex {
			t.Errorf("%d lines, %+v", st.Stats.Lines, st.Index)
		}
		a.Close()
	}
}

// A new index that lacks lines the old one has is not used.
func TestIndexKeptWhenLinesAreMissing(t *testing.T) {
	cfg := oldArchive(t, byV129)
	chunks, _ := archive.ListChunks(cfg.DataDir)
	p := filepath.Join(cfg.DataDir, filepath.FromSlash(chunks[0].Path))
	good, _ := os.ReadFile(p)
	os.WriteFile(p, good[:len(good)/2], 0o644)
	a := open(t, cfg)
	asks(t, a)
	if err := a.StartReindex(); err != nil {
		t.Fatal(err)
	}
	q := asks(t, a)
	for q.Note == "" {
		q = asks(t, a)
	}
	if !q.Failed || !strings.HasPrefix(q.Note, "1 of your archive's files could not be read") || !strings.Contains(q.Note, "old search index is as it was") {
		t.Errorf("%+v", q)
	}
	if st := wait(t, a); st.Stats.Lines != 37 || sides(cfg) != nil {
		t.Errorf("%d lines, left %v", st.Stats.Lines, sides(cfg))
	}
	// The file is whole again: now it goes well.
	os.WriteFile(p, good, 0o644)
	if err := a.StartReindex(); err != nil {
		t.Fatal(err)
	}
	if st := settled(t, a); st.Stats.Lines != 37 || st.OldIndex {
		t.Errorf("%d lines, old %v", st.Stats.Lines, st.OldIndex)
	}
}

func TestAboutHowLong(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0:                 "under a minute",
		39 * time.Second:  "under a minute",
		70 * time.Second:  "about 1 to 2 minutes",
		3 * time.Minute:   "about 2 to 5 minutes",
		12 * time.Minute:  "about 8 to 20 minutes",
		14 * time.Minute:  "about 10 to 25 minutes",
		55 * time.Minute:  "about 40 to 90 minutes",
		100 * time.Minute: "about 1 to 3 hours",
		5 * time.Hour:     "about 3 to 8 hours",
	} {
		if got := aboutHowLong(d); got != want {
			t.Errorf("%v: %q, want %q", d, got, want)
		}
	}
}

// TestEstimate: the time said holds the time it really took (see growsBy).
func TestEstimate(t *testing.T) {
	for _, c := range []struct {
		archive, piece int64
		took, real     time.Duration
		says           string
	}{
		{18_867_754, 5_000_000, 1595 * time.Millisecond, 11300 * time.Millisecond, "under a minute"},
		{112_000_000, 5_100_000, 1617 * time.Millisecond, 85 * time.Second, "about 1 to 3 minutes"},
		{669_108_588, 5_340_000, 1516 * time.Millisecond, 874 * time.Second, "about 10 to 25 minutes"},
	} {
		d := estimate(index.Sample{Bytes: c.piece, Total: c.archive, Took: c.took})
		if r := float64(d) / float64(c.real); r < 0.5 || r > 2 {
			t.Errorf("%d bytes: %v, and it took %v", c.archive, d, c.real)
		}
		if got := aboutHowLong(d); got != c.says {
			t.Errorf("%d bytes: %q, want %q", c.archive, got, c.says)
		}
	}
	if d := estimate(index.Sample{}); d != 0 {
		t.Errorf("nothing tried: %v", d)
	}
}
