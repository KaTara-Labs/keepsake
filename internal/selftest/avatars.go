package selftest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/index"
	"keepsake/internal/server"
	"keepsake/internal/settings"
	"keepsake/internal/travel"
)

// avatarSteps checks Settings, Avatars (v0.21.0) through the local web
// server, the way the page asks, on an archive of its own ("avatars"):
// two made-up avatars with chats and teleport lists. Turning one off stops
// the scanner and Travel and hides it from search, the Avatar row and the
// Friends list; the last one on can't be turned off; on again reads it in
// with no doubles; Change History undoes and redoes; the originals are
// never touched; a new avatar folder waits for the bell; an import of an
// avatar turned off is copied and stays hidden; a locked -logs folder
// keeps the list; the log has counts only; and the page has its parts.
func (r *run) avatarSteps() bool {
	root := filepath.Join(r.dir, "avatars")
	logs := filepath.Join(root, "logs")
	data := filepath.Join(root, "archive")
	state := filepath.Join(root, "state")
	put := func(dir, rel, text string) error {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			return err
		}
		return r.settle(p)
	}
	tp := func(title string) string {
		return fmt.Sprintf("{'date':d\"2026-11-10T20:00:00Z\",'global_pos':[r256128,r512064,r22.5],'slurl':'','title':'%s'}\n", title)
	}
	for _, f := range []struct{ rel, text string }{
		{"wren_holloway/Cobalt Quill.txt", "[2026/11/10 20:00]  Cobalt Quill: a lantern by the quay\n"},
		{"wren_holloway/" + travel.FileName, tp("Quay, Lantern Isle")},
		{"orla_penhallow/Rowan Ellery.txt", "[2026/11/10 21:00]  Rowan Ellery: a teapot for two\n"},
		{"orla_penhallow/" + travel.FileName, tp("Moss Garden, Brindle Cove")},
	} {
		if err := put(logs, f.rel, f.text); err != nil {
			return r.check("make the avatar logs", false, "%v", err)
		}
	}
	// Every file's bytes and time, to show the originals are never touched.
	stat := func(dir string) map[string]string {
		out := tree(dir)
		for rel := range out {
			if fi, err := os.Stat(filepath.Join(dir, rel)); err == nil {
				out[rel] += "|" + fi.ModTime().UTC().Format(time.RFC3339Nano)
			}
		}
		return out
	}

	var logMu sync.Mutex
	var logBuf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(io.MultiWriter(prev, lockedWriter{&logMu, &logBuf}))
	defer log.SetOutput(prev)

	a, err := app.Open(app.Config{
		LogRoots: []string{logs}, DataDir: data, StateDir: state,
		DefaultDataDir: data, DefaultLogRoots: []string{logs},
		Settings: settings.Settings{AutoUpdate: "off"},
	})
	if err != nil {
		return r.check("open the avatars archive", false, "%v", err)
	}
	idle := func(a *app.App) {
		for deadline := time.Now().Add(2 * time.Minute); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if st, err := a.Status(); err == nil && !st.Running {
				return
			}
		}
	}
	srv, err := server.New(a, 0)
	if err != nil {
		a.Close()
		return r.check("start the local server", false, "%v", err)
	}
	go srv.Serve()
	closeA := sync.OnceFunc(func() { srv.Close(); a.Close() })
	defer closeA()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Timeout: time.Minute}
	if res, err := c.Get(srv.URL()); err != nil || res.StatusCode != http.StatusOK {
		return r.check("open the page", false, "%v", err)
	} else {
		res.Body.Close()
	}
	base := strings.SplitN(srv.URL(), "/?", 2)[0]
	get := func(path string, v any) int {
		res, err := c.Get(base + path)
		if err != nil {
			return 0
		}
		defer res.Body.Close()
		if s, ok := v.(*string); ok {
			b, _ := io.ReadAll(res.Body)
			*s = string(b)
		} else if v != nil {
			json.NewDecoder(res.Body).Decode(v)
		}
		return res.StatusCode
	}
	post := func(path string, body, v any) int {
		b, _ := json.Marshal(body)
		res, err := c.Post(base+path, "application/json", bytes.NewReader(b))
		if err != nil {
			return 0
		}
		defer res.Body.Close()
		if v != nil {
			json.NewDecoder(res.Body).Decode(v)
		}
		return res.StatusCode
	}
	check := func() {
		post("/api/update", map[string]any{}, nil)
		time.Sleep(20 * time.Millisecond)
		idle(a)
	}
	count := func(q string) int {
		var n struct{ Total int }
		get("/api/count?"+url.Values{"q": {q}}.Encode(), &n)
		return n.Total
	}
	type row struct {
		Name                  string
		Files, Lines          int
		On, New, Here, Locked bool
		Newest                *time.Time
	}
	type avatars struct {
		Avatars []row
		On, Off int
	}
	list := func() avatars {
		var v avatars
		get("/api/avatars", &v)
		return v
	}
	find := func(v avatars, name string) row {
		for _, r := range v.Avatars {
			if r.Name == name {
				return r
			}
		}
		return row{}
	}
	type status struct {
		Stats struct {
			Lines   int
			Avatars []struct{ Name string }
		}
		HiddenAvatars []string
		NewAvatars    []struct{ Name, ID string }
		Last          *struct{ LinesAdded int }
	}
	status1 := func() status {
		var st status
		get("/api/status", &st)
		return st
	}
	use := func(name string, on bool, via string) (int, map[string]any) {
		var out map[string]any
		code := post("/api/avatars/use", map[string]any{"name": name, "on": on, "via": via}, &out)
		return code, out
	}
	inRow := func(st status, name string) bool {
		for _, av := range st.Stats.Avatars {
			if av.Name == name {
				return true
			}
		}
		return false
	}

	// 1. The first check makes the list: every avatar on, nothing asked.
	check()
	v := list()
	_, listErr := os.Stat(filepath.Join(state, "avatars.json"))
	o := find(v, "orla_penhallow")
	if !r.check("avatars: the first run turns every avatar on", listErr == nil && v.On == 2 && v.Off == 0 && o.Files == 1 && o.Newest != nil && o.Here &&
		count("teapot") == 1 && count("lantern") == 1 && len(status1().NewAvatars) == 0,
		"%d on, %d off; each row with its chat files and newest chat; no bell", v.On, v.Off) {
		return false
	}
	logsBefore := stat(logs)

	// 2. Off: not read, gone from search, the Avatar row, All avatars, the
	// Friends list and Travel; the archive keeps every line.
	code, _ := use("orla_penhallow", false, "")
	if err := os.WriteFile(filepath.Join(logs, "orla_penhallow", "Rowan Ellery.txt"),
		[]byte("[2026/11/10 21:00]  Rowan Ellery: a teapot for two\n[2026/11/11 21:00]  Rowan Ellery: a kettle on the quay\n"), 0o644); err == nil {
		r.settle(filepath.Join(logs, "orla_penhallow", "Rowan Ellery.txt"))
	}
	logsBefore = stat(logs)
	check()
	st := status1()
	var people struct{ People []struct{ Name string } }
	get("/api/people?list=friends", &people)
	rowan := 0
	for _, p := range people.People {
		if p.Name == "Rowan Ellery" {
			rowan++
		}
	}
	var trav struct {
		Travel struct {
			Avatars []struct{ Name string }
			All     int
		}
	}
	get("/api/travel", &trav)
	if !r.check("avatar off: not read, hidden everywhere the picker reaches", code == http.StatusOK && count("teapot") == 0 && count("kettle") == 0 &&
		!inRow(st, "orla_penhallow") && inRow(st, "wren_holloway") && len(st.HiddenAvatars) == 1 && st.Stats.Lines == 2 && rowan == 0 &&
		len(trav.Travel.Avatars) == 1 && trav.Travel.All == 1,
		"search 0 hits, Avatar row %d avatar, Friends list without its friend, Travel reads %d teleport list; the archive still holds %d lines", len(st.Stats.Avatars), len(trav.Travel.Avatars), st.Stats.Lines) {
		return false
	}

	// 3. The last avatar on can't be turned off.
	var refused struct{ Error string }
	code = post("/api/avatars/use", map[string]any{"name": "wren_holloway", "on": false}, &refused)
	r.check("turning off every avatar is refused", code == http.StatusBadRequest && strings.Contains(refused.Error, "at least one avatar") && find(list(), "wren_holloway").Locked && count("lantern") == 1,
		"a plain sentence; the switch is locked")

	// 4. On again: read in at once (the progress panel's job), no doubles.
	code, out := use("orla_penhallow", true, "")
	idle(a)
	r.check("avatar on again reads it in, no doubles", code == http.StatusOK && out["reading"] == true && count("teapot") == 1 && count("kettle") == 1 && status1().Stats.Lines == 3,
		"an update started at once; %d lines in the archive, each once", status1().Stats.Lines)

	// 5. Change History: each switch is one entry, with Undo and Redo.
	type hist struct {
		Entries []struct {
			ID      int
			Kind    string
			Store   string
			To      string
			Name    string
			Undone  bool
			Current bool
		}
	}
	var h hist
	get("/api/sorting", &h)
	var ids []int
	for _, e := range h.Entries {
		if e.Store == "avatars" && e.Kind == "avatar" && e.Name == "orla_penhallow" {
			ids = append(ids, e.ID)
		}
	}
	undo := len(ids) == 2 && post("/api/avatars/undo", map[string]any{"id": ids[0]}, nil) == http.StatusOK
	off := len(status1().HiddenAvatars) == 1
	twice := len(ids) == 2 && post("/api/avatars/undo", map[string]any{"id": ids[0]}, nil) == http.StatusBadRequest
	redo := len(ids) == 2 && post("/api/avatars/undo", map[string]any{"id": ids[0], "redo": true}, nil) == http.StatusOK
	idle(a)
	r.check("avatar switches in Change History with Undo and Redo", undo && off && twice && redo && len(status1().HiddenAvatars) == 0 && count("teapot") == 1,
		"%d entries; Undo turned it off again, Redo on again; undoing twice is refused", len(ids))

	// 6. Nothing deleted: the originals byte for byte with their times.
	r.check("avatar switches never touch the chat logs", same(logsBefore, stat(logs)),
		"%s compared byte for byte with their times", plural(len(logsBefore), "file"))

	// 7. A new avatar folder waits for the bell: Not now keeps it off and
	// lists it in Settings; Use it reads it in.
	put(logs, "nell_quarry/Juno Brightwell.txt", "[2026/11/12 10:00]  Juno Brightwell: marmalade on the quay\n")
	check()
	st = status1()
	asked := len(st.NewAvatars) == 1 && st.NewAvatars[0].Name == "nell_quarry" && st.NewAvatars[0].ID == "avatar-nell_quarry"
	notRead := count("marmalade") == 0
	notNow, _ := use("nell_quarry", false, "notnow")
	check()
	n := find(list(), "nell_quarry")
	kept := notNow == http.StatusOK && len(status1().NewAvatars) == 0 && !n.On && !n.New && count("marmalade") == 0
	useIt, _ := use("nell_quarry", true, "bell")
	idle(a)
	r.check("a new avatar folder waits for the bell", asked && notRead && kept && useIt == http.StatusOK && count("marmalade") == 1,
		"not read until asked; Not now keeps it off and lists it in Settings; Use it reads it in")

	// 8. Import: an avatar turned off is still copied, and stays hidden;
	// the preview says so.
	use("orla_penhallow", false, "")
	other := filepath.Join(root, "other computer")
	put(other, "orla_penhallow/Rowan Ellery.txt", "[2026/10/01 09:00]  Rowan Ellery: a lighthouse at dawn\n")
	var pv struct {
		New     int
		Avatars []struct {
			Name string
			Off  bool
		}
	}
	post("/api/import/preview", map[string]string{"path": other}, &pv)
	var js string
	get("/settings.js", &js)
	post("/api/import/run", map[string]string{"path": other}, nil)
	time.Sleep(20 * time.Millisecond)
	idle(a)
	// The archive holds it: the index counts it with no avatar left out.
	ix, _ := a.Index().Count(context.Background(), "lighthouse", index.Filters{})
	r.check("import with an avatar turned off", pv.New == 1 && len(pv.Avatars) == 1 && pv.Avatars[0].Off && strings.Contains(js, "hidden: you turned this avatar off") &&
		ix.Total == 1 && count("lighthouse") == 0,
		"the preview says it stays hidden; copied into the archive (%d line) and not found by search", ix.Total)

	// 9. -logs: a locked folder reads what it is told, and the list still
	// applies to the avatars in it.
	locked := filepath.Join(root, "locked")
	put(locked, "orla_penhallow/Rowan Ellery.txt", "[2026/11/20 09:00]  Rowan Ellery: a seashell for orla\n")
	put(locked, "wren_holloway/Cobalt Quill.txt", "[2026/11/20 09:00]  Cobalt Quill: a seashell for wren\n")
	closeA()
	b, err := app.Open(app.Config{LogRoots: []string{locked}, DataDir: data, StateDir: state, Locked: map[string]string{"logs": "-logs"},
		Settings: settings.Settings{AutoUpdate: "off"}})
	if err != nil {
		return r.check("-logs keeps the avatar list", false, "%v", err)
	}
	b.StartUpdate(true)
	idle(b)
	bc, _ := b.Index().Count(context.Background(), "seashell", index.Filters{})
	r.check("-logs keeps the avatar list", bc.Total == 1 && len(b.HiddenAvatars()) == 1,
		"the locked folder was read for the avatar turned on only (%d of 2 lines)", bc.Total)
	b.Close()

	// 10. Counts only in the log; the page's parts, with nothing parsed as
	// HTML; the honest words where an avatar is turned off.
	logMu.Lock()
	logged := logBuf.String()
	logMu.Unlock()
	leaks := 0
	for _, s := range []string{"wren_holloway", "orla_penhallow", "nell_quarry", "Rowan", "Cobalt", "teapot", "marmalade", root} {
		if strings.Contains(logged, s) {
			leaks++
		}
	}
	page, _ := server.WebFile("index.html")
	ajs, _ := server.WebFile("app.js")
	sjs, _ := server.WebFile("settings.js")
	honest := "Chats Keepsake has already saved stay in your archive. Turning an avatar off stops new lines and hides it from search, but its saved lines can't be separated out. Delete everything is the only way to remove them."
	parts := 0
	for _, ok := range []bool{
		strings.Contains(string(page), `id="h-avatars"`), strings.Contains(string(page), `id="avatars-list"`),
		strings.Contains(string(page), honest), strings.Contains(string(sjs), honest), strings.Contains(string(page), `id="avatars-help"`),
		strings.Contains(string(page), `<option value="avatars" data-words="filter">`), strings.Contains(string(sjs), `"/api/avatars/use"`),
		strings.Contains(string(sjs), "Use this avatar"), strings.Contains(string(ajs), `"Found chats from another avatar of yours: "`),
		strings.Contains(string(ajs), `"/api/avatars/undo"`), strings.Contains(string(ajs), `" to who was with you on"`),
		!strings.Contains(string(sjs), "innerHTML") && !strings.Contains(string(ajs), "innerHTML"),
	} {
		if ok {
			parts++
		}
	}
	ok := r.check("avatars log counts only and page parts", leaks == 0 && strings.Contains(logged, "avatars: ") && parts == 12,
		"%d names, words and paths checked, %d in the log; %d of 12 page parts found: Avatars with Use this avatar, the honest words, Help, the bell, Change History, the trip wording, no HTML parsed", 8, leaks, parts)

	// 148. Turning an avatar on shows the warning that it can't be undone
	// (v0.21.0 amendments): Settings asks first, the bell shows it before
	// Use it, Undo of "Turned off" asks too, Import chats says it, the
	// words live in one place, and nothing is read before Use it.
	put(logs, "ivy_tamsin/Juno Brightwell.txt", "[2026/11/13 09:00]  Juno Brightwell: quince by the harbour\n")
	waiting := false
	if c, err := app.Open(app.Config{LogRoots: []string{logs}, DataDir: data, StateDir: state, Settings: settings.Settings{AutoUpdate: "off"}}); err == nil {
		c.StartUpdate(true)
		idle(c)
		cc, _ := c.Index().Count(context.Background(), "quince", index.Filters{})
		fresh := c.NewAvatars()
		waiting = len(fresh) == 1 && fresh[0] == "ivy_tamsin" && cc.Total == 0
		c.Close()
	}
	all := string(page) + string(ajs) + string(sjs)
	body := func(src, start string) string {
		i := strings.Index(src, start)
		if i < 0 {
			return ""
		}
		j := strings.Index(src[i:], "\n}\n")
		if j < 0 {
			return ""
		}
		return src[i : i+j]
	}
	before := func(fn, first, then string) bool {
		a, b := strings.Index(fn, first), strings.Index(fn, then)
		return a >= 0 && b > a
	}
	words := []string{
		`"Keepsake will read its chats and teleports now and from then on."`,
		`"Once chats are read into your archive, there is no way to remove them, not even one avatar's. Turning the avatar off later only stops new lines and hides it."`,
		`"once read in, its chats stay in your archive for good."`,
		`"Use your avatar "`,
	}
	once := 0
	for _, w := range words {
		if strings.Count(all, w) == 1 && strings.Contains(body(string(ajs), "const AVATAR_ON = "), w) {
			once++
		}
	}
	settingsOn := before(body(string(sjs), "async function useAvatar("), "confirmAvatarOn(label)", `"/api/avatars/use"`) &&
		strings.Contains(body(string(sjs), "async function useAvatar("), "box.checked = false; return;")
	undoOn := before(body(string(ajs), "async function avatarUndo("), "confirmAvatarOn(avLabel(e.name))", `"/api/avatars/undo"`) &&
		strings.Contains(body(string(ajs), "function turnsAvatarOn("), `e.to === "off" && e.via !== "notnow"`)
	bellOn := strings.Contains(body(string(ajs), "function showAvatarBanner("), "warn: true") &&
		strings.Contains(body(string(ajs), "function renderBell("), `avatarWarnBox("avatar-on-warn-bell", "short")`) &&
		strings.Contains(string(ajs), "AVATAR_ON.more")
	confirm := strings.Contains(body(string(ajs), "function confirmAvatarOn("), `avatarWarnBox("avatar-on-warn")`) &&
		strings.Contains(body(string(ajs), "function confirmAvatarOn("), "AVATAR_ON.yes")
	importOn := strings.Contains(string(sjs), `avatarWarnBox("import-warn", "import")`)
	found := 0
	for _, b := range []bool{waiting, once == len(words), settingsOn, undoOn, bellOn, confirm, importOn} {
		if b {
			found++
		}
	}
	return r.check("turning an avatar on shows the warning", found == 7,
		"%d of 7 found: a new folder not read before Use it, the words in one place (%d of %d), Settings asks first, Undo of off asks, the bell shows it, the confirm box, Import chats", found, once, len(words)) && ok
}
