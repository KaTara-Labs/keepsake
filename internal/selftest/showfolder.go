package selftest

import (
	"bytes"
	"io"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"keepsake/internal/app"
	"keepsake/internal/server"
)

// showFolderKey is the made-up Aurora account of the Show me this folder
// steps (v0.22.4). Not a real avatar's key.
const showFolderKey = "3c4d5e6f-7a8b-4c9d-8e0f-1a2b3c4d5e6f"

// showFolderSteps checks v0.22.4's "Show me this folder": a link next to
// every chat log folder the picker, Find my chat logs myself, Settings,
// Chats and the bell list, tied to the folder by ref; only a folder
// Keepsake knows opens, anything else is refused with a 400; a folder not
// there any more gets the kind words, no error; the folder is only
// opened, never changed; the log says counts only. No window opens: the
// self-test puts its own opener in. Made-up files only, in the
// self-test's own folder.
func (r *run) showFolderSteps() bool {
	root := filepath.Join(r.dir, "showfolder")
	base := filepath.Join(root, "base")
	acc := filepath.Join(base, "Aurora", "AuroraViewer", "config", "accounts", showFolderKey)
	chosen := filepath.Join(root, "chosen")
	gone := filepath.Join(root, "soon-gone")
	write := func(p, text string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
		r.settle(p)
	}
	write(filepath.Join(base, "Firestorm_x64", "mira_okonkwo", "Tansy Vale.txt"), "[2026/12/10 20:00]  Tansy Vale: a quokkashowfs here\n")
	write(filepath.Join(acc, "chat_logs", "secondlife", "Pell Marrow.txt"), "[2026/12/10 10:00] Pell Marrow: quokkashowsl\r\n")
	write(filepath.Join(acc, "chat_logs", "osgrid", "Pell Marrow.txt"), "[2026/12/10 11:00] Pell Marrow: quokkashowos\r\n")
	write(filepath.Join(chosen, "bram_ellory", "Quill Avery.txt"), "[2026/12/11 09:00]  Quill Avery: quokkashowchosen\n")
	write(filepath.Join(gone, "sola_fenn", "Wren Abbot.txt"), "[2026/12/11 10:00]  Wren Abbot: quokkashowgone\n")

	var logMu sync.Mutex
	var logBuf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(io.MultiWriter(prev, lockedWriter{&logMu, &logBuf}))
	defer log.SetOutput(prev)

	var openMu sync.Mutex
	var opened []string
	restore := server.SwapOpenFolder(func(p string) error {
		openMu.Lock()
		opened = append(opened, p)
		openMu.Unlock()
		return nil
	})
	defer restore()

	data, state := filepath.Join(root, "archive"), filepath.Join(root, "state")
	w, err := serve(app.Config{DataDir: data, DefaultDataDir: data, StateDir: state, ViewerBases: []string{base}, Locked: map[string]string{}})
	if err != nil {
		return r.check("open an install for Show me this folder", false, "%v", err)
	}
	defer w.close()
	before := tree(base)

	pjs, _ := server.WebFile("picker.js")
	sjs, _ := server.WebFile("settings.js")
	ajs, _ := server.WebFile("app.js")
	css, _ := server.WebFile("app.css")

	show := func(ref string) (int, map[string]any) {
		var out map[string]any
		code := w.post("/api/reveal-folder", map[string]string{"key": "chat", "ref": ref}, &out)
		return code, out
	}
	allRefs := func(rows []app.PickRow) bool {
		for _, x := range rows {
			if !strings.HasPrefix(x.Folder, "dir-") {
				return false
			}
		}
		return len(rows) > 0
	}

	// 1. Every picker step's rows carry their folder by ref: Firestorm's
	// avatars, Aurora's chat_logs\secondlife and chat_logs\osgrid, and a
	// folder chosen ("Other"), which has its own link too. Each opens.
	var fs, au, other app.PickStep
	w.post("/api/picker/look", map[string]string{"viewer": "firestorm"}, &fs)
	w.post("/api/picker/look", map[string]string{"viewer": "aurora"}, &au)
	w.post("/api/picker/look", map[string]string{"viewer": "other", "path": chosen}, &other)
	nested := false
	for _, x := range au.Rows {
		if x.Sub == filepath.Join("chat_logs", "osgrid") && x.Folder != "" {
			nested = true
		}
	}
	opens := 0
	for _, rows := range [][]app.PickRow{fs.Rows, au.Rows, other.Rows} {
		for _, x := range rows {
			if code, out := show(x.Folder); code == 200 && out["ok"] == true {
				opens++
			}
		}
	}
	if code, out := show(other.PathRef); code == 200 && out["ok"] == true {
		opens++
	}
	want := len(fs.Rows) + len(au.Rows) + len(other.Rows) + 1
	openMu.Lock()
	osgridOpened := false
	for _, p := range opened {
		if strings.HasSuffix(filepath.ToSlash(p), "chat_logs/osgrid") {
			osgridOpened = true
		}
	}
	openMu.Unlock()
	pickOK := allRefs(fs.Rows) && allRefs(au.Rows) && allRefs(other.Rows) && nested && other.PathRef != "" &&
		opens == want && osgridOpened &&
		strings.Contains(body(pjs, "function pickerRows("), `showFolderLink(r.folder, prefix + "-show-" + i)`) &&
		strings.Contains(body(pjs, "function drawStep("), `showFolderLink(st.lookedRef, "vp-step-show")`)
	r.check("Show me this folder in every picker step", pickOK,
		"Firestorm %s, Aurora %s (chat_logs\\osgrid too %v), Other %s and its folder; %d of %d open", plural(len(fs.Rows), "row"), plural(len(au.Rows), "row"), nested, plural(len(other.Rows), "row"), opens, want)

	// 2. Settings, Chats and Find my chat logs myself: every chat log
	// folder row, ticked or not, and the folder chosen, by ref. The bell's
	// "Found a new chat folder" has it next to Show me and Not now.
	var added app.PickAdded
	auRefs := []string{}
	for _, x := range au.Rows {
		if x.Ticked {
			auRefs = append(auRefs, x.Ref)
		}
	}
	w.post("/api/picker/add", map[string]any{"viewer": "aurora", "ticked": auRefs}, &added)
	w.idle()
	var sv app.SettingsView
	w.get("/api/settings", &sv)
	setOpens, setRows, unticked := 0, 0, 0
	for _, f := range sv.Logs {
		setRows++
		if code, out := show(f.Ref); code == 200 && out["ok"] == true {
			setOpens++
		}
		for _, x := range f.Folders {
			setRows++
			if !x.Read {
				unticked++
			}
			if code, out := show(x.Folder); code == 200 && out["ok"] == true {
				setOpens++
			}
		}
	}
	var pre app.FolderPreview
	w.post("/api/logfolder/preview", map[string]string{"path": chosen}, &pre)
	preOK := pre.Ref != ""
	if code, out := show(pre.Ref); code != 200 || out["ok"] != true {
		preOK = false
	}
	setOK := setRows >= 3 && setOpens == setRows && unticked >= 1 && preOK &&
		strings.Contains(sjs, `f.exists && !lines.length ? showFolderLink(f.ref, "logs-show-" + n) : null`) &&
		strings.Contains(sjs, `showFolderLink(r.folder, "logs-show-" + n + "-" + i)`) &&
		strings.Contains(body(sjs, "function manualWords("), `showFolderLink(v.ref, "manual-show")`) &&
		strings.Contains(ajs, `folder: f.folder,`) && strings.Contains(ajs, `n.folder ? showFolderLink(n.folder, "bell-folder-" + n.id) : null`)
	r.check("Show me this folder in Settings, Find my chat logs myself and the bell", setOK,
		"%s in Settings, Chats (%d not ticked), %d open; the folder chosen opens %v; the bell's link sits by Show me and Not now", plural(setRows, "folder row"), unticked, setOpens, preOK)

	// 3. Only a folder Keepsake knows: a made-up ref, a whole path in its
	// place, an empty one and a path under the old keys are refused with
	// a plain 400, and nothing opens.
	openMu.Lock()
	n0 := len(opened)
	openMu.Unlock()
	c1, _ := show("dir-00000000")
	c2, _ := show(chosen)
	c3, _ := show("")
	var e4 map[string]any
	c4 := w.post("/api/reveal-folder", map[string]any{"key": "chat", "path": base}, &e4)
	c5 := w.post("/api/reveal-folder", map[string]any{"key": filepath.Join(root, "x"), "n": 0}, &e4)
	openMu.Lock()
	n1 := len(opened)
	openMu.Unlock()
	refused := c1 == 400 && c2 == 400 && c3 == 400 && c4 == 400 && c5 == 400 && n1 == n0
	r.check("an unknown folder is refused", refused, "a made-up ref %d, a path %d, empty %d, a path field %d, an unknown key %d; %d opened", c1, c2, c3, c4, c5, n1-n0)

	// 4. A folder not there any more (moved): the kind words, no error,
	// nothing opened, nothing made again.
	var g app.PickStep
	w.post("/api/picker/look", map[string]string{"viewer": "other", "path": gone}, &g)
	os.RemoveAll(gone)
	gc, gout := show(g.PathRef)
	var gr map[string]any
	grc := 0
	if len(g.Rows) > 0 {
		grc, gr = show(g.Rows[0].Folder)
	}
	openMu.Lock()
	n2 := len(opened)
	openMu.Unlock()
	_, statErr := os.Stat(gone)
	goneOK := g.PathRef != "" && gc == 200 && gout["gone"] == true && grc == 200 && gr["gone"] == true && n2 == n1 && os.IsNotExist(statErr) &&
		strings.Contains(ajs, `gone: "This folder is not there any more. It may have been moved.",`) &&
		strings.Contains(body(ajs, "function showFolderLink("), `if (r && r.gone) b.replaceWith(folderGoneNote(`)
	r.check("a folder that was moved gets the kind words", goneOK, "the folder and its row answer gone %v, nothing opened, the folder not made again %v", gout["gone"] == true && gr["gone"] == true, os.IsNotExist(statErr))

	// 5. One place for the words, a real button (keyboard), wraps at
	// 360 px, no yellow; the folders only opened, never changed; the log
	// says counts only.
	logMu.Lock()
	logs := logBuf.String()
	logMu.Unlock()
	pathInLog := strings.Contains(logs, root) || strings.Contains(logs, "mira_okonkwo") || strings.Contains(logs, showFolderKey) || strings.Contains(logs, "dir-")
	words := strings.Count(ajs+pjs+sjs, `"Show me this folder"`) == 1 && strings.Contains(ajs, `show: "Show me this folder",`)
	cssOK := strings.Contains(css, `.show-folder { font-size: 13px; min-height: 24px; text-align: left; white-space: normal; overflow-wrap: anywhere; max-width: 100%; }`) &&
		strings.Contains(body(ajs, "function showFolderLink("), `el("button", { type: "button", class: "link small show-folder"`) &&
		!regexp.MustCompile(`(?i)amber|gold|yellow`).MatchString(cssBlock(css, "Show me this folder"))
	same := maps.Equal(before, tree(base))
	r.check("Show me this folder: words, keys, wrap, only opens, counts in the log", words && cssOK && same && !pathInLog && strings.Contains(logs, "show folder: refused 1 unknown folder"),
		"the words in one place %v, a real button that wraps %v, the viewers' folders unchanged %v, no path, name, key or ref in the log %v", words, cssOK, same, !pathInLog)
	return true
}

// cssBlock is the CSS from a comment naming what to the end of the file.
func cssBlock(css, what string) string {
	if i := strings.Index(css, what); i >= 0 {
		return css[i:]
	}
	return ""
}
