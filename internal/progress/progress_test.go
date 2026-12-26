package progress

import (
	"testing"
	"time"
)

// fakeClock lets tests move time on by hand.
type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }

func TestTracker(t *testing.T) {
	c := &fakeClock{t: time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)}
	tr := New("update", 3, "This happens once.")
	tr.now, tr.start = c.now, c.t

	tr.Step(1, "finding", "Finding your chat files", "files", 0)
	if s := tr.Snapshot(); s.Percent != -1 || s.Left != -1 || s.Label != "Finding your chat files" || s.StepNo != 1 || s.Steps != 3 {
		t.Fatalf("unknown total should show no percentage: %+v", s)
	}

	tr.Step(2, "reading", "Reading chats", "files", 100)
	if s := tr.Snapshot(); s.Percent != 0 || s.Total != 100 {
		t.Fatalf("known total should start at 0%%: %+v", s)
	}
	c.t = c.t.Add(time.Second)
	tr.Set(5, 0.01)
	if s := tr.Snapshot(); s.Left != -1 {
		t.Errorf("too early for an estimate: %+v", s)
	}
	c.t = c.t.Add(9 * time.Second) // 10 s in, a quarter done
	tr.Set(25, 0.25)
	s := tr.Snapshot()
	if s.Percent != 25 || s.Done != 25 || s.Left != 30 || s.Elapsed != 10 {
		t.Errorf("want 25%%, 30 s left, 10 s elapsed: %+v", s)
	}
	if s.Note != "This happens once." {
		t.Errorf("note lost: %+v", s)
	}
	tr.Stopping()
	if !tr.Snapshot().Stopping {
		t.Error("Stopping should show")
	}
}

// A step can be renamed part way, so a slow part at its end (saving,
// tidying) shows what is happening instead of a bar that looks stuck.
func TestLabelRenamesStep(t *testing.T) {
	tr := New("update", 3, "")
	tr.Step(3, "tidying", "Tidying up the search index", "parts", 3)
	tr.Set(1, 1.0/3)
	tr.Label("Tidying up the search index: freeing disk space")
	s := tr.Snapshot()
	if s.Label != "Tidying up the search index: freeing disk space" || s.Step != "tidying" || s.Done != 1 || s.Percent != 33 {
		t.Errorf("unexpected snapshot: %+v", s)
	}
}

func TestEndClearsTheStep(t *testing.T) {
	for _, c := range []struct {
		stopped, failed bool
		want            string
	}{{true, false, "Stopped"}, {false, true, "Did not finish"}, {false, false, "Finished"}, {true, true, "Stopped"}} {
		tr := New("rebuild", 2, "")
		tr.Step(2, "indexing", "Building the search index", "lines", 100)
		tr.Set(50, .5)
		tr.Label("Saving the search index")
		tr.Stopping()
		tr.End(c.stopped, c.failed)
		s := tr.Snapshot()
		if s.Label != c.want || s.Step != "ended" || s.Done != 0 || s.Total != 0 || s.Percent != -1 || s.Left != -1 || s.Stopping {
			t.Errorf("End(%v, %v): %+v", c.stopped, c.failed, s)
		}
	}
}
