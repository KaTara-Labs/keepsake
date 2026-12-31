package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"keepsake/internal/progress"
)

// pretendAuto makes the app look as if an automatic update were running,
// for as long as the test says: real ones on the small made-up logs end
// too quickly to press anything during them.
func pretendAuto(a *App) (end func()) {
	a.mu.Lock()
	a.running, a.auto = true, true
	a.mu.Unlock()
	return func() {
		a.mu.Lock()
		a.running, a.auto, a.endedAt = false, false, time.Now()
		a.mu.Unlock()
	}
}

// A Rebuild pressed during an automatic update waits for it to end and
// then starts, instead of being refused as busy (Windows test T15 of
// v0.5.2 met the refusal).
func TestRebuildWaitsForAutomaticUpdate(t *testing.T) {
	a, _ := openLive(t, "30s")
	end := pretendAuto(a)
	go func() {
		time.Sleep(300 * time.Millisecond)
		end()
	}()
	start := time.Now()
	release := a.WaitForAuto(context.Background())
	if waited := time.Since(start); waited < 250*time.Millisecond {
		t.Errorf("should have waited for the update, waited %v", waited)
	}
	err := a.StartRebuild()
	release()
	if err != nil {
		t.Fatalf("the rebuild should start once the update ended: %v", err)
	}
	if r := waitJob(t, a); r == nil || r.Job != "rebuild" || !r.OK {
		t.Fatalf("rebuild result: %+v", r)
	}
}

// While anyone waits, no new automatic update may start, so one cannot
// slip in between the end of the wait and the start of the job.
func TestWaitingHoldsAutomaticUpdates(t *testing.T) {
	a, _ := openLive(t, "30s")
	release := a.WaitForAuto(context.Background())
	if a.autoDue(time.Now().Add(time.Hour)) {
		t.Error("no automatic update may be due while a job waits to start")
	}
	release()
	if !a.autoDue(time.Now().Add(time.Hour)) {
		t.Error("automatic updates should be due again once the job started")
	}
}

// An update the user started is not waited for, and an automatic one that
// takes too long gets a plain message; both still count as busy, so two
// jobs never run at once.
func TestBusyWhenWaitingIsNotEnough(t *testing.T) {
	a, dir := openLive(t, "30s")
	old := autoWait
	autoWait = 100 * time.Millisecond
	t.Cleanup(func() { autoWait = old })

	end := pretendAuto(a)
	release := a.WaitForAuto(context.Background())
	err := a.StartMove(MoveIndex, dir+"/elsewhere", false)
	release()
	if !errors.Is(err, ErrAutoBusy) || !errors.Is(err, ErrBusy) {
		t.Errorf("a long automatic update should give the automatic-update message, counted as busy: %v", err)
	}
	if err := a.Rebuild(); !errors.Is(err, ErrAutoBusy) {
		t.Errorf("rebuild: %v", err)
	}
	end()

	a.mu.Lock()
	a.running, a.auto = true, false // an update the user asked for
	a.mu.Unlock()
	start := time.Now()
	release = a.WaitForAuto(context.Background())
	release()
	if time.Since(start) > 50*time.Millisecond {
		t.Error("an update the user started should not be waited for")
	}
	if err := a.Rebuild(); !errors.Is(err, ErrBusy) || errors.Is(err, ErrAutoBusy) {
		t.Errorf("want the ordinary busy refusal, got %v", err)
	}
	a.mu.Lock()
	a.running = false
	a.mu.Unlock()
}

// After a stopped rebuild the progress no longer names the step it was on
// (it said "Saving the search index" in a Windows test of v0.5.2).
func TestStoppedJobSaysStopped(t *testing.T) {
	a, _ := openLive(t, "off")
	if err := a.Rebuild(); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	a.mu.Lock()
	a.running, a.job = true, "rebuild"
	a.tracker = progress.New("rebuild", 2, "")
	a.mu.Unlock()
	a.tracker.Step(1, "indexing", "Building the search index", "lines", 0)
	a.tracker.Label("Saving the search index")
	sum := a.update(ctx, a.Config(), a.Index(), a.nb, false, false, parcelWork{})
	a.finish(sum, false, nil)

	st, err := a.Status()
	if err != nil {
		t.Fatal(err)
	}
	if st.Running || st.Progress.Label != "Stopped" || st.Progress.Step != "ended" || st.Progress.Percent != -1 {
		t.Errorf("a stopped job should say Stopped and nothing else: %+v", st.Progress)
	}
	if st.Job == nil || !st.Job.Cancelled {
		t.Errorf("the rebuild should be reported as stopped: %+v", st.Job)
	}
}

// A cancelled move says Stopped too.
func TestCancelledMoveSaysStopped(t *testing.T) {
	a, dir := openLive(t, "off")
	if err := a.StartMove(MoveIndex, dir+"/new index", false); err != nil {
		t.Fatal(err)
	}
	a.Stop()
	r := waitJob(t, a)
	st, _ := a.Status()
	switch {
	case r == nil:
		t.Fatal("no result")
	case r.Cancelled && st.Progress.Label != "Stopped":
		t.Errorf("a cancelled move should say Stopped: %+v", st.Progress)
	case r.OK && st.Progress.Label != "Finished":
		t.Errorf("a finished move should say Finished: %+v", st.Progress)
	}
}
