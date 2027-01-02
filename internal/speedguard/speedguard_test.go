package speedguard

import (
	"path/filepath"
	"testing"
	"time"

	"keepsake/internal/madeup"
)

// TestSpeedGuard fails when something people wait for begins to do much more
// work than it did. go test -v shows all the numbers.
//
// Under the race detector everything takes some twenty times as long and the
// work is the same, so there it only goes through a tiny history, to look
// for races. The limits are not for that one: its longest logs are short
// enough to be looked up line by line at every check (see update's
// checked.go).
func TestSpeedGuard(t *testing.T) {
	shape := Small
	if raceDetector {
		shape = madeup.Shape{Avatars: 2, Lines: 1_500, Friends: 30, Conferences: 5, Groups: 5, NearbyDays: 3, Offers: 60, DayFirst: 60}
	}
	dir := t.TempDir()
	logs := filepath.Join(dir, "logs")
	n, err := madeup.History(logs, 1, shape)
	if err != nil {
		t.Fatal(err)
	}
	met := map[string]bool{}
	g, err := New(logs, filepath.Join(dir, "work"), SmallLimits, func(r Result) {
		met[r.Name] = true
		t.Log(r)
		if over := r.Over(); over != "" && !raceDetector {
			t.Errorf("%s: %s", r.Name, over)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := g.Fill(); err != nil {
		t.Fatal(err)
	}
	pages, err := g.Pages()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d lines in %d files, read in %v; the index has %d pages", n.Lines, n.Files, time.Since(start).Round(time.Millisecond), pages)
	// The limits are for an index of about this size. In a much smaller one
	// nothing would ever reach them.
	if !raceDetector && (pages < 10_000 || pages > 20_000) {
		t.Errorf("the index has %d pages: set SmallLimits again", pages)
	}
	if err := g.Run(); err != nil {
		t.Fatal(err)
	}
	for _, limits := range []map[string]Limit{SmallLimits, FullLimits} {
		for name := range limits {
			if !met[name] {
				t.Errorf("%q has a limit and is not measured", name)
			}
		}
		if len(limits) != len(met) {
			t.Errorf("%d limits for %d things", len(limits), len(met))
		}
	}
}

func TestOver(t *testing.T) {
	l := Limit{Pages: 100, Allocs: 50, Took: time.Second}
	for _, c := range []struct {
		r    Result
		over bool
	}{
		{Result{Pages: 100, Allocs: 50, Took: time.Second, Limit: l}, false},
		{Result{Pages: 101, Limit: l}, true},
		{Result{Allocs: 51, Limit: l}, true},
		{Result{Took: time.Second + 1, Limit: l}, true},
		{Result{Pages: 1000, Allocs: 1000, Took: time.Hour}, false}, // no limit
	} {
		if got := c.r.Over(); (got != "") != c.over {
			t.Errorf("%+v: %q", c.r, got)
		}
	}
}
