package selftest

import (
	"bytes"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"keepsake/internal/app"
	"keepsake/internal/server"
	"keepsake/internal/settings"
	"keepsake/internal/viewers"
)

// Made-up Aurora account keys.
const (
	auroraKeyA = "0a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"
	auroraKeyB = "11112222-3333-4444-5555-66667777abcd"
)

// viewerSteps checks viewer detection (v0.21.1) on a made-up base folder
// (what -viewers gives), never this computer's own AppData: Firestorm
// with two avatars, Aurora with two key folders (one with chats, offered
// and marked Beta; one with only settings, not offered: auroraSteps reads
// Aurora end to end), the official viewer (not Beta since v0.22.5), an empty base, an
// unreadable folder and a link that is not followed; then the bell's new
// viewer folder (never read before Add it) and a vanished folder (the
// archive untouched), and counts only in the log.
func (r *run) viewerSteps() bool {
	root := filepath.Join(r.dir, "viewers")
	base := filepath.Join(root, "base")
	fs := filepath.Join(base, "Firestorm_x64")
	files := map[string]string{
		"Firestorm_x64/wren_holloway/Cobalt Quill.txt":                               "[2026/11/10 20:00]  Cobalt Quill: a lantern by the quay\n",
		"Firestorm_x64/wren_holloway/chat.txt":                                       "[2026/11/10 20:05]  Cobalt Quill: hello the quay\n",
		"Firestorm_x64/orla_penhallow/Rowan Ellery.txt":                              "[2026/11/10 21:00]  Rowan Ellery: a teapot for two\n",
		"Firestorm_x64/logs/Firestorm.txt":                                           "viewer log\n",
		"SecondLife/ivy_tamsin/Juno Brightwell.txt":                                  "[2026/11/12 10:00]  Juno Brightwell: quince by the harbour\n",
		"Aurora/AuroraViewer/config/accounts/" + auroraKeyA + "/settings.xml":        "<llsd/>\n",
		"Aurora/AuroraViewer/config/accounts/" + auroraKeyB + "/Juno Brightwell.txt": "[2026/11/12 10:00]  Juno Brightwell: aurora borealis\n",
	}
	for rel, text := range files {
		p := filepath.Join(base, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err == nil {
			err = os.WriteFile(p, []byte(text), 0o644)
		}
		r.settle(p)
	}
	// A link to a folder outside the base, where a viewer folder would be:
	// never followed.
	outside := filepath.Join(root, "outside", "nell_quarry")
	os.MkdirAll(outside, 0o755)
	os.WriteFile(filepath.Join(outside, "Juno Brightwell.txt"), []byte("[2026/11/12 10:00]  Juno Brightwell: marmalade\n"), 0o644)
	linked := os.Symlink(filepath.Dir(outside), filepath.Join(base, "Firestorm")) == nil

	var logMu sync.Mutex
	var logBuf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(io.MultiWriter(prev, lockedWriter{&logMu, &logBuf}))
	defer log.SetOutput(prev)

	data, state := filepath.Join(root, "archive"), filepath.Join(root, "state")
	w, err := serve(app.Config{LogRoots: []string{fs}, DataDir: data, StateDir: state, DefaultDataDir: data,
		ViewerBases: []string{base}, Settings: settings.Settings{AutoUpdate: "off", LogRoots: []string{fs}, LogRootsChosen: true}})
	if err != nil {
		return r.check("open the viewers archive", false, "%v", err)
	}
	defer w.close()
	w.post("/api/update", map[string]any{}, nil)
	w.idle()

	type viewer struct {
		ID, Name, Kind                              string
		Supported, Confirmed, New, Unreadable, Beta bool
		Files                                       int
		Avatars                                     []struct {
			Name   string
			Files  int
			KeyEnd string
		}
	}
	var v struct {
		Viewers          []viewer
		Found, Confirmed int
		Gone             []struct{ Name, ID string }
	}
	w.get("/api/viewers", &v)
	byID := map[string]viewer{}
	for _, x := range v.Viewers {
		byID[x.ID] = x
	}
	f, au, sl := byID["firestorm_x64"], byID["aurora"], byID["secondlife"]
	_, linkedSeen := byID["firestorm"]
	keyShown := 0
	var raw string
	w.get("/api/viewers", &raw)
	for _, k := range []string{auroraKeyA, auroraKeyB} {
		if strings.Contains(raw, k) {
			keyShown++
		}
	}
	if !r.check("viewers found on a made-up base", v.Found == 3 && v.Confirmed == 1 && f.Supported && f.Confirmed && len(f.Avatars) == 2 && f.Files == 3 &&
		!sl.Beta && !strings.Contains(raw, "unverified") && sl.Supported && sl.Name == "Second Life" && !linkedSeen,
		"%d viewer folders, %d confirmed: Firestorm with %d avatars and %d chat files, Second Life not Beta, the link %s", v.Found, v.Confirmed, len(f.Avatars), f.Files,
		map[bool]string{true: "not followed", false: "not made here (no links on this computer)"}[linked]) {
		return false
	}
	r.check("Aurora found, readable and Beta, not read before Add it", au.Kind == "aurora" && au.Supported && au.Beta && au.New && len(au.Avatars) == 1 && keyShown == 0 &&
		au.Avatars[0].KeyEnd == viewers.KeyEnd(auroraKeyB) && accountLabel.MatchString(au.Avatars[0].Name) && r.count(w, "borealis") == 0,
		"%s with chats shown as “Aurora account N”, the key's last %d characters beside it, never in it (the one with only settings not offered), offered in the bell, not read yet", plural(len(au.Avatars), "account"), viewers.AccountEndLen)

	// An empty base, and an unreadable viewer folder.
	empty := filepath.Join(root, "empty base")
	os.MkdirAll(empty, 0o755)
	e, err := serve(app.Config{DataDir: filepath.Join(root, "archive2"), StateDir: filepath.Join(root, "state2"), ViewerBases: []string{empty},
		Settings: settings.Settings{AutoUpdate: "off"}})
	emptyOK := false
	if err == nil {
		var ev struct{ Found int }
		emptyOK = e.get("/api/viewers?look=1", &ev) == http.StatusOK && ev.Found == 0
		e.close()
	}
	unreadable := "not tried (folder permissions work differently here)"
	unreadOK := true
	if runtime.GOOS != "windows" && os.Getuid() != 0 {
		lockedBase := filepath.Join(root, "locked base")
		os.MkdirAll(filepath.Join(lockedBase, "SecondLife", "ivy_tamsin"), 0o755)
		os.Chmod(filepath.Join(lockedBase, "SecondLife"), 0)
		u, err := serve(app.Config{DataDir: filepath.Join(root, "archive3"), StateDir: filepath.Join(root, "state3"), ViewerBases: []string{lockedBase},
			Settings: settings.Settings{AutoUpdate: "off"}})
		unreadOK = false
		if err == nil {
			var uv struct{ Viewers []viewer }
			unreadOK = u.get("/api/viewers?look=1", &uv) == http.StatusOK && len(uv.Viewers) == 1 && uv.Viewers[0].Unreadable && !uv.Viewers[0].New
			u.close()
		}
		os.Chmod(filepath.Join(lockedBase, "SecondLife"), 0o755)
		unreadable = "reported, not asked about"
	}
	r.check("viewers: an empty base and an unreadable folder", emptyOK && unreadOK, "the empty base finds nothing; the unreadable folder is %s", unreadable)

	// The bell asks about a viewer folder never answered: not read before
	// Add it; Add it adds it, and its avatar then waits for the bell like
	// any new avatar folder. A folder remembered (seen) is not added.
	type status struct {
		NewViewers  []struct{ ID, Kind, Notice string }
		NewAvatars  []struct{ Name string }
		GoneFolders []struct{ Name, ID string }
	}
	var st status
	w.get("/api/status", &st)
	asked := len(st.NewViewers) == 2 && r.count(w, "quince") == 0
	ajs, _ := server.WebFile("app.js")
	var added struct{ Added bool }
	addCode := w.post("/api/viewers", map[string]string{"id": "secondlife", "action": "add"}, &added)
	w.idle()
	seenCode := w.post("/api/viewers", map[string]string{"id": "aurora", "action": "seen"}, nil)
	badCode := w.post("/api/viewers", map[string]string{"id": "../elsewhere", "action": "add"}, nil)
	st = status{}
	w.get("/api/status", &st)
	r.check("the bell asks about a new viewer folder", asked && addCode == http.StatusOK && added.Added && seenCode == http.StatusOK && badCode == http.StatusBadRequest &&
		len(st.NewViewers) == 0 && len(st.NewAvatars) == 1 && st.NewAvatars[0].Name == "ivy_tamsin" && r.count(w, "quince") == 0 && r.count(w, "borealis") == 0 &&
		strings.Contains(ajs, `"Found a new viewer folder: "`) && strings.Contains(ajs, `{ label: "Add it", primary: true`) && strings.Contains(ajs, `hideForVisit(v.notice)`),
		"not read before Add it; Add it adds the folder and its avatar waits for the bell; a folder remembered is not added; Not now for the rest of the visit")

	// A confirmed folder that disappears: the bell says so, the archive is
	// untouched.
	before := r.count(w, "lantern")
	os.Rename(fs, filepath.Join(root, "moved away"))
	w.get("/api/status", &st)
	r.check("the bell says when a chat folder is gone", len(st.GoneFolders) == 1 && st.GoneFolders[0].Name == "Firestorm_x64" && before == 1 && r.count(w, "lantern") == 1 &&
		strings.Contains(ajs, `" is not there any more. Your archive is untouched."`) && strings.Contains(ajs, `{ label: "Choose another", href: "#settings/chats/logs"`),
		"one notice with Hide and Choose another (v0.23.3: it opens Chat log folders by itself); the archive still finds the folder's lines")

	// Counts only in the log.
	logMu.Lock()
	logged := logBuf.String()
	logMu.Unlock()
	leaks := 0
	for _, s := range []string{auroraKeyA, auroraKeyB, viewers.KeyEnd(auroraKeyA), "wren_holloway", "orla_penhallow", "ivy_tamsin", base} {
		if strings.Contains(logged, s) {
			leaks++
		}
	}
	return r.check("viewers log counts only", leaks == 0 && strings.Contains(logged, "viewers: 3 found, 1 confirmed"),
		"keys, names and paths checked, %d in the log", leaks)
}

// count is how many lines search finds for q.
func (r *run) count(w *web, q string) int {
	var n struct{ Total int }
	w.get("/api/count?q="+q, &n)
	return n.Total
}
