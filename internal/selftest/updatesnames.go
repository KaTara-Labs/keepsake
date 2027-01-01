package selftest

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/appcheck"
	"keepsake/internal/index"
	"keepsake/internal/settings"
	"keepsake/internal/version"
)

// updateAndNameSteps checks v0.99.9, on made-up files and with a made-up
// GitHub on this computer (nothing here goes online):
//
//   - Check for app update: nothing is asked until the button is pressed
//     or the switch is on, every way it can end has its words, and what is
//     shown and opened is never a link from the reply;
//   - finding a name: every tab counted, by every name a friend has, and
//     never by what was said;
//   - "New chats found": only checks that found something, kept over a
//     restart;
//   - Settings' badge goes to the line it names.
func (r *run) updateAndNameSteps() {
	root := filepath.Join(r.dir, "updates")
	logs := filepath.Join(root, "logs")
	write := func(name, text string) {
		p := filepath.Join(logs, "wren_holloway", name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		old, _ := os.ReadFile(p)
		os.WriteFile(p, append(old, text...), 0o644)
		r.settle(p)
	}
	write("marlow.finch.txt", "[2026/11/01 10:00]  Old Moon (marlow.finch): a teapot\n[2026/11/02 10:00]  Zoë Étoile (marlow.finch): hello\n")
	write("Cobalt Quill.txt", "[2026/11/03 10:00]  Cobalt Quill: hello zoe\n")
	write("Zoo Keepers (group).txt", "[2026/11/04 10:00]  Cobalt Quill: hello all\n")

	var asked atomic.Int32
	var reply atomic.Value // "code body"
	reply.Store("404 ")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		r.check("start a made-up GitHub on this computer", false, "%v", err)
		return
	}
	hub := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		code, body, _ := strings.Cut(reply.Load().(string), " ")
		n := 0
		fmt.Sscan(code, &n)
		w.WriteHeader(n)
		w.Write([]byte(body))
	})}
	go hub.Serve(ln)
	defer hub.Close()
	checker, err := appcheck.ForTest("http://"+ln.Addr().String(), version.Version)
	if err != nil {
		r.check("start a made-up GitHub on this computer", false, "%v", err)
		return
	}
	data, state := filepath.Join(root, "archive"), filepath.Join(root, "state")
	cfg := app.Config{LogRoots: []string{logs}, DataDir: data, DefaultDataDir: data, StateDir: state, Locked: map[string]string{},
		ViewerBases: []string{filepath.Join(root, "no viewers")}, AppChecker: checker,
		Settings: settings.Settings{AutoUpdate: "off", LogRoots: []string{logs}, LogRootsChosen: true}}
	w, err := serve(cfg)
	if err != nil {
		r.check("open an install for the v0.99.9 steps", false, "%v", err)
		return
	}
	defer func() { w.close() }()
	opened := ""
	w.srv.OnOpenPage = func(u string) error { opened = u; return nil }
	w.post("/api/update", map[string]any{}, nil)
	w.idle()

	// The update check.
	w.a.AutoAppCheck(context.Background())
	var v app.AppCheckView
	w.get("/api/appcheck", &v)
	r.check("nothing is asked online until the user says so", asked.Load() == 0 && !v.Auto && v.Result == nil, "asked %d times, auto %v", asked.Load(), v.Auto)
	ends := ""
	for _, c := range []struct{ reply, kind string }{
		{"404 ", "norelease"}, {"403 ", "badreply"}, {"429 ", "toomany"}, {"200 <html>", "badreply"},
		{`200 {"tag_name":"v` + version.Version + `"}`, "uptodate"},
		{`200 {"tag_name":"v99.0.0","html_url":"https://example.com/elsewhere","body":"- <b>new</b>"}`, "newer"},
	} {
		reply.Store(c.reply)
		v = app.AppCheckView{}
		w.post("/api/appcheck", map[string]any{"action": "check"}, &v)
		if v.Result == nil || string(v.Result.Kind) != c.kind || v.Result.Words == "" {
			ends += " " + c.kind
		}
	}
	r.check("Check for app update has words for every way it ends", ends == "" && asked.Load() == 6, "asked %d times, wrong:%s", asked.Load(), orNone(ends))
	code := w.post("/api/appcheck", map[string]any{"action": "open"}, nil)
	files := lookFiles()
	r.check("the release page is the fixed one, and the notes are only text",
		code == 200 && opened == appcheck.Page() && strings.HasPrefix(opened, "https://github.com/KaTara-Labs/") && v.Result != nil && strings.Contains(v.Result.Notes, "<b>new</b>") &&
			strings.Contains(files.sjs, `$("app-notes").textContent`), "status %d", code)

	// Finding a name.
	type list struct {
		People []struct {
			index.Person
			FoundBy string `json:"foundBy"`
		} `json:"people"`
		Found map[string]int `json:"found"`
	}
	wrong := ""
	for _, c := range []struct{ typed, want string }{
		{"zo", "marlow.finch 1 1"}, {"ZOE", "marlow.finch 1 0"}, {"old%20moon", "marlow.finch 1 0"}, {"marlow%20fi", "marlow.finch 1 0"},
		{"teapot", " 0 0"}, {"hello", " 0 0"}, {"quill", "Cobalt Quill 1 0"},
	} {
		var l list
		w.get("/api/people?list=friends&find="+c.typed, &l)
		var names []string
		for _, p := range l.People {
			names = append(names, p.Name)
		}
		if got := fmt.Sprintf("%s %d %d", strings.Join(names, ","), l.Found["friends"], l.Found["groups"]); got != c.want {
			wrong += " " + c.typed
		}
	}
	r.check("a name is found by every name it has, never by what was said", wrong == "", "wrong:%s", orNone(wrong))
	typed := body(files.ajs, "function quickTyped() {")
	r.check("the pills and the name box are on the page, and a letter typed looks nothing up by itself",
		strings.Contains(files.page, `id="quick" class="quick"`) && strings.Contains(files.page, `placeholder="Find in Friends…"`) && strings.Contains(files.page, `<span class="quick-words">Search lines</span>`) &&
			strings.Contains(files.ajs, `$("q").addEventListener("input", quickTyped);`) && !strings.Contains(typed, "runSearch") && !strings.Contains(typed, "loadPeople") &&
			strings.Contains(typed, "if (!asYouType()) return;") && strings.Contains(typed, "setTimeout(typedNow, TYPE_WAIT);"), "pills, name box and their code")

	// New chats found.
	var st app.Status
	w.get("/api/status", &st)
	first := len(st.NewChats)
	write("Cobalt Quill.txt", "[2026/11/05 10:00]  Cobalt Quill: one\n[2026/11/05 10:01]  Cobalt Quill: two\n")
	write("marlow.finch.txt", "[2026/11/05 10:02]  Zoë Étoile (marlow.finch): three\n")
	for range 2 { // the second check finds nothing, and adds nothing
		w.post("/api/update", map[string]any{}, nil)
		w.idle()
	}
	st = app.Status{}
	w.get("/api/status", &st)
	ok := first == 0 && len(st.NewChats) == 1 && st.NewChats[0].Lines == 3 && st.NewChats[0].Chats == 2
	w.close()
	if w, err = serve(cfg); err != nil {
		r.check("open the install again", false, "%v", err)
		return
	}
	st = app.Status{}
	w.get("/api/status", &st)
	r.check("New chats found lists only checks that found some, and is kept", ok && len(st.NewChats) == 1 && time.Since(st.NewChats[0].At) < time.Hour,
		"%d before, %d after a restart", first, len(st.NewChats))

	r.check("a section's badge goes to the line it names",
		strings.Contains(files.sjs, `badge.dataset.at = !now.length ? "" : now[0].at || "warn-" + k;`) && strings.Contains(body(files.sjs, "function openBadge(k)"), `.dataset.at`),
		"openBadge follows the badge")
}

func orNone(s string) string {
	if s == "" {
		return " none"
	}
	return s
}
