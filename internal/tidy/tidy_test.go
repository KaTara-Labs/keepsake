package tidy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/health"
)

const (
	me    = "studio-0001"
	other = "laptop-0002"
)

// now is a fixed "today" for every test: a Wednesday.
var now = time.Date(2026, 11, 25, 12, 0, 0, 0, time.Local)

// liveChunks writes n tiny chunks of made-up lines into a computer's
// notebook, the way live chat leaves them, one every interval going back
// from age before now. It returns the notebook.
func liveChunks(t *testing.T, data, computer string, n, perChunk int, age, interval time.Duration) *archive.Notebook {
	t.Helper()
	nb, err := archive.OpenNotebook(data, computer)
	if err != nil {
		t.Fatal(err)
	}
	line := 0
	for i := 0; i < n; i++ {
		w, err := nb.NewWriter()
		if err != nil {
			t.Fatal(err)
		}
		for j := 0; j < perChunk; j++ {
			line++
			text := fmt.Sprintf("made-up line %d from %s", line, computer)
			stamp := fmt.Sprintf("2026/10/%02d %02d:%02d", 1+line%28, line%24, line%60)
			w.Add(archive.Record{T: archive.TypeLine, FP: fmt.Sprintf("%s%020d", computer[:6], line), Avatar: "wren_holloway",
				File: "Maple Fairweather.txt", Line: line, Chat: "Maple Fairweather", ChatType: "im", Lines: 1,
				Stamp: stamp, Speaker: "Maple Fairweather", Kind: "message", Text: text, Raw: "[" + stamp + "]  Maple Fairweather: " + text + "\n"})
			if j == 0 {
				// A duplicate copy of the line, as a source record.
				w.Add(archive.SourceRecord(fmt.Sprintf("%s%020d", computer[:6], line), "wren_holloway", "Maple Fairweather.1.txt", line))
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		mod := now.Add(-age - time.Duration(n-1-i)*interval)
		if err := os.Chtimes(filepath.Join(nb.Dir(), w.Wrote[0]), mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	return nb
}

// records reads the archive as the index sees it: every chunk in
// ListChunks order, each record once by its exact bytes (a crash may leave
// a merged chunk beside its sources; their records are the same and the
// index drops the repeat by fingerprint).
func records(t *testing.T, data string) []string {
	t.Helper()
	chunks, err := archive.ListChunks(data)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	var out []string
	for _, c := range chunks {
		recs, err := archive.ReadRecords(data, c)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range recs {
			b, _ := json.Marshal(r)
			if !seen[string(b)] {
				seen[string(b)] = true
				out = append(out, string(b))
			}
		}
	}
	return out
}

// mustBeIntact runs Check Archive Health and fails on any damaged or
// missing file.
func mustBeIntact(t *testing.T, data, when string) health.Report {
	t.Helper()
	rep, err := health.Check(context.Background(), data, me, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Damaged+rep.Missing > 0 {
		t.Fatalf("%s: archive not intact: %+v", when, rep.Problems)
	}
	for _, o := range rep.Others {
		if o.Kind != health.Leftover {
			t.Errorf("%s: unexpected %s file %s", when, o.Kind, o.Path)
		}
	}
	return rep
}

// files lists every file under dir with its contents' checksum.
func files(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(p)
			rel, _ := filepath.Rel(dir, p)
			out[filepath.ToSlash(rel)] = archive.SumBytes(b)
		}
		return nil
	})
	return out
}

func topChunks(t *testing.T, nb *archive.Notebook) []string {
	t.Helper()
	entries, _ := os.ReadDir(nb.Dir())
	var out []string
	for _, e := range entries {
		if archive.IsChunk(e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out
}

func TestPlan(t *testing.T) {
	data := t.TempDir()
	// 40 tiny chunks, 6 hours apart, the newest 8 days old: about ten days
	// of live chat, so two or three calendar weeks.
	nb := liveChunks(t, data, me, 40, 3, 8*24*time.Hour, 6*time.Hour)
	p, err := Make(nb, now)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Worth() || p.Small != 40 || p.Into < 2 || p.Into > 3 {
		t.Fatalf("plan: %d small into %d, groups %v", p.Small, p.Into, p.Groups)
	}
	sums, _ := archive.LoadChecksums(data, me)
	mods := map[string]time.Time{}
	for _, name := range topChunks(t, nb) {
		info, _ := os.Stat(filepath.Join(nb.Dir(), name))
		mods[name] = info.ModTime()
	}
	last := 0
	for _, g := range p.Groups {
		y, w := mods[g.Sources[0]].ISOWeek()
		recs := 0
		for _, name := range g.Sources {
			n, _ := archive.ChunkNumber(name)
			if n != last+1 {
				t.Errorf("group is not a run of neighbouring chunks: %v", g.Sources)
			}
			last = n
			if yy, ww := mods[name].ISOWeek(); yy != y || ww != w {
				t.Errorf("group spans two calendar weeks: %v", g.Sources)
			}
			recs += sums.Chunks[name].Records
		}
		if recs != g.Records {
			t.Errorf("group records %d, want %d", g.Records, recs)
		}
	}

	// Chunks newer than a week are never merged.
	data2 := t.TempDir()
	nb2 := liveChunks(t, data2, me, 40, 3, 3*24*time.Hour, time.Hour)
	if p, _ := Make(nb2, now); p.Work() || len(p.Groups) != 0 {
		t.Errorf("recent chunks planned: %+v", p)
	}

	// A few small chunks are not worth a tidy.
	data3 := t.TempDir()
	nb3 := liveChunks(t, data3, me, 6, 3, 10*24*time.Hour, time.Hour)
	if p, _ := Make(nb3, now); p.Worth() || p.Work() {
		t.Errorf("six chunks should be nothing to tidy yet: %+v", p)
	}
}

func TestPlanLimits(t *testing.T) {
	data := t.TempDir()
	nb := liveChunks(t, data, me, 30, 3, 9*24*time.Hour, time.Minute)
	// A big chunk in the middle (an import) breaks the run, so the groups
	// either side of it stay in the archive's order.
	sums, _ := archive.LoadChecksums(data, me)
	big := archive.ChunkFile(15)
	s := sums.Chunks[big]
	s.Records = MaxRecords
	sums.Chunks[big] = s
	sums.Save(data)
	path := filepath.Join(nb.Dir(), big)
	b, _ := os.ReadFile(path)
	info, _ := os.Stat(path)
	padded := append(b, make([]byte, SmallSize)...) // too big to be small; Make reads only sizes
	os.WriteFile(path, padded, 0o644)
	os.Chtimes(path, info.ModTime(), info.ModTime())
	s.Size = int64(len(padded))
	sums.Chunks[big] = s
	sums.Save(data)

	p, err := Make(nb, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range p.Groups {
		for _, name := range g.Sources {
			if name == big {
				t.Errorf("a big chunk was planned for merging")
			}
		}
		if g.Records > MaxRecords || g.Bytes > MaxBytes {
			t.Errorf("group over the limits: %+v", g)
		}
	}
	if len(p.Groups) != 2 || len(p.Groups[0].Sources) != 14 || len(p.Groups[1].Sources) != 15 {
		t.Errorf("want 14 and 15 chunks either side of the big one, got %+v", p.Groups)
	}
}

func TestTidy(t *testing.T) {
	data := t.TempDir()
	nb := liveChunks(t, data, me, 40, 3, 8*24*time.Hour, 6*time.Hour)
	liveChunks(t, data, other, 30, 2, 20*24*time.Hour, time.Hour)
	otherBefore := files(t, filepath.Join(data, archive.NotebooksDir, other))
	before := records(t, data)
	sumsBefore, _ := archive.LoadChecksums(data, me)
	mustBeIntact(t, data, "before")
	originals := map[string]string{}
	for _, name := range topChunks(t, nb) {
		b, _ := os.ReadFile(filepath.Join(nb.Dir(), name))
		originals[name] = archive.SumBytes(b)
	}

	plan, _ := Make(nb, now)
	res, err := Run(context.Background(), nb, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Merged != plan.Small || res.Into != plan.Into || res.Moved != plan.Small || res.Kept != 0 {
		t.Fatalf("result %+v for plan %d into %d", res, plan.Small, plan.Into)
	}
	if got := records(t, data); !reflect.DeepEqual(got, before) {
		t.Fatal("the archive's records changed")
	}
	rep := mustBeIntact(t, data, "after")
	if rep.SetAside != res.Merged {
		t.Errorf("health check counts %d set aside, want %d", rep.SetAside, res.Merged)
	}
	if !reflect.DeepEqual(files(t, filepath.Join(data, archive.NotebooksDir, other)), otherBefore) {
		t.Error("another computer's notebook was touched")
	}
	// Every original is in merged-originals, unchanged.
	aside := files(t, filepath.Join(nb.Dir(), archive.SetAsideDir))
	if len(aside) != res.Merged {
		t.Errorf("%d files set aside, want %d", len(aside), res.Merged)
	}
	for name, sum := range aside {
		if originals[name] != sum {
			t.Errorf("%s changed when it was set aside", name)
		}
	}
	// Numbers are never used twice, and the old checksums are kept.
	sums, _ := archive.LoadChecksums(data, me)
	for name, s := range sumsBefore.Chunks {
		if sums.Chunks[name] != s {
			t.Errorf("checksum of %s lost or changed", name)
		}
	}
	if len(topChunks(t, nb)) != plan.Into {
		t.Errorf("%d chunks left in the notebook, want %d", len(topChunks(t, nb)), plan.Into)
	}
	w, _ := nb.NewWriter()
	w.Add(archive.Record{T: archive.TypeLine, FP: "new"})
	w.Close()
	if n, _ := archive.ChunkNumber(w.Wrote[0]); n != 40+plan.Into+1 {
		t.Errorf("next chunk is %s", w.Wrote[0])
	}

	// Nothing left: a second tidy does nothing.
	if p, _ := Make(nb, now.Add(48*time.Hour)); p.Work() {
		t.Errorf("a second tidy would do something: %+v", p)
	}

	// The user deletes merged-originals by hand: nothing is lost.
	os.RemoveAll(filepath.Join(nb.Dir(), archive.SetAsideDir))
	mustBeIntact(t, data, "originals deleted")
	if got := records(t, data); !reflect.DeepEqual(got[:len(before)], before) {
		t.Fatal("deleting merged-originals changed the archive")
	}
}

func TestTidyStops(t *testing.T) {
	data := t.TempDir()
	nb := liveChunks(t, data, me, 40, 3, 8*24*time.Hour, 6*time.Hour)
	before := records(t, data)
	ctx, stop := context.WithCancel(context.Background())
	res, err := Run(ctx, nb, now, func(p Progress) {
		if p.Files > 0 {
			stop() // after the first group
		}
	})
	if err != nil || !res.Stopped || res.Into != 1 {
		t.Fatalf("stop: %+v %v", res, err)
	}
	if !reflect.DeepEqual(records(t, data), before) {
		t.Fatal("records changed")
	}
	mustBeIntact(t, data, "stopped")
	res, err = Run(context.Background(), nb, now, nil)
	if err != nil || res.Stopped || res.Into < 1 {
		t.Fatalf("carry on: %+v %v", res, err)
	}
	if p, _ := Make(nb, now); p.Work() {
		t.Error("work left after carrying on")
	}
}

// TestCrashAnywhere stops a tidy dead at every point a power cut could,
// in the first and in a later group. Each time the archive must be valid
// (the same records, every file intact), and the next tidy must finish
// the job and end exactly where an uninterrupted one does.
func TestCrashAnywhere(t *testing.T) {
	clean := t.TempDir()
	cleanNb := liveChunks(t, clean, me, 40, 3, 8*24*time.Hour, 6*time.Hour)
	before := records(t, clean)
	if _, err := Run(context.Background(), cleanNb, now, nil); err != nil {
		t.Fatal(err)
	}
	want := topChunks(t, cleanNb)
	wantAside := files(t, filepath.Join(cleanNb.Dir(), archive.SetAsideDir))

	for _, point := range []string{"planned", "written", "placed", "summed", "recorded", "moving"} {
		for _, nth := range []int{1, 2} {
			t.Run(fmt.Sprintf("%s-%d", point, nth), func(t *testing.T) {
				data := t.TempDir()
				nb := liveChunks(t, data, me, 40, 3, 8*24*time.Hour, 6*time.Hour)
				seen := 0
				crash = func(p string) bool {
					if p == point {
						seen++
					}
					return p == point && seen == nth
				}
				_, err := Run(context.Background(), nb, now, nil)
				crash = nil
				if !errors.Is(err, errCrash) {
					t.Fatalf("no crash at %s: %v", point, err)
				}
				if !reflect.DeepEqual(records(t, data), before) {
					t.Fatal("records changed after the crash")
				}
				mustBeIntact(t, data, "after the crash")

				res, err := Run(context.Background(), nb, now, nil)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(records(t, data), before) {
					t.Fatal("records changed after carrying on")
				}
				rep := mustBeIntact(t, data, "after carrying on")
				if p, _ := Make(nb, now); p.Work() {
					t.Errorf("work left: %+v (result %+v)", p, res)
				}
				m, _ := archive.LoadMerged(data, me)
				for name, mg := range m.Merges {
					if !mg.Done() {
						t.Errorf("merge %s left unfinished", name)
					}
				}
				// Same number of files as an uninterrupted tidy. A merge
				// forgotten after a crash before its file was placed may
				// take a later number; the count and the originals match.
				if got := topChunks(t, nb); len(got) != len(want) {
					t.Errorf("chunks %v, want %v", got, want)
				}
				aside := files(t, filepath.Join(nb.Dir(), archive.SetAsideDir))
				if !reflect.DeepEqual(aside, wantAside) {
					t.Errorf("set-aside files differ: %d vs %d", len(aside), len(wantAside))
				}
				if rep.SetAside != len(wantAside) {
					t.Errorf("health counts %d set aside, want %d", rep.SetAside, len(wantAside))
				}
			})
		}
	}
}

// TestNeverReplaces: a file of the same name already in merged-originals
// (from a backup copied back by hand, say) is never replaced, and the
// chunk stays where it is, still stood in for by the merged chunk.
func TestNeverReplaces(t *testing.T) {
	data := t.TempDir()
	nb := liveChunks(t, data, me, 20, 3, 8*24*time.Hour, time.Hour)
	before := records(t, data)
	dir := filepath.Join(nb.Dir(), archive.SetAsideDir)
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, archive.ChunkFile(1)), []byte("someone else's"), 0o644)
	res, err := Run(context.Background(), nb, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Kept != 1 {
		t.Errorf("kept %d, want 1", res.Kept)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, archive.ChunkFile(1))); !bytes.Equal(b, []byte("someone else's")) {
		t.Error("a file in merged-originals was replaced")
	}
	if _, err := os.Stat(filepath.Join(nb.Dir(), archive.ChunkFile(1))); err != nil {
		t.Error("the chunk that could not be moved should stay where it was")
	}
	if !reflect.DeepEqual(records(t, data), before) {
		t.Fatal("records changed")
	}
	mustBeIntact(t, data, "after")
}

// TestMergedChunkMissing: if a merged chunk is lost, its lines are read
// from the set-aside originals and the health check names it missing.
func TestMergedChunkMissing(t *testing.T) {
	data := t.TempDir()
	nb := liveChunks(t, data, me, 20, 3, 8*24*time.Hour, time.Hour)
	before := records(t, data)
	if _, err := Run(context.Background(), nb, now, nil); err != nil {
		t.Fatal(err)
	}
	merged := topChunks(t, nb)
	os.Remove(filepath.Join(nb.Dir(), merged[0]))
	got := records(t, data)
	sort.Strings(got)
	want := append([]string(nil), before...)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatal("lines lost when a merged chunk went missing")
	}
	rep, _ := health.Check(context.Background(), data, me, nil, nil)
	if rep.Missing != 1 || rep.Problems[0].Path != archive.NotebooksDir+"/"+me+"/"+merged[0] {
		t.Fatalf("want the merged chunk named missing: %+v", rep.Problems)
	}
}

// TestDamagedRecord: a damaged merged.json makes the tidy refuse, and the
// archive reads every chunk there is.
func TestDamagedRecord(t *testing.T) {
	data := t.TempDir()
	nb := liveChunks(t, data, me, 20, 3, 8*24*time.Hour, time.Hour)
	before := records(t, data)
	if _, err := Run(context.Background(), nb, now, nil); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(nb.Dir(), archive.MergedName), []byte("{not json"), 0o644)
	if _, err := Run(context.Background(), nb, now, nil); err == nil {
		t.Error("a tidy should refuse with its record damaged")
	}
	rep, _ := health.Check(context.Background(), data, me, nil, nil)
	if rep.Damaged != 1 || rep.Missing != 0 || rep.SetAside != 20 {
		t.Errorf("health should name only the damaged record (and count 20 set aside): %+v %+v", rep, rep.Problems)
	}
	// Every line is still read: the merged chunks are on disk.
	if got := records(t, data); len(got) != len(before) {
		t.Errorf("%d records with the record damaged, want %d", len(got), len(before))
	}
}
