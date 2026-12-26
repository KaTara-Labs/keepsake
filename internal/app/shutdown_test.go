package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"keepsake/internal/progress"
	"keepsake/internal/settings"
)

// pretendJob makes the app look as if a job were running until it is
// asked to stop, and reports when it was asked; real jobs on the small
// made-up logs end too quickly to close the window during one.
func pretendJob(a *App) (stopped <-chan struct{}) {
	ctx, stop := context.WithCancel(context.Background())
	a.mu.Lock()
	a.running, a.stop, a.job, a.tracker = true, stop, "update", progress.New("update", 1, "")
	a.mu.Unlock()
	done := make(chan struct{})
	go func() {
		<-ctx.Done()
		time.Sleep(100 * time.Millisecond) // saving the file it was on
		a.mu.Lock()
		a.running, a.stop = false, nil
		a.mu.Unlock()
		close(done)
	}()
	return done
}

// Closing Keepsake stops a running job exactly as the Stop button does and
// waits for it to save, and no job may start afterwards.
func TestShutdownStopsJobSafely(t *testing.T) {
	a, dir := openLive(t, "30s")
	stopped := pretendJob(a)
	if err := a.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	select {
	case <-stopped:
	default:
		t.Fatal("Shutdown returned before the job had saved and ended")
	}
	if a.StartUpdate(true) {
		t.Error("an update started after Shutdown")
	}
	if a.startAuto(time.Now().Add(time.Hour)) {
		t.Error("an automatic update started after Shutdown")
	}
	if err := a.StartRebuild(); !errors.Is(err, ErrClosing) {
		t.Errorf("rebuild after Shutdown: %v, want ErrClosing", err)
	}
	if err := a.StartMove(MoveIndex, dir+"/elsewhere", false); !errors.Is(err, ErrClosing) {
		t.Errorf("move after Shutdown: %v, want ErrClosing", err)
	}
}

// A job that will not end in time does not keep Keepsake open forever.
func TestShutdownGivesUpAfterItsTime(t *testing.T) {
	a, _ := openLive(t, "30s")
	a.mu.Lock()
	a.running = true // a job that ignores Stop
	a.mu.Unlock()
	t.Cleanup(func() {
		a.mu.Lock()
		a.running = false
		a.mu.Unlock()
	})
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if err := a.Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Shutdown: %v, want the deadline", err)
	}
}

func TestShutdownWithNothingRunning(t *testing.T) {
	a, _ := openLive(t, "30s")
	start := time.Now()
	if err := a.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > time.Second {
		t.Error("Shutdown with nothing running should return at once")
	}
}

// The window's position is kept in this computer's settings file.
func TestSaveWindow(t *testing.T) {
	a, _ := openLive(t, "30s")
	w := settings.Window{X: 40, Y: 30, W: 1300, H: 860, Maximised: true}
	if err := a.SaveWindow(w); err != nil {
		t.Fatal(err)
	}
	got, err := settings.Load(a.Config().StateDir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Window == nil || *got.Window != w {
		t.Fatalf("saved window %+v, want %+v", got.Window, w)
	}
	if got.Auto() != "30s" {
		t.Errorf("saving the window changed other settings: auto %q", got.Auto())
	}
}
