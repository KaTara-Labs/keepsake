package selftest

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"keepsake/internal/app"
	"keepsake/internal/server"
	"keepsake/internal/settings"
	"keepsake/internal/viewers"
)

// pickerKey is the made-up Aurora account of the picker steps (v0.22.2).
// Not a real avatar's key.
const pickerKey = "8a9b0c1d-2e3f-4a5b-9c6d-7e8f9a0b1c2d"

// pickerSteps checks v0.22.2's viewer picker: the four rows, always, with
// only what was found ticked; Continue and Add the ticked ones greyed
// until something is ticked; one step per viewer, "Step n of m", focus on
// the step's heading and working keys; a viewer not found leads to its
// folder; Aurora's folders one row each with only the Second Life grid
// ticked; Do this later leaves an empty archive working; unticked rows
// are not read; a folder already added (or inside or holding one) and
// Keepsake's own folders are refused; a folder found later waits in the
// bell, never read by itself; Settings' untick stops reading and deletes
// nothing; an existing install keeps its folders as they are; it fits
// 360 px; and the log says counts only. Made-up files only, in the
// self-test's own folder; nothing is written into them.
func (r *run) pickerSteps() bool {
	root := filepath.Join(r.dir, "picker")
	base := filepath.Join(root, "base")
	acc := filepath.Join(base, "Aurora", "AuroraViewer", "config", "accounts", pickerKey)
	moved := filepath.Join(root, "moved", "SecondLife")
	write := func(p, text string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
		r.settle(p)
	}
	for rel, text := range map[string]string{
		"Firestorm_x64/wren_holloway/Cobalt Quill.txt":  "[2026/12/01 20:00]  Cobalt Quill: a quokkapickfs by the quay\n",
		"Firestorm_x64/orla_penhallow/Rowan Ellery.txt": "[2026/12/01 21:00]  Rowan Ellery: a quokkapickorla for two\n",
	} {
		write(filepath.Join(base, filepath.FromSlash(rel)), text)
	}
	write(filepath.Join(acc, "chat_logs", "secondlife", "Juno Brightwell.txt"), "[2026/12/02 10:00] Juno Brightwell: quokkapicksl lights\r\n")
	write(filepath.Join(acc, "chat_logs", "osgrid", "Juno Brightwell.txt"), "[2026/12/02 11:00] Juno Brightwell: quokkapickos quiet\r\n")
	write(filepath.Join(moved, "nell_quarry", "Ivy Tamsin.txt"), "[2026/12/03 09:00]  Ivy Tamsin: quokkapickmoved\n")

	var logMu sync.Mutex
	var logBuf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(io.MultiWriter(prev, lockedWriter{&logMu, &logBuf}))
	defer log.SetOutput(prev)

	data, state := filepath.Join(root, "archive"), filepath.Join(root, "state")
	w, err := serve(app.Config{DataDir: data, DefaultDataDir: data, StateDir: state, ViewerBases: []string{base}, Welcome: true,
		Locked: map[string]string{}})
	if err != nil {
		return r.check("open a fresh install for the picker", false, "%v", err)
	}
	defer w.close()
	before := tree(base)
	movedBefore := tree(moved)

	page, _ := server.WebFile("index.html")
	pjs, _ := server.WebFile("picker.js")
	wjs, _ := server.WebFile("welcome.js")
	sjs, _ := server.WebFile("settings.js")
	ajs, _ := server.WebFile("app.js")
	css, _ := server.WebFile("app.css")

	// 1. The four rows, always, in their order; only a viewer found is
	// ticked, with its counts; one not found says so; Other never ticked.
	var pv app.PickerView
	var raw string
	w.get("/api/picker?look=1", &pv)
	w.get("/api/picker", &raw)
	order := []string{}
	found := map[string]app.PickViewer{}
	for _, v := range pv.Viewers {
		order = append(order, v.ID)
		found[v.ID] = v
	}
	rowsOK := strings.Join(order, ",") == "secondlife,firestorm,aurora,other" &&
		found["firestorm"].Found && found["firestorm"].Avatars == 2 && found["firestorm"].Files == 2 &&
		found["aurora"].Found && found["aurora"].Avatars == 1 && found["aurora"].Files == 2 && found["aurora"].Beta &&
		!found["secondlife"].Found && !found["secondlife"].Beta && !found["other"].Found && pv.Fresh
	srcOK := strings.Contains(pjs, `vp.ticked = new Set(vp.viewers.filter((v) => v.found).map((v) => v.id));`) &&
		strings.Contains(pjs, `: "not in the usual place"`) && strings.Contains(pjs, `const TITLE = "Where does your viewer keep your chats?";`) &&
		strings.Contains(pjs, `"found: " + who + ", " + n(v.files, "chat file", "chat files")`) && !strings.Contains(raw, pickerKey)
	r.check("the picker's four rows, ticked only when found", rowsOK && srcOK,
		"Second Life Viewer (not in the usual place), Firestorm (2 avatars, 2 chat files), Aurora (1 account, 2 chat files), Other; found ones ticked, Other never %v; no whole key %v", rowsOK, !strings.Contains(raw, pickerKey))

	// 2. Continue is greyed until one row is ticked, with the quiet hint;
	// Add the ticked ones likewise.
	greyed := strings.Contains(body(pjs, "function canContinue("), `$("vp-continue").disabled = none;`) &&
		strings.Contains(body(pjs, "function canContinue("), `$("vp-hint").hidden = !none;`) &&
		strings.Contains(pjs, `"Tick at least one, or choose Do this later."`) && strings.Contains(body(pjs, "async function go("), "if (vp.look || (!vp.ticked.size && !vp.extra.length)) return;") && strings.Contains(body(pjs, "function canContinue("), "const none = vp.ticked.size === 0 && !vp.extra.length;") &&
		strings.Contains(body(pjs, "function canAdd("), `$("vp-add").disabled = !any`) && strings.Contains(pjs, `"Add the ticked ones"`) &&
		strings.Contains(body(pjs, "function drawChoose("), `box.addEventListener("change", () => {`) && strings.Contains(body(pjs, "function drawChoose("), "canContinue();")
	r.check("Continue greyed until a row is ticked", greyed, "Continue off with no viewer ticked and no folder added, Add the ticked ones off with nothing ticked, on after one; the hint says Tick at least one, or choose Do this later.")

	// 3. One step per viewer ticked, in the list's order, with "Step n of
	// m", Back on every step, the focus on the step's heading, and keys.
	focusOK := strings.Contains(pjs, `vp.steps = vp.viewers.map((v) => v.id).filter((id) => vp.ticked.has(id));`) &&
		strings.Contains(body(pjs, "function progress("), `"Step " + now + " of " + total`) &&
		strings.Contains(body(pjs, "function heading("), `$("vp-title").focus();`) && strings.Contains(page, `<h2 id="vp-title" tabindex="-1">`) &&
		strings.Contains(body(pjs, "function drawStep("), `button("vp-back", "Back"`) && strings.Contains(body(pjs, "function drawChoose("), `button("vp-back", "Back"`) &&
		strings.Contains(pjs, `if (e.key === "Enter") lookAt(input.value);`) && strings.Contains(page, `<p id="vp-progress" class="eyebrow vp-progress" aria-live="polite">`) &&
		strings.Contains(wjs, "if (picking) { showPicker(); return; }") && !strings.Contains(pjs, "innerHTML") &&
		!regexp.MustCompile(`el\("(div|span|li)"[^)]*onclick`).MatchString(pjs)
	r.check("one step per viewer, Step n of m, focus and keys", focusOK,
		"the steps in the list's order, “Step n of m”, Back, the heading focused, Enter looks, every control a real button or box")

	// 4. A viewer ticked but not found: its step asks where its chats are,
	// and the folder chosen is read flat as that viewer's.
	var slStep, slMoved app.PickStep
	w.post("/api/picker/look", map[string]string{"viewer": "secondlife"}, &slStep)
	w.post("/api/picker/look", map[string]string{"viewer": "secondlife", "path": moved}, &slMoved)
	notFound := !slStep.Found && len(slStep.Rows) == 0 && strings.Contains(ajs, `lookedNowhere: (name) => "We looked in the usual places on this computer and did not find a chats folder for " + name + "."`) &&
		slMoved.Found && !slMoved.Deep && len(slMoved.Rows) == 1 && slMoved.Rows[0].Kind == "avatar" && slMoved.Rows[0].Ticked && slMoved.Rows[0].Files == 1
	r.check("a viewer not found leads to its folder", notFound,
		"not in the usual place: “did not find a chats folder”, then the folder chosen lists %s, read flat", plural(len(slMoved.Rows), "avatar"))

	// 5. Aurora: one row per folder with chats, named "Aurora account N"
	// (v0.23.1) with the key's end as small print, only the Second Life
	// grid ticked.
	var au app.PickStep
	var auRaw string
	w.post("/api/picker/look", map[string]string{"viewer": "aurora"}, &au)
	w.post("/api/picker/look", map[string]string{"viewer": "aurora"}, &auRaw)
	label := ""
	if len(au.Rows) > 0 {
		label = au.Rows[0].Label
	}
	slSub, osSub := filepath.Join("chat_logs", "secondlife"), filepath.Join("chat_logs", "osgrid")
	var slRef, osRef string
	auOK := au.Found && au.Deep && len(au.Rows) == 2
	for _, row := range au.Rows {
		auOK = auOK && row.Kind == "folder" && accountLabel.MatchString(row.Label) && row.Label == label && row.Default == label && row.KeyEnd == viewers.KeyEnd(pickerKey) && row.Files == 1
		switch row.Sub {
		case slSub:
			slRef = row.Ref
			auOK = auOK && row.Ticked
		case osSub:
			osRef = row.Ref
			auOK = auOK && !row.Ticked
		}
	}
	auOK = auOK && slRef != "" && osRef != "" && !strings.Contains(auRaw, pickerKey) &&
		strings.Contains(pjs, `"We looked and these are the places we found chat logs:"`) && strings.Contains(pjs, `"We looked and found chat logs for these avatars:"`)
	r.check("Aurora's folders one row each, only the Second Life grid ticked", auOK,
		"%s under one heading, each %s, its key's ending beside it, never in it; secondlife ticked, osgrid not", plural(len(au.Rows), "folder row"), label)

	// 6. Do this later: the guide closes, the archive is empty and works,
	// and the bell asks nothing.
	lroot := filepath.Join(root, "later")
	laterOK := false
	if l, err := serve(app.Config{DataDir: filepath.Join(lroot, "archive"), DefaultDataDir: filepath.Join(lroot, "archive"), StateDir: filepath.Join(lroot, "state"),
		ViewerBases: []string{base}, Welcome: true, Locked: map[string]string{}}); err == nil {
		l.get("/api/picker?look=1", nil)
		code := l.post("/api/welcome/start", map[string]any{"picks": []any{}, "later": true}, nil)
		l.idle()
		var st struct {
			Welcome    bool
			Stats      struct{ Lines int }
			LogRoots   []string
			NewViewers []any
			NewFolders []any
		}
		l.get("/api/status", &st)
		saved, _ := settings.Load(filepath.Join(lroot, "state"))
		var n struct{ Total int }
		cc := l.get("/api/count?q=quokkapickfs", &n)
		laterOK = code == http.StatusOK && !st.Welcome && st.Stats.Lines == 0 && len(st.LogRoots) == 0 && len(st.NewViewers) == 0 && len(st.NewFolders) == 0 &&
			!saved.SetupPending && saved.LogRootsChosen && cc == http.StatusOK && n.Total == 0
		l.close()
	}
	laterOK = laterOK && strings.Contains(wjs, "onLater: () => startSetup(true),") && strings.Contains(page, `id="empty-add-chats" class="primary pill" aria-label="Add my chats">Add my chats</button>`) &&
		strings.Contains(ajs, `$("empty-add").hidden = !firstRun || !!st.running;`)
	r.check("Do this later leaves a working empty archive", laterOK,
		"the guide closed, nothing read, no folder added, search answers, Add my chats on the empty page, nothing in the bell")

	// 7. Start with some rows unticked: only the ticked ones are read.
	var fs app.PickStep
	w.post("/api/picker/look", map[string]string{"viewer": "firestorm"}, &fs)
	var wrenRef, orlaRef string
	for _, row := range fs.Rows {
		switch {
		case strings.Contains(strings.ToLower(row.Label), "wren"):
			wrenRef = row.Ref
		case strings.Contains(strings.ToLower(row.Label), "orla"):
			orlaRef = row.Ref
		}
	}
	picks := []app.PickChoice{
		{Viewer: "firestorm", Ticked: []string{wrenRef}, Unticked: []string{orlaRef}},
		{Viewer: "aurora", Ticked: []string{slRef}, Unticked: []string{osRef}},
	}
	var res struct{ On, Off, Folders int }
	code := w.post("/api/welcome/start", map[string]any{"picks": picks, "later": false}, &res)
	w.idle()
	saved, _ := settings.Load(state)
	readOK := code == http.StatusOK && r.count(w, "quokkapickfs") == 1 && r.count(w, "quokkapickorla") == 0 &&
		r.count(w, "quokkapicksl") == 1 && r.count(w, "quokkapickos") == 0 && len(saved.LogRoots) == 2 &&
		len(saved.LogFolders) == 1 && len(saved.LogFoldersOff) == 1 && same(before, tree(base))
	r.check("unticked rows are not read", readOK,
		"Start read the ticked avatar and the ticked grid folder only; %s and %s written down; the viewer's folders unchanged %v",
		plural(len(saved.LogFolders), "folder ticked"), plural(len(saved.LogFoldersOff), "folder unticked"), same(before, tree(base)))

	// 8. Already added (the same folder, one inside or one holding it)
	// and Keepsake's own folders are refused, in plain words.
	fsRoot := filepath.Join(base, "Firestorm_x64")
	var inside, holding app.PickStep
	w.post("/api/picker/look", map[string]string{"viewer": "other", "path": filepath.Join(fsRoot, "wren_holloway")}, &inside)
	w.post("/api/picker/look", map[string]string{"viewer": "other", "path": base}, &holding)
	var addErr, ownErr, ownPrev struct{ Error string }
	addCode := w.post("/api/picker/add", map[string]any{"viewer": "other", "path": filepath.Join(fsRoot, "wren_holloway"), "ticked": []string{}}, &addErr)
	addCode2 := w.post("/api/picker/add", map[string]any{"viewer": "other", "path": filepath.Join(fsRoot, "wren_holloway"), "ticked": refs(inside.Rows)}, &addErr)
	ownCode := w.post("/api/picker/look", map[string]string{"viewer": "other", "path": data}, &ownErr)
	prevCode := w.post("/api/logfolder/preview", map[string]string{"path": data}, &ownPrev)
	saved2, _ := settings.Load(state)
	guardOK := inside.Already && holding.Already && addCode == http.StatusBadRequest && addCode2 == http.StatusBadRequest &&
		strings.HasPrefix(addErr.Error, "Already added") && ownCode == http.StatusBadRequest && strings.Contains(ownErr.Error, "Keepsake's own archive folder") &&
		prevCode == http.StatusBadRequest && strings.Contains(ownPrev.Error, "Keepsake's own archive") && len(saved2.LogRoots) == 2 &&
		strings.Contains(sjs, `already: "Good news: this folder is already on your list. Nothing more to do.",`)
	r.check("a folder already added, or Keepsake's own, refused", guardOK,
		"a folder inside one added and one holding it: Already added (%v, %v, %d, %d), nothing added; the archive folder refused in plain words (%d, %d); still %s",
		inside.Already, holding.Already, addCode, addCode2, ownCode, prevCode, plural(len(saved2.LogRoots), "chat log folder"))

	// 9. A chat folder that appears later waits in the bell, never read by
	// itself; Not now keeps it unread and stops asking.
	write(filepath.Join(acc, "chat_logs", "newgrid", "Juno Brightwell.txt"), "[2026/12/05 10:00] Juno Brightwell: quokkapicknew grid\r\n")
	w.post("/api/update", map[string]any{}, nil)
	w.idle()
	var st struct {
		LogRoots   []string
		NewFolders []app.NewFolder
	}
	w.get("/api/status", &st)
	bellOK := len(st.NewFolders) == 1 && st.NewFolders[0].Viewer == "aurora" && st.NewFolders[0].Count == 1 && r.count(w, "quokkapicknew") == 0
	nn := -1
	if len(st.NewFolders) == 1 {
		nn = st.NewFolders[0].Root
	}
	notNow := w.post("/api/picker/notnow", map[string]int{"root": nn}, nil)
	w.post("/api/update", map[string]any{}, nil)
	w.idle()
	st.NewFolders = nil
	w.get("/api/status", &st)
	saved3, _ := settings.Load(state)
	bellOK = bellOK && notNow == http.StatusOK && len(st.NewFolders) == 0 && r.count(w, "quokkapicknew") == 0 && len(saved3.LogFoldersOff) == 2 &&
		strings.Contains(ajs, `text: "Found a new chat folder. Want it?"`) && strings.Contains(body(ajs, "function showFolderBanner("), "openPicker(")
	r.check("a new chat folder waits in the bell, never read by itself", bellOK,
		"“Found a new chat folder. Want it?” for 1 folder, 0 lines read; Not now kept it unread and the bell quiet")

	// 10. Settings: untick a folder or a whole chat log folder, and new
	// chats there are not read; nothing is deleted from the archive.
	slDir := filepath.Join(acc, "chat_logs", "secondlife")
	auRoot := filepath.Dir(acc) // Aurora's accounts folder, the chat log folder
	var off app.PickAdded
	offCode := w.post("/api/settings/logs", map[string]any{"action": "folder", "path": auRoot, "ref": slRef, "on": false}, &off)
	rmCode := w.post("/api/settings/logs", map[string]any{"action": "remove", "path": fsRoot}, nil)
	write(filepath.Join(slDir, "Juno Brightwell-2026-12.txt"), "[2026/12/06 10:00] Juno Brightwell: quokkapicklater after untick\r\n")
	write(filepath.Join(fsRoot, "wren_holloway", "Maple Fairweather.txt"), "[2026/12/06 11:00]  Maple Fairweather: quokkapickfslater\n")
	w.post("/api/update", map[string]any{}, nil)
	w.idle()
	untickOK := offCode == http.StatusOK && rmCode == http.StatusOK && r.count(w, "quokkapicklater") == 0 && r.count(w, "quokkapickfslater") == 0 &&
		r.count(w, "quokkapicksl") == 1 && r.count(w, "quokkapickfs") == 1 &&
		strings.Contains(body(sjs, "function renderLogs("), "onclick: () => removeLog(f.path) }, \"Remove\")") &&
		strings.Contains(body(sjs, "async function setLogFolder("), `"Stop reading it"`) && strings.Contains(sjs, `"Stop reading this folder?"`)
	r.check("Settings' untick stops reading and deletes nothing", untickOK,
		"a grid folder unticked and Firestorm's folder removed from the list: new chats in them not read, the lines already saved still found")

	// 11. An existing install: no guide, and its folders keep being read
	// as before, written down without reading anything again.
	ex := filepath.Join(root, "existing")
	exBase := filepath.Join(ex, "base")
	exAcc := filepath.Join(exBase, "Aurora", "AuroraViewer", "config", "accounts", pickerKey)
	write(filepath.Join(exAcc, "chat_logs", "secondlife", "Juno Brightwell.txt"), "[2026/12/02 10:00] Juno Brightwell: quokkaexsl\r\n")
	write(filepath.Join(exAcc, "chat_logs", "osgrid", "Juno Brightwell.txt"), "[2026/12/02 11:00] Juno Brightwell: quokkaexos\r\n")
	exRoot := filepath.Dir(exAcc)
	exOK, exNote := false, ""
	exState := filepath.Join(ex, "state")
	if e, err := serve(app.Config{LogRoots: []string{exRoot}, DataDir: filepath.Join(ex, "archive"), StateDir: exState, ViewerBases: []string{exBase},
		Settings: settings.Settings{AutoUpdate: "off", LogRoots: []string{exRoot}, LogRootsChosen: true, ViewersSeen: []string{exRoot}}}); err == nil {
		e.post("/api/avatars/use", map[string]any{"name": pickerKey, "on": true, "via": "bell"}, nil)
		e.post("/api/update", map[string]any{}, nil)
		e.idle()
		first := r.count(e, "quokkaexsl") + r.count(e, "quokkaexos")
		var est struct {
			Welcome    bool
			NewFolders []any
		}
		e.post("/api/update", map[string]any{}, nil)
		e.idle()
		e.get("/api/status", &est)
		s, _ := settings.Load(exState)
		var step app.PickStep
		e.post("/api/picker/look", map[string]string{"viewer": "aurora"}, &step)
		ticked := 0
		for _, row := range step.Rows {
			if row.Ticked && row.Read {
				ticked++
			}
		}
		exNote = fmt.Sprintf(" (%d, %d, %d, %d, %d)", first, len(est.NewFolders), len(s.LogFolders), len(s.LogFoldersOff), ticked)
		exOK = !est.Welcome && first == 2 && r.count(e, "quokkaexsl")+r.count(e, "quokkaexos") == 2 && len(est.NewFolders) == 0 &&
			len(s.LogFolders) == 2 && len(s.LogFoldersOff) == 0 && ticked == 2
		e.close()
	}
	r.check("an existing install keeps its folders as they are", exOK,
		"no guide; both grid folders read as before, written down as read, nothing read twice, nothing new in the bell%s", exNote)

	// 12. One picker in every place, fitting 360 px with no sideways
	// scroll.
	win := cssRule(css, "dialog#picker-window {")
	row := cssRule(css, ".vp-list li.vp-row {")
	sub := cssRule(css, ".vp-row .vp-sub {")
	acts := cssRule(css, ".vp-acts {")
	input := cssRule(css, ".vp .pick-row input[type=\"text\"] {")
	fit := strings.Contains(win, "calc(100vw - 16px)") && strings.Contains(row, "overflow-wrap: anywhere") && strings.Contains(row, "min-width: 0") &&
		strings.Contains(sub, "word-break: break-all") && strings.Contains(acts, "flex-wrap: wrap") && strings.Contains(input, "min-width: 0") &&
		strings.Contains(body(pjs, "function middle("), "p.slice(0, 16) + \"…\" + p.slice(-26)")
	one := strings.Count(page, `id="vp"`) == 1 && strings.Contains(body(pjs, "async function mountPicker("), `slot.append($("vp"));`) &&
		strings.Contains(body(pjs, "async function openPicker("), `$("picker-window-body").append($("vp"));`) &&
		strings.Contains(pjs, `$("empty-add-aurora").addEventListener("click", () => openPicker(PICK_AURORA));`) &&
		!strings.Contains(page, `id="logs-aurora"`) && !strings.Contains(page, `id="logs-manual"`) && !strings.Contains(page, `id="log-path"`) &&
		strings.Contains(sjs, `$("logs-picker").addEventListener("click", () => openPicker());`) &&
		strings.Contains(body(pjs, "function addFolder("), "manualOpen(")
	r.check("one picker everywhere, fitting 360 px", fit && one,
		"the guide, Add my chats, Add Aurora chats, Settings' one Add chats button and the bell use the one #vp; rows wrap, paths shorten in the middle, nothing scrolls sideways %v", fit)

	// 13. Counts only in the log, and nothing written into any chat folder.
	logMu.Lock()
	logged := logBuf.String()
	logMu.Unlock()
	leaks := 0
	for _, s := range []string{pickerKey, viewers.KeyEnd(pickerKey), "wren_holloway", "orla_penhallow", "nell_quarry", "Juno", base, moved, data} {
		leaks += strings.Count(logged, s)
	}
	r.check("the picker logs counts only, and never writes a chat folder", leaks == 0 && strings.Contains(logged, "picker: ") && same(movedBefore, tree(moved)),
		"keys, names and paths checked, %d in the log; the folder looked at unchanged", leaks)

	// v0.22.3, from test v1.9.0. 14. Start with picks that name a viewer
	// but tick nothing in any of them is refused, nothing saved and the
	// guide still open; Start with no picks at all still starts empty.
	lroot2 := filepath.Join(root, "last")
	lastOK, lastNote := false, ""
	if l, err := serve(app.Config{DataDir: filepath.Join(lroot2, "archive"), DefaultDataDir: filepath.Join(lroot2, "archive"), StateDir: filepath.Join(lroot2, "state"),
		ViewerBases: []string{base}, Welcome: true, Locked: map[string]string{}}); err == nil {
		var lf app.PickStep
		l.post("/api/picker/look", map[string]string{"viewer": "firestorm"}, &lf)
		setFile := filepath.Join(lroot2, "state", "settings.json")
		sBefore, _ := os.ReadFile(setFile)
		var e1 struct{ Error string }
		c1 := l.post("/api/welcome/start", map[string]any{"picks": []app.PickChoice{{Viewer: "firestorm", Ticked: []string{}, Unticked: refs(lf.Rows)}}, "later": false}, &e1)
		sAfter, _ := os.ReadFile(setFile)
		_, avErr := os.Stat(filepath.Join(lroot2, "state", "avatars.json"))
		var st1 struct{ Welcome bool }
		l.get("/api/status", &st1)
		c2 := l.post("/api/welcome/start", map[string]any{"picks": []any{}, "later": false}, nil)
		l.idle()
		var st2 struct {
			Welcome  bool
			LogRoots []string
		}
		l.get("/api/status", &st2)
		lastOK = len(lf.Rows) == 2 && c1 == http.StatusBadRequest &&
			e1.Error == "Keepsake needs at least one of your avatars to read. Go back and tick one, or choose Do this later." &&
			bytes.Equal(sBefore, sAfter) && os.IsNotExist(avErr) && st1.Welcome && c2 == http.StatusOK && !st2.Welcome && len(st2.LogRoots) == 0
		lastNote = fmt.Sprintf(" (HTTP %d, then %d)", c1, c2)
		l.close()
	}
	r.check("Start with every avatar unticked is refused", lastOK,
		"picks naming Firestorm with nothing ticked: refused in plain words, settings the same bytes, no avatar list, the guide still open; no picks at all still starts empty%s", lastNote)

	// 15. A new chat folder still waiting is logged once, not on every
	// check, and the bell draws it from every status (Check for new chats
	// and a page load alike).
	logMu.Lock()
	n0 := strings.Count(logBuf.String(), "new chat folders found")
	logMu.Unlock()
	write(filepath.Join(acc, "chat_logs", "newgrid2", "Juno Brightwell.txt"), "[2026/12/07 10:00] Juno Brightwell: quokkapicknew2 grid\r\n")
	for i := 0; i < 3; i++ {
		w.post("/api/update", map[string]any{}, nil)
		w.idle()
	}
	var st4 struct{ NewFolders []app.NewFolder }
	w.get("/api/status", &st4)
	logMu.Lock()
	n1 := strings.Count(logBuf.String(), "new chat folders found")
	logMu.Unlock()
	onceOK := n1-n0 == 1 && len(st4.NewFolders) == 1 && r.count(w, "quokkapicknew2") == 0 &&
		strings.Contains(body(ajs, "async function refreshStatus("), "showFolderBanner(st);") &&
		strings.Contains(body(ajs, "function showFolderBanner("), `actions: [{ label: "Show me", primary: true, run: show }, { label: "Not now", run: notNow }]`) &&
		strings.Contains(body(ajs, "function showFolderBanner("), `setNotice("folder", { id: f.notice, beta: aurora,`)
	if len(st4.NewFolders) == 1 {
		w.post("/api/picker/notnow", map[string]int{"root": st4.NewFolders[0].Root}, nil)
	}
	r.check("a waiting chat folder logged once, the bell drawn from every status", onceOK,
		"3 checks with 1 new folder waiting: %d log lines (expected 1), still unread; the bell's notice drawn by refreshStatus with Show me, Not now and the Beta pill", n1-n0)

	// 16. Focus: every screen the picker draws ends with its heading
	// focused, after the drawing, in the guide and the window alike; the
	// guide leaves step 2's focus to the picker.
	choose, stepB, showStep := body(pjs, "function drawChoose("), body(pjs, "function drawStep("), body(wjs, "function showStep(")
	after := func(src, first, then string) bool {
		i, j := strings.LastIndex(src, first), strings.LastIndex(src, then)
		return i >= 0 && j > i
	}
	focus2 := after(choose, "replaceChildren(", "heading(") && after(stepB, "body.replaceChildren(...parts);", "heading(v.name);") &&
		strings.Contains(body(pjs, "function heading("), `$("vp-title").focus();`) && strings.Contains(page, `<h2 id="vp-title" tabindex="-1">`) &&
		strings.Index(showStep, "if (picking) { showPicker(); return; }") >= 0 &&
		strings.Index(showStep, "if (picking) { showPicker(); return; }") < strings.Index(showStep, `$("welcome-title").focus();`) &&
		!strings.Contains(body(pjs, "function heading("), "vp.mode")
	r.check("the picker's heading takes the focus on every screen", focus2,
		"the first screen and each step focus #vp-title after drawing, in the guide and the window; the guide's own heading is not focused on step 2")

	// 17. A step's order: the Aurora note first (on every Aurora step, guide
	// and window), then the line, the honest words, then the ticks; the
	// first screen's Beta pill on Aurora only (the Second Life Viewer is
	// not Beta since v0.22.5).
	iNote, iLine := strings.Index(stepB, `betaNote("vp-aurora-note")`), strings.Index(stepB, `id: "vp-step-line"`)
	iWarn, iRows := strings.Index(stepB, `avatarWarnBox("vp-warn", "short")`), strings.Index(stepB, "pickerRows(")
	orderOK := iNote >= 0 && iNote < iLine && iLine < iWarn && iWarn < iRows &&
		strings.Contains(stepB, `if (found && id === PICK_AURORA) what.push(betaNote("vp-aurora-note"));`) &&
		strings.Contains(pjs, `const PICK_AURORA = "`+app.PickAurora+`";`) &&
		!strings.Contains(pjs, "slPill") && !strings.Contains(pjs, "SL_BETA") && strings.Contains(choose, `const pill = v.id === "aurora" ? betaPill("vp-beta-" + v.id) : null;`)
	r.check("the Aurora note and the honest words come before the ticks", orderOK,
		"each step: the Aurora note (Aurora only, guide and window), the line, This cannot be undone, then the ticks; the Beta pill on the first screen for Aurora only")

	// 18. The window never shows the guide's buttons: openPicker draws in
	// window mode, and nothing of an earlier drawing stays while it looks.
	start := body(pjs, "async function start(")
	winOK := after(body(pjs, "async function openPicker("), `vp.mode = "window";`, "await start(") &&
		after(start, "working({ words: LOOK_WORDS.viewers, calm: LOOK_WORDS.soon }, true,", `await api("/api/picker"`) &&
		strings.Contains(body(pjs, "function working("), `$("vp-body").replaceChildren(look.box);`) && strings.Contains(body(pjs, "function working("), "if (now) show();") &&
		strings.Contains(choose, `button("vp-later", "Do this later"`) && strings.Contains(choose, `: button("vp-close", "Close"`)
	return r.check("the picker window shows Close, never Do this later", winOK,
		"openPicker draws in window mode, the last drawing cleared before the look answers; Do this later only in the guide")
}

// refs are a step's rows by ref.
func refs(rows []app.PickRow) []string {
	out := []string{}
	for _, r := range rows {
		out = append(out, r.Ref)
	}
	return out
}
