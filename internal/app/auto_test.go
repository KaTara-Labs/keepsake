package app

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"keepsake/internal/index"
	"keepsake/internal/settings"
)

// copyLogs copies the made-up logs somewhere a test can add lines to them.
func copyLogs(t *testing.T) string {
	t.Helper()
	src := filepath.Join("..", "..", "testdata", "logs")
	dst := t.TempDir()
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func openLive(t *testing.T, auto string) (*App, string) {
	t.Helper()
	dir := t.TempDir()
	logs := copyLogs(t)
	a, err := Open(Config{
		LogRoots: []string{logs},
		DataDir:  filepath.Join(dir, "data"),
		StateDir: filepath.Join(dir, "state"),
		Settings: settings.Settings{AutoUpdate: auto},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.StartUpdate(true)
	wait(t, a)
	return a, logs
}

func hits(t *testing.T, a *App, word string) int {
	t.Helper()
	c, err := a.Index().Count(context.Background(), word, index.Filters{})
	if err != nil {
		t.Fatal(err)
	}
	return c.Total
}

// A line Firestorm adds while the app is open shows up by itself, with
// nothing pressed (in v0.5.1 a hand test waited five minutes in vain).
func TestNewLineArrivesByItself(t *testing.T) {
	a, logs := openLive(t, "")
	f, err := os.OpenFile(filepath.Join(logs, "wren_holloway", "Cobalt Quill.txt"), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("[2026/11/22 16:40]  Cobalt Quill: marker-auto-0001 typed in world\n")
	f.Close()

	start := time.Now()
	if a.startAuto(start.Add(10 * time.Second)) {
		t.Fatal("an automatic update must wait its interval after the last one")
	}
	if !a.startAuto(start.Add(31 * time.Second)) {
		t.Fatal("an automatic update should start once the interval has passed")
	}
	st := wait(t, a)
	// One new line is not worth a chunk of its own yet (see liveSave): it
	// is found and reported, and waits.
	if st.Last.Pending != 1 || hits(t, a, "marker-auto-0001") != 0 {
		t.Errorf("the new line should be found and wait to be written: %+v", st.Last)
	}
	if st.LastAt == nil || time.Since(*st.LastAt) > 10*time.Second || st.AutoEvery != 30 {
		t.Errorf("the status should say when it updated and how often it does: %+v", st)
	}

	// Once waiting longer would take the line past liveSave, the next
	// automatic update writes it.
	a.mu.Lock()
	a.pendingSince = a.pendingSince.Add(-liveSave)
	a.mu.Unlock()
	if !a.startAuto(time.Now().Add(31 * time.Second)) {
		t.Fatal("the next automatic update should start")
	}
	st = wait(t, a)
	if hits(t, a, "marker-auto-0001") != 1 || st.Last.Pending != 0 || st.Last.LinesAdded != 1 {
		t.Errorf("the new line should be written and found once: %+v", st.Last)
	}

	// With nothing new, an automatic update changes nothing and reads no
	// file.
	if !a.startAuto(time.Now().Add(31 * time.Second)) {
		t.Fatal("the next automatic update should start")
	}
	st = wait(t, a)
	if st.Last.Changed != 0 || st.Last.LinesAdded != 0 || st.Last.Indexed != 0 {
		t.Errorf("an update with nothing new should be cheap: %+v", st.Last)
	}
}

// Automatic updates never overlap a running job, follow the Settings
// choice, wait after the user pressed Stop, and come back sooner for a
// message that was still being written.
func TestAutomaticUpdateRules(t *testing.T) {
	a, _ := openLive(t, "1m")
	later := func(d time.Duration) time.Time { return a.endedAt.Add(d) }

	if a.autoDue(later(59*time.Second)) || !a.autoDue(later(61*time.Second)) {
		t.Error("the 1 minute setting should be followed")
	}

	a.mu.Lock()
	a.running = true // a rebuild or a move is under way
	a.mu.Unlock()
	if a.startAuto(later(time.Hour)) {
		t.Error("an automatic update must never start while another job runs")
	}
	a.mu.Lock()
	a.running = false
	a.paused = true // the user pressed Stop
	a.mu.Unlock()
	if a.autoDue(later(time.Hour)) {
		t.Error("after Stop, automatic updates wait until the user asks for one")
	}
	a.StartUpdate(true)
	st := wait(t, a)
	if st.AutoPaused || !a.autoDue(later(time.Hour)) {
		t.Error("Check for new chats should start automatic updates again")
	}

	a.mu.Lock()
	a.last = &Summary{Held: 1}
	a.mu.Unlock()
	if !a.autoDue(a.endedAt.Add(soonAfterHeld() + time.Second)) {
		t.Error("a held message should be looked at again soon, not a whole interval later")
	}

	a.mu.Lock()
	a.cfg.Settings.AutoUpdate = "off"
	a.mu.Unlock()
	if a.autoDue(later(24 * time.Hour)) {
		t.Error("off means off")
	}
	a.mu.Lock()
	a.cfg.Settings.AutoUpdate, a.cfg.NoAutoUpdate = "", true
	a.mu.Unlock()
	if v, _ := a.Settings(); a.autoDue(later(24*time.Hour)) || v.AutoLocked != "-no-update" {
		t.Error("-no-update switches automatic updates off for the run")
	}
}

// Stop pauses the automatic updates, and a failed update does not look like
// a fresh one.
func TestStopPausesAutomaticUpdates(t *testing.T) {
	a, _ := openLive(t, "")
	before := a.lastAt
	a.finish(Summary{Stopped: true}, true, nil)
	if st, _ := a.Status(); !st.AutoPaused || a.autoDue(time.Now().Add(time.Hour)) {
		t.Error("a stopped update should pause automatic ones")
	}
	a.finish(Summary{Error: "disk full"}, true, nil)
	if !a.lastAt.Equal(before) {
		t.Error("a failed or stopped update must not count as a successful one")
	}
}

// Choosing how often to update is saved, and a page that only changes the
// theme leaves it alone.
func TestAutoUpdatePreference(t *testing.T) {
	a, _ := openLive(t, "")
	if err := a.SetPrefs(Prefs{NoticeMB: 1024, WarnMB: 5120, AutoUpdate: "off"}); err != nil {
		t.Fatal(err)
	}
	if err := a.SetPrefs(Prefs{NoticeMB: 1024, WarnMB: 5120, Theme: "light"}); err != nil {
		t.Fatal(err)
	}
	if got := a.Config().Settings.Auto(); got != "off" {
		t.Errorf("auto update is %q, want off", got)
	}
	if err := a.SetPrefs(Prefs{NoticeMB: 1024, WarnMB: 5120, AutoUpdate: "10s"}); err == nil {
		t.Error("an unknown choice should be refused")
	}
	saved, _ := settings.Load(a.Config().StateDir)
	if saved.AutoUpdate != "off" {
		t.Errorf("the choice should be saved, file has %q", saved.AutoUpdate)
	}
}
