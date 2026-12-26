package update

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"keepsake/internal/archive"
)

// These tests cover Options.Hold, which lets automatic updates gather a few
// minutes of live chat into one chunk. All names and lines are made up.

// runHold is env.run with a Hold that answers hold.
func (e env) runHold(hold bool) Result {
	e.t.Helper()
	nb, err := archive.OpenNotebook(e.data, e.computer)
	if err != nil {
		e.t.Fatal(err)
	}
	ms, err := archive.LoadManifests(e.data, e.computer, e.computer)
	if err != nil {
		e.t.Fatal(err)
	}
	res, err := RunWith(context.Background(), []string{e.logs}, nb, ms, loadMem(e.t, e.data), nil,
		Options{Hold: func(int) bool { return hold }})
	if err != nil {
		e.t.Fatal(err)
	}
	return res
}

// snapshot lists every file in the data folder with its size and time.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			out[p] = fmt.Sprint(info.Size(), info.ModTime().UnixNano())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sameFiles(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// A held run writes nothing at all, so being killed straight after it loses
// nothing: the next run reads the same lines again and archives them once.
func TestHeldRunWritesNothing(t *testing.T) {
	e := env{t: t, logs: copyFixtures(t), data: t.TempDir(), computer: "studio-0001"}
	e.run()
	path := filepath.Join(e.logs, "wren_holloway", "Cobalt Quill.txt")
	appendAt(t, path, "[2026/11/22 19:00]  Cobalt Quill: marker-hold-0001 a live line\n", time.Now())

	before := snapshot(t, e.data)
	res := e.runHold(true)
	if res.Pending != 1 || res.LinesAdded != 0 || res.SourcesAdded != 0 {
		t.Fatalf("a held run should report 1 pending line and add none: %+v", res)
	}
	if !sameFiles(before, snapshot(t, e.data)) {
		t.Fatal("a held run must not create, change or remove any file in the data folder")
	}

	// Held again (Keepsake still waiting), then the program is "killed" and
	// started again: an ordinary run archives the line exactly once.
	if res := e.runHold(true); res.Pending != 1 {
		t.Fatalf("the line should still be found while held: %+v", res)
	}
	res, idx := e.run()
	if res.LinesAdded != 1 || idx.count("marker-hold-0001") != 1 {
		t.Fatalf("the held line should be archived once by the next run: %+v, %d", res, idx.count("marker-hold-0001"))
	}
	if res, _ := e.run(); res.LinesAdded != 0 || res.Changed != 0 {
		t.Fatalf("nothing should be left to do: %+v", res)
	}
}

// When Hold says not to wait, the run writes as Run always did.
func TestHoldNoWritesAtOnce(t *testing.T) {
	e := env{t: t, logs: copyFixtures(t), data: t.TempDir(), computer: "studio-0001"}
	e.run()
	appendAt(t, filepath.Join(e.logs, "wren_holloway", "Cobalt Quill.txt"),
		"[2026/11/22 19:01]  Cobalt Quill: marker-hold-0002 another live line\n", time.Now())
	if res := e.runHold(false); res.LinesAdded != 1 || res.Pending != 0 {
		t.Fatalf("not held: the line should be written: %+v", res)
	}
	if _, idx := e.run(); idx.count("marker-hold-0002") != 1 {
		t.Fatal("the line should be in the archive once")
	}
}

// A run that finds HoldMax records or more writes them all without asking,
// so a big import never sits in memory.
func TestHoldMaxWritesWithoutAsking(t *testing.T) {
	e := env{t: t, logs: copyFixtures(t), data: t.TempDir(), computer: "studio-0001"}
	e.run()
	var lines string
	for i := 0; i < HoldMax+5; i++ {
		lines += fmt.Sprintf("[2026/11/22 20:%02d]  Cobalt Quill: marker-many-%05d\n", i%60, i)
	}
	appendAt(t, filepath.Join(e.logs, "wren_holloway", "Cobalt Quill.txt"), lines, time.Now())
	res := e.runHold(true)
	if res.LinesAdded != HoldMax+5 || res.Pending != 0 {
		t.Fatalf("a big batch should be written even when Hold says wait: %+v", res)
	}
	if _, idx := e.run(); idx.count("marker-many-") != HoldMax+5 {
		t.Fatal("every line should be archived once")
	}
}

// A run with nothing new does not ask Hold and opens no writer.
func TestHoldNotAskedWithoutNewLines(t *testing.T) {
	e := env{t: t, logs: copyFixtures(t), data: t.TempDir(), computer: "studio-0001"}
	e.run()
	nb, _ := archive.OpenNotebook(e.data, e.computer)
	ms, _ := archive.LoadManifests(e.data, e.computer, e.computer)
	asked := false
	if _, err := RunWith(context.Background(), []string{e.logs}, nb, ms, loadMem(t, e.data), nil,
		Options{Hold: func(int) bool { asked = true; return true }}); err != nil {
		t.Fatal(err)
	}
	if asked {
		t.Error("Hold should only be asked when there is something to write")
	}
}

// One hour of live chat, updated every 30 seconds and written at most every
// 5 minutes, makes about 12 chunks instead of one per update with news.
func TestLiveChatChunkCount(t *testing.T) {
	for _, held := range []bool{false, true} {
		e := env{t: t, logs: copyFixtures(t), data: t.TempDir(), computer: "studio-0001"}
		e.run()
		first, _ := archive.ListChunks(e.data)
		t0 := time.Now().Add(48 * time.Hour)
		path := filepath.Join(e.logs, "wren_holloway", "Cobalt Quill.txt")
		var since time.Time
		wrote := 0
		for i := 0; i < 120; i++ {
			at := t0.Add(time.Duration(i) * 30 * time.Second)
			if i%3 != 2 { // news in two updates out of three
				appendAt(t, path, fmt.Sprintf("[2026/11/22 21:%02d]  Cobalt Quill: marker-live-%03d\n", (i/2)%60, i), at)
				wrote++
			}
			clock(t, at.Add(20*time.Second))
			if !held {
				e.run()
				continue
			}
			// The app's rule (see app.holdNew): wait while the oldest
			// pending line is under 5 minutes old at the next update.
			nb, _ := archive.OpenNotebook(e.data, e.computer)
			ms, _ := archive.LoadManifests(e.data, e.computer, e.computer)
			r, err := RunWith(context.Background(), []string{e.logs}, nb, ms, loadMem(t, e.data), nil, Options{Hold: func(int) bool {
				if since.IsZero() {
					since = at
				}
				return at.Sub(since)+30*time.Second < 5*time.Minute
			}})
			if err != nil {
				t.Fatal(err)
			}
			if r.Pending == 0 {
				since = time.Time{}
			}
		}
		e.run() // quitting writes what is left
		chunks, _ := archive.ListChunks(e.data)
		_, idx := e.run()
		n := len(chunks) - len(first)
		t.Logf("held=%v: %d live lines in 1 hour made %d chunks", held, wrote, n)
		if idx.count("marker-live-") != wrote {
			t.Fatalf("held=%v: %d of %d lines archived", held, idx.count("marker-live-"), wrote)
		}
		if held && n > 13 {
			t.Errorf("held: %d chunks in an hour, want at most 13", n)
		}
	}
}
