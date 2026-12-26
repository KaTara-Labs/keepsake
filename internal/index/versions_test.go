package index

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"keepsake/internal/archive"
	"keepsake/internal/parser"
	"keepsake/internal/update"
)

// These tests cover a line that is archived before Firestorm has finished
// writing it, because the file stayed unfinished for longer than the
// update's quiet period (update.Grace, 0 in these tests, so every file is
// read in full at once). Once the rest arrives the finished line is
// archived too; search must show it once, finished, and the archive must
// still hold both. All names and lines are made up.

// liveLogs copies the made-up logs somewhere they can be appended to.
func liveLogs(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	err := filepath.WalkDir(fixtures, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(fixtures, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

// live is one computer archiving and indexing a log folder.
type live struct {
	t          *testing.T
	logs, data string
	ix         *Index
}

func newLive(t *testing.T) *live {
	l := &live{t: t, logs: liveLogs(t), data: t.TempDir()}
	ix, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ix.Close() })
	l.ix = ix
	l.update()
	return l
}

// update archives what changed in the logs and indexes it, as the app does.
func (l *live) update() {
	l.t.Helper()
	nb, _ := archive.OpenNotebook(l.data, "studio-0001")
	ms, err := archive.LoadManifests(l.data, "studio-0001", "Studio")
	if err != nil {
		l.t.Fatal(err)
	}
	res, err := update.Run(context.Background(), []string{l.logs}, nb, ms, l.ix, nil)
	if err != nil || len(res.Problems) > 0 {
		l.t.Fatalf("update: %v %v", err, res.Problems)
	}
	if _, err := l.ix.Sync(context.Background(), l.data, nil); err != nil {
		l.t.Fatal(err)
	}
}

func (l *live) append(avatar, file, text string) {
	l.t.Helper()
	f, err := os.OpenFile(filepath.Join(l.logs, avatar, file), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		l.t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		l.t.Fatal(err)
	}
}

// found returns the text of every searchable line containing word.
func found(t *testing.T, ix *Index, word string) []string {
	t.Helper()
	page, _, err := ix.Search(context.Background(), word, Filters{}, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, l := range page.Lines {
		out = append(out, l.Text)
	}
	return out
}

// archived counts the line records in the archive whose text contains word.
func archived(t *testing.T, data, word string) int {
	t.Helper()
	chunks, err := archive.ListChunks(data)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, c := range chunks {
		archive.ReadChunk(data, c, func(r archive.Record) error {
			if r.T == archive.TypeLine && strings.Contains(r.Text, word) {
				n++
			}
			return nil
		})
	}
	return n
}

// The Windows test's F1 leftover: a half line filed after the quiet period,
// then finished, is found once, with its finished text.
func TestLateFinishedLineFoundOnce(t *testing.T) {
	l := newLive(t)
	before, _ := l.ix.Stats()

	l.append("wren_holloway", "Cobalt Quill.txt", "[2026/11/21 19:00]  Cobalt Quill: marker-late-0001 the first half of")
	l.update()
	if got := found(t, l.ix, "marker-late-0001"); len(got) != 1 || got[0] != "marker-late-0001 the first half of" {
		t.Fatalf("the unfinished line should be filed as it is once the file is quiet: %q", got)
	}

	l.append("wren_holloway", "Cobalt Quill.txt", " a long sentence\n")
	l.update()
	got := found(t, l.ix, "marker-late-0001")
	if len(got) != 1 || got[0] != "marker-late-0001 the first half of a long sentence" {
		t.Errorf("search should find the line once, finished: %q", got)
	}
	if after, _ := l.ix.Stats(); after.Lines != before.Lines+1 {
		t.Errorf("one new line in all, got %d more", after.Lines-before.Lines)
	}
	if c, _ := l.ix.Count(context.Background(), "marker-late-0001", Filters{}); c.Total != 1 {
		t.Errorf("count says %d, want 1", c.Total)
	}
	if n := archived(t, l.data, "marker-late-0001"); n != 2 {
		t.Errorf("the archive keeps both versions, has %d", n)
	}
	l.checkRaw("wren_holloway", "Cobalt Quill.txt")

	// Updating again adds nothing: the unfinished version is known.
	l.update()
	if got := found(t, l.ix, "marker-late-0001"); len(got) != 1 {
		t.Errorf("a further update brought the old version back: %q", got)
	}
	if n := archived(t, l.data, "marker-late-0001"); n != 2 {
		t.Errorf("a further update archived the line again: %d records", n)
	}
}

// A wrapped message whose second part arrives after the first part was
// filed is found once, whole.
func TestLateWrappedMessageFoundOnce(t *testing.T) {
	l := newLive(t)
	l.append("orla_penhallow", "Wren Holloway-2026-11.txt", "[2026/11/21 20:10]  Wren Holloway: marker-wrap-0002 packing list:\n- lantern\n")
	l.update()
	l.append("orla_penhallow", "Wren Holloway-2026-11.txt", "- rope\n")
	l.update()
	got := found(t, l.ix, "marker-wrap-0002")
	if want := "marker-wrap-0002 packing list:\n- lantern\n- rope"; len(got) != 1 || got[0] != want {
		t.Errorf("want the whole message once, got %q", got)
	}
	l.checkRaw("orla_penhallow", "Wren Holloway-2026-11.txt")

	// A line that only follows the message, with its own timestamp, is a
	// line of its own and changes nothing.
	l.append("orla_penhallow", "Wren Holloway-2026-11.txt", "[2026/11/21 20:11]  Wren Holloway: marker-wrap-0003 and one more\n")
	l.update()
	if got := found(t, l.ix, "marker-wrap-0002"); len(got) != 1 {
		t.Errorf("the message should still be found once: %q", got)
	}
	if got := found(t, l.ix, "marker-wrap-0003"); len(got) != 1 {
		t.Errorf("the next line should be found once: %q", got)
	}
}

// checkRaw rebuilds a log from the archive and compares it with the file on
// disk: only the finished versions make up the file.
func (l *live) checkRaw(avatar, file string) {
	l.t.Helper()
	disk, err := os.ReadFile(filepath.Join(l.logs, avatar, file))
	if err != nil {
		l.t.Fatal(err)
	}
	raw, err := l.ix.RawFile(l.data, avatar, file)
	if err != nil {
		l.t.Fatal(err)
	}
	if raw != string(disk) {
		l.t.Errorf("rebuilt %s differs from the file on disk:\n got  %q\n want %q", file, raw, disk)
	}
}

// Two computers can hold the two versions, and their chunks can be indexed
// in either order (a rebuild reads them sorted by computer). The finished
// version wins both ways.
func TestFinishedVersionWinsInAnyOrder(t *testing.T) {
	info := parser.FileInfo{Chat: "Cobalt Quill", Type: parser.TypeIM}
	half := parser.Parse([]byte("[2026/11/21 19:00]  Cobalt Quill: marker-order the first half of"), info, nil)[0]
	full := parser.Parse([]byte("[2026/11/21 19:00]  Cobalt Quill: marker-order the first half of a long sentence\n"), info, nil)[0]
	for _, tc := range []struct {
		name        string
		first, last parser.Entry // written by computers "aaa" and "zzz", indexed in that order
	}{
		{"half first", half, full},
		{"finished first", full, half},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := t.TempDir()
			for comp, e := range map[string]parser.Entry{"aaa-0001": tc.first, "zzz-0001": tc.last} {
				nb, _ := archive.OpenNotebook(data, comp)
				w, _ := nb.NewWriter()
				if err := w.Add(archive.LineRecord("wren_holloway", "Cobalt Quill.txt", info, e)); err != nil {
					t.Fatal(err)
				}
				if err := w.Close(); err != nil {
					t.Fatal(err)
				}
			}
			ix, err := Open(filepath.Join(t.TempDir(), "index.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer ix.Close()
			if _, err := ix.Sync(context.Background(), data, nil); err != nil {
				t.Fatal(err)
			}
			got := found(t, ix, "marker-order")
			if len(got) != 1 || got[0] != full.Text {
				t.Errorf("want only the finished line, got %q", got)
			}
			for _, e := range []parser.Entry{half, full} {
				if ok, _ := ix.HasLine(archive.Fingerprint("wren_holloway", info, e)); !ok {
					t.Errorf("both versions must count as known, so neither is archived again: %q", e.Text)
				}
			}
		})
	}
}

// Different lines at the same place are not versions of each other: a log
// that was cleared and started again, or rewritten, keeps every line.
func TestDifferentLinesAtOnePlaceKept(t *testing.T) {
	info := parser.FileInfo{Chat: "Cobalt Quill", Type: parser.TypeIM}
	data := t.TempDir()
	nb, _ := archive.OpenNotebook(data, "studio-0001")
	w, _ := nb.NewWriter()
	for _, line := range []string{
		"[2026/11/21 19:00]  Cobalt Quill: marker-keep one thing\n",
		"[2026/11/21 19:00]  Cobalt Quill: marker-keep another thing\n",      // same time, not an extension
		"[2026/11/21 19:05]  Cobalt Quill: marker-keep one thing and more\n", // an extension, but another time
	} {
		e := parser.Parse([]byte(line), info, nil)[0]
		if err := w.Add(archive.LineRecord("wren_holloway", "Cobalt Quill.txt", info, e)); err != nil {
			t.Fatal(err)
		}
	}
	w.Close()
	ix, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	if _, err := ix.Sync(context.Background(), data, nil); err != nil {
		t.Fatal(err)
	}
	if got := found(t, ix, "marker-keep"); len(got) != 3 {
		t.Errorf("every different line should be kept, got %q", got)
	}
}
