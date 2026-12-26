package selftest

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/runfrom"
	"keepsake/internal/server"
	"keepsake/internal/settings"
)

// firstHourSteps checks what a new user meets first (v0.99.3): the box
// about the Downloads folder, a folder being read that never looks frozen,
// Find my chat logs myself and Added chats, every avatar's folder under
// its name, and the first copy told at the top of the page.
func (r *run) firstHourSteps() bool {
	f := lookFiles()
	pjs, _ := server.WebFile("picker.js")
	wjs, _ := server.WebFile("welcome.js")
	r.runFromSteps(f)

	root := filepath.Join(r.dir, "firsthour")
	base, own := filepath.Join(root, "base"), filepath.Join(root, "old computer", "logs")
	usual := filepath.Join(base, "Firestorm_x64")
	r.madeLogs(usual, "wren_holloway", 2)
	r.madeLogs(own, "wren_holloway", 3)
	r.madeLogs(own, "orla_penhallow", 4)
	before := tree(root)
	state := filepath.Join(root, "state")
	w, err := serve(app.Config{DataDir: filepath.Join(root, "archive"), StateDir: state, ViewerBases: []string{base}, Welcome: true,
		Locked: map[string]string{"data": "test"}, Settings: settings.Settings{AutoUpdate: "off"}})
	if err != nil {
		return r.check("open the new user's archive", false, "%v", err)
	}
	defer w.close()

	// The folder reads.
	var pv app.FolderPreview
	code := w.post("/api/logfolder/preview", map[string]string{"path": own, "look": "look-a"}, &pv)
	var lp app.LookProgress
	lookCode := w.get("/api/looking?id=look-a", &lp)
	start := body(f.ajs, "function startLook(")
	working := cssRule(f.css, ".working {")
	looks := strings.Count(f.sjs, "startLook({") == 2 && strings.Count(pjs, "startLook({") == 1 &&
		strings.Contains(body(f.sjs, "async function manualLook("), `postJSON("/api/logfolder/preview", { path, look: look.id }, look.signal)`) &&
		strings.Contains(body(f.sjs, "async function manualLook("), `look.box.scrollIntoView({ block: "nearest" });`) &&
		strings.Contains(body(f.sjs, "async function importLook("), `postJSON("/api/import/preview", { path, look: look.id }, look.signal)`) &&
		strings.Contains(body(f.sjs, "async function importLook("), `look.box.scrollIntoView({ block: "nearest" });`) &&
		strings.Contains(body(pjs, "function working("), `look.box.scrollIntoView({ block: "nearest" });`)
	shows := strings.Contains(start, `class: "spinner"`) && strings.Contains(start, `class: "job-bar unknown"`) && strings.Contains(start, `role: "status"`) &&
		strings.Contains(start, "if (!look.over && p.total > 0)") && !strings.Contains(start, "%") &&
		strings.Contains(f.ajs, `calm: "This can take a minute for a big folder. Keepsake has not frozen.",`) &&
		strings.Contains(working, "border: 2px solid var(--rose);") && strings.Contains(cssRule(f.css, ".working .working-calm {"), "color: var(--text);")
	busy := strings.Contains(body(f.sjs, "function lookBusy("), "b.disabled = on;") && strings.Count(f.sjs, "look.abort();") == 2
	r.check("a folder being read never looks frozen", code == http.StatusOK && lookCode == http.StatusOK && lp == app.LookProgress{} && looks && shows && busy,
		"a spinner, plain words and a moving bar while Find my chat logs myself, the import and the viewer picker read a folder, brought into view: %v; words, frame and only real counts, never a percentage: %v; the buttons greyed meanwhile and Cancel gives up: %v; the count is gone once the look is over: %v",
		looks, shows, busy, lp == app.LookProgress{})

	// Find my chat logs myself.
	add := body(f.sjs, "async function manualAdd(")
	words := body(f.sjs, "function manualWords(")
	closes := strings.Contains(add, `$("manual").close();`) && strings.Contains(add, "if (done) await done(added);") &&
		strings.Contains(f.page, `aria-label="Add this folder">Add this folder</button>`) && !strings.Contains(f.sjs+pjs, "Read the ticked ones too")
	details := strings.Index(words, `id: "manual-details"`)
	short := details > 0 && strings.Index(words, "not in your archive yet") > 0 && strings.Index(words, `id: "manual-sum"`) < details &&
		strings.Contains(words, `...facts.map(`) && strings.Index(words, "...facts.map(") > details
	look := body(f.sjs, "async function manualLook(")
	already := strings.Contains(f.sjs, `already: "Good news: this folder is already on your list. Nothing more to do.",`) && strings.Contains(look, "manualFinished(true);") &&
		strings.Contains(look, `$("manual-done").focus();`) && strings.Index(look, "manualFinished(true);") < strings.Index(look, "manualWords(v)") &&
		strings.Contains(body(f.sjs, "function manualFinished("), `$("manual-add").hidden = yes;`)
	r.check("Find my chat logs myself: add, close, show", pv.Looks && len(pv.Avatars) == 2 && pv.Files == 7 && !pv.Already && closes && short && already,
		"2 avatars, 7 chat files found: %v; Add this folder closes the window and the page behind is told: %v; one line of what was found, the line counts and skipped files under Details: %v; a folder already there says only so, with Done: %v",
		pv.Looks && pv.Files == 7, closes, short, already)

	// Added chats, in the guide: one avatar unticked, saved at Start.
	var step app.PickStep
	w.post("/api/picker/look", map[string]string{"viewer": "other", "path": own}, &step)
	var on, off string
	where := len(step.Rows) == 2
	for _, row := range step.Rows {
		if strings.Contains(row.Where, "orla_penhallow") {
			on = row.Ref
		} else {
			off = row.Ref
		}
		where = where && filepath.Dir(row.Where) == filepath.Clean(own)
	}
	section := body(pjs, "function addedSection(") + body(pjs, "function addedOne(")
	lists := strings.Contains(section, "...mine.map(") && strings.Contains(section, "...vp.byHand.map(") && strings.Contains(section, "pickerRows(") &&
		strings.Contains(section, `"Remove"`) && strings.Contains(section, "more ? el(\"p\", {}, moreButton(ADDED_WORDS.more)) : null") && strings.Contains(section, `" just-added"`) &&
		strings.Contains(body(pjs, "function drawChoose("), "addedSection()") && strings.Contains(body(pjs, "function drawStep("), "addedSection()") &&
		strings.Contains(body(pjs, "function showFresh("), "one.scrollIntoView(") &&
		strings.Contains(body(pjs, "function removeAdded("), "vp.extra = vp.extra.filter(") && !strings.Contains(body(pjs, "function removeAdded("), "postJSON") &&
		strings.Contains(body(pjs, "function guidePicks("), "vp.extra.map(")
	var st app.Status
	startCode := w.post("/api/welcome/start", map[string]any{"picks": []map[string]any{{"viewer": "other", "path": own, "ticked": []string{on}, "unticked": []string{off}}}}, nil)
	w.idle()
	w.get("/api/status", &st)
	var view app.PickerView
	w.get("/api/picker", &view)
	hand := len(view.ByHand) == 1 && len(view.ByHand[0].Rows) == 2
	if hand {
		for _, row := range view.ByHand[0].Rows {
			hand = hand && row.Read == strings.Contains(row.Where, "orla_penhallow")
		}
	}
	// A null handed to replaceChildren shows as the word: the first screen
	// did that in its own window.
	lists = lists && strings.Contains(body(pjs, "function drawChoose("), "].filter(Boolean));")
	r.check("Added chats lists every folder added by hand", lists && on != "" && off != "" && startCode == http.StatusOK && hand && len(st.Stats.Avatars) == 1,
		"each with its avatars, ticks, path, Remove (off the list only) and Add another folder, the new one highlighted and in view: %v; after Start the unticked avatar was left out: %v; the folder and both avatars listed again later: %v",
		lists, len(st.Stats.Avatars) == 1, hand)

	// Every avatar's folder.
	under := strings.Contains(body(pjs, "function pickerRows("), "whereLine(r.where,") && strings.Contains(body(pjs, "function pickerRows("), "whereLine(r.home || r.where,") &&
		strings.Contains(body(f.sjs, "function renderLogs("), "logsPath(r.home || r.where,") && strings.Contains(body(f.sjs, "function renderLogs("), "logsPath(r.where,") && strings.Contains(f.sjs, "(a.where || []).map((w, i) => whereLine(w,")
	r.check("every avatar has its folder under its name", where && under && strings.Contains(cssRule(f.css, ".av-where {"), "overflow-wrap: anywhere;"),
		"the full folder sent with each row: %v; shown, wrapping, in the guide, Added chats, Find my chat logs myself and Settings: %v", where, under)

	// The first copy, and every view from its top.
	done := st.FirstCopy
	hideCode := w.post("/api/hide", map[string]string{"what": "firstcopy"}, nil)
	badCode := w.post("/api/hide", map[string]string{"what": "everything"}, nil)
	var st2 app.Status
	w.get("/api/status", &st2)
	job, copied, building := strings.Index(f.page, `<section id="job"`), strings.Index(f.page, `<div id="copied"`), strings.Index(f.page, `<div id="building"`)
	told := strings.Contains(f.ajs, `copying: "Keepsake is copying your chats. You can watch here; it has not frozen.",`) &&
		strings.Contains(f.ajs, "updateProgress.show(st.progress, firstCopying(st));") && strings.Contains(f.ajs, "firstCopying(state.status) ? FIRST_COPY.listShort") &&
		strings.Contains(body(f.ajs, "function renderEmpty("), "title = FIRST_COPY.listTitle;") && strings.Contains(f.page, "<b>All your chats are in.</b>") &&
		job > 0 && copied > job && building > copied
	r.check("the first copy is told at the top, and its end", done == "done" && hideCode == http.StatusOK && badCode == http.StatusBadRequest && st2.FirstCopy == "" && told,
		"after Start the app says the first copy is %s; OK puts it away (%d), an unknown name refused (%d); the words over the progress, in the list and at the end: %v", done, hideCode, badCode, told)

	show := body(f.ajs, "function showView(")
	top := strings.Contains(show, "if (state.view !== now) { state.view = now; window.scrollTo({ top: 0 }); }") &&
		strings.Contains(f.ajs, `history.scrollRestoration = "manual";`) && strings.Contains(body(wjs, "async function startSetup("), "window.scrollTo({ top: 0 });")
	clash := ""
	for _, id := range []string{"search", "calendar", "travel", "settings"} {
		if strings.Contains(f.page, `id="`+id+`"`) {
			clash = id
		}
	}
	r.check("every view opens at its top", top && clash == "",
		"a new view scrolls to the top, after Start too: %v; nothing on the page has a view's own address as its id, which made the browser scroll to it: %v", top, clash == "")

	after := tree(root)
	kept := true
	for name, sum := range before {
		kept = kept && after[name] == sum
	}
	return r.check("the made-up chat logs were only read", kept && len(before) == 9, "%d files as they were: %v", len(before), kept)
}

// runFromSteps checks the Downloads and zip box: the folder comparison,
// what the page is told, and its words.
func (r *run) runFromSteps(f webFiles) {
	down, temp := []string{`C:\Users\Wren\Downloads`}, []string{`C:\Users\Wren\AppData\Local\Temp`}
	moved := []string{`E:\Stuff\Downloads`}
	ok := 0
	cases := []struct {
		exe   string
		downs []string
		want  string
	}{
		{`C:\Users\Wren\Downloads\Keepsake.exe`, down, runfrom.Downloads},
		{`C:\Users\Wren\Downloads\keepsake-windows\Keepsake.exe`, down, runfrom.Downloads},
		{`c:\USERS\wren\downloads\Keepsake.exe`, down, runfrom.Downloads},
		{`E:\Stuff\Downloads\k\Keepsake.exe`, moved, runfrom.Downloads},
		{`C:\Users\Wren\Downloads\Keepsake.exe`, moved, runfrom.OK},
		{`C:\Users\Wren\Downloads2\Keepsake.exe`, down, runfrom.OK},
		{`C:\Users\Wren\My Downloads\Keepsake.exe`, down, runfrom.OK},
		{`C:\Users\Wren\AppData\Local\Temp\Temp1_keepsake.zip\Keepsake.exe`, down, runfrom.Temp},
		{`C:\Keepsake\Keepsake.exe`, down, runfrom.OK},
		{`C:\Work\keepsake\dist\Keepsake.exe`, down, runfrom.OK},
	}
	for _, c := range cases {
		if runfrom.Where(c.exe, c.downs, temp) == c.want {
			ok++
		}
	}
	r.check("the Downloads and zip folders are told apart from others", ok == len(cases),
		"%d of %d (inside, a folder inside it, other letter case, a moved Downloads folder and the old one after it, Downloads2, My Downloads, the zip, C:\\Keepsake, a build folder)", ok, len(cases))

	said := map[string]string{}
	hidden := true
	for i, from := range []string{runfrom.Downloads, runfrom.Temp, runfrom.OK} {
		root := filepath.Join(r.dir, fmt.Sprintf("runfrom%d", i))
		w, err := serve(app.Config{DataDir: filepath.Join(root, "archive"), StateDir: filepath.Join(root, "state"), RunFrom: from,
			Settings: settings.Settings{AutoUpdate: "off"}, ViewerBases: []string{filepath.Join(root, "no viewers")}})
		if err != nil {
			said[from] = err.Error()
			continue
		}
		var st, st2 app.Status
		w.get("/api/status", &st)
		w.post("/api/hide", map[string]string{"what": "runfrom"}, nil)
		w.get("/api/status", &st2)
		w.close()
		said[from] = st.RunFrom
		hidden = hidden && st2.RunFrom == ""
	}
	told := said["downloads"] == "downloads" && said["temp"] == "temp" && said[""] == ""
	words := strings.Contains(f.ajs, "Close Keepsake, move its folder somewhere you will keep, such as C:\\\\Keepsake") &&
		strings.Contains(f.ajs, "Close Keepsake, extract the zip first") && strings.Count(f.ajs, "Your chats and settings are not affected.") >= 2
	box := between(f.page, `<div id="run-warn-live"`, `<section id="job"`)
	place := strings.Contains(box, `class="rez-banner warn-box" hidden>`) && strings.Contains(box, "Hide for now") &&
		strings.Contains(f.css, "body.welcome-on main.wrap > :not(#view-welcome):not(#job):not(#run-warn-live),")
	r.check("the box about the Downloads folder", told && hidden && words && place,
		"the page is told which: %v; Hide for now lasts for this run: %v; plain words, chats and settings not affected: %v; under the menu and over the first-run guide: %v", told, hidden, words, place)
}

// madeLogs writes one avatar's folder with n private chats in it.
func (r *run) madeLogs(root, avatar string, n int) {
	dir := filepath.Join(root, avatar)
	os.MkdirAll(dir, 0o755)
	at := time.Date(2026, 5, 2, 20, 0, 0, 0, time.Local)
	for i := range n {
		p := filepath.Join(dir, fmt.Sprintf("Maple Fairweather%d.txt", i))
		os.WriteFile(p, []byte(at.Add(time.Duration(i)*time.Hour).Format("[2006/01/02 15:04]")+"  Maple Fairweather: lantern number "+fmt.Sprint(i)+" in "+filepath.Base(filepath.Dir(root))+"\n"), 0o644)
		r.settle(p)
	}
}
