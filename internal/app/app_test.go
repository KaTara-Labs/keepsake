package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"keepsake/internal/progress"
)

// wait blocks until the background update finishes.
func wait(t *testing.T, a *App) Status {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		s, err := a.Status()
		if err != nil {
			t.Fatal(err)
		}
		if !s.Running {
			return s
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("update did not finish")
	return Status{}
}

// A rebuilt index must be filled from the notebooks even when the logs are
// not read (-rebuild -no-update), or search shows nothing.
func TestRebuildWithoutReadingLogs(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{
		LogRoots: []string{filepath.Join("..", "..", "testdata", "logs")},
		DataDir:  filepath.Join(dir, "data"),
		StateDir: filepath.Join(dir, "state"),
	}
	a, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	a.StartUpdate(true)
	first := wait(t, a)
	if first.Stats.Lines == 0 {
		t.Fatalf("first update archived nothing: %+v", first.Last)
	}
	a.Close()

	b, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if err := b.Rebuild(); err != nil {
		t.Fatal(err)
	}
	b.StartUpdate(false)
	got := wait(t, b)
	if got.Stats.Lines != first.Stats.Lines {
		t.Fatalf("after rebuild without reading logs: %d lines, want %d", got.Stats.Lines, first.Stats.Lines)
	}
	if got.Last.Changed != 0 || got.Last.Files != 0 {
		t.Fatalf("no log files should be read, got %+v", got.Last)
	}
}

// Stop leaves the index marked unfinished, and the next update finishes it
// with nothing lost.
func TestStopAndCarryOn(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{
		LogRoots: []string{filepath.Join("..", "..", "testdata", "logs")},
		DataDir:  filepath.Join(dir, "data"),
		StateDir: filepath.Join(dir, "state"),
	}
	a, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	ctx, stop := context.WithCancel(context.Background())
	stop() // pressed before anything was read
	a.tracker = progress.New("update", 4, "")
	sum := a.update(ctx, a.Config(), a.Index(), a.nb, true, false, parcelWork{})
	if !sum.Stopped || a.Index().Built() {
		t.Fatalf("a stopped update should say so and leave the index unfinished: %+v", sum)
	}
	if !a.StartUpdate(true) {
		t.Fatal("update should start")
	}
	if st := wait(t, a); st.Stats.Lines == 0 || st.Last.Stopped || !a.Index().Built() || st.Building {
		t.Fatalf("the next update should finish the job: %+v", st)
	}
	if a.Stop() {
		t.Error("Stop with nothing running should report false")
	}
}
