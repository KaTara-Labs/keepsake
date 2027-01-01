package index

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func (c *countsArchive) one(query string, args ...any) (n int) {
	c.t.Helper()
	if err := c.ix.db.QueryRow(query, args...).Scan(&n); err != nil {
		c.t.Fatal(query, err)
	}
	return n
}

func (c *countsArchive) do(query string, args ...any) {
	c.t.Helper()
	if _, err := c.ix.db.Exec(query, args...); err != nil {
		c.t.Fatal(query, err)
	}
}

// reopen opens the index again, as at the next launch.
func (c *countsArchive) reopen() {
	c.t.Helper()
	c.ix.Close()
	ix, err := Open(c.ix.path)
	if err != nil {
		c.t.Fatal(err)
	}
	c.t.Cleanup(func() { ix.Close() })
	if ix.Created {
		c.t.Fatal("the index was made again")
	}
	c.ix = ix
}

// wasMadeBy126 takes away everything 1.2.7 added, as in an index from before.
func (c *countsArchive) wasMadeBy126() {
	c.t.Helper()
	c.do(`DROP TRIGGER chunks_come; DROP TRIGGER lines_change; DROP TABLE countstrange;
		DROP TABLE chatcounts; DROP TABLE confcounts; DROP TABLE countdirty; DROP TABLE checked;
		DROP INDEX lines_unsettled; DROP INDEX lines_longname; DELETE FROM meta WHERE key = 'counts'`)
}

// mixedLogs has a name that is both a person's and a group's, and two
// spellings of one name.
func mixedLogs() map[string]string {
	files := map[string]string{
		"ivy_quillon/Lantern Cove.txt":         "[2026/10/01 10:00]  Lantern Cove: hello\n[2026/10/01 10:01]  Ivy Quillon: hi\n",
		"ivy_quillon/Lantern Cove (group).txt": "[2026/10/02 10:00]  Dov Ashcombe: hello all\n",
		"ivy_quillon/Zoe Etoile.txt":           "[2026/10/03 10:00]  Zoe Etoile: one\n",
		"ivy_quillon/Second Life.txt":          "[2026/10/04 10:00]  Second Life: Your object has been returned\n",
		"ivy_quillon/Moss Fenn.txt":            "[10:00]  Moss Fenn: no date here\n",
	}
	for k, v := range peopleLogs {
		files[k] += v
	}
	return files
}

// An index from before the counts were written down gets them at its first
// check, without being made again, and shows the same before and after.
func TestOldIndexGetsCounts(t *testing.T) {
	c := newCounts(t, mixedLogs())
	want := c.right("at first")
	lines := c.one(`SELECT COUNT(*) FROM lines`)
	c.wasMadeBy126()
	c.reopen()
	if _, ok, err := c.ix.loadCounts(); ok || err != nil {
		t.Fatalf("counts written down before the first check: %v %v", ok, err)
	}
	if got := showAll(t, c.ix); !reflect.DeepEqual(got, want) {
		t.Error("before the first check, something else is shown")
	}
	c.sync()
	if got := c.right("after the first check"); !reflect.DeepEqual(got, want) {
		t.Error("after the first check, something else is shown")
	}
	if n := c.one(`SELECT COUNT(*) FROM sqlite_master WHERE name IN ('lines_unsettled', 'lines_longname')`); n != 2 {
		t.Errorf("%d of the 2 small indexes made", n)
	}
	if n := c.one(`SELECT COUNT(*) FROM lines`); n != lines {
		t.Errorf("%d lines, was %d", n, lines)
	}
}

// Lines that only add to a chat are added to its numbers, and no chat is
// counted again; a chat with a line replaced is, and only that one.
func TestOnlyChangedChatsAreCounted(t *testing.T) {
	c := newCounts(t, mixedLogs())
	c.right("at first")
	// A wrong count is noticed only where it is counted again.
	c.do(`UPDATE chatcounts SET lines = lines + 1000`)
	c.archive(map[string]string{"ivy_quillon/Zoe Etoile.txt": "[2026/12/01 10:00]  Zoe Etoile: two\n"})
	if r := c.sync(); r.Lines != 1 {
		t.Fatalf("%+v", r)
	}
	if again := c.one(`SELECT COUNT(*) FROM chatcounts WHERE lines < 1000`); again != 0 {
		t.Errorf("%d chats counted again, want none", again)
	}
	c.archive(map[string]string{"ivy_quillon/Zoe Etoile.txt": " and more\n"}) // the last line grew
	c.sync()
	if again := c.one(`SELECT COUNT(*) FROM chatcounts WHERE lines < 1000`); again != 1 {
		t.Errorf("%d chats counted again after a line was replaced, want 1", again)
	}
	if n := c.one(`SELECT COUNT(*) FROM countdirty`); n != 0 {
		t.Errorf("%d chats still to count", n)
	}
}

// An older Keepsake knows nothing of the counts. What it writes is counted
// all the same: the database itself notes a changed date, and the chunk that
// lines came or went with.
func TestLinesWrittenBehindItsBack(t *testing.T) {
	c := newCounts(t, mixedLogs())
	before := c.right("at first").Stats.Lines
	for _, q := range []string{
		`UPDATE lines SET day = '1999-01-01' WHERE id = (SELECT MIN(id) FROM lines)`,
		`INSERT INTO chunks(path, size) VALUES ('older-1', 1); DELETE FROM lines WHERE id = (SELECT MAX(id) FROM lines)`,
		`INSERT INTO chunks(path, size) VALUES ('older-2', 1); INSERT INTO lines SELECT 999999, x'00', chat, conv, file, 9999, 1, speaker, stamp, day, time, date_source, kind, text, chunk, rec
			FROM lines WHERE id = (SELECT MIN(id) FROM lines)`,
	} {
		c.do(q)
		c.reopen()
		if !strings.Contains(q, "INTO chunks") {
			c.right(q)
			continue
		}
		// Counted from the lines until the next check writes it all down.
		if _, ok, err := c.ix.loadCounts(); ok || err != nil {
			t.Errorf("the counts are trusted after %s: %v", q, err)
		}
		shown := showAll(t, c.ix)
		if c.one(`SELECT COUNT(*) FROM countstrange`) != 1 {
			t.Error("the older version's chunk was not noted")
		}
		c.sync()
		if got := c.right(q); !reflect.DeepEqual(got, shown) {
			t.Errorf("before and after the next check something else is shown: %s", q)
		}
	}
	if got := c.right("at the end").Stats.Lines; got != before {
		t.Errorf("%d lines, want %d", got, before)
	}
	c.sync()
	c.right("after a check")
	if n := c.one(`SELECT (SELECT COUNT(*) FROM countdirty) + (SELECT COUNT(*) FROM countstrange)`); n != 0 {
		t.Errorf("%d still to count", n)
	}
}

// Noting which chats changed must not break the word index up: a chunk's
// lines go into it as one piece, however many there are. Many pieces make
// every search slower, and an import far slower.
func TestChunkIsOnePieceOfTheWordIndex(t *testing.T) {
	c := newCounts(t, mixedLogs())
	pieces := func() int { return c.one(`SELECT COUNT(DISTINCT segid) FROM lines_fts_idx`) }
	before := pieces()
	var b strings.Builder
	for i := range 300 {
		fmt.Fprintf(&b, "[2026/12/02 %02d:%02d]  Zoe Etoile: line number %d\n", i/60, i%60, i)
	}
	c.archive(map[string]string{"ivy_quillon/Zoe Etoile.txt": b.String()})
	if r := c.sync(); r.Lines != 300 {
		t.Fatalf("%+v", r)
	}
	if n := pieces() - before; n > 1 {
		t.Errorf("300 lines went into the word index as %d pieces, want 1", n)
	}
	c.right("after 300 lines")
}

// Dates and long names are found through their small indexes, never by
// reading every line.
func TestSmallIndexesAreUsed(t *testing.T) {
	c := newCounts(t, mixedLogs())
	for q, want := range map[string]string{
		`SELECT l.id FROM lines l JOIN files f ON f.id = l.file WHERE ` + unsettledLine: "lines_unsettled",
		`SELECT text FROM lines WHERE id > 0 AND id <= 99999999 AND ` + longNameLine + `
			AND speaker = (SELECT id FROM speakers WHERE name = '')`: "lines_longname",
	} {
		rows, err := c.ix.db.Query(`EXPLAIN QUERY PLAN ` + q)
		if err != nil {
			t.Fatal(err)
		}
		plan := ""
		for rows.Next() {
			var a, b, n int
			var s string
			if err := rows.Scan(&a, &b, &n, &s); err != nil {
				t.Fatal(err)
			}
			plan += s + "; "
		}
		rows.Close()
		if !strings.Contains(plan, want) {
			t.Errorf("%s is not used: %s", want, plan)
		}
	}
}
