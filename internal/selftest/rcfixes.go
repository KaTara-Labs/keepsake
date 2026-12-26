package selftest

import (
	"context"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/archive"
	"keepsake/internal/index"
	"keepsake/internal/server"
	"keepsake/internal/settings"
)

// rcSteps checks v0.23.6's release-candidate fixes, on made-up files in
// the self-test's own folder only:
//
//   - Tidy archive's set-aside files: the line in the Tidy message and the
//     box under Tidy archive, the plain confirm, every refusal, and Clean
//     up itself followed by Check archive health;
//   - the old copy a move of the archive leaves: the box, the typed
//     Delete, every refusal, and Clean up;
//   - read problems you can't miss: the reasons table, the attention
//     colour with its "!" and its contrast in every look, the line as a
//     button with Look again;
//   - no text in the page tells anyone to delete something by hand;
//   - Settings draws only its newest answer (the stale "No backup to this
//     folder yet." after a backup).
func (r *run) rcSteps() {
	root := filepath.Join(r.dir, "rc")
	logs := filepath.Join(root, "logs")
	chat := filepath.Join(logs, "wren_holloway", "Cobalt Quill.txt")
	os.MkdirAll(filepath.Dir(chat), 0o755)
	os.WriteFile(chat, []byte("[2026/11/10 20:00]  Cobalt Quill: the lantern is lit\n"), 0o644)
	r.settle(chat)
	data, state, backup := filepath.Join(root, "archive"), filepath.Join(root, "state"), filepath.Join(root, "backup")
	cfg := app.Config{LogRoots: []string{logs}, DataDir: data, DefaultDataDir: data, StateDir: state, Locked: map[string]string{},
		ViewerBases: []string{filepath.Join(root, "no viewers")},
		Settings:    settings.Settings{AutoUpdate: "off", LogRoots: []string{logs}, LogRootsChosen: true}}
	w, err := serve(cfg)
	if err != nil {
		r.check("open an install for the v0.23.6 steps", false, "%v", err)
		return
	}
	defer w.close()
	a := w.a
	ajs, _ := server.WebFile("app.js")
	sjs, _ := server.WebFile("settings.js")
	page, _ := server.WebFile("index.html")
	css, _ := server.WebFile("app.css")

	// Live chat leaves many small chunks; a week later they are tidied.
	for i := 0; i < 25; i++ {
		f, err := os.OpenFile(chat, os.O_APPEND|os.O_WRONLY, 0o644)
		if err == nil {
			fmt.Fprintf(f, "[2026/11/10 21:%02d]  Cobalt Quill: harbour lantern note %d\n", i, i)
			f.Close()
		}
		r.settle(chat)
		a.StartUpdate(true)
		w.idle()
	}
	nb := filepath.Join(data, archive.NotebooksDir, a.Computer.ID)
	old := time.Now().Add(-10 * 24 * time.Hour)
	entries, _ := os.ReadDir(nb)
	for _, e := range entries {
		if archive.IsChunk(e.Name()) {
			os.Chtimes(filepath.Join(nb, e.Name()), old, old)
		}
	}
	if _, err := a.SetBackupFolder(backup, false); err != nil {
		r.check("choose a backup folder for the v0.23.6 steps", false, "%v", err)
		return
	}
	if res := wjob(w, func() error { return a.StartBackup(false) }); !res.OK {
		r.check("back up before the v0.23.6 tidy", false, "%s", res.Error)
		return
	}
	tidy := wjob(w, func() error { return a.StartTidy(app.TidyAsk{}) })
	if !tidy.OK || tidy.Tidy == nil || tidy.Tidy.Moved == 0 {
		r.check("tidy before the v0.23.6 steps", false, "%s", tidyWords(tidy))
		return
	}
	lanterns := rcHits(a, "lantern")
	aside := filepath.Join(nb, archive.SetAsideDir)

	// 286. The Tidy message and the box under Tidy archive say how many,
	// how big, when and exactly where, with Show me this folder and Clean
	// up…; the box hides when the folder is not there or empty.
	var lo struct {
		SetAside  app.SetAsideView
		OldCopies []app.OldCopyView
	}
	w.get("/api/leftovers", &lo)
	sa := lo.SetAside
	showPath, showOK := a.Folder("setaside", 0)
	tr := body(sjs, "async function tidyResult(r) {")
	rs := body(sjs, "function renderSetAside(v) {")
	line := body(sjs, "function setAsideLine(v) {")
	words := strings.Contains(line, `"Small files set aside by Tidy archive: " + plural(v.files, "file", "files")`) &&
		strings.Contains(line, `fmtBytes(v.bytes)`) && strings.Contains(line, `", tidied " + fmtStamp(v.tidied)`) && strings.Contains(line, `", in: " + v.path`) &&
		strings.Contains(tr, `await api("/api/leftovers")`) && strings.Contains(tr, "setAsideLine(v)") && strings.Contains(tr, `openSectionFor("setaside"`) &&
		strings.Contains(rs, "if (!v || !v.files) { box.hidden = true;") && strings.Contains(rs, `revealFolder("setaside", 0)`) &&
		strings.Contains(rs, "FOLDER_WORDS.show") && strings.Contains(rs, `"Clean up…"`) &&
		strings.Contains(page, `<div id="setaside" class="leftovers" hidden aria-live="polite"></div>`) &&
		strings.Contains(body(sjs, "async function loadSettings() {"), "loadLeftovers();")
	r.check("Tidy archive's message and box name the set-aside files", words && sa.Files == tidy.Tidy.Moved && sa.Bytes > 0 && sa.Tidied != nil &&
		sa.Can && sa.Path == aside && showOK && showPath == aside,
		"%s set aside (%d KB), tidied date %v, Clean up available %v, the place the box shows and Show me this folder opens is merged-originals: %v; the line, the box, its two buttons and hiding when empty in the page: %v",
		plural(sa.Files, "small file"), sa.Bytes>>10, sa.Tidied != nil, sa.Can, sa.Path == aside && showPath == aside, words)

	// 287. The confirm is a plain one (no typed word): what goes, that
	// Keepsake no longer needs it, that it cannot be undone, and that the
	// backup keeps its copies; Cancel and Clean up.
	cs := body(sjs, "async function cleanSetAside(v) {")
	plain := strings.Contains(cs, "confirmBox(") && strings.Contains(cs, `"This deletes " + plural(v.files, "file", "files")`) &&
		strings.Contains(cs, "Keepsake no longer needs them") && strings.Contains(cs, "This cannot be undone.") &&
		strings.Contains(cs, "not moved to the Recycle Bin or the Trash") && strings.Contains(cs, "Your backup keeps its own copies") &&
		strings.Contains(cs, `], "Clean up");`) && !strings.Contains(cs, "danger") && strings.Contains(cs, `postJSON("/api/cleanup/setaside", {})`) &&
		strings.Contains(page, "Clean up leaves the backup's copies exactly where they are")
	r.check("Clean up's confirm for the set-aside files is plain and says what goes", plain,
		"a plain confirm (no typed word) listing how many files, how big and where, that Keepsake no longer needs them, that it cannot be undone (not to the Recycle Bin or the Trash) and that the backup keeps its copies, with Cancel and Clean up; the page sends no path: %v", plain)

	// 288-297. Each refusal leaves merged-originals exactly as it was.
	merged := filepath.Join(nb, archive.MergedName)
	m, _ := archive.LoadMerged(data, a.Computer.ID)
	var into string
	for k := range m.Merges {
		into = k
	}
	keep := rcTree(aside)
	saved := func(p string) func() {
		b, _ := os.ReadFile(p)
		return func() { os.WriteFile(p, b, 0o644) }
	}
	refuse := func(name, want string, spoil, mend func()) {
		spoil()
		view := a.SetAside()
		var answer struct{ Error string }
		why := ""
		if code := w.post("/api/cleanup/setaside", map[string]any{}, &answer); code == 200 {
			// Some checks are made only inside the job, right before deleting.
			w.idle()
			if st, err := a.Status(); err == nil && st.Job != nil && !st.Job.OK {
				why = st.Job.Error
			}
		} else {
			why = answer.Error
		}
		mend()
		same := rcTree(aside) == keep
		r.check("Clean up refuses the set-aside files: "+name, strings.Contains(why, want) && same,
			"refused (%q in the reason: %v), the page offered Clean up: %v, merged-originals unchanged: %v", want, strings.Contains(why, want), view.Can, same)
	}
	// (a) Another job runs. Clean up is asked straight after a rebuild
	// starts, so the rebuild is certainly still running.
	{
		err := a.StartRebuild()
		cerr := a.StartCleanSetAside()
		w.idle()
		same := rcTree(aside) == keep
		r.check("Clean up refuses the set-aside files: another job is running", err == nil && cerr != nil && strings.Contains(cerr.Error(), "busy") && same,
			"refused while a rebuild ran: %v, merged-originals unchanged: %v", cerr != nil, same)
	}
	back := saved(merged)
	refuse("merged.json missing", "missing", func() { os.Remove(merged) }, back)
	refuse("merged.json damaged", "damaged", func() { os.WriteFile(merged, []byte("{"), 0o644) }, back)
	refuse("a merge not checked", "did not finish", func() {
		m, _ := archive.LoadMerged(data, a.Computer.ID)
		mg := m.Merges[into]
		mg.Verified = time.Time{}
		m.Merges[into] = mg
		m.Save(data)
	}, back)
	chunk := filepath.Join(nb, into)
	mendChunk := saved(chunk)
	refuse("a merged file missing", "missing", func() { os.Remove(chunk) }, mendChunk)
	refuse("a merged file changed, same size", "did not pass its check", func() {
		b, _ := os.ReadFile(chunk)
		b[len(b)/2] ^= 0xff
		os.WriteFile(chunk, b, 0o644)
	}, mendChunk)
	stray := filepath.Join(aside, "my notes.txt")
	refuse("a file the tidy did not put there", "did not put there", func() { os.WriteFile(stray, []byte("mine"), 0o644) }, func() { os.Remove(stray) })
	sub := filepath.Join(aside, "keep me")
	refuse("a folder inside", "not an ordinary file", func() { os.Mkdir(sub, 0o755) }, func() { os.Remove(sub) })
	// Links need extra rights on Windows. Where none can be made, the two
	// steps say so (the Go tests check them on the Mac), so the steps keep
	// their numbers; nothing is asked to clean up without its link.
	link := filepath.Join(aside, "a link")
	if err := os.Symlink(root, link); err != nil {
		for _, name := range []string{"a link inside", "the folder is a link to somewhere else"} {
			r.check("Clean up refuses the set-aside files: "+name, true, "this computer does not let Keepsake make a link to try it (%s); checked by the Go tests on the Mac", runtime.GOOS)
		}
	} else {
		os.Remove(link)
		refuse("a link inside", "not an ordinary file", func() { os.Symlink(root, link) }, func() { os.Remove(link) })
		elsewhere := filepath.Join(root, "elsewhere")
		refuse("the folder is a link to somewhere else", "link", func() {
			os.Rename(aside, elsewhere)
			os.Symlink(elsewhere, aside)
		}, func() {
			os.Remove(aside)
			os.Rename(elsewhere, aside)
		})
	}

	// 298. Clean up: the files go, then the folder; the backup keeps its
	// copies; search finds the same; Check archive health passes; a tidy
	// can still be previewed; the box hides.
	{
		backupBefore := rcTree(backup)
		var started struct{ Started bool }
		code := w.post("/api/cleanup/setaside", map[string]any{}, &started)
		w.idle()
		st, _ := a.Status()
		var c app.CleanupResult
		ok := code == 200 && started.Started && st.Job != nil && st.Job.OK && st.Job.Cleanup != nil
		if ok {
			c = *st.Job.Cleanup
		}
		_, gone := os.Stat(aside)
		w.get("/api/leftovers", &lo)
		check := wjob(w, a.StartCheck)
		healthy := check.OK && check.Check != nil && check.Check.Damaged+check.Check.Missing == 0
		r.check("Clean up deletes the set-aside files, then Check archive health passes", ok && c.Deleted == sa.Files && c.Gone && os.IsNotExist(gone) &&
			lo.SetAside.Files == 0 && rcTree(backup) == backupBefore && rcHits(a, "lantern") == lanterns && healthy && a.PreviewTidy().Error == "",
			"%s deleted (%d KB) and the folder: %v; the box hides: %v; backup unchanged: %v; search the same: %v; archive health: %v; Tidy archive still works: %v",
			plural(c.Deleted, "file"), c.Bytes>>10, c.Gone && os.IsNotExist(gone), lo.SetAside.Files == 0, rcTree(backup) == backupBefore,
			rcHits(a, "lantern") == lanterns, healthy, a.PreviewTidy().Error == "")
	}

	// 299. A move of the archive leaves its old copy marked, noted in the
	// settings and listed with Show me this folder and Clean up….
	moved := filepath.Join(root, "moved")
	var mv struct{ Error string }
	w.post("/api/move", map[string]any{"what": "data", "to": moved, "allowCloud": false}, &mv)
	w.idle()
	st, _ := a.Status()
	moveOK := st.Job != nil && st.Job.Job == "move" && st.Job.OK && st.Job.OldKept
	lo.OldCopies = nil
	w.get("/api/leftovers", &lo)
	var oc app.OldCopyView
	if len(lo.OldCopies) == 1 {
		oc = lo.OldCopies[0]
	}
	_, markErr := os.Stat(filepath.Join(data, app.OldCopyMarker))
	rec := a.Config().Settings.OldArchives
	ro := body(sjs, "function renderOldCopies(list) {")
	mr := body(sjs, "function moveResult(r) {")
	listed := strings.Contains(ro, `"Left behind when you moved your archive on " + fmtStamp(v.movedAt)`) && strings.Contains(ro, "FOLDER_WORDS.show") &&
		strings.Contains(ro, `"Clean up…"`) && strings.Contains(ro, "if (!list.length) { box.hidden = true;") &&
		strings.Contains(body(sjs, "async function revealOldCopy(id) {"), `{ key: "oldcopy", ref: id }`) &&
		strings.Contains(mr, "with Show me this folder and Clean up…") && !strings.Contains(mr, "delete it") &&
		strings.Contains(page, `<div id="oldcopies" class="leftovers" hidden aria-live="polite"></div>`)
	reveal, revealOK := a.OldCopyFolder(oc.ID)
	r.check("a move of the archive lists its old copy with Clean up…", moveOK && oc.Path == data && oc.Can && oc.Files > 0 && markErr == nil &&
		len(rec) == 1 && rec[0].Path == data && !rec[0].MovedAt.IsZero() && revealOK && reveal == data && listed,
		"moved: %v; old copy listed (%s, %d KB), Clean up available: %v; marker in it: %v; noted in the settings with the move's date: %v; Show me this folder opens it: %v; the box and the move's message in the page: %v",
		moveOK, plural(oc.Files, "file"), oc.Bytes>>10, oc.Can, markErr == nil, len(rec) == 1 && !rec[0].MovedAt.IsZero(), revealOK && reveal == data, listed)

	// 300. Clean up of an old copy is the danger box Reset settings uses:
	// nothing but Delete typed unlocks it, and the app checks the word.
	oldKeep := rcTree(data)
	open := body(sjs, "function oldCopyOpen(v) {")
	dg := body(sjs, "async function dangerGo(e) {")
	typed := strings.Contains(open, `d.dataset.level = "oldcopy";`) && strings.Contains(open, `$("danger-lock").hidden = false;`) &&
		strings.Contains(open, `$("danger-yes").textContent = "Delete old copy";`) && strings.Contains(open, `$("danger-yes").disabled = true;`) &&
		strings.Contains(open, "This cannot be undone.") && strings.Contains(open, "not moved to the Recycle Bin or the Trash") &&
		strings.Contains(body(sjs, "function dangerTyped() {"), `$("danger-word").value !== "Delete"`) &&
		strings.Contains(dg, `$("danger-word").value !== "Delete") return;`) &&
		strings.Contains(dg, `level === "oldcopy" ? ["/api/cleanup/oldcopy", { id: $("danger").dataset.id, word }]`)
	wrong := 0
	for _, try := range []struct{ id, word string }{{oc.ID, ""}, {oc.ID, "delete"}, {oc.ID, "Delete "}, {"not-a-record", "Delete"}} {
		if code := w.post("/api/cleanup/oldcopy", map[string]any{"id": try.id, "word": try.word}, nil); code != 200 {
			wrong++
		}
	}
	w.idle()
	r.check("the old copy's Clean up needs Delete typed", typed && wrong == 4 && rcTree(data) == oldKeep,
		"the danger box with Delete typed before Delete old copy unlocks, routed to the old copy by its record's id: %v; refused by the app: %d of 4 (no word, delete, Delete with a space, an unknown record); old copy unchanged: %v",
		typed, wrong, rcTree(data) == oldKeep)

	// 301-308. Each refusal leaves the old copy exactly as it was.
	oldRefuse := func(name, want string, spoil, mend func()) {
		spoil()
		var view app.OldCopyView
		for _, v := range a.OldCopies() {
			if v.ID == oc.ID {
				view = v
			}
		}
		var answer struct{ Error string }
		why := ""
		if code := w.post("/api/cleanup/oldcopy", map[string]any{"id": oc.ID, "word": "Delete"}, &answer); code == 200 {
			w.idle()
			if st, err := a.Status(); err == nil && st.Job != nil && !st.Job.OK {
				why = st.Job.Error
			}
		} else {
			why = answer.Error
		}
		mend()
		same := rcTree(data) == oldKeep
		r.check("Clean up refuses the old copy: "+name, !view.Can && strings.Contains(view.Why, want) && strings.Contains(why, want) && same,
			"Clean up unavailable in Settings: %v; refused (%q in the reason: %v); old copy unchanged: %v", !view.Can, want, strings.Contains(why, want), same)
	}
	{
		err := a.StartRebuild()
		cerr := a.StartCleanOldCopy(oc.ID, app.ConfirmWord)
		w.idle()
		same := rcTree(data) == oldKeep
		r.check("Clean up refuses the old copy: another job is running", err == nil && cerr != nil && strings.Contains(cerr.Error(), "busy") && same,
			"refused while a rebuild ran: %v, old copy unchanged: %v", cerr != nil, same)
	}
	inside := filepath.Join(data, "backups")
	oldRefuse("the backup folder is inside it", "backup folder", func() {
		os.Mkdir(inside, 0o755)
		a.SetBackupFolder(inside, false)
	}, func() {
		a.SetBackupFolder(backup, false)
		os.Remove(inside)
	})
	oldRefuse("it is a chat log folder", "chat log folder", func() { a.AddLogFolder(data, false); w.idle() }, func() { a.RemoveLogFolder(data); w.idle() })
	oldRefuse("Firestorm's own folder for Travel is in it", "Firestorm", func() { a.SetFirestormFolder(data) }, func() { a.SetFirestormFolder("") })
	marker := filepath.Join(data, app.OldCopyMarker)
	mendMarker := saved(marker)
	oldRefuse("its marker is gone", "cannot tell", func() { os.Remove(marker) }, mendMarker)
	oldRefuse("its marker is another move's", "cannot tell", func() {
		b, _ := os.ReadFile(marker)
		os.WriteFile(marker, []byte(strings.Replace(string(b), oc.ID, "0000000000000000", 1)), 0o644)
	}, mendMarker)
	mine := filepath.Join(data, "my letter.txt")
	oldRefuse("it holds a file Keepsake did not make", "did not make", func() { os.WriteFile(mine, []byte("mine"), 0o644) }, func() { os.Remove(mine) })
	manifest := filepath.Join(data, archive.NotebooksDir, a.Computer.ID, archive.ManifestName)
	if info, err := os.Stat(manifest); err == nil {
		was := info.ModTime()
		oldRefuse("a file in it changed after the move", "changed after the move", func() {
			now := time.Now().Add(time.Minute)
			os.Chtimes(manifest, now, now)
		}, func() { os.Chtimes(manifest, was, was) })
	} else {
		r.check("Clean up refuses the old copy: a file in it changed after the move", false, "no manifest in the old copy: %v", err)
	}

	// 309. Clean up of the old copy: it goes, and its record; the archive
	// in its new place is untouched and healthy.
	{
		var started struct{ Started bool }
		code := w.post("/api/cleanup/oldcopy", map[string]any{"id": oc.ID, "word": app.ConfirmWord}, &started)
		w.idle()
		st, _ := a.Status()
		var c app.CleanupResult
		ok := code == 200 && started.Started && st.Job != nil && st.Job.OK && st.Job.Cleanup != nil
		if ok {
			c = *st.Job.Cleanup
		}
		_, gone := os.Stat(data)
		lo.OldCopies = nil
		w.get("/api/leftovers", &lo)
		check := wjob(w, a.StartCheck)
		healthy := check.OK && check.Check != nil && check.Check.Damaged+check.Check.Missing == 0
		r.check("Clean up deletes only the old copy of the archive", ok && c.Deleted == oc.Files && c.Bytes == oc.Bytes && c.Gone && os.IsNotExist(gone) && len(lo.OldCopies) == 0 &&
			len(a.Config().Settings.OldArchives) == 0 && a.Config().DataDir == moved && healthy && rcHits(a, "lantern") == lanterns,
			"%s deleted (%d KB), as the box said: %v, and the folder: %v; the record and the box gone: %v; the archive in use is the new place, healthy: %v, search the same: %v",
			plural(c.Deleted, "file"), c.Bytes>>10, c.Deleted == oc.Files && c.Bytes == oc.Bytes, c.Gone && os.IsNotExist(gone), len(lo.OldCopies) == 0 && len(a.Config().Settings.OldArchives) == 0,
			healthy, rcHits(a, "lantern") == lanterns)
	}

	r.readProblemSteps(w, root, ajs, page, css)
	r.noDeleteByHand()
	r.newestSettings(w, sjs)
	r.linkSteps(w, root, moved, logs, ajs, page, css)
}

// readProblemSteps: the reasons table, the attention colour, and the
// box under the menu with See why and Look again (on a real unreadable
// folder where the system allows one to be made).
func (r *run) readProblemSteps(w *web, root, ajs, page, css string) {
	// 310. The reasons, for Windows' messages and those of macOS and
	// Linux; never "corrupt"; anything else is the system's own words.
	rows := []struct{ line, goos, kind, says string }{
		{`wren_holloway/Cobalt Quill.txt: open C:\Logs\wren_holloway\Cobalt Quill.txt: Access is denied.`, "windows", app.ProblemDenied, "Windows won't let Keepsake open it"},
		{`wren_holloway/chat.txt: open C:\Logs\wren_holloway\chat.txt: The process cannot access the file because it is being used by another process.`, "windows", app.ProblemInUse, "another program is using it right now; Keepsake tries again at the next check"},
		{`wren_holloway/chat.txt: open C:\Logs\wren_holloway\chat.txt: The process cannot access the file because another process has locked a portion of the file.`, "windows", app.ProblemInUse, "another program is using it right now"},
		{`wren_holloway/chat.txt: open C:\Logs\wren_holloway\chat.txt: The system cannot find the file specified.`, "windows", app.ProblemGone, "it isn't there any more (moved, renamed, or its drive isn't connected)"},
		{`D:\Logs: open D:\Logs: The system cannot find the path specified.`, "windows", app.ProblemGone, "it isn't there any more"},
		{`E:\Logs: open E:\Logs: The device is not ready.`, "windows", app.ProblemGone, "its drive isn't connected"},
		{`wren_holloway/chat.txt: open C:\Users\x\OneDrive\Logs\chat.txt: The cloud file provider is not running.`, "windows", app.ProblemSyncing, "your sync service hasn't finished downloading it yet"},
		{`wren_holloway/chat.txt: read C:\Users\x\OneDrive\Logs\chat.txt: The cloud operation was not completed before the time-out period expired.`, "windows", app.ProblemSyncing, "your sync service hasn't finished downloading it yet"},
		{`wren_holloway/chat.txt: open /Logs/wren_holloway/chat.txt: permission denied`, "darwin", app.ProblemDenied, "macOS won't let Keepsake open it"},
		{`wren_holloway/chat.txt: open /Logs/wren_holloway/chat.txt: operation not permitted`, "darwin", app.ProblemDenied, "macOS won't let Keepsake open it"},
		{`wren_holloway/chat.txt: open /Logs/wren_holloway/chat.txt: permission denied`, "linux", app.ProblemDenied, "Your computer won't let Keepsake open it"},
		{`wren_holloway/chat.txt: open /Logs/wren_holloway/chat.txt: no such file or directory`, "darwin", app.ProblemGone, "it isn't there any more"},
		{`wren_holloway/chat.txt: open /Logs/wren_holloway/chat.txt: resource busy`, "linux", app.ProblemInUse, "another program is using it right now"},
		{`wren_holloway/chat.txt: open /Logs/wren_holloway/chat.txt: resource deadlock avoided`, "darwin", app.ProblemSyncing, "your sync service hasn't finished downloading it yet"},
		{`wren_holloway/chat.txt: read /Logs/wren_holloway/chat.txt: input/output error`, "linux", app.ProblemOther, "input/output error; Keepsake tries again at each check"},
	}
	right := 0
	var wrong []string
	for i, row := range rows {
		p := app.ExplainReadProblem(row.line, row.goos)
		low := strings.ToLower(p.Reason)
		if p.Kind == row.kind && strings.Contains(p.Reason, row.says) && strings.Contains(p.Reason, "Keepsake tries again") &&
			!strings.Contains(low, "corrupt") && !strings.Contains(low, "damaged") && p.Where != "" && !strings.Contains(p.Where, ": ") {
			right++
		} else {
			wrong = append(wrong, strconv.Itoa(i+1))
		}
	}
	r.check("read problems are put in plain words", right == len(rows),
		"%d of %d system messages (Windows, macOS and Linux) given the right reason, never \"corrupt\", with where split off cleanly (a drive's colon kept); wrong: %v", right, len(rows), wrong)

	// 311. The attention colour: the Aurora Beta pill's pink in each look,
	// never the bell's red or a yellow. Since v0.23.8 it marks the box
	// under the menu, not the top bar: the "!" (and the box's frame) and
	// the box's words are each at least 4.5:1 on the box, over the page and
	// both glows. The status pill has no attention colour at all.
	worst, looks := 99.0, 0
	for _, sel := range []string{":root {", `:root[data-look="light"] {`, `:root[data-look="katara"] {`} {
		v := func(name string) string {
			if c := cssVar(css, sel, name); c != "" {
				return c
			}
			return cssVar(css, ":root {", name)
		}
		at, attn, red, ink := v("--attention"), v("--attn"), v("--danger"), v("--cream")
		glass := rgbaVar(css, sel, "--glass")
		if at == "" || at != attn || at == red || yellowish(at) || glass == nil || ink == "" {
			continue
		}
		low := 99.0
		for _, under := range []string{v("--bg"), v("--glow"), v("--glow2")} {
			box := blend(glass, under)
			low = math.Min(low, math.Min(contrast(at, box), contrast(ink, box)))
		}
		if low >= 4.5 {
			looks++
		}
		worst = math.Min(worst, low)
	}
	rs := body(ajs, "function renderStatus() {")
	mark := cssRule(css, ".attn-mark {")
	marked := strings.Contains(mark, "color: var(--attention)") && strings.Contains(mark, "border: 1.5px solid var(--attention)") &&
		strings.Contains(css, ".rez-banner.warn-box { border-color: var(--attn); }") &&
		strings.Contains(css, ".rez-text { flex: 1 1 360px; min-width: 0; color: var(--cream); }") &&
		strings.Contains(page, `<span class="attn-mark" aria-hidden="true">!</span><b id="check-warn-head">Last check had problems:</b>`) &&
		strings.Contains(css, ".beta-pill {") && strings.Contains(between(css, ".beta-pill {", "}"), "color: var(--attn)") &&
		!strings.Contains(css, "#status.attention") && !strings.Contains(css, ".status-attn") && !strings.Contains(rs, "attention") &&
		strings.Contains(rs, "notes.push(problemsSaid(st.last));") && strings.Contains(body(ajs, "function problemsSaid(last) {"), "last.unreadLine")
	r.check("the read-problem box's attention colour, \"!\" and contrast", looks == 3 && marked,
		"%d of 3 looks use the Aurora Beta pill's pink (not the bell's red, not yellow), its \"!\" and the box's words at least 4.5:1 on the box, worst %.1f:1; the \"!\" mark and the attention frame on the box, none on the pill: %v", looks, worst, marked)

	// 312. See why in the box is a button (Tab, Enter, Space) that opens
	// what could not be read; the pill's hover text stays; Look again is
	// Check for new chats; on a folder the system really will not open,
	// the box says so, and Look again clears it once it opens again.
	ou := body(ajs, "function openUnread(list) {")
	button := strings.Contains(page, `<button type="button" id="check-warn-see" class="primary pill small-btn" aria-haspopup="dialog">See why</button>`) &&
		strings.Contains(ajs, `$("check-warn-see").addEventListener("click", () => openUnread(state.warnUnread || []));`) &&
		strings.Contains(rs, `s.dataset.tip = [text + extra, when, how, ...news, ...notes].join("\n");`) &&
		strings.Contains(page, `<dialog id="unread" aria-labelledby="unread-title">`) &&
		strings.Contains(page, `<button type="button" id="unread-again" class="primary pill small-btn"`) && strings.Contains(page, ">Look again</button>") &&
		strings.Contains(page, `<button type="button" id="unread-close"`) &&
		strings.Contains(ajs, `$("unread-again").addEventListener("click", () => { $("unread").close(); startUpdate(); });`) &&
		strings.Contains(ou, "hideKeys(p.where)") && strings.Contains(ou, `p.what === "folder" ? "Folder" : p.what === "archive" ? "Chat log not saved" : "File"`)
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		// Windows has no "chmod 000"; it is checked on the Mac, and Windows'
		// own messages are in the table above.
		r.check("the read-problem box opens what and why, with Look again", button,
			"See why in the box, the pill's hover text kept, opening a window with what, where and why, Close and Look again (Check for new chats): %v; an unreadable folder made on the Mac only", button)
		return
	}
	a := w.a
	locked := filepath.Join(root, "locked logs")
	os.MkdirAll(filepath.Join(locked, "orla_penhallow"), 0o755)
	p := filepath.Join(locked, "orla_penhallow", "Rowan Ellery.txt")
	os.WriteFile(p, []byte("[2026/11/12 20:00]  Rowan Ellery: the teapot is on\n"), 0o644)
	r.settle(p)
	_, addErr := a.AddLogFolder(locked, false)
	w.idle()
	os.Chmod(locked, 0)
	w.post("/api/update", map[string]any{}, nil)
	w.idle()
	var st app.Status
	w.get("/api/status", &st)
	var first app.ReadProblem
	n := 0
	if st.Last != nil {
		n = len(st.Last.Unread)
		if n > 0 {
			first = st.Last.Unread[0]
		}
	}
	// The name is written out here, not asked of the app, so a wrong one
	// is noticed. Windows' own is in the table above.
	system := "Your computer"
	if runtime.GOOS == "darwin" {
		system = "macOS"
	}
	shown := st.Last != nil && strings.HasPrefix(st.Last.UnreadLine, "1 folder could not be read: "+system+" won't let Keepsake open it") &&
		first.What == "folder" && first.Kind == app.ProblemDenied
	os.Chmod(locked, 0o755)
	w.post("/api/update", map[string]any{}, nil) // what Look again asks for
	w.idle()
	var after app.Status
	w.get("/api/status", &after)
	clear := after.Last != nil && len(after.Last.Problems) == 0 && after.Last.UnreadLine == ""
	r.check("the read-problem box opens what and why, with Look again", button && addErr == nil && shown && clear,
		"See why in the box, the pill's hover text kept, opening a window with what, where and why, Close and Look again: %v; a locked folder shows as %s, 1 folder, \"%s won't let Keepsake open it\": %v; Look again after it opens clears the box: %v",
		button, plural(n, "problem"), system, shown, clear)
	a.RemoveLogFolder(locked)
	w.idle()
}

// noDeleteByHand (313) scans every text the page is made of, comments
// included, for wording that leaves a delete to the user: the app never
// tells anyone to delete anything by hand (v0.23.6). Restoring by hand
// is a restore, not a delete, and stays.
func (r *run) noDeleteByHand() {
	pats := []*regexp.Regexp{
		regexp.MustCompile(`(?i)\b(delete|remove|erase|trash|bin)\b[^.\n]{0,60}\b(by hand|yourself|manually)\b`),
		regexp.MustCompile(`(?i)\b(by hand|yourself|manually)\b[^.\n]{0,60}\b(delete|remove|erase|trash)\b`),
		regexp.MustCompile(`(?i)\byou (can|may|could|should|might want to) (safely )?(delete|remove|erase|trash)\b`),
		regexp.MustCompile(`(?i)\b(delete|remove) (it|them|that|those|this) (yourself|by hand|manually|later|when)\b`),
		regexp.MustCompile(`(?i)\b(delete|remove) (that|the|this) [\w -]{0,30}folder\b`),
		regexp.MustCompile(`(?i)\b(for you|yours) to (delete|remove)\b`),
	}
	names := []string{"index.html", "app.js", "settings.js", "welcome.js", "picker.js", "travel.js", "app.css"}
	files, found := 0, 0
	var where []string
	for _, n := range names {
		s, err := server.WebFile(n)
		if err != nil {
			continue
		}
		files++
		for _, p := range pats {
			for _, m := range p.FindAllStringIndex(s, -1) {
				found++
				where = append(where, fmt.Sprintf("%s line %d", n, strings.Count(s[:m[0]], "\n")+1))
			}
		}
	}
	page, _ := server.WebFile("index.html")
	restore := strings.Contains(page, "<summary>How to restore by hand</summary>")
	r.check("no text tells anyone to delete something by hand", files == len(names) && found == 0 && restore,
		"%d of %d page files scanned, comments included: %d delete-by-hand wordings %v; How to restore by hand (a restore) kept: %v", files, len(names), found, where, restore)
}

// newestSettings (314) is v0.23.6's look-into 4(a): "No backup to this
// folder yet." for about ten seconds after a backup had finished. The app
// has saved the backup before the job ends, so a Settings asked for then
// says so at once; the page draws only the newest of overlapping answers,
// so one worked out while the backup still ran can no longer arrive late
// and put the old line back.
func (r *run) newestSettings(w *web, sjs string) {
	var started struct{ Started bool }
	w.post("/api/backup", map[string]any{}, &started)
	w.idle()
	var v struct{ Backup app.BackupState }
	w.get("/api/settings", &v)
	fresh := v.Backup.Last != nil && time.Since(*v.Backup.Last) < 5*time.Minute
	ls := body(sjs, "async function loadSettings() {")
	ll := body(sjs, "async function loadLeftovers() {")
	guard := strings.Contains(ls, "const seq = set.loadSeq = (set.loadSeq || 0) + 1;") &&
		strings.Index(ls, "if (seq !== set.loadSeq) return;") > strings.Index(ls, `await api("/api/settings")`) &&
		strings.Index(ls, "if (seq !== set.loadSeq) return;") < strings.Index(ls, "set.view = v;") &&
		strings.Contains(ll, "const seq = set.leftSeq = (set.leftSeq || 0) + 1;") && strings.Contains(ll, "if (seq !== set.leftSeq) return;")
	r.check("Settings shows a backup at once and draws only its newest answer", fresh && guard,
		"Settings asked for as the backup ends has its date: %v; an older answer arriving late is dropped (Settings and the Clean up boxes): %v", fresh, guard)
}

// wjob starts a job on w's app and returns how it ended.
func wjob(w *web, start func() error) app.JobResult {
	if err := start(); err != nil {
		return app.JobResult{Error: err.Error()}
	}
	w.idle()
	st, err := w.a.Status()
	if err != nil || st.Job == nil {
		return app.JobResult{Error: "no result"}
	}
	return *st.Job
}

func rcHits(a *app.App, word string) int {
	c, err := a.Index().Count(context.Background(), word, index.Filters{})
	if err != nil {
		return -1
	}
	return c.Total
}

// rcTree is a folder's files, sizes and contents' sums, as one string, to
// see that nothing in it changed.
func rcTree(dir string) string {
	var out []string
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		if d.Type()&fs.ModeSymlink != 0 {
			out = append(out, rel+" link")
		} else if d.IsDir() {
			out = append(out, rel+"/")
		} else {
			out = append(out, rel+" "+fileHash(p))
		}
		return nil
	})
	sort.Strings(out)
	return strings.Join(out, "\n")
}

// rgbaVar is a colour variable written rgba(r, g, b, a) in the CSS block
// that starts with sel: red, green, blue (0-255) and alpha.
func rgbaVar(css, sel, name string) []float64 {
	i := strings.Index(css, "\n"+sel)
	if i < 0 {
		return nil
	}
	block := css[i:]
	if j := strings.Index(block, "\n}"); j >= 0 {
		block = block[:j]
	}
	m := regexp.MustCompile(regexp.QuoteMeta(name) + `:\s*rgba\(\s*(\d+),\s*(\d+),\s*(\d+),\s*([\d.]+)\s*\)`).FindStringSubmatch(block)
	if m == nil {
		return nil
	}
	out := make([]float64, 4)
	for k := range out {
		out[k], _ = strconv.ParseFloat(m[k+1], 64)
	}
	return out
}

// blend is the colour rgba c makes over the solid colour under.
func blend(c []float64, under string) string {
	var u [3]int
	fmt.Sscanf(strings.TrimPrefix(under, "#"), "%02x%02x%02x", &u[0], &u[1], &u[2])
	a := c[3]
	mix := func(k int) int { return int(math.Round(c[k]*a + float64(u[k])*(1-a))) }
	return fmt.Sprintf("#%02x%02x%02x", mix(0), mix(1), mix(2))
}

// yellowish is a colour whose hue is between orange and green: the
// attention colour is never yellow (2026-12-09).
func yellowish(hex string) bool {
	var c [3]int
	fmt.Sscanf(strings.TrimPrefix(hex, "#"), "%02x%02x%02x", &c[0], &c[1], &c[2])
	r, g, b := float64(c[0])/255, float64(c[1])/255, float64(c[2])/255
	hi, lo := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	if hi-lo < 0.1 {
		return false // grey: no hue
	}
	var h float64
	switch hi {
	case r:
		h = math.Mod((g-b)/(hi-lo), 6)
	case g:
		h = (b-r)/(hi-lo) + 2
	default:
		h = (r-g)/(hi-lo) + 4
	}
	h *= 60
	if h < 0 {
		h += 360
	}
	return h >= 35 && h <= 75
}
