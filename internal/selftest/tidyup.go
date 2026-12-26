package selftest

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/reset"
	"keepsake/internal/server"
	"keepsake/internal/settings"
	"keepsake/internal/window"
)

// tidyUpSteps checks v0.18.0 ("Tidy up") through the local web server, on
// an archive of its own in a "page" folder: the bell's notices, the
// settings the page keeps (notices seen, filters folded) and Reset
// settings clearing them, the rule for the Export results button, the
// HTML export's looks and the names the Save picker starts with. The
// page's own drawing (the pulse, the panel, a narrow window) is checked by
// eye. Only counts are reported.
func (r *run) tidyUpSteps() bool {
	root := filepath.Join(r.dir, "page")
	logs := filepath.Join(root, "logs")
	p := filepath.Join(logs, "ivo_lark", "Mira Quell.txt")
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte("[2026/05/01 10:00]  Mira Quell: bring the lantern <b>tonight</b>\n[2026/05/01 10:01]  Ivo Lark: the lantern is packed\n"), 0o644); err != nil {
		return r.check("make the page logs", false, "%v", err)
	}
	r.settle(p)
	state := filepath.Join(root, "state")
	a, err := app.Open(app.Config{
		LogRoots: []string{logs}, DataDir: filepath.Join(root, "archive"), StateDir: state,
		DefaultDataDir: filepath.Join(root, "archive"), DefaultLogRoots: []string{logs},
		Settings: settings.Settings{AutoUpdate: "off"},
	})
	if err != nil {
		return r.check("open the page archive", false, "%v", err)
	}
	defer a.Close()
	idle := func() {
		for deadline := time.Now().Add(2 * time.Minute); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if st, err := a.Status(); err == nil && !st.Running {
				return
			}
		}
	}
	a.StartUpdate(true)
	idle()
	srv, err := server.New(a, 0)
	if err != nil {
		return r.check("start the local server", false, "%v", err)
	}
	go srv.Serve()
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Timeout: time.Minute}
	res, err := c.Get(srv.URL())
	if err != nil {
		return r.check("open the page", false, "%v", err)
	}
	indexHTML, _ := io.ReadAll(res.Body)
	res.Body.Close()
	base := strings.SplitN(srv.URL(), "/?", 2)[0]
	get := func(path string) (int, http.Header, string) {
		res, err := c.Get(base + path)
		if err != nil {
			return 0, nil, ""
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, res.Header, string(b)
	}
	type pageState struct {
		FiltersOpen bool     `json:"filtersOpen"`
		NoticesSeen []string `json:"noticesSeen"`
	}
	getPage := func() pageState {
		var ps pageState
		_, _, body := get("/api/page")
		json.Unmarshal([]byte(body), &ps)
		return ps
	}
	post := func(body string) int {
		res, err := c.Post(base+"/api/page", "application/json", bytes.NewReader([]byte(body)))
		if err != nil {
			return 0
		}
		res.Body.Close()
		return res.StatusCode
	}
	settingsText := func() string {
		b, _ := os.ReadFile(filepath.Join(state, settings.FileName))
		return string(b)
	}
	html := string(indexHTML)
	_, _, js := get("/app.js")

	// 1. The bell: every notice that was a banner has its group, the old
	// banners are gone (the rezday banner and "Still building" stay), and
	// the app's status gives the backup notice on a new archive.
	groups := 0
	for _, g := range []string{`setNotice("size"`, `setNotice("nearby"`, `setNotice("backup"`, `setNotice("tidy"`, `setNotice("same"`} {
		if strings.Contains(js, g) {
			groups++
		}
	}
	oldBanners := 0
	for _, id := range []string{`id="sizebanner"`, `id="nearbybanner"`, `id="backupbanner"`, `id="tidybanner"`, `id="same-banner"`} {
		if strings.Contains(html, id) {
			oldBanners++
		}
	}
	st, _ := a.Status()
	r.check("bell notices", groups == 5 && oldBanners == 0 && strings.Contains(html, `id="bell"`) && strings.Contains(html, `id="bell-panel"`) &&
		strings.Contains(html, `>Nothing new.</p>`) && strings.Contains(html, `id="rezbanner"`) && strings.Contains(html, `id="building"`) &&
		strings.Contains(js, `"Notifications, " + fresh + " new"`) && strings.Contains(js, `dot.classList.toggle("warm", list.some((n) => n.warm))`) &&
		st.Backup.Due && st.Backup.Folder == "",
		"%d of 5 notice kinds in the bell, %d old banners left; a new archive gives the backup notice", groups, oldBanners)

	// 2. Notices seen: kept in the settings file as short ids, in order,
	// once each; names, paths and too many are refused.
	okCode := post(`{"noticesSeen":["same-2","backup-none","same-2"]}`)
	seen := getPage().NoticesSeen
	refused := 0
	for _, bad := range []string{`{"noticesSeen":["../x"]}`, `{"noticesSeen":["Mira Quell"]}`, `{"noticesSeen":["a","b","c","d","e","f","g","h","i","j","k","l","m","n","o","p","q","r","s","t","u"]}`} {
		if post(bad) == http.StatusBadRequest {
			refused++
		}
	}
	r.check("notices seen setting", okCode == http.StatusOK && strings.Join(seen, ",") == "backup-none,same-2" &&
		strings.Contains(settingsText(), `"noticesSeen"`) && strings.Join(getPage().NoticesSeen, ",") == "backup-none,same-2" && refused == 3,
		"%s kept; %d of 3 bad lists refused", plural(len(seen), "id"), refused)

	// 3. The search filters (v0.18.1): folded by default, opened and
	// folded again, written to the settings file only while open. The
	// Filters button counts the filters in use.
	wasFolded := !getPage().FiltersOpen && !strings.Contains(settingsText(), "searchFilters")
	post(`{"filtersOpen":true}`)
	opened := getPage().FiltersOpen && strings.Contains(settingsText(), `"searchFiltersOpen": true`)
	post(`{"filtersOpen":false}`)
	folded := !getPage().FiltersOpen && !strings.Contains(settingsText(), "searchFilters")
	post(`{"filtersOpen":true}`)
	r.check("search filters setting", wasFolded && opened && folded && getPage().FiltersOpen &&
		strings.Contains(html, `id="filters-toggle" class="ghost pill small-btn filters-toggle" aria-expanded="false"`) &&
		strings.Contains(html, `<div id="filters" hidden>`) &&
		strings.Contains(js, `"Filters (" + n + ")"`) && strings.Contains(js, "function activeFilters()"),
		"folded by default; opened and folded again; only kept while open")

	// 4. Reset settings clears both, so the filters are folded again and
	// every notice counts as new.
	resetErr := a.StartReset(reset.Settings, app.ConfirmWord)
	idle()
	after := getPage()
	r.check("reset settings clears the page settings", resetErr == nil && !after.FiltersOpen && len(after.NoticesSeen) == 0 &&
		!strings.Contains(settingsText(), "noticesSeen") && !strings.Contains(settingsText(), "searchFilters"),
		"filters folded, no notice seen")

	// 5. Export results is a real button, shown only with results on
	// screen and no search loading; the other text links became buttons.
	links := 0
	for _, id := range []string{"export-line", "openraw", "reveal", "cancel", "hidden-back", "with-aka", "backup-show", "size-reset"} {
		if strings.Contains(html, `id="`+id+`" class="link`) {
			links++
		}
	}
	r.check("export button rule", strings.Contains(js, "if (state.searched && state.query && state.results.length && !state.searchCtl) {") &&
		strings.Contains(js, `class: "ghost accent pill small-btn export-results", id: "export-results"`) &&
		strings.Contains(html, `<a id="saveraw" class="ghost pill small-btn btn-link"`) && links == 0,
		"only with results and nothing loading; %d text links left of 8", links)

	// 6. The HTML export's look: each of the three looks and plain have no
	// script and fetch nothing, the looks colour the screen only, and every
	// one prints dark on white.
	q := url.Values{"scope": {"results"}, "q": {"lantern"}, "format": {"html"}}
	good, looked := 0, 0
	for _, look := range []string{"katara", "plum", "light", "plain"} {
		q.Set("look", look)
		code, _, body := get("/api/export?" + q.Encode())
		low := strings.ToLower(body)
		clean := code == http.StatusOK && strings.Contains(body, "@media print") && strings.Contains(body, "Content-Security-Policy") &&
			strings.Contains(body, "&lt;b&gt;tonight&lt;/b&gt;")
		for _, s := range []string{"<script", "http:", "https:", "href=", "src=", "url(", "@import", "<link"} {
			if strings.Contains(low, s) {
				clean = false
			}
		}
		if clean {
			good++
		}
		if strings.Contains(body, "@media screen") == (look != "plain") {
			looked++
		}
	}
	q.Set("look", "neon")
	badLook, _, _ := get("/api/export?" + q.Encode())
	r.check("export html looks", good == 4 && looked == 4 && badLook == http.StatusBadRequest,
		"%d of 4 pages clean (no script, nothing fetched, escaped, print styles); %d of 4 drawn as chosen; an unknown look refused", good, looked)

	// 7. Save names: the name the picker starts with (from the size line)
	// is the name the file is sent with, for each file type, and the copy
	// of a raw log ends in .txt.
	names := 0
	for _, f := range []string{"md", "csv", "html"} {
		q := url.Values{"scope": {"results"}, "q": {"lantern"}, "format": {f}}
		var sz struct{ File string }
		_, _, body := get("/api/export?" + q.Encode() + "&count=1")
		json.Unmarshal([]byte(body), &sz)
		_, h, _ := get("/api/export?" + q.Encode())
		_, params, _ := mime.ParseMediaType(h.Get("Content-Disposition"))
		if sz.File != "" && sz.File == params["filename"] && strings.HasPrefix(sz.File, "Keepsake export - ") && strings.HasSuffix(sz.File, "."+f) {
			names++
		}
	}
	_, rh, _ := get("/api/raw?" + url.Values{"avatar": {"ivo_lark"}, "file": {"Mira Quell.txt"}, "download": {"1"}}.Encode())
	_, rp, _ := mime.ParseMediaType(rh.Get("Content-Disposition"))
	r.check("save name default", names == 3 && rp["filename"] == "Mira Quell.txt" &&
		strings.Contains(js, `suggestedName: name`) && strings.Contains(js, `id: "keepsake-save", startIn: "documents"`),
		"%d of 3 file types start with the name they are sent with; a raw log copy ends in .txt", names)

	r.tidyUpTwoSteps(html, js, get)
	return true
}

// tidyUpTwoSteps checks v0.18.1 ("Tidy up, round 2") on the same page: the
// accent buttons, windows that keep the wheel to themselves, the raw
// window's Save button, and the first-run window size. How they look is
// checked by eye.
func (r *run) tidyUpTwoSteps(html, js string, get func(string) (int, http.Header, string)) {
	_, _, css := get("/app.css")

	// 8. Accent buttons: drawn in all three looks; used for the buttons
	// that add something or start a task, while Search stays the one solid
	// button and the bell's main action is no longer solid.
	looks := 0
	for _, from := range []string{":root {", `:root[data-look="light"] {`, `:root[data-look="katara"] {`} {
		if i := strings.Index(css, from); i >= 0 {
			block := css[i:]
			block = block[:strings.Index(block, "}")]
			if strings.Contains(block, "--accent-bg:") && strings.Contains(block, "--accent-ink:") && strings.Contains(block, "--accent-ink-hi:") {
				looks++
			}
		}
	}
	accent := 0
	for _, want := range []string{`id="export-line" class="ghost accent pill small-btn"`, `id="conv-export" class="ghost accent pill small-btn"`} {
		if strings.Contains(html, want) {
			accent++
		}
	}
	for _, want := range []string{`class: "ghost accent pill small-btn export-results"`, `(a.primary ? "ghost accent" : "ghost") + " pill small-btn btn-link"`, `(a.primary ? "ghost accent" : "ghost") + " pill small-btn"`} {
		if strings.Contains(js, want) {
			accent++
		}
	}
	r.check("accent buttons", looks == 3 && accent == 5 && strings.Contains(css, ".ghost.accent, a.ghost.accent.btn-link {") &&
		strings.Contains(html, `<button type="submit" class="primary pill" data-tip="Find these words in your chats. Pressing Enter does the same.">Search</button>`) &&
		strings.Contains(html, `<button type="button" id="export-save" class="primary pill small-btn">Save…</button>`),
		"drawn in %d of 3 looks; %d of 5 buttons use it", looks, accent)

	// 9. Windows keep the wheel: the page behind never scrolls while one
	// is open, and the raw log scrolls in its own box, with its marked
	// line placed without scrolling anything else.
	r.check("windows keep the scroll", strings.Contains(css, "html:has(dialog[open]) { overflow: hidden;") &&
		strings.Contains(css, "border-radius: 22px; background: var(--bg2); color: var(--text); overscroll-behavior: contain; }") && // 22px corners since v0.22.0
		strings.Contains(css, "#raw[open] { display: flex; flex-direction: column; overflow: hidden; }") &&
		strings.Contains(css, ".raw-body { position: relative; flex: 1 1 auto; min-height: 0; max-height: calc(100vh - 160px); overflow: auto; overscroll-behavior: contain;") &&
		strings.Contains(js, "body.scrollTop = target ?") && !strings.Contains(js, "if (target) target.scrollIntoView"),
		"page locked while a window is open; the raw log scrolls in its own box")

	// 10. The raw window's Save a copy as .txt is a button that uses the
	// Save picker, and the copy is sent as a .txt.
	_, rh, _ := get("/api/raw?" + url.Values{"avatar": {"ivo_lark"}, "file": {"Mira Quell.txt"}, "download": {"1"}}.Encode())
	_, rp, _ := mime.ParseMediaType(rh.Get("Content-Disposition"))
	r.check("raw window save button", strings.Contains(html, `<button type="button" id="raw-save" class="ghost pill small-btn"`) &&
		!strings.Contains(html, `<a id="raw-save"`) && strings.Contains(html, `id="raw-save-msg"`) &&
		strings.Contains(js, `saveRawCopy(rawShown.url, rawShown.file, $("raw-save-msg"))`) &&
		strings.Contains(js, `const r = await saveAs(url, rawSaveName(file), "txt");`) && rp["filename"] == "Mira Quell.txt",
		"a button with the Save picker; the copy ends in .txt")

	// 11. The first-run window: about 1280 x 860, centred, at most 90
	// percent of the screen, never under 720 x 480; a saved place on a
	// screen that is gone falls back to it.
	screen := window.Bounds{W: 1920, H: 1040}
	big := window.FirstRun(screen, window.FirstRunW, window.FirstRunH, 720, 480)
	small := window.FirstRun(window.Bounds{W: 1366, H: 728}, window.FirstRunW, window.FirstRunH, 720, 480)
	tiny := window.FirstRun(window.Bounds{W: 760, H: 500}, window.FirstRunW, window.FirstRunH, 720, 480)
	gone := window.Fit(&window.Bounds{X: 2400, Y: 200, W: 1200, H: 800}, 720, 480, []window.Bounds{screen})
	r.check("first-run window size", big == window.Bounds{X: 320, Y: 90, W: 1280, H: 860} &&
		small.W <= 1366*9/10 && small.H <= 728*9/10 && small.X > 0 && small.Y > 0 &&
		tiny.W == 720 && tiny.H == 480 && gone == nil,
		"%dx%d on a 1920x1040 screen, %dx%d on 1366x728, %dx%d on 760x500; an unplugged screen's place is dropped",
		big.W, big.H, small.W, small.H, tiny.W, tiny.H)
}
