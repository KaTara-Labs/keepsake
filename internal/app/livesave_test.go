package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepsake/internal/archive"
)

// These tests cover liveSave: automatic updates gather a few minutes of
// live chat into one chunk, and nothing is lost on the way. All names and
// lines are made up.

// addLine appends a made-up line to one of the copied logs.
func addLine(t *testing.T, logs, text string) {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(logs, "wren_holloway", "Cobalt Quill.txt"), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString("[2026/11/22 16:45]  Cobalt Quill: " + text + "\n"); err != nil {
		t.Fatal(err)
	}
}

// autoOnce runs one automatic update and waits for it.
func autoOnce(t *testing.T, a *App) Status {
	t.Helper()
	if !a.startAuto(time.Now().Add(time.Hour)) {
		t.Fatal("an automatic update should start")
	}
	return wait(t, a)
}

// archived counts the archived lines (in the notebooks, not the index)
// that contain s.
func archived(t *testing.T, dataDir, s string) int {
	t.Helper()
	chunks, err := archive.ListChunks(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, c := range chunks {
		archive.ReadChunk(dataDir, c, func(r archive.Record) error {
			if r.T == archive.TypeLine && strings.Contains(r.Text, s) {
				n++
			}
			return nil
		})
	}
	return n
}

// Check for new chats writes waiting lines at once.
func TestUpdateNowWritesWaitingLines(t *testing.T) {
	a, logs := openLive(t, "30s")
	addLine(t, logs, "marker-wait-0001 live")
	if st := autoOnce(t, a); st.Last.Pending != 1 {
		t.Fatalf("the line should wait: %+v", st.Last)
	}
	a.StartUpdate(true)
	st := wait(t, a)
	if st.Last.Pending != 0 || hits(t, a, "marker-wait-0001") != 1 || archived(t, a.Config().DataDir, "marker-wait-0001") != 1 {
		t.Fatalf("Check for new chats should write the waiting line: %+v", st.Last)
	}
	a.mu.Lock()
	waiting := !a.pendingSince.IsZero()
	a.mu.Unlock()
	if waiting {
		t.Error("nothing should be waiting after Check for new chats")
	}
}

// Quitting Keepsake writes waiting lines before it closes.
func TestQuitWritesWaitingLines(t *testing.T) {
	a, logs := openLive(t, "30s")
	addLine(t, logs, "marker-wait-0002 live")
	autoOnce(t, a)
	if archived(t, a.Config().DataDir, "marker-wait-0002") != 0 {
		t.Fatal("the line should still be waiting")
	}
	if err := a.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := archived(t, a.Config().DataDir, "marker-wait-0002"); n != 1 {
		t.Fatalf("quitting should write the waiting line once, got %d", n)
	}
}

// Keepsake killed while lines wait: nothing is lost. The next launch reads
// the line again from the log and archives it once.
func TestKilledWhileWaitingLosesNothing(t *testing.T) {
	a, logs := openLive(t, "30s")
	addLine(t, logs, "marker-wait-0003 live")
	autoOnce(t, a)
	cfg := a.Config()
	a.Close() // no Shutdown: as if the program were killed

	b, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	b.StartUpdate(true)
	wait(t, b)
	if n := archived(t, cfg.DataDir, "marker-wait-0003"); n != 1 || hits(t, b, "marker-wait-0003") != 1 {
		t.Fatalf("the line should be archived once after the restart, got %d", n)
	}
}

// With updates 5 minutes or more apart, nothing waits: each update writes.
func TestSlowUpdatesNeverWait(t *testing.T) {
	a, logs := openLive(t, "5m")
	addLine(t, logs, "marker-wait-0004 live")
	st := autoOnce(t, a)
	if st.Last.Pending != 0 || archived(t, a.Config().DataDir, "marker-wait-0004") != 1 {
		t.Fatalf("with 5 minute updates the line should be written at once: %+v", st.Last)
	}
}
