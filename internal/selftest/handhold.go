package selftest

import (
	"bytes"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"keepsake/internal/app"
	"keepsake/internal/server"
	"keepsake/internal/settings"
)

// handholdSteps checks v0.22.6, "hand-hold the viewer picker" (the
// eyes-on: nobody gets stuck or lost): the first screen's friendly line;
// every viewer step's three parts (What we found, Is this right?, the way
// forward); the calm stuck-proof panel for a ticked viewer with no chats,
// every button wired and no dead end; Browse into an empty folder says
// so; chats one folder down are offered with one click, never added by
// themselves; Do this later says what happens; the same panel in
// Settings, Chats; and it fits 360 px. Made-up files only, in the
// self-test's own folder; nothing is written into them.
func (r *run) handholdSteps() bool {
	root := filepath.Join(r.dir, "handhold")
	base := filepath.Join(root, "base")
	write := func(p, text string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
		r.settle(p)
	}
	// Firestorm's usual folder with an avatar folder but no chats in it,
	// only the viewer's own settings file.
	write(filepath.Join(base, "Firestorm_x64", "petra_lumen", "settings_per_account.xml"), "<llsd/>\n")
	// A moved chats folder: the right folder is one level inside the one
	// the user picks.
	above := filepath.Join(root, "moved")
	write(filepath.Join(above, "Firestorm_x64", "petra_lumen", "Quill Ashdown.txt"), "[2026/12/10 20:00]  Quill Ashdown: quokkahandinner\n")
	write(filepath.Join(above, "Firestorm_x64", "petra_lumen", "chat.txt"), "[2026/12/10 20:01]  Quill Ashdown: quokkahandnearby\n")
	empty := filepath.Join(root, "empty")
	os.MkdirAll(empty, 0o755)

	var logMu sync.Mutex
	var logBuf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(io.MultiWriter(prev, lockedWriter{&logMu, &logBuf}))
	defer log.SetOutput(prev)

	data, state := filepath.Join(root, "archive"), filepath.Join(root, "state")
	w, err := serve(app.Config{DataDir: data, DefaultDataDir: data, StateDir: state, ViewerBases: []string{base}, Welcome: true,
		Locked: map[string]string{}})
	if err != nil {
		return r.check("open a fresh install for the hand-holding", false, "%v", err)
	}
	defer w.close()
	baseBefore, aboveBefore := tree(base), tree(above)

	ajs, _ := server.WebFile("app.js")
	pjs, _ := server.WebFile("picker.js")
	sjs, _ := server.WebFile("settings.js")
	css, _ := server.WebFile("app.css")
	words := body(ajs, "const HELP_WORDS = {")
	step := body(pjs, "function drawStep(")
	choose := body(pjs, "function drawChoose(")
	panel := body(ajs, "function stuckPanel(")

	// 1. The first screen's friendly line, always shown, from the one
	// place the words live.
	firstOK := strings.Contains(words, `firstLine: "Not right, or a viewer says nothing was found? No problem. The next screens let you check the folder and add the right one."`) &&
		strings.Contains(choose, `el("p", { class: "vp-first-line", id: "vp-first-line" }, HELP_WORDS.firstLine)`) &&
		!regexp.MustCompile(`if \([^)]*\)[^;]*vp-first-line`).MatchString(choose) &&
		!strings.Contains(pjs, "somewhere else, let me") && !strings.Contains(pjs, "vp-elsewhere")
	r.check("the first screen says the next screens can fix a wrong folder", firstOK,
		"“Not right, or a viewer says nothing was found? No problem.” under the viewer list, always; no second way to add a folder under it")

	// 2. Every viewer step: What we found (the folder with Show me this
	// folder, and the counts), Is this right? (Wrong folder?), then the way
	// forward (Back, Skip this viewer, Do this later in the guide).
	var fs, moved app.PickStep
	w.post("/api/picker/look", map[string]string{"viewer": "firestorm", "path": filepath.Join(above, "Firestorm_x64")}, &moved)
	w.post("/api/picker/look", map[string]string{"viewer": "firestorm"}, &fs)
	iFound, iRight, iFwd := strings.Index(step, `part("vp-found", W.foundTitle`), strings.Index(step, `part("vp-right", W.rightTitle`), strings.Index(step, `id: "vp-forward"`)
	partsOK := iFound >= 0 && iFound < iRight && iRight < iFwd &&
		strings.Contains(step, `showFolderLink(st.lookedRef, "vp-step-show")`) && strings.Contains(step, `countsLine(id, st.avatars, st.files)`) &&
		!strings.Contains(step, "W.yes") && strings.Count(step, `button("vp-no", W.no`) == 1 &&
		!strings.Contains(words, "my chats folder\"") && strings.Contains(words, `no: "Wrong folder? Choose another"`) && strings.Contains(body(pjs, "async function addTicked("), "delete vp.wrong[id];") &&
		strings.Contains(step, `button("vp-back", "Back"`) && strings.Contains(step, `button("vp-skip", W.skip`) && strings.Contains(words, `skip: "Skip this viewer"`) &&
		strings.Contains(step, `vp.mode === "welcome" && vp.onLater ? button("vp-later", W.later`) &&
		strings.Contains(body(pjs, "function wrongFolder("), `$("vp-browse").focus();`) &&
		moved.Found && moved.Looked != "" && moved.LookedRef != "" && moved.Avatars == 1 && moved.Files == 2
	r.check("every viewer step shows what we found, is this right?, and the way forward", partsOK,
		"the folder looked in with Show me this folder and “%s, %s”; Add the ticked ones is the only yes, Wrong folder? Choose another the no; Back, Skip this viewer, Do this later in the guide",
		plural(moved.Avatars, "avatar"), plural(moved.Files, "chat file"))

	// 3. A ticked viewer with no chats: the calm panel, four numbered
	// steps, each with its own working button, the last one moving on.
	btns := regexp.MustCompile(`(more|act)\(id \+ "-[a-z]+", `).FindAllString(panel, -1)
	stuckOK := !fs.Found && len(fs.Rows) == 0 &&
		strings.Contains(words, `stuckTitle: (name) => "We found " + name + ", but no chats yet. Here is how to fix that."`) &&
		strings.Contains(step, `parts.push(stuckPanel({ id: "vp-stuck", viewer: id, name: v.name,`) &&
		strings.Contains(step, `onChoose: () => given ? addFolder() : browse("vp-path"), onStill: () => next() }`) &&
		len(btns) == 4 && strings.Count(panel, `addEventListener("click"`) == 2 &&
		strings.Contains(words, `computerBtn: "Chats from another computer?"`) && strings.Contains(words, `movedBtn: "Choose the folder myself"`) &&
		strings.Contains(words, `savingBtn: "How to check in your viewer"`) && strings.Contains(words, `stillBtn: "Skip this viewer for now"`) &&
		strings.Contains(words, "“Firstname Lastname.txt” and “chat.txt”") && strings.Contains(words, "Firestorm: usually Preferences > Network & Files > Directories.") &&
		strings.Contains(words, "Second Life Viewer: usually Me > Preferences (Ctrl-P), then the Privacy tab.") &&
		strings.Contains(words, "Aurora: look in the viewer's Preferences for where it saves chat logs") &&
		!strings.Contains(panel, "error") && strings.Contains(panel, `role: "region"`)
	r.check("a ticked viewer with no chats shows the stuck-proof panel, no dead end", stuckOK,
		"“We found Firestorm, but no chats yet. Here is how to fix that.”: right computer?, moved folder? (Choose the folder myself), saving at all? (how to check, menu paths marked usually), still stuck? (Skip this viewer for now); %d buttons wired", len(btns))

	// 4. Browse into an empty folder: it says so, plainly.
	var none app.PickStep
	noneCode := w.post("/api/picker/look", map[string]string{"viewer": "other", "path": empty}, &none)
	emptyOK := noneCode == 200 && !none.Found && none.Inner == "" && none.Looked != "" &&
		strings.Contains(words, `seesNone: "No chat files in this folder."`) && strings.Contains(step, `el("p", { class: "note small", id: "vp-sees" }, W.seesNone)`) &&
		strings.Contains(words, `sees: (files) => "Looks like chat logs: "`)
	r.check("Browse into an empty folder says no chat files", emptyOK, "“No chat files in this folder.”, nothing offered, the panel and the folder box still there")

	// 5. Chats one folder down: offered with one click, never added by
	// themselves.
	var up app.PickStep
	w.post("/api/picker/look", map[string]string{"viewer": "firestorm", "path": above}, &up)
	saved, _ := settings.Load(state)
	innerOK := !up.Found && up.Inner == filepath.Join(above, "Firestorm_x64") && up.InnerFiles == 2 && len(saved.LogRoots) == 0 &&
		strings.Contains(words, `inner: "I found chats in a folder inside this one. Use that folder?"`) &&
		strings.Contains(step, `button("vp-inner-use", W.innerBtn, "primary pill", () => lookAt(st.inner)`) &&
		r.count(w, "quokkahandinner") == 0
	r.check("chats one folder down are offered, never added by themselves", innerOK,
		"“I found chats in a folder inside this one. Use that folder?” with %s; nothing added, nothing read", plural(up.InnerFiles, "chat file"))

	// 6. Do this later says what happens, on the first screen and on
	// every step in the guide.
	laterOK := strings.Contains(words, `laterSays: "Keepsake stays empty. Add your chats any time with Settings > Chats or the Add my chats button."`) &&
		strings.Contains(choose, `vp.mode === "welcome" ? el("p", { class: "muted small", id: "vp-later-says" }, HELP_WORDS.laterSays) : null`) &&
		strings.Contains(step, `parts.push(el("p", { class: "muted small", id: "vp-later-says" }, W.laterSays))`)
	r.check("Do this later says what happens", laterOK, "“Keepsake stays empty. Add your chats any time with Settings > Chats or the Add my chats button.”")

	// 7. The same panel in Settings, Chats, for a chat log folder that
	// holds no chats yet; the bell's new folder opens the picker, which
	// carries the same panel.
	setOK := strings.Contains(sjs, "f.exists && !f.avatars && !set.stuckHidden[f.path] ? logsStuck(f, n) : null") &&
		strings.Contains(body(sjs, "function logsStuck("), "stuckPanel({") && strings.Contains(body(sjs, "function logsStuck("), "onChoose: () => openPicker(pick)") &&
		strings.Contains(body(sjs, "function logsStuck("), "onStill: () => { set.stuckHidden[f.path] = true; loadSettings(); }") &&
		strings.Contains(body(ajs, "function showFolderBanner("), "openPicker(")
	r.check("the same stuck-proof panel in Settings, Chats and from the bell", setOK,
		"a chat log folder with no avatars: Choose the right folder opens the picker at its viewer, Hide this for now keeps the folder; the bell's Show me opens the same picker")

	// 8. It fits 360 px: everything wraps, nothing scrolls sideways, and
	// no yellow, amber or gold.
	newCSS := css[strings.Index(css, "/* The hand-holding (v0.22.6)"):]
	fitOK := strings.Contains(cssRule(css, ".vp-wrong, .stuck-acts {"), "flex-wrap: wrap") && strings.Contains(cssRule(css, ".stuck {"), "overflow-wrap: anywhere") &&
		strings.Contains(cssRule(css, ".stuck {"), "min-width: 0") && strings.Contains(cssRule(css, ".vp-wrong > button, .stuck-acts > button {"), "white-space: normal") &&
		strings.Contains(cssRule(css, ".vp-part {"), "overflow-wrap: anywhere") && !regexp.MustCompile(`(?i)yellow|amber|gold|orange|#f[0-9a-f]c[0-9a-f]0`).MatchString(newCSS) &&
		!regexp.MustCompile(`(?i)width: *[4-9][0-9]{2}px`).MatchString(newCSS)
	r.check("the hand-holding fits 360 px", fitOK, "buttons and paths wrap, no fixed widths, the look's own colours only")

	// 9. Counts only in the log, and no chat folder written.
	logMu.Lock()
	logged := logBuf.String()
	logMu.Unlock()
	leaks := 0
	for _, s := range []string{"petra", "Petra", "Quill", "quokkahand", root} {
		leaks += strings.Count(logged, s)
	}
	return r.check("the hand-holding logs counts only and writes no chat folder", leaks == 0 && same(baseBefore, tree(base)) && same(aboveBefore, tree(above)),
		"%d names or paths in the log; the viewer folders unchanged", leaks)
}
