package index

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"keepsake/internal/archive"
	"keepsake/internal/parser"
	"keepsake/internal/update"
)

// An archive that v0.4.2 wrote, and the logs it read (see the README there).
const (
	oldLogs    = "../../testdata/oldarchives/logs"
	oldArchive = "../../testdata/oldarchives/v0.4.2"
)

// oldRecords are the lines as v0.4.2 wrote them, by file, in order.
func oldRecords(t *testing.T, data string) map[string][]archive.Record {
	t.Helper()
	chunks, err := archive.ListChunks(data)
	if err != nil || len(chunks) == 0 {
		t.Fatalf("no old archive: %v", err)
	}
	out := map[string][]archive.Record{}
	for _, c := range chunks {
		recs, err := archive.ReadRecords(data, c)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range recs {
			out[r.File] = append(out[r.File], r)
		}
	}
	return out
}

// Reading the logs again gives every archive record v0.4.2 wrote, fingerprint
// and all, and the records hold the logs' own bytes.
func TestOldArchiveRecordsAreTheSame(t *testing.T) {
	const avatar = "wren_holloway"
	total := 0
	for file, want := range oldRecords(t, oldArchive) {
		data, err := os.ReadFile(filepath.Join(oldLogs, avatar, file))
		if err != nil {
			t.Fatal(err)
		}
		info := parser.ClassifyFile(file, nil)
		got := parser.Parse(data, info, update.SelfNames(avatar))
		if len(got) != len(want) {
			t.Errorf("%s: %d entries, v0.4.2 had %d", file, len(got), len(want))
			continue
		}
		raw := ""
		for i, e := range got {
			g, _ := json.Marshal(archive.LineRecord(avatar, file, info, e))
			w, _ := json.Marshal(want[i])
			if string(g) != string(w) {
				t.Errorf("%s: the record changed\n got %s\nwant %s", file, g, w)
			}
			raw += want[i].Raw
			total++
		}
		if raw != string(data) {
			t.Errorf("%s: the archive does not hold the log as written", file)
		}
	}
	if total != 37 {
		t.Errorf("%d records, want 37", total)
	}
}

// upgraded is v0.4.2's archive opened by today's Keepsake.
func upgraded(t *testing.T) *live {
	t.Helper()
	l := &live{t: t, logs: t.TempDir(), data: t.TempDir()}
	for from, to := range map[string]string{oldLogs: l.logs, oldArchive: l.data} {
		if err := os.CopyFS(to, os.DirFS(from)); err != nil {
			t.Fatal(err)
		}
	}
	ix, err := Open(filepath.Join(t.TempDir(), FileName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.ix.Close() })
	l.ix = ix
	if _, err := ix.Sync(context.Background(), l.data, nil); err != nil {
		t.Fatal(err)
	}
	return l
}

// recordsIn counts the records of each kind in an archive.
func recordsIn(t *testing.T, data string) (lines, sources int, fps map[string]bool) {
	t.Helper()
	fps = map[string]bool{}
	for _, recs := range oldRecords(t, data) {
		for _, r := range recs {
			if r.T == archive.TypeLine {
				lines++
				fps[r.FP] = true
			} else {
				sources++
			}
		}
	}
	return lines, sources, fps
}

// Not one line of an old archive is archived again, whatever its name looks
// like, and a new line is archived once.
func TestOldArchiveNothingTwice(t *testing.T) {
	l := upgraded(t)
	l.update() // every log looks changed: the files are new here
	l.update()
	lines, sources, before := recordsIn(t, l.data)
	if lines != 37 || sources != 0 || len(before) != 37 {
		t.Fatalf("%d lines and %d places in the archive, %d different, want 37, 0 and 37", lines, sources, len(before))
	}
	if st, err := l.ix.Stats(); err != nil || st.Lines != 37 {
		t.Errorf("%d lines can be found, want 37 (%v)", st.Lines, err)
	}
	f, err := os.OpenFile(filepath.Join(l.logs, "wren_holloway", "cleo.marsh.txt"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("[2026/10/03 10:05]  [Cleo] ~ Night Shift ~ (cleo.marsh): one more\n")
	f.Close()
	l.update()
	l.update()
	lines, sources, after := recordsIn(t, l.data)
	if lines != 38 || sources != 0 {
		t.Errorf("after one new line: %d lines and %d places, want 38 and 0", lines, sources)
	}
	for fp := range before {
		if !after[fp] {
			t.Errorf("line %s is gone", fp)
		}
	}
}

// What the rebuild is for: with the reader before v1.2.10 a friend with a
// long name in fancy letters has no lines of their own; afterwards they are
// the friend's in every way. The old index works too, as it did.
func TestOldArchiveReadAgain(t *testing.T) {
	const fancy = "𝓜𝓪𝓻𝓲𝓰𝓸𝓵𝓭 𝓡𝓪𝓿𝓮𝓷𝓼𝓬𝓻𝓸𝓯𝓽 𝓔𝓿𝓮𝓻𝓶𝓸𝓻𝓮"
	type seen struct {
		lines, hidden, from int    // all, without system lines, from: that friend
		theirs, days        int    // the friend's profile: their lines and the talking days
		names               string // the friend's known names
		friend, other       string // what a line is and whose: the name menu is on the name
	}
	look := func(kept keptNames) (s seen) {
		l := upgraded(t)
		if kept == namesFrom129 { // it found these names in its own way
			if _, err := l.ix.db.Exec(`INSERT OR IGNORE INTO namedirty SELECT DISTINCT conv FROM lines`); err != nil {
				t.Fatal(err)
			}
			l.ix.keptNames = kept
			if _, err := l.ix.refreshNames(); err != nil {
				t.Fatal(err)
			}
		}
		ctx := context.Background()
		count := func(q string, f Filters) int {
			n, err := l.ix.Count(ctx, q, f)
			if err != nil {
				t.Fatal(err)
			}
			return n.Total
		}
		s.lines, s.hidden = count("", Filters{}), count("", Filters{HideSystem: true})
		s.from = count("", Filters{Person: "marigold.evermore"})
		p := profileOf(t, l.ix, plainRules, "marigold.evermore", "", "2026-10-31")
		s.theirs, s.days = p.Talk.ThemLines, p.Talk.TalkingDays
		known, err := l.ix.KnownNames(im("marigold.evermore"), "", nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range known {
			s.names += n.Name + " " + n.First + " " + n.Last
		}
		who := func(text string) string {
			pg, _, err := l.ix.Search(ctx, text, Filters{}, 0, 9)
			if err != nil || len(pg.Lines) != 1 {
				t.Fatalf("%q: %d lines (%v)", text, len(pg.Lines), err)
			}
			return pg.Lines[0].Kind + " " + pg.Lines[0].Speaker
		}
		s.friend, s.other = who("good evening"), who("so they are")
		return s
	}
	now := look(namesWhole)
	readLine = func(_ string, _ parser.ChatType, speaker string, kind parser.Kind, text string) (string, parser.Kind, string) {
		return speaker, kind, text
	}
	defer func() { readLine = parser.Read }()
	before := look(namesFrom129)
	names := fancy + " 2026-10-01 2026-10-07"
	friend, other := "message "+fancy+" (marigold.evermore)", "message [Cleo] ~ Night Shift ~ (cleo.marsh)"
	// Counted by hand in the logs.
	if want := (seen{37, 12, 8, 0, 0, names, "system ", "system "}); before != want {
		t.Errorf("with the reader before:\n got %+v\nwant %+v", before, want)
	}
	if want := (seen{37, 29, 10, 7, 2, names, friend, other}); now != want {
		t.Errorf("now:\n got %+v\nwant %+v", now, want)
	}
}
