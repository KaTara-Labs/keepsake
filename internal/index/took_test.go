package index

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

// A Sync does not stand still because something is being read, and what it
// wrote is there all the same: at once, and in the index file once nothing
// is being read any more.
func TestSyncDoesNotWaitForReaders(t *testing.T) {
	c := newCounts(t, mixedLogs())
	tx, err := c.ix.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var before, n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM lines`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	c.archive(map[string]string{"ivy_quillon/Zoe Etoile.txt": "[2026/12/01 10:00]  Zoe Etoile: two\n"})
	r := c.sync()
	// It would be busyWait, ten seconds; on a slow computer a little of the
	// work comes on top of the short wait.
	if r.Lines != 1 || !r.Took.Kept || r.Took.Parts[PartSave] > busyWait/2 {
		t.Errorf("with a reader: %d lines, kept %v, saving took %v", r.Lines, r.Took.Kept, r.Took.Parts[PartSave])
	}
	if got := c.one(`SELECT COUNT(*) FROM lines`); got != before+1 {
		t.Errorf("%d lines, want %d", got, before+1)
	}
	if err := tx.QueryRow(`SELECT COUNT(*) FROM lines`).Scan(&n); err != nil || n != before {
		t.Errorf("the reader sees %d lines, had %d (%v)", n, before, err)
	}
	tx.Rollback()
	c.archive(map[string]string{"ivy_quillon/Zoe Etoile.txt": "[2026/12/01 10:01]  Zoe Etoile: three\n"})
	if r := c.sync(); r.Took.Kept || c.ix.sideSize() != 0 {
		t.Errorf("without one: kept %v, %d bytes left", r.Took.Kept, c.ix.sideSize())
	}
	// The connection used for it waits as long as the others again.
	for range 3 {
		if ms := c.one(`PRAGMA busy_timeout`); ms != int(busyWait.Milliseconds()) {
			t.Errorf("a connection waits %d ms", ms)
		}
	}
}

// The parts of a Sync add up to all of it, and the counts say what was done.
func TestSyncTook(t *testing.T) {
	c := newCounts(t, mixedLogs())
	c.wasMadeBy126()
	c.reopen()
	c.archive(map[string]string{
		"ivy_quillon/Zoe Etoile.txt": "[2026/12/01 10:00]  Second Life: Teleport offer sent to secondlife:///app/agent/0f3c1a2b-0000-4000-8000-00000000abcd/about\n",
		"ivy_quillon/Pia Dune.txt":   "[03/04/2026 10:00]  Pia Dune: which month\n",
	})
	start := time.Now()
	r := c.sync()
	all := time.Since(start)
	var sum time.Duration
	for _, d := range r.Took.Parts {
		sum += d
	}
	if sum > all || all-sum > all/2+50*time.Millisecond {
		t.Errorf("the parts are %v of %v", sum, all)
	}
	chats := c.one(`SELECT COUNT(DISTINCT conv) FROM chats`)
	if k := r.Took; k.Files == 0 || k.Counted < chats-1 || k.Dates != 1 || k.Links != 1 || k.Talked == 0 || k.Side == 0 || k.Kept {
		t.Errorf("%+v, with %d chats", k, chats)
	}
	two := r.Took
	two.Add(r.Took)
	if two.Parts[PartLines] != 2*r.Took.Parts[PartLines] || two.Files != r.Took.Files || two.Links != 2 {
		t.Errorf("two of them: %+v", two)
	}
}

// What a Sync asks of the whole index never goes through every line of it
// (v1.2.8): the made-up archives of 1.2.7 had no links to people and no
// dates to settle, so nobody saw that these two did.
func TestSyncNeverReadsEveryLine(t *testing.T) {
	c := newCounts(t, mixedLogs())
	work := func() int {
		t.Helper()
		n, err := c.ix.Work()
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	c.ix.CountWork()
	c.archive(map[string]string{
		"ivy_quillon/Zoe Etoile.txt": "[2026/12/01 10:00]  Second Life: Teleport offer sent to secondlife:///app/agent/0f3c1a2b-0000-4000-8000-00000000abcd/about\n",
	})
	c.sync()
	offers := func() int {
		work()
		if _, err := c.ix.rewriteNames(nil); err != nil {
			t.Fatal(err)
		}
		return work()
	}
	evidence := func() int {
		work()
		if _, err := orderEvidence(c.ix.db, int64(c.one(`SELECT canon FROM files WHERE name = 'Zoe Etoile.txt' LIMIT 1`)), ""); err != nil {
			t.Fatal(err)
		}
		return work()
	}
	o, e := offers(), evidence()
	var more string
	for i := range 4000 {
		more += fmt.Sprintf("[2026/12/02 %02d:%02d]  Moss Fenn: one of very many lines, number %d\n", i/60%24, i%60, i)
	}
	c.archive(map[string]string{"ivy_quillon/Moss Fenn.txt": more})
	c.sync()
	if o2 := offers(); o2 > 2*o+20 {
		t.Errorf("names for links: %d pages, %d with 4,000 more lines elsewhere", o, o2)
	}
	if e2 := evidence(); e2 > 2*e+20 {
		t.Errorf("a file's dates: %d pages, %d with 4,000 more lines elsewhere", e, e2)
	}
}

// The quicker way to a file's dated lines (v1.2.8) finds the same lines, in
// the same order, as going through all of them: lines two avatars share, and
// more than the 500 that are looked at.
func TestOrderEvidenceSameLines(t *testing.T) {
	logs := mixedLogs()
	var many string
	for i := range 700 {
		many += fmt.Sprintf("[%d/10/%02d %02d:%02d]  Moss Fenn: number %d\n", 2020+i%5, 1+i%28, i%24, i%60, i)
	}
	logs["ivy_quillon/Pia Dune.txt"] = many + "[13/10/2026 10:00]  Moss Fenn: day first\n"
	logs["ivy_quillon/Pia Dune (1).txt"] = many
	logs["wren_holloway/Pia Dune.txt"] = many
	c := newCounts(t, logs)
	list := func(query string, args ...any) (out []string) {
		t.Helper()
		if err := eachRow(c.ix.db, func(stamp, day string) { out = append(out, stamp+"|"+day) }, query, args...); err != nil {
			t.Fatal(err)
		}
		return out
	}
	files, longest := 0, 0
	for canon := 1; canon <= c.one(`SELECT MAX(canon) FROM files`); canon++ {
		want := list(`SELECT l.stamp, l.day FROM lines l JOIN files f ON f.id = l.file
			WHERE f.canon = ? AND l.date_source = 'written' AND l.stamp GLOB ? ORDER BY l.id LIMIT 500`, canon, stampGlob)
		got := list(fileEvidence, canon, stampGlob)
		if !slices.Equal(got, want) {
			t.Errorf("file %d: %d lines, want %d, or in another order", canon, len(got), len(want))
		}
		if len(want) > 0 {
			files++
		}
		longest = max(longest, len(want))
	}
	if files < 4 || longest != 500 {
		t.Errorf("only %d files with dates, the longest %d", files, longest)
	}
}
