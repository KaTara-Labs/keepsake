package index

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/tidy"
)

// liveArchive copies the made-up logs' archive into a new data location
// as many tiny chunks, the way live chat leaves them: the same records in
// the same order, a few per chunk, one chunk every few hours over the
// last weeks.
func liveArchive(t *testing.T, from, computer string, perChunk int) string {
	t.Helper()
	chunks, err := archive.ListChunks(from)
	if err != nil {
		t.Fatal(err)
	}
	var recs []archive.Record
	for _, c := range chunks {
		rs, err := archive.ReadRecords(from, c)
		if err != nil {
			t.Fatal(err)
		}
		recs = append(recs, rs...)
	}
	data := t.TempDir()
	nb, err := archive.OpenNotebook(data, computer)
	if err != nil {
		t.Fatal(err)
	}
	n := (len(recs) + perChunk - 1) / perChunk
	for i := 0; i < n; i++ {
		w, _ := nb.NewWriter()
		for _, r := range recs[i*perChunk : min((i+1)*perChunk, len(recs))] {
			if err := w.Add(r); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		mod := time.Now().Add(-8*24*time.Hour - time.Duration(n-1-i)*3*time.Hour)
		os.Chtimes(filepath.Join(nb.Dir(), w.Wrote[0]), mod, mod)
	}
	return data
}

func openIndex(t *testing.T, data string) *Index {
	t.Helper()
	ix, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ix.Close() })
	if _, err := ix.Sync(context.Background(), data, nil); err != nil {
		t.Fatal(err)
	}
	return ix
}

func sameGolden(t *testing.T, what string, got, want golden) {
	t.Helper()
	if !reflect.DeepEqual(got.Searches, want.Searches) {
		for i := range want.Searches {
			if !reflect.DeepEqual(got.Searches[i], want.Searches[i]) {
				t.Errorf("%s: search %q differs", what, want.Searches[i].Q)
				break
			}
		}
	}
	if !reflect.DeepEqual(got.Panes, want.Panes) {
		t.Errorf("%s: reading panes differ", what)
	}
	if !reflect.DeepEqual(got.Raw, want.Raw) {
		t.Errorf("%s: raw files differ", what)
	}
	if !reflect.DeepEqual(got.Stats, want.Stats) {
		t.Errorf("%s: stats differ: %+v vs %+v", what, got.Stats, want.Stats)
	}
}

// TestTidyGolden: a tidy changes no search result, no reading pane and no
// rebuilt raw file, whether the index follows the tidy as it goes, is
// rebuilt from the tidied archive, or the merged-originals folder is
// deleted afterwards.
func TestTidyGolden(t *testing.T) {
	orig, built := build(t)
	data := liveArchive(t, built, "studio-0001", 1)
	before := openIndex(t, data)
	want := collectGolden(t, before, data)
	sameGolden(t, "many small chunks", want, collectGolden(t, orig, built))

	nb, _ := archive.OpenNotebook(data, "studio-0001")
	res, err := tidy.Run(context.Background(), nb, time.Now(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Merged < 2*tidy.MinSaving || res.Moved != res.Merged {
		t.Fatalf("tidy did too little to test: %+v", res)
	}

	// The same index, brought up to date: the lines are pointed at the
	// merged chunks and the retired ones are forgotten.
	if _, err := before.Sync(context.Background(), data, nil); err != nil {
		t.Fatal(err)
	}
	sameGolden(t, "after the tidy", collectGolden(t, before, data), want)
	paths, _ := before.ChunkPaths()
	m, _ := archive.LoadMerged(data, "studio-0001")
	for _, p := range paths {
		if _, ok := m.RetiredBy(filepath.Base(p)); ok {
			t.Errorf("the index still lists retired chunk %s", p)
		}
	}

	// A fresh index from the tidied archive.
	sameGolden(t, "rebuilt after the tidy", collectGolden(t, openIndex(t, data), data), want)

	// The user deletes merged-originals: nothing needs it any more.
	os.RemoveAll(filepath.Join(nb.Dir(), archive.SetAsideDir))
	sameGolden(t, "originals deleted", collectGolden(t, before, data), want)
	sameGolden(t, "rebuilt, originals deleted", collectGolden(t, openIndex(t, data), data), want)
}

// TestTidySeenFromAnotherComputer follows a second computer that reads
// the tidied notebook through a sync service, which may deliver the
// changes in any order. Whatever it sees, it finds every line once.
func TestTidySeenFromAnotherComputer(t *testing.T) {
	_, built := build(t)
	shared := liveArchive(t, built, "studio-0001", 1)

	// The laptop's copy of the shared folder, and its own index, which
	// read the studio's notebook before the tidy.
	laptop := t.TempDir()
	copyTree(t, shared, laptop)
	ix := openIndex(t, laptop)
	want := collectGolden(t, ix, laptop)

	nb, _ := archive.OpenNotebook(shared, "studio-0001")
	if _, err := tidy.Run(context.Background(), nb, time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	studio := filepath.Join(shared, archive.NotebooksDir, "studio-0001")
	mine := filepath.Join(laptop, archive.NotebooksDir, "studio-0001")

	// 1. The merged chunks arrive first, nothing else yet: they are read
	// as duplicates of lines already indexed.
	entries, _ := os.ReadDir(studio)
	merged, _ := archive.LoadMerged(shared, "studio-0001")
	for _, e := range entries {
		if _, ok := merged.Merges[e.Name()]; ok {
			copyFile(t, filepath.Join(studio, e.Name()), filepath.Join(mine, e.Name()))
		}
	}
	syncAndCompare(t, ix, laptop, want, "merged chunks arrived")

	// 2. The small chunks disappear (the move syncs as deletes) before
	// merged-originals and merged.json arrive. The index still has every
	// line; only reading a whole raw file would need the originals.
	for name := range merged.Retired {
		os.Remove(filepath.Join(mine, name))
	}
	if _, err := ix.Sync(context.Background(), laptop, nil); err != nil {
		t.Fatal(err)
	}
	for i, q := range goldenQueries {
		res, err := searchAll(ix, q.Q, q.F)
		if err != nil {
			t.Fatal(err)
		}
		if got := (goldenSearch{q.Q, q.F, res.Total, res.Chats, toGolden(res.Lines)}); !reflect.DeepEqual(got, want.Searches[i]) {
			t.Errorf("search %q changed while the small chunks were missing", q.Q)
		}
	}

	// 3. merged-originals arrives: raw files read again (from there).
	copyTree(t, filepath.Join(studio, archive.SetAsideDir), filepath.Join(mine, archive.SetAsideDir))
	syncAndCompare(t, ix, laptop, want, "originals arrived")

	// 4. merged.json and the checksum list arrive: the lines are pointed
	// at the merged chunks, and the originals are no longer needed.
	for _, name := range []string{archive.MergedName, archive.ChecksumsName} {
		copyFile(t, filepath.Join(studio, name), filepath.Join(mine, name))
	}
	syncAndCompare(t, ix, laptop, want, "tidy record arrived")
	os.RemoveAll(filepath.Join(mine, archive.SetAsideDir))
	syncAndCompare(t, ix, laptop, want, "originals deleted on the laptop")
	sameGolden(t, "laptop rebuilt", collectGolden(t, openIndex(t, laptop), laptop), want)
}

func syncAndCompare(t *testing.T, ix *Index, data string, want golden, what string) {
	t.Helper()
	res, err := ix.Sync(context.Background(), data, nil)
	if err != nil || len(res.Problems) > 0 {
		t.Fatalf("%s: %v %v", what, err, res.Problems)
	}
	sameGolden(t, what, collectGolden(t, ix, data), want)
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	b, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(to), 0o755)
	if err := os.WriteFile(to, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func copyTree(t *testing.T, from, to string) {
	t.Helper()
	filepath.Walk(from, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		copyFile(t, p, filepath.Join(to, rel))
		return nil
	})
}
