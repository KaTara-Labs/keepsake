package selftest

import (
	"bytes"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"keepsake/internal/app"
	"keepsake/internal/index"
	"keepsake/internal/server"
	"keepsake/internal/settings"
)

// reindexSteps checks what happens when the search index was made by
// another version (v1.2.10), through the local web server: an older one is
// asked about before anything else, keeps working after Not now, and is
// built again once, beside the old one; a newer one is left alone. A person
// with a long name in fancy letters is found afterwards, and the archive is
// only read. It uses an archive of its own, in a "reindex" folder, and
// reports only counts.
func (r *run) reindexSteps() bool {
	const about = "a search index from another version"
	root := filepath.Join(r.dir, "reindex")
	logs, data, stateDir := filepath.Join(root, "logs"), filepath.Join(root, "archive"), filepath.Join(root, "state")
	log := filepath.Join(logs, "wren_holloway", "chat.txt")
	// 24 letters, and 91 bytes with the account.
	long := "𝓜𝓪𝓻𝓲𝓰𝓸𝓵𝓭 𝓡𝓪𝓿𝓮𝓷𝓼𝓬𝓻𝓸𝓯𝓽 (marigold.ravenscroft)"
	text := "[2026/03/01 10:00]  " + long + ": good evening\r\n[2026/03/01 10:01]  [Cleo] Marsh (cleo.marsh): hello\r\n[2026/03/01 10:02]  dov.ashby: hi both\r\n"
	if err := os.MkdirAll(filepath.Dir(log), 0o755); err != nil {
		return r.check(about, false, "%v", err)
	}
	if err := os.WriteFile(log, []byte(text), 0o644); err != nil {
		return r.check(about, false, "%v", err)
	}
	r.settle(log)
	cfg := app.Config{LogRoots: []string{logs}, DataDir: data, StateDir: stateDir, DefaultDataDir: data,
		Settings: settings.Settings{AutoUpdate: "off", LogRootsChosen: true, DeepLogRoots: []string{logs}}}
	file := filepath.Join(stateDir, index.FileName)

	// with opens Keepsake, does something and closes it again.
	with := func(do func(w *web)) error {
		w, err := serve(cfg)
		if err != nil {
			return err
		}
		defer w.close()
		do(w)
		return nil
	}
	// made makes the finished index look like another version's.
	made := func(sqls string) error {
		db, err := sql.Open("sqlite", file)
		if err != nil {
			return err
		}
		defer db.Close()
		_, err = db.Exec(sqls)
		return err
	}
	type answer struct{ Index *app.IndexAsk }
	asked := func(w *web) *app.IndexAsk {
		var out answer
		w.get("/api/index", &out)
		return out.Index
	}
	from := func(w *web, who string) int {
		var out struct{ Lines []struct{ ID int } }
		w.get("/api/search?limit=50&q="+url.QueryEscape(`from:"`+who+`"`), &out)
		return len(out.Lines)
	}
	lines := func(w *web) int {
		st, _ := w.a.Status()
		return int(st.Stats.Lines)
	}

	var fresh bool
	err := with(func(w *web) {
		fresh = asked(w) == nil
		w.a.StartUpdate(true)
		w.idle()
	})
	// As v1.2.9 left it: no reader's number, and these two lines nobody's.
	if err == nil {
		err = made(`DELETE FROM meta WHERE key='reader'; UPDATE meta SET value='7' WHERE key='schema'`)
	}
	if err != nil {
		return r.check(about, false, "%v", err)
	}
	before := tree(data)

	var first, waited, again bool
	var kept int
	err = with(func(w *web) {
		q := asked(w)
		first = q != nil && q.State == "ask" && q.Why == app.AskOlder && q.CanWait
		kept = from(w, "dov.ashby")
		var out answer
		code := w.post("/api/index", map[string]string{"do": "later"}, &out)
		waited = code == 200 && out.Index == nil && from(w, "dov.ashby") == 1
	})
	if err == nil {
		err = with(func(w *web) { again = asked(w) != nil })
	}
	r.check("an older search index is asked about first, and Not now keeps it", err == nil && fresh && first && waited && again && kept == 1,
		"a new user is not asked: %v; asked before anything else: %v; after Not now it works as before: %v; asked again the next time: %v", fresh, first, waited, again)

	var once bool
	var long1, bracket, all int
	err = with(func(w *web) {
		code := w.post("/api/index", map[string]string{"do": "rebuild"}, nil)
		w.idle()
		once = code == 200 && asked(w) == nil
		long1, bracket, all = from(w, "marigold.ravenscroft"), from(w, "cleo.marsh"), lines(w)
	})
	if err == nil {
		err = with(func(w *web) { once = once && asked(w) == nil })
	}
	left := 0
	for _, p := range index.SideFiles(file) {
		if _, err := os.Stat(p); err == nil {
			left++
		}
	}
	untouched := same(before, tree(data))
	r.check("the search index is built again once, beside the old one", err == nil && once && all == 3 && left == 0 && untouched,
		"%s in the new one; not asked again: %v; files left over: %d; the archive is as it was: %v", plural(all, "line"), once, left, untouched)
	r.check("long names in fancy letters and names in square brackets are people", long1 == 1 && bracket == 1,
		"from: finds %s and %s", plural(long1, "line"), plural(bracket, "line"))

	err = made(`UPDATE meta SET value='99' WHERE key='reader'`)
	was, _ := os.ReadFile(file)
	var newer bool
	if err == nil {
		err = with(func(w *web) {
			q := asked(w)
			newer = q != nil && q.Why == app.AskNewer && !q.CanWait
		})
	}
	now, _ := os.ReadFile(file)
	r.check("a newer version's search index is left alone", err == nil && newer && len(was) > 0 && bytes.Equal(was, now),
		"Keepsake says so: %v; not a byte changed: %v", newer, bytes.Equal(was, now))

	page, err1 := server.WebFile("index.html")
	js, err2 := server.WebFile("reindex.js")
	dialog := strings.Contains(page, `<dialog id="reindex" aria-labelledby="reindex-title">`) && strings.Contains(page, `<script src="/reindex.js" defer></script>`)
	words := true
	for _, want := range []string{"Your chat logs and your archive are not touched.", "Keep the computer plugged in and awake", "A backup first is a good idea",
		`rebuild: "Rebuild now"`, `not: "Not now"`, `cancel: "Cancel"`, `quit: "Quit Keepsake"`} {
		words = words && strings.Contains(js, want)
	}
	return r.check("the window about it says what matters", err1 == nil && err2 == nil && dialog && words,
		"the window is in the page: %v; what is not touched, power, a backup, and the buttons: %v", dialog, words)
}
