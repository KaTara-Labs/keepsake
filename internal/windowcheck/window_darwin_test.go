//go:build darwin && cgo

package windowcheck

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"keepsake/internal/window"
)

// A Mac's windows only work on the main thread, so the tests run beside it
// and hand it their windows.
var onMain = make(chan func())

func init() { runtime.LockOSThread() }

func TestMain(m *testing.M) {
	code := make(chan int, 1)
	go func() { code <- m.Run() }()
	for {
		select {
		case f := <-onMain:
			f()
		case c := <-code:
			os.Exit(c)
		}
	}
}

const page = `<!doctype html><title>made up</title><body><a id="save" href="/file" download>Save</a>
<a id="out" href="https://example.com/help">out</a><a id="new" target="_blank" href="https://example.com/new">new</a>
<a id="bad" href="file:///etc/hosts">bad</a><input id="box" value="one two"></body>`

type opened struct {
	t       *testing.T
	done    chan struct{}
	bounds  window.Bounds
	err     error
	mu      sync.Mutex
	outside []string
}

func open(t *testing.T, o window.Options) *opened {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			// As Keepsake does: a key in the address becomes a cookie.
			if r.URL.Query().Get("t") != "" {
				http.SetCookie(w, &http.Cookie{Name: "k", Value: "1", Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
				http.Redirect(w, r, "/", http.StatusSeeOther)
				return
			}
			if _, err := r.Cookie("k"); err != nil {
				http.Error(w, "no cookie", http.StatusForbidden)
				return
			}
			fmt.Fprint(w, page)
		case "/file":
			w.Header().Set("Content-Disposition", `attachment; filename="chat.txt"`)
			fmt.Fprint(w, "made up")
		default:
			http.Error(w, "no", http.StatusNotFound)
		}
	}))
	w := &opened{t: t, done: make(chan struct{})}
	o.Title, o.MinW, o.MinH, o.Offscreen = "Made-up title", 720, 480, true
	if o.URL == "" {
		o.URL = srv.URL + "/?t=x"
	}
	o.OpenExternal = func(u string) { w.mu.Lock(); w.outside = append(w.outside, u); w.mu.Unlock() }
	onMain <- func() {
		w.bounds, w.err = window.Run(o)
		close(w.done)
	}
	t.Cleanup(func() { window.Close(); w.wait(); srv.Close() })
	return w
}

func (w *opened) wait() {
	w.t.Helper()
	select {
	case <-w.done:
	case <-time.After(10 * time.Second):
		w.t.Fatal("the window did not close")
	}
}

// until asks the page until it answers want.
func until(t *testing.T, script, want string) {
	t.Helper()
	var got string
	for range 100 {
		if got = Ask(script); got == want {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%s: %q, want %q", script, got, want)
}

const loaded = `return document.title`

func TestWindow(t *testing.T) {
	w := open(t, window.Options{Theme: "katara"})
	until(t, loaded, "made up")

	about := About()
	for _, want := range []string{"visible=0", "hidden=0", "buttons=1", "look=NSAppearanceNameDarkAqua", "colour=080D1B", "min=720x480", "title=Made-up title", "stored=0",
		"Settings…=,", "Hide Keepsake=h", "Quit Keepsake=q", "Edit[Undo=z|Redo=Z|Cut=x|Copy=c|Paste=v|Delete|Select All=a", "Window[Close=w|", "|Minimize=m|Zoom", "Enter Full Screen", "Help[Keepsake Help=?"} {
		if !strings.Contains(about, want) {
			t.Errorf("%q is not in %s", want, about)
		}
	}
	if strings.Contains(about, "Writing Tools") {
		t.Error("macOS's AI writing help is on")
	}
	if ua := Ask(`return navigator.userAgent`); !strings.HasSuffix(ua, " KeepsakeWindow") {
		t.Errorf("the page can't tell its window: %s", ua)
	}
	if a := Ask(`return String(!!(window.webkit && window.webkit.messageHandlers && window.webkit.messageHandlers.keepsake))`); a != "false" {
		t.Error("the page can talk to the program")
	}

	// The looks.
	for theme, want := range map[string]string{"light": "look=NSAppearanceNameAqua colour=FBF4F1", "plum": "look=NSAppearanceNameDarkAqua colour=170C1C", "system": "look=system"} {
		window.SetTheme(theme)
		if a := About(); !strings.Contains(a, want) {
			t.Errorf("%s: want %q in %s", theme, want, a)
		}
	}

	// The menus reach the page's own places.
	Press("Keepsake", "Settings…")
	until(t, `return location.hash`, "#settings")
	Press("Help", "Keepsake Help")
	until(t, `return location.hash`, "#settings/about")

	// Links: out to the browser, or nowhere; the page stays.
	for _, id := range []string{"out", "new", "bad"} {
		Ask(`document.getElementById("` + id + `").click(); return ""`)
	}
	Ask(`window.open("https://example.com/script"); return ""`)
	time.Sleep(300 * time.Millisecond)
	until(t, loaded, "made up")
	w.mu.Lock()
	got := strings.Join(w.outside, " ")
	w.mu.Unlock()
	if !strings.Contains(got, "https://example.com/help") || !strings.Contains(got, "https://example.com/new") || strings.Contains(got, "file:") {
		t.Errorf("opened outside: %s", got)
	}

	// A save reaches the window, which answers the page (offscreen it is
	// always Cancel: no Save panel is shown).
	Ask(`window.keepsakeSaved = (r) => { window.said = JSON.stringify(r); }; document.getElementById("save").click(); return ""`)
	until(t, `return window.said || ""`, `{"cancelled":true}`)

	// Closing gives the window's place, counted from the top.
	MoveTo(140, 90, 1000, 700)
	window.Close()
	w.wait()
	if w.err != nil || w.bounds != (window.Bounds{X: 140, Y: 90, W: 1000, H: 700}) {
		t.Errorf("closed with %+v, %v", w.bounds, w.err)
	}
}

// A saved file arrives whole under its own name, replaces an older one only
// then, and leaves no part-files; one that can't be written leaves
// everything as it was, and the page is told.
func TestSaving(t *testing.T) {
	folder := t.TempDir()
	open(t, window.Options{OffscreenSaves: folder})
	until(t, loaded, "made up")
	file := filepath.Join(folder, "chat.txt")
	save := func(want string) {
		t.Helper()
		Ask(`window.said = ""; window.keepsakeSaved = (r) => { window.said = r.error ? "error" : JSON.stringify(r); }; document.getElementById("save").click(); return ""`)
		until(t, `return window.said`, want)
	}
	only := func(want string) {
		t.Helper()
		b, err := os.ReadFile(file)
		entries, _ := os.ReadDir(folder)
		if err != nil || string(b) != want || len(entries) != 1 {
			t.Errorf("the file holds %q (%v), want %q; %d files in the folder", b, err, want, len(entries))
		}
	}
	save(`{"saved":"chat.txt"}`)
	only("made up")
	if err := os.WriteFile(file, []byte("an older one, longer than the new"), 0o644); err != nil {
		t.Fatal(err)
	}
	save(`{"saved":"chat.txt"}`)
	only("made up")
	if os.Geteuid() == 0 {
		return
	}
	os.WriteFile(file, []byte("kept"), 0o644)
	os.Chmod(folder, 0o500)
	defer os.Chmod(folder, 0o700)
	save("error")
	only("kept")
}

// Every way to quit ends Run, and Finish keeps answering the Mac while the
// last work is done.
func TestWaysToQuit(t *testing.T) {
	for name, quit := range map[string]func() string{
		"Quit in the menu":       func() string { return Press("Keepsake", "Quit Keepsake") },
		"the Dock or a shutdown": QuitEvent,
	} {
		w := open(t, window.Options{Theme: "system", Bounds: &window.Bounds{X: 60, Y: 60, W: 900, H: 600}})
		until(t, loaded, "made up")
		quit()
		w.wait()
		if w.err != nil || w.bounds.W != 900 || w.bounds.H != 600 {
			t.Errorf("%s: %+v, %v", name, w.bounds, w.err)
		}
	}
	finished := make(chan bool)
	onMain <- func() {
		ok := false
		window.Finish(func() { ok = About() != ""; time.Sleep(50 * time.Millisecond) })
		finished <- ok
	}
	select {
	case ok := <-finished:
		if !ok {
			t.Error("Finish came back before its work was done")
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Finish did not come back")
	}
}

// A page that can't be reached ends Run with an error, so Keepsake can go
// on in the browser.
func TestPageNotThere(t *testing.T) {
	w := open(t, window.Options{URL: "http://127.0.0.1:1/"})
	w.wait()
	if w.err == nil {
		t.Error("no error")
	}
}

func TestPickFolderNeedsAWindow(t *testing.T) {
	if _, err := window.PickFolder("made up", ""); err == nil {
		t.Error("a folder window without Keepsake's")
	}
}
