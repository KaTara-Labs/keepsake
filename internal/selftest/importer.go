package selftest

import (
	"bytes"
	"encoding/json"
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
	"keepsake/internal/archive"
	"keepsake/internal/server"
	"keepsake/internal/settings"
)

// importSteps checks Import chats (v0.20.0) through the local web server,
// the way the page asks, on an archive of its own ("import"): a made-up
// folder "from another computer" with a Windows copy of a chat this
// computer already has (a BOM and CRLF line ends, one line more), a chat
// this computer never had, and an avatar Keepsake does not know, with an
// accented file name. The preview writes nothing; the import adds only
// the new lines, in a notebook of its own; a second import adds nothing;
// the folder is only read (byte for byte, times and all, and nothing is
// left open); a cut-short import's leftovers are removed; and the log
// has counts only.
func (r *run) importSteps() bool {
	root := filepath.Join(r.dir, "import")
	logs := filepath.Join(root, "logs")
	other := filepath.Join(root, "other computer")
	data := filepath.Join(root, "archive")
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
	for _, f := range []struct{ dir, rel, text string }{
		{logs, "wren_holloway/Cobalt Quill.txt", "[2026/11/01 10:00]  Cobalt Quill: shall we light the lantern?\n"},
		{other, "wren_holloway/Cobalt Quill.txt", "\ufeff[2026/11/01 10:00]  Cobalt Quill: shall we light the lantern?\r\n[2026/11/03 20:00]  Cobalt Quill: a marmalade lighthouse\r\n"},
		{other, "wren_holloway/Juno Brightwell.txt", "[2026/10/05 18:00]  Juno Brightwell: marmalade for everyone\r\n"},
		{other, "nell_quarry/Zoë Ashgrove.txt", "[2026/09/01 09:30]  Zoë Ashgrove: marmalade on the quay\n"},
	} {
		if err := put(f.dir, f.rel, f.text); err != nil {
			return r.check("make the import logs", false, "%v", err)
		}
	}
	// What the folder holds before Keepsake sees it: every file's bytes
	// and time.
	stat := func() map[string]string {
		out := tree(other)
		for rel := range out {
			if fi, err := os.Stat(filepath.Join(other, rel)); err == nil {
				out[rel] += "|" + fi.ModTime().UTC().Format(time.RFC3339Nano)
			}
		}
		return out
	}
	otherBefore := stat()

	var logMu sync.Mutex
	var logBuf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(io.MultiWriter(prev, lockedWriter{&logMu, &logBuf}))
	defer log.SetOutput(prev)

	a, err := app.Open(app.Config{
		LogRoots: []string{logs}, DataDir: data, StateDir: filepath.Join(root, "state"),
		DefaultDataDir: data, DefaultLogRoots: []string{logs},
		Settings: settings.Settings{AutoUpdate: "off"},
	})
	if err != nil {
		return r.check("open the import archive", false, "%v", err)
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
	post := func(path, folder string, v any) int {
		b, _ := json.Marshal(map[string]string{"path": folder})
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
	type preview struct {
		Files, Lines, New, Have, Unreadable int
		About                               bool
		Avatars                             []struct {
			Name  string
			Known bool
			New   int
		}
	}
	type status struct {
		Computers int
		Job       *struct {
			Job    string
			OK     bool
			Import *struct {
				ID             string
				Added, Have    int
				Cleaned        int
				Stopped        bool
				Files, Twice   int
				Unreadable     int
				NotChat        int
				Guessed, Lines int
			}
		}
	}
	run := func() status {
		var st status
		if post("/api/import/run", other, nil) != http.StatusOK {
			return st
		}
		time.Sleep(20 * time.Millisecond)
		idle()
		get("/api/status", &st)
		return st
	}
	addedOf := func(st status) int {
		if st.Job == nil || st.Job.Import == nil {
			return -1
		}
		return st.Job.Import.Added
	}
	count := func(q string) int {
		var n struct{ Total int }
		get("/api/count?"+url.Values{"q": {q}}.Encode(), &n)
		return n.Total
	}

	// 1. The preview counts and writes nothing.
	dataBefore := tree(data)
	var pv preview
	code := post("/api/import/preview", other, &pv)
	unknown := 0
	for _, av := range pv.Avatars {
		if !av.Known && av.Name == "nell_quarry" && av.New == 1 {
			unknown++
		}
	}
	if !r.check("import preview", code == http.StatusOK && pv.Files == 3 && pv.Lines == 4 && pv.New == 3 && pv.Have == 1 && pv.Unreadable == 0 && !pv.About &&
		len(pv.Avatars) == 2 && unknown == 1 && same(dataBefore, tree(data)) && len(archive.Imports(data)) == 0,
		"%s with %s: %d new, %d already in the archive (a Windows copy of a chat this computer has), %s Keepsake does not know yet; nothing written",
		plural(pv.Files, "chat file"), plural(pv.Lines, "line"), pv.New, pv.Have, plural(unknown, "avatar")) {
		return false
	}

	// 2. The import: the new lines only, in a notebook of its own, found by
	// search and listed in Settings, not as a computer.
	st := run()
	var set struct {
		Computers []struct{ ID string }
		Imports   []struct {
			ID           string
			Lines, Files int
		}
	}
	get("/api/settings", &set)
	ok := st.Job != nil && st.Job.Job == "import" && st.Job.OK && st.Job.Import != nil && st.Job.Import.Added == 3 && st.Job.Import.Have == 1 &&
		archive.IsImport(st.Job.Import.ID) && st.Computers == 1 && len(set.Computers) == 1 && len(set.Imports) == 1 && set.Imports[0].Lines == 3 && set.Imports[0].Files == 3
	found := count("marmalade")
	byName := count("from:Zoë")
	if !r.check("import chats", ok && found == 3 && byName == 1,
		"%s added in a notebook of its own, %d found by search (%d by an accented name), Settings lists %s",
		plural(addedOf(st), "line"), found, byName, plural(len(set.Imports), "import")) {
		return false
	}

	// 3. A second import of the same folder adds nothing.
	var again preview
	post("/api/import/preview", other, &again)
	st = run()
	r.check("import twice adds nothing", again.New == 0 && again.Have == 4 && st.Job != nil && st.Job.OK && addedOf(st) == 0 && len(archive.Imports(data)) == 1 && count("marmalade") == 3,
		"the preview says %d new, the import added %d, still %s", again.New, addedOf(st), plural(len(archive.Imports(data)), "import"))

	// 4. The folder is only read: every file byte for byte with its time,
	// and nothing left open (the folder can be renamed and put back).
	moved := other + " moved"
	renamed := os.Rename(other, moved) == nil && os.Rename(moved, other) == nil
	r.check("import never writes to the chosen folder", same(otherBefore, stat()) && renamed,
		"%s compared byte for byte with their times; nothing left open", plural(len(otherBefore), "file"))

	// 5. What a cut-short import left behind is removed by the next one,
	// only this computer's; the health check is clean.
	id1, _ := archive.NewImportID(time.Now().Add(-time.Hour))
	id2, _ := archive.NewImportID(time.Now().Add(-time.Hour))
	mine := archive.StageDir(data, a.Computer.ID, id1)
	theirs := archive.StageDir(data, "willow-laptop-99887766", id2)
	for _, d := range []string{mine, theirs} {
		os.MkdirAll(filepath.Join(d, archive.NotebooksDir), 0o755)
		os.WriteFile(filepath.Join(d, "half.jsonl.gz"), []byte("cut short"), 0o644)
	}
	st = run()
	_, mineErr := os.Stat(mine)
	_, theirsErr := os.Stat(theirs)
	cleaned := 0
	if st.Job != nil && st.Job.Import != nil {
		cleaned = st.Job.Import.Cleaned
	}
	res := r.job(a.StartCheck)
	healthy := res.OK && res.Check != nil && res.Check.Damaged == 0 && res.Check.Missing == 0
	r.check("import leftovers removed", os.IsNotExist(mineErr) && theirsErr == nil && cleaned == 1 && healthy && len(archive.Imports(data)) == 1,
		"%s of this computer's removed, another computer's kept; archive health clean", plural(cleaned, "cut-short import"))
	os.RemoveAll(theirs)

	// 6. The log has counts only, and the page has its parts with nothing
	// parsed as HTML.
	logMu.Lock()
	logged := logBuf.String()
	logMu.Unlock()
	leaks := 0
	for _, s := range []string{"wren_holloway", "nell_quarry", "Cobalt", "Juno", "Zo", "marmalade", "lantern", "other computer", root} {
		if strings.Contains(logged, s) {
			leaks++
		}
	}
	var page, sjs string
	get("/", &page)
	get("/settings.js", &sjs)
	parts := 0
	for _, ok := range []bool{
		strings.Contains(page, `id="import-open"`), strings.Contains(page, `<dialog id="import"`), strings.Contains(page, `id="import-path"`),
		strings.Contains(page, `data-browse="import-path"`), strings.Contains(page, `id="import-add"`), strings.Contains(page, `id="import-cancel"`),
		strings.Contains(page, `id="imports"`), strings.Contains(page, "Chats from other computers are not read unless you import them."),
		strings.Contains(sjs, `"/api/import/preview"`), strings.Contains(sjs, `"/api/import/run"`),
		!strings.Contains(sjs, "innerHTML") && !strings.Contains(sjs, "insertAdjacentHTML") && !strings.Contains(sjs, "fetch(\"http"),
	} {
		if ok {
			parts++
		}
	}
	r.check("import logs counts only and page parts", leaks == 0 && strings.Contains(logged, "import preview: ") && strings.Contains(logged, "import: ") && parts == 11,
		"%d names, words and paths checked, %d in the log; %d of 11 page parts found: Import chats…, the dialog with Browse, Imported chats, no HTML parsed", 9, leaks, parts)
	return true
}
