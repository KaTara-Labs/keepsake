package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"keepsake/internal/appcheck"
	"keepsake/internal/settings"
)

// fakeGitHub is a made-up GitHub on this computer: how many times it was
// asked, and a way to change its answer.
func fakeGitHub(t *testing.T) (c *appcheck.Checker, asked *atomic.Int32, answer func(code int, body string)) {
	t.Helper()
	asked = &atomic.Int32{}
	var mu sync.Mutex
	code, body := 200, `{"tag_name":"v1.3.0","body":"New things"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		mu.Lock()
		defer mu.Unlock()
		w.WriteHeader(code)
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	c, err := appcheck.ForTest(srv.URL, "1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	return c, asked, func(c int, b string) { mu.Lock(); code, body = c, b; mu.Unlock() }
}

func openChecked(t *testing.T, dir string, c *appcheck.Checker) *App {
	t.Helper()
	set, err := settings.Load(filepath.Join(dir, "state"))
	if err != nil {
		t.Fatal(err)
	}
	a, err := Open(Config{DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state"),
		ViewerBases: []string{filepath.Join(dir, "none")}, Settings: set, AppChecker: c})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// With the switch off nothing asks but the button; turning it on asks
// nothing either; then one question per start, and Reset settings turns
// it off again.
func TestAppCheckOnlyWhenAsked(t *testing.T) {
	c, asked, _ := fakeGitHub(t)
	dir, ctx := t.TempDir(), context.Background()
	a := openChecked(t, dir, c)
	a.AutoAppCheck(ctx)
	st, _ := a.Status()
	if v := a.AppCheck(); asked.Load() != 0 || v.Auto || v.Result != nil || st.AppUpdate != "" {
		t.Fatalf("off by default: asked %d times, %+v", asked.Load(), v)
	}
	v, err := a.CheckApp(ctx)
	if err != nil || asked.Load() != 1 || v.Result.Kind != appcheck.Newer || v.Result.Version != "1.3.0" || v.Result.Notes != "New things" {
		t.Fatalf("the button: asked %d times, %+v %v", asked.Load(), v.Result, err)
	}
	if st, _ := a.Status(); st.AppUpdate != "" {
		t.Error("the button's answer went to the bell")
	}
	if err := a.SetAppCheckAuto(true); err != nil || asked.Load() != 1 || !a.AppCheck().Auto {
		t.Fatalf("turning it on: asked %d times, %v", asked.Load(), err)
	}
	a.Close()

	a = openChecked(t, dir, c)
	defer a.Close()
	if asked.Load() != 1 {
		t.Fatal("opening asked by itself")
	}
	a.AutoAppCheck(ctx)
	if st, _ := a.Status(); asked.Load() != 2 || st.AppUpdate != "1.3.0" {
		t.Fatalf("at the next start: asked %d times, bell %q", asked.Load(), st.AppUpdate)
	}
	if err := a.StartReset("settings", ConfirmWord); err != nil {
		t.Fatal(err)
	}
	wait(t, a)
	if a.Config().Settings.AppCheckAuto {
		t.Error("Reset settings left Auto check on app launch on")
	}
}

// An automatic check that gets no answer says nothing; the button's says
// why, and the bell keeps to the newest answer.
func TestAppCheckFailuresAndBell(t *testing.T) {
	c, _, answer := fakeGitHub(t)
	ctx := context.Background()
	a := openChecked(t, t.TempDir(), c)
	defer a.Close()
	a.SetAppCheckAuto(true)
	for _, code := range []int{429, 500} {
		answer(code, "")
		a.AutoAppCheck(ctx)
		if st, _ := a.Status(); st.AppUpdate != "" || a.AppCheck().Result != nil {
			t.Fatalf("a failed automatic check (%d) showed something", code)
		}
	}
	answer(200, `{"tag_name":"v1.3.0"}`)
	a.AutoAppCheck(ctx)
	answer(500, "")
	if v, err := a.CheckApp(ctx); err != nil || v.Result.Kind != appcheck.BadReply {
		t.Fatalf("the button after a failure: %+v %v", v.Result, err)
	}
	if st, _ := a.Status(); st.AppUpdate != "1.3.0" {
		t.Error("a failure took the bell's notice away")
	}
	answer(200, `{"tag_name":"v1.4.0"}`)
	a.CheckApp(ctx)
	if st, _ := a.Status(); st.AppUpdate != "1.4.0" {
		t.Errorf("bell says %q", st.AppUpdate)
	}
	answer(200, `{"tag_name":"v1.2.3"}`)
	a.CheckApp(ctx)
	if st, _ := a.Status(); st.AppUpdate != "" {
		t.Errorf("bell still says %q", st.AppUpdate)
	}
}

// Two presses at once ask once; without a checker nothing can be asked.
func TestAppCheckOneAtATime(t *testing.T) {
	var asked atomic.Int32
	hold := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		<-hold
		w.WriteHeader(404)
	}))
	defer srv.Close()
	c, _ := appcheck.ForTest(srv.URL, "1.2.3")
	a := openChecked(t, t.TempDir(), c)
	defer a.Close()
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			if v, err := a.CheckApp(context.Background()); err != nil || v.Result.Kind != appcheck.NoRelease {
				t.Errorf("%+v %v", v.Result, err)
			}
		})
	}
	for !a.AppCheck().Checking {
	}
	// A page that goes away stops waiting; the check carries on.
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := a.CheckApp(gone); err == nil {
		t.Error("a page that is gone still got an answer")
	}
	close(hold)
	wg.Wait()
	if n := asked.Load(); n < 1 || n > 2 {
		t.Errorf("asked %d times", n)
	}

	b := openChecked(t, t.TempDir(), nil)
	defer b.Close()
	b.SetAppCheckAuto(true)
	b.AutoAppCheck(context.Background())
	if _, err := b.CheckApp(context.Background()); err == nil {
		t.Error("checked without a checker")
	}
}

// ---------- new chats found (newchats.go) ----------

func addTo(t *testing.T, logs, file, line string) {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(logs, "wren_holloway", file), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(line + "\n"); err != nil {
		t.Fatal(err)
	}
}

func found(t *testing.T, a *App) (out [][2]int) {
	t.Helper()
	st, err := a.Status()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range st.NewChats {
		if c.At.IsZero() {
			t.Error("a check without a time")
		}
		out = append(out, [2]int{c.Lines, c.Chats})
	}
	return out
}

func same2(a, b [][2]int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestNewChatsFound(t *testing.T) {
	a, logs := openLive(t, "30s")
	check := func(want ...[2]int) {
		t.Helper()
		a.StartUpdate(true)
		wait(t, a)
		if got := found(t, a); !same2(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	check() // the first copy is no news, nor is a check that finds nothing
	addTo(t, logs, "Cobalt Quill.txt", "[2026/11/22 16:45]  Cobalt Quill: one\n[2026/11/22 16:46]  Cobalt Quill: two")
	addTo(t, logs, "Harbour Lights (group).txt", "[2026/11/22 16:45]  Cobalt Quill: three")
	check([2]int{3, 2})
	check([2]int{3, 2})

	// Lines an automatic check leaves for later count once, when written.
	addTo(t, logs, "Cobalt Quill.txt", "[2026/11/22 17:00]  Cobalt Quill: four")
	autoOnce(t, a)
	if got := found(t, a); !same2(got, [][2]int{{3, 2}}) {
		t.Fatalf("lines still waiting are listed: %v", got)
	}
	if err := a.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := found(t, a); !same2(got, [][2]int{{1, 1}, {3, 2}}) {
		t.Fatalf("written while quitting: %v", got)
	}

	// Kept across a restart; at most five; a rebuild adds none.
	cfg := a.Config()
	a.Close()
	a, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.StartRebuild()
	wait(t, a)
	check([2]int{1, 1}, [2]int{3, 2})
	for i := range 4 {
		addTo(t, logs, "Cobalt Quill.txt", "[2026/11/23 10:0"+string(rune('0'+i))+"]  Cobalt Quill: more")
		a.StartUpdate(true)
		wait(t, a)
	}
	if got := found(t, a); !same2(got, [][2]int{{1, 1}, {1, 1}, {1, 1}, {1, 1}, {1, 1}}) {
		t.Fatalf("after six: %v", got)
	}
	b, err := os.ReadFile(filepath.Join(cfg.StateDir, newChatsName))
	if err != nil || strings.Contains(string(b), "Cobalt") || strings.Contains(string(b), "wren") {
		t.Errorf("the file holds a name, or is missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cfg.DataDir, newChatsName)); err == nil {
		t.Error("the list is in the archive folder")
	}

	// Reset settings keeps it, Delete everything clears it.
	for _, level := range []string{"settings", "everything"} {
		if err := a.StartReset(level, ConfirmWord); err != nil {
			t.Fatal(err)
		}
		wait(t, a)
		_, err := os.Stat(filepath.Join(cfg.StateDir, newChatsName))
		if kept := level == "settings"; kept != (err == nil) || kept != (len(found(t, a)) == 5) {
			t.Errorf("after %s: %d listed, file: %v", level, len(found(t, a)), err)
		}
	}
}

func when(hour int) time.Time { return time.Date(2026, 11, 22, hour, 0, 0, 0, time.UTC) }

// Lines written but not searchable yet are listed once the index has
// them, once, even after a restart; and a first copy cut short stays a
// first copy at the next start.
func TestNewChatsWaitForTheIndex(t *testing.T) {
	dir := t.TempDir()
	var n newChats
	n.load(dir)
	n.fills()
	n.load(dir)
	n.archived(when(1), 500, 9)
	n.searchable(false)
	n.archived(when(2), 500, 9)
	if len(n.list()) != 0 {
		t.Fatal("a first copy is listed")
	}
	n.searchable(true)
	n.archived(when(3), 7, 2)
	if len(n.list()) != 0 {
		t.Fatal("listed before it can be searched")
	}
	n.load(dir)
	n.archived(when(4), 1, 1)
	n.archived(when(5), 0, 0)
	n.searchable(false)
	n.searchable(true)
	n.load(dir)
	if l := n.list(); len(l) != 2 || l[0].Lines != 1 || l[1].Lines != 7 {
		t.Fatalf("%+v", l)
	}
	os.WriteFile(filepath.Join(dir, newChatsName), []byte("{broken"), 0o600)
	n.load(dir)
	if len(n.list()) != 0 {
		t.Error("a damaged file gave a list")
	}
}
