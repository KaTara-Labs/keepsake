package selftest

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"keepsake/internal/agentlink"
	"keepsake/internal/app"
	"keepsake/internal/fsretry"
	"keepsake/internal/index"
	"keepsake/internal/settings"
)

// namesCloudSteps (v0.99.14), on an archive of its own: names in place of
// links to people, a backup into a folder whose files are held a moment, and
// the warning about cloud folders.
func (r *run) namesCloudSteps() bool {
	const (
		wren = "secondlife:///app/agent/0f3c1a2b-0000-4000-8000-00000000abcd/about"
		moss = "0f3c1a2b-0000-4000-8000-00000000cafe"
		link = "secondlife:///app/agent/" + moss + "/about"
	)
	root := filepath.Join(r.dir, "names-cloud")
	logs := filepath.Join(root, "logs")
	for name, text := range map[string]string{
		"ivy_quillon/Wren Holloway.txt": "[2026/11/01 10:01]  Second Life: " + wren + " has offered to teleport you to their location\n",
		"ivy_quillon/chat.txt": "[2026/11/03 09:00]  " + wren + ": the kettle is on\n" +
			"[2026/11/03 09:01]  " + link + ": what a lovely lantern\n" +
			"[2026/11/03 09:02]  Tip Jar: " + link + " paid the lantern fund\n",
	} {
		p := filepath.Join(logs, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			return r.check("make the logs with links", false, "%v", err)
		}
		r.settle(p)
	}
	before := rcTree(logs)
	data := filepath.Join(root, "archive")
	w, err := serve(app.Config{LogRoots: []string{logs}, DataDir: data, DefaultDataDir: data, StateDir: filepath.Join(root, "state"),
		Locked: map[string]string{}, Settings: settings.Settings{AutoUpdate: "off"}})
	if err != nil {
		return r.check("open the archive with links", false, "%v", err)
	}
	defer w.close()
	w.a.StartUpdate(true)
	w.idle()

	count := func(q string) int {
		n, err := w.a.Index().Count(context.Background(), q, index.Filters{})
		if err != nil {
			return -1
		}
		return n.Total
	}
	learnt, unknown := count(`"Wren Holloway"`), count(`"`+agentlink.NotSaved+`"`)
	r.check("names in place of links, learnt from teleport offers", learnt == 2 && unknown == 2 && count("secondlife") == 0,
		"%d lines show the name the offer gave; %d say the name is not saved; no link is shown", learnt, unknown)

	var said struct{ Added []struct{ ID int } }
	w.post("/api/sorting", map[string]string{"action": "agentname", "key": moss, "to": "Juniper Vale"}, &said)
	named := count(`"Juniper Vale"`)
	w.a.StartRebuild()
	w.idle()
	rebuilt := count(`"Juniper Vale"`)
	if len(said.Added) == 1 {
		w.post("/api/sorting", map[string]any{"action": "undo", "id": said.Added[0].ID}, nil)
	}
	undone := count(`"Juniper Vale"`)
	var raw string
	w.get("/api/raw?avatar=ivy_quillon&file=chat.txt", &raw)
	r.check("Who is this? names every line at once", named == 2 && rebuilt == 2 && undone == 0 && strings.Contains(raw, link) && rcTree(logs) == before,
		"%d lines named by one answer, %d after a rebuild, %d after Undo; the raw log still shows the link; the chat logs unchanged: %v", named, rebuilt, undone, rcTree(logs) == before)

	// Another program holds every new file for its first try.
	cloud := filepath.Join(root, "Dropbox", "backup")
	os.MkdirAll(filepath.Dir(cloud), 0o755)
	var warned, saved struct {
		Saved bool
		Cloud string
	}
	w.post("/api/backup/folder", map[string]any{"path": cloud}, &warned)
	w.post("/api/backup/folder", map[string]any{"path": cloud, "allowCloud": true}, &saved)
	var mu sync.Mutex
	held := map[string]bool{}
	fsretry.Fault = func(op, path string) error {
		mu.Lock()
		defer mu.Unlock()
		if !strings.Contains(path, "Dropbox") || held[op+path] {
			return nil
		}
		held[op+path] = true
		return fs.ErrPermission
	}
	w.post("/api/backup", map[string]any{}, nil)
	w.idle()
	fsretry.Fault = nil
	st, _ := w.a.Status()
	done := st.Job != nil && st.Job.Job == "backup" && st.Job.OK
	mu.Lock()
	n := len(held)
	mu.Unlock()
	r.check("a backup waits for a file another program holds", done && n > 0, "%d writes refused once and made again; the backup is complete: %v", n, done)

	os.MkdirAll(filepath.Join(root, "OneDrive"), 0o755)
	var moved struct {
		Started bool
		Cloud   string
	}
	w.post("/api/move", map[string]any{"what": "data", "to": filepath.Join(root, "OneDrive", "archive")}, &moved)
	asks := !warned.Saved && warned.Cloud == "Dropbox" && saved.Saved && !moved.Started && moved.Cloud == "OneDrive"

	// A new user whose Documents is in a cloud folder.
	std, local := filepath.Join(root, "OneDrive", "Documents", "Keepsake"), filepath.Join(root, "home", "Keepsake")
	offered := false
	if n, err := app.Open(app.Config{DataDir: std, DefaultDataDir: std, LocalDataDir: local, StateDir: filepath.Join(root, "new-state"), Welcome: true, Locked: map[string]string{}}); err == nil {
		offered = n.Welcome().LocalDir == local
		n.Close()
	}
	f := lookFiles()
	pink := strings.Contains(body(f.sjs, "function cloudWarnBox(kind, service, id, ...more) {"), `class: "keep-warn cloud-warn"`) &&
		strings.Contains(f.page, `id="backup-warn" class="keep-warn cloud-warn"`)
	quiet := !strings.Contains(f.page+f.ajs+f.sjs, "(a shared drive, Dropbox or OneDrive)") && !strings.Contains(f.sjs, "such as Documents, Dropbox or OneDrive")
	return r.check("cloud folders are warned about", asks && offered && pink && quiet,
		"the archive and backups ask first: %v; a new user is offered a folder on this computer: %v; the warning is the pink box: %v; no text suggests a cloud folder: %v", asks, offered, pink, quiet)
}
