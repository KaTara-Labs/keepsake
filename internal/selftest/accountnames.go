package selftest

import (
	"bytes"
	"context"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"keepsake/internal/app"
	"keepsake/internal/archive"
	"keepsake/internal/index"
	"keepsake/internal/region"
	"keepsake/internal/server"
	"keepsake/internal/viewers"
)

// The made-up Aurora accounts of the account name steps (v0.23.1). Not
// real avatars' keys.
const (
	namesKeyA = "1b2c3d4e-5f60-4a7b-8c9d-0e1f2a3b4c5e"
	namesKeyB = "2c3d4e5f-6071-4b8c-9d0e-1f2a3b4c5d6f"
	namesKeyC = "3d4e5f60-7182-4c9d-8e1f-2a3b4c5d6e70"
)

// accountNameSteps checks v0.23.1's "Name your Aurora accounts": the
// picker's Aurora step has a name box under each account and one plain
// hint; a name typed there is saved with Add the ticked ones, only for an
// account with something ticked, and shows on the Search page's Your
// avatar row; an unnamed account is "Aurora account N", a number given
// once and kept (a new account gets the next one, a restart keeps them);
// a name can be changed and cleared from the row's Rename and from
// Settings; each change is in Change History with Undo and Redo; naming
// never touches a folder, a chat file or the archive; and the log says
// counts only. Made-up files only, in the self-test's own folder.
func (r *run) accountNameSteps() bool {
	root := filepath.Join(r.dir, "names")
	base := filepath.Join(root, "base")
	accounts := filepath.Join(base, "Aurora", "AuroraViewer", "config", "accounts")
	write := func(p, text string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
		r.settle(p)
	}
	write(filepath.Join(accounts, namesKeyA, "chat_logs", "secondlife", "Juno Brightwell.txt"), "[2026/12/02 10:00] Juno Brightwell: quokkanamea lights\r\n")
	write(filepath.Join(accounts, namesKeyA, "chat_logs", "osgrid", "Juno Brightwell.txt"), "[2026/12/02 11:00] Juno Brightwell: quokkanamea quiet\r\n")
	write(filepath.Join(accounts, namesKeyB, "Pell Avery.txt"), "[2026/12/03 09:00] Pell Avery: quokkanameb hello\r\n")

	var logMu sync.Mutex
	var logBuf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(io.MultiWriter(prev, lockedWriter{&logMu, &logBuf}))
	defer log.SetOutput(prev)

	data, state := filepath.Join(root, "archive"), filepath.Join(root, "state")
	cfg := app.Config{DataDir: data, DefaultDataDir: data, StateDir: state, ViewerBases: []string{base}, Locked: map[string]string{}}
	w, err := serve(cfg)
	if err != nil {
		return r.check("open an install with Aurora accounts", false, "%v", err)
	}
	closed := false
	defer func() {
		if !closed {
			w.close()
		}
	}()
	before := tree(base)
	ajs, _ := server.WebFile("app.js")
	pjs, _ := server.WebFile("picker.js")
	sjs, _ := server.WebFile("settings.js")
	page, _ := server.WebFile("index.html")

	// 1. The picker's Aurora step: every account row has a name box, with
	// one plain hint above the rows; labels are "Aurora account N".
	w.get("/api/picker?look=1", nil)
	var au app.PickStep
	var auRaw string
	w.post("/api/picker/look", map[string]string{"viewer": "aurora"}, &au)
	w.post("/api/picker/look", map[string]string{"viewer": "aurora"}, &auRaw)
	labels := map[string]string{} // account ref -> label
	rowsOK := au.Found && len(au.Rows) == 3
	for _, row := range au.Rows {
		rowsOK = rowsOK && row.Account && accountLabel.MatchString(row.Label) && row.Default == row.Label && len(row.KeyEnd) == viewers.AccountEndLen && !strings.Contains(row.Label, row.KeyEnd)
		labels[row.Group] = row.Label
	}
	refA, refB := viewers.Ref(namesKeyA), viewers.Ref(namesKeyB)
	rowsOK = rowsOK && len(labels) == 2 && labels[refA] != labels[refB] && !strings.Contains(auRaw, namesKeyA) && !strings.Contains(auRaw, namesKeyB)
	nb := body(pjs, "function nameBox(r, i) {")
	pr := body(pjs, "function pickerRows(st, ticks, changed, prefix, names) {")
	hint := "Give each account your avatar’s name, the way it shows in front of your own lines in your chats. It also tells Keepsake which lines are yours. You can change it any time in Settings > Chats."
	pageOK := strings.Contains(ajs, `hint: "`+hint+`"`) && strings.Contains(pjs, `el("p", { class: "small vp-name-hint", id: "vp-name-hint" }, NAME_WORDS.hint)`) &&
		strings.Contains(pjs, `pickerRows(st, vp.ticks[id], () => canAdd(id), "vp-r", vp.names[id])`) &&
		strings.Contains(pr, `groupHead(r, g.items.length, prefix + "-head-" + i, names && r.account ? nameBox(r, i) : null)`) && strings.Contains(nb, `maxlength: "60"`) && strings.Contains(nb, `"aria-label": NAME_WORDS.box + ": "`) &&
		strings.Contains(nb, `el("label", { for: id, class: "small" }, NAME_WORDS.box + " ")`) && strings.Contains(nb, `keyEnd(r.keyEnd)`)
	r.check("the picker's Aurora rows have a Name box and the hint", rowsOK && pageOK,
		"%s for 2 accounts, each “Aurora account N” with its key's ending beside it, never in it (%v); one name box per account, in its heading, labelled, 60 characters, under the plain hint (%v)",
		plural(len(au.Rows), "folder row"), rowsOK, pageOK)

	// 2 and 3. Add the ticked ones with a name typed for both accounts and
	// only the first ticked: the first is named, the second is not (nothing
	// of it is read). The name shows on the Search page's Your avatar row.
	var tick, untick []string
	for _, row := range au.Rows {
		if row.Group == refA {
			tick = append(tick, row.Ref)
		} else {
			untick = append(untick, row.Ref)
		}
	}
	addCode := w.post("/api/picker/add", map[string]any{"viewer": "aurora", "ticked": tick, "unticked": untick,
		"names": map[string]string{refA: "  Juno   Lights ", refB: "Pell Home"}}, nil)
	w.idle()
	var st struct {
		AvatarLabels map[string]string
		Accounts     map[string]app.AccountInfo
		Stats        struct{ Avatars []struct{ Name string } }
	}
	w.get("/api/status", &st)
	onRow := false
	for _, a := range st.Stats.Avatars {
		onRow = onRow || a.Name == namesKeyA
	}
	rd := body(ajs, "function renderAvatars(list) {")
	chipOK := onRow && st.AvatarLabels[namesKeyA] == "Juno Lights" && st.Accounts[namesKeyA].Own == "Juno Lights" && st.Accounts[namesKeyA].End == viewers.KeyEnd(namesKeyA) &&
		strings.Contains(rd, `label: avLabel(a.name)`)
	var h app.History
	w.get("/api/sorting", &h)
	viaPicker := 0
	for _, e := range h.Entries {
		if e.Store == "names" && e.Via == "picker" && e.To == "Juno Lights" {
			viaPicker++
		}
	}
	r.check("naming in the picker is saved on Add the ticked ones and shows on the Search chip", addCode == http.StatusOK && chipOK && viaPicker == 1 && r.count(w, "quokkanamea") == 2,
		"saved with the ticks, on the Your avatar row as typed (spaces tidied) %v, in Change History %v", chipOK, viaPicker == 1)
	var avs app.AvatarsView
	w.get("/api/avatars", &avs)
	bOwn, bLabel := "?", ""
	for _, a := range avs.Avatars {
		if a.Name == namesKeyB {
			bOwn, bLabel = a.Own, a.Label
		}
	}
	r.check("an unticked row is not named", bOwn == "" && bLabel == labels[refB] && r.count(w, "quokkanameb") == 0,
		"the unticked account keeps “Aurora account N” and is not read")

	// 4. "Aurora account N" is stable: a third account turns up and gets
	// the next number; the others keep theirs, and so does a restart.
	write(filepath.Join(accounts, namesKeyC, "Ivy Tamsin.txt"), "[2026/12/04 09:00] Ivy Tamsin: quokkanamec hi\r\n")
	var au2 app.PickStep
	w.post("/api/picker/look", map[string]string{"viewer": "aurora"}, &au2)
	after := map[string]string{}
	for _, row := range au2.Rows {
		after[row.Group] = row.Default
	}
	newOK := after[refA] == labels[refA] && after[refB] == labels[refB] && accountLabel.MatchString(after[viewers.Ref(namesKeyC)]) &&
		after[viewers.Ref(namesKeyC)] != labels[refA] && after[viewers.Ref(namesKeyC)] != labels[refB]
	w.close()
	closed = true
	w, err = serve(cfg)
	if err != nil {
		return r.check("open the install again", false, "%v", err)
	}
	closed = false
	var au3 app.PickStep
	w.get("/api/picker?look=1", nil)
	w.post("/api/picker/look", map[string]string{"viewer": "aurora"}, &au3)
	restartOK := len(au3.Rows) == 4
	for _, row := range au3.Rows {
		restartOK = restartOK && row.Default == after[row.Group]
	}
	r.check("the default “Aurora account N” stays after a second account and a restart", newOK && restartOK,
		"a new account got the next number and the others kept theirs %v; the same after a restart %v", newOK, restartOK)

	// 5. Rename and clear, from the row's Rename (the chip) and from
	// Settings; the default comes back when the name is cleared.
	archBefore := tree(data)
	var ch1, ch2, ch3 app.LabelChange
	c1 := w.post("/api/avatars/label", map[string]string{"ref": namesKeyA, "label": "Juno at Home", "via": "chip"}, &ch1)
	dup := w.post("/api/avatars/label", map[string]string{"ref": namesKeyB, "label": "juno at home"}, nil)
	c2 := w.post("/api/avatars/label", map[string]string{"ref": namesKeyA, "label": "", "via": ""}, &ch2)
	c3 := w.post("/api/avatars/label", map[string]string{"ref": namesKeyA, "label": "Juno at Home", "via": "chip"}, &ch3)
	html := w.post("/api/avatars/label", map[string]string{"ref": namesKeyB, "label": "<b>Pell</b>"}, nil)
	// v0.23.3: the chip row is names only (no ✎); Rename is on the chip's
	// right-click menu, and Settings' row has one Rename button that opens
	// the same window (via "" for Change History, as its box had).
	ren := body(ajs, "function renameAvatar(name, opts) {")
	pageRename := !strings.Contains(rd, "seg-rename") && !strings.Contains(rd, "✎") &&
		strings.Contains(rd, `openMenu([{ text: NAME_WORDS.rename + "…", tip: NAME_WORDS.renameTip(!!info.account), run: () => renameAvatar(a.name) }], chip, e)`) &&
		strings.Contains(ren, `nameAccount(name, how === "original" ? "" : input.value, via)`) && strings.Contains(ren, `const via = typeof opts.via === "string" ? opts.via : "chip";`) &&
		strings.Contains(page, `<input id="rename-input" type="text" maxlength="60"`) &&
		strings.Contains(page, `<button type="submit" id="rename-yes" class="primary pill small-btn" value="ok">Save</button>`) &&
		strings.Contains(page, `<button type="button" id="rename-no" class="ghost pill small-btn">Cancel</button>`) &&
		strings.Contains(sjs, `onclick: () => renameAvatar(a.name, { via: "", info: a, done: (r) => renamedHere(r, a.name) }) }, NAME_WORDS.rename);`) &&
		strings.Contains(body(sjs, "async function renamedHere(r, name) {"), `message(NAME_WORDS.saved(r));`) && !strings.Contains(sjs, `accountNameField("av-name-"`)
	renameOK := c1 == http.StatusOK && ch1.Label == "Juno at Home" && c2 == http.StatusOK && ch2.Label == labels[refA] && ch2.Own == "" &&
		c3 == http.StatusOK && ch3.Label == "Juno at Home" && dup == http.StatusBadRequest && html == http.StatusBadRequest
	r.check("rename and clear from the chip and from Settings", renameOK && pageRename,
		"renamed, cleared back to “Aurora account N”, named again; a name another account has and one with markup refused %v; the chip's right-click Rename (no ✎) and Settings' Rename button, one window %v",
		renameOK, pageRename)

	// 6. Change History: each name given, changed or cleared, with Undo
	// and Redo, worded with the account's default label, never its key.
	w.get("/api/sorting", &h)
	var last app.HistoryEntry
	n, keyShown := 0, 0
	for _, e := range h.Entries {
		if e.Store != "names" {
			continue
		}
		n++
		if last.ID == 0 {
			last = e
		}
		if strings.Contains(e.Name+e.From+e.To, namesKeyA[:8]) || strings.Contains(e.Name, viewers.KeyEnd(namesKeyA)) {
			keyShown++
		}
	}
	undo := w.post("/api/avatars/label/undo", map[string]any{"id": last.ID}, nil)
	w.get("/api/status", &st)
	undone := st.AvatarLabels[namesKeyA] == labels[refA]
	redo := w.post("/api/avatars/label/undo", map[string]any{"id": last.ID, "redo": true}, nil)
	w.get("/api/status", &st)
	redone := st.AvatarLabels[namesKeyA] == "Juno at Home"
	histPage := strings.Contains(page, `<option value="names">Avatar names</option>`) && strings.Contains(ajs, `case "label": return NAME_WORDS.history(e);`) &&
		strings.Contains(ajs, `e.store === "names" ? labelUndo(action, e)`)
	r.check("account names are in Change History with Undo and Redo", n == 4 && keyShown == 0 && last.Name == labels[refA] && undo == http.StatusOK && undone && redo == http.StatusOK && redone && histPage,
		"%d changes, each named “Aurora account N”, no key (%d); undo back to the number %v, redo %v; a filter of their own %v", n, keyShown, undone, redone, histPage)

	// 7. No folder or chat file, and nothing in the archive, changed.
	r.check("no folder or chat file changed by naming", sameButNew(before, tree(base), "Ivy Tamsin.txt") && same(chatsOf(archBefore), chatsOf(tree(data))),
		"the account folders hold only what was put there; %s of the archive compared byte for byte", plural(len(archBefore), "file"))

	// 8. Counts only in the log.
	logMu.Lock()
	logged := logBuf.String()
	logMu.Unlock()
	leaks := 0
	for _, s := range []string{namesKeyA, namesKeyB, namesKeyC, viewers.KeyEnd(namesKeyA), "Juno Lights", "Juno at Home", "Pell Home", base} {
		if strings.Contains(logged, s) {
			leaks++
		}
	}
	return r.check("account names log counts only", leaks == 0 && strings.Contains(logged, "accounts numbered") && strings.Contains(logged, "avatars named"),
		"keys, their ends, names and paths checked, %d in the log", leaks)
}

// chatsOf is an archive's files without the avatar names it keeps for the
// user's other computers (v1.2.0), which naming does change.
func chatsOf(files map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range files {
		if filepath.Base(k) != archive.NamesName {
			out[k] = v
		}
	}
	return out
}

// sameButNew says whether after is before plus files named name, and
// nothing else changed.
func sameButNew(before, after map[string]string, name string) bool {
	for k, v := range before {
		if after[k] != v {
			return false
		}
	}
	for k := range after {
		if _, ok := before[k]; !ok && filepath.Base(k) != name {
			return false
		}
	}
	return true
}

// dateSettingSteps checks v0.23.1's always-available date order: Dates in
// your chats lists every chats folder, always, with what Keepsake decided
// and why; Automatic (the default) changes nothing; Day first and Month
// first re-date only the lines a folder's own chats do not settle, and
// Undo puts them back; fingerprints and the archive never change; and the
// new parts fit 360 px, with a label on every new control.
func (r *run) dateSettingSteps() bool {
	restoreRegion := region.Override(region.Info{})
	defer restoreRegion()

	root := filepath.Join(r.dir, "datesetting")
	settled, unsure := filepath.Join(root, "settled"), filepath.Join(root, "unsure")
	for rel, text := range datesLogs {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
		r.settle(p)
	}
	data, state := filepath.Join(root, "archive"), filepath.Join(root, "state")
	w, err := serve(app.Config{LogRoots: []string{settled, unsure}, DataDir: data, DefaultDataDir: data, StateDir: state, Locked: map[string]string{}})
	if err != nil {
		return r.check("open an install for the date setting", false, "%v", err)
	}
	defer w.close()
	w.a.StartUpdate(true)
	w.idle()
	archiveBefore := tree(data)
	logsBefore := tree(root + string(filepath.Separator) + "settled")

	// snap is every made-up line's date, how it was found, and its
	// fingerprint.
	snap := func() map[string]string {
		out := map[string]string{}
		p, _, err := w.a.Index().Search(context.Background(), "quokkadate", index.Filters{}, 0, 200)
		if err != nil {
			return out
		}
		for _, l := range p.Lines {
			out[l.Text] = l.Day + " " + l.DateSource + " " + l.FP
		}
		return out
	}
	diff := func(a, b map[string]string) (n int, only []string) {
		for k, v := range a {
			if b[k] != v {
				n++
				only = append(only, k)
			}
		}
		return n + len(b) - len(a), only
	}
	set := func(folder, order string) (app.DateOrderChange, int) {
		var ch app.DateOrderChange
		code := w.post("/api/dates/order", map[string]string{"folder": folder, "order": order}, &ch)
		w.idle()
		return ch, code
	}

	// 1. Every folder is listed, always, with why.
	var v app.DatesView
	w.get("/api/dates", &v)
	sf, okS := folderIn(v, settled)
	uf, okU := folderIn(v, unsure)
	sjs, _ := server.WebFile("settings.js")
	ajs, _ := server.WebFile("app.js")
	rd := body(sjs, "function renderDates() {")
	listed := okS && okU && len(v.Folders) == 2 && sf.Why == "files" && uf.Why == "open" &&
		strings.Contains(rd, `$("dates-box").hidden = false;`) && !strings.Contains(rd, "hidden = !folders.length") &&
		strings.Contains(ajs, `if (f.why === "answer") return "You chose this: "`) && strings.Contains(ajs, `if (f.why === "region") return "From your computer's region: "`) &&
		strings.Contains(ajs, `return "Read from your files.";`)
	r.check("Dates in your chats is always shown with a row per folder", listed,
		"%s listed, each saying what Keepsake decided and why (read from your files / not decided yet)", plural(len(v.Folders), "chats folder"))

	// 2. Automatic is no change.
	start := snap()
	ch, code := set(unsure, "auto")
	same1, _ := diff(start, snap())
	set(unsure, "dmy")
	set(unsure, "auto")
	same2, _ := diff(start, snap())
	r.check("Automatic changes nothing", code == http.StatusOK && !ch.Changed && same1 == 0 && same2 == 0 && len(start) == 16,
		"Automatic at first wrote nothing; day first then Automatic again gives back %s exactly (%d differences)", plural(len(start), "line"), same2)

	// 3. Day first and Month first re-date only the ambiguous lines; Undo
	// restores them.
	set(unsure, "dmy")
	n1, only1 := diff(start, snap())
	set(settled, "mdy")
	n2, _ := diff(start, snap())
	w.get("/api/dates", &v)
	sf, _ = folderIn(v, settled)
	uf, _ = folderIn(v, unsure)
	var h app.History
	w.get("/api/sorting", &h)
	var ids []int
	for _, e := range h.Entries {
		if e.Store == "dates" && (e.To == "dmy" || e.To == "mdy") && e.Current {
			ids = append(ids, e.ID)
		}
	}
	for _, id := range ids {
		w.post("/api/dates/undo", map[string]any{"id": id}, nil)
		w.idle()
	}
	n3, _ := diff(start, snap())
	onlyAmbiguous := n1 == 2 && len(only1) == 2 && strings.Contains(strings.Join(only1, "|"), "ambiguous first") && strings.Contains(strings.Join(only1, "|"), "ambiguous later")
	r.check("Day first and Month first re-date only the ambiguous lines, and Undo restores them", onlyAmbiguous && n2 == 2 && sf.Why == "files" && sf.Answer == "mdy" &&
		uf.Why == "answer" && len(ids) == 2 && n3 == 0,
		"day first changed %s (both like 03/04/2026); month first on a folder its chats settle changed none; undo put back all %s",
		plural(n1, "line"), plural(len(start), "line"))

	// 4. Fingerprints and the archive never change; reading again adds no
	// line.
	w.a.StartUpdate(true)
	w.idle()
	st, _ := w.a.Status()
	chunks := func(t map[string]string) map[string]string {
		out := map[string]string{}
		for k, v := range t {
			if strings.Contains(k, "chunk") || strings.HasSuffix(k, ".jsonl.gz") {
				out[k] = v
			}
		}
		return out
	}
	fpSame := true
	for k, v := range start {
		fields := strings.Fields(v)
		now := strings.Fields(snap()[k])
		if len(fields) == 0 || len(now) == 0 || fields[len(fields)-1] != now[len(now)-1] {
			fpSame = false
		}
	}
	archOK := same(chunks(archiveBefore), chunks(tree(data))) && len(chunks(archiveBefore)) > 0 && st.Last != nil && st.Last.LinesAdded == 0 &&
		same(logsBefore, tree(root+string(filepath.Separator)+"settled"))
	r.check("the date setting never changes a fingerprint or the archive", fpSame && archOK,
		"%s' fingerprints the same %v; archive files byte for byte, no line added on reading again, chat logs untouched %v", plural(len(start), "line"), fpSame, archOK)

	// 5. The new parts fit 360 px in every look, are reached by keyboard
	// and say what they are.
	css, _ := server.WebFile("app.css")
	pjs, _ := server.WebFile("picker.js")
	// v0.23.3: the pencil and its rules are gone; a chip on the row wraps
	// by itself.
	newCSS := cssRule(css, "#avatars .seg {") + cssRule(css, ".vp-name {") + cssRule(css, ".key-end {")
	dc := body(sjs, "function dateChoice(f, order, label, i) {")
	fit := strings.Contains(cssRule(css, "#avatars .seg {"), "min-width: 0") && strings.Contains(cssRule(css, "#avatars .seg {"), "overflow-wrap: anywhere") &&
		!strings.Contains(css, ".seg-rename") && !strings.Contains(css, ".seg-acct") &&
		strings.Contains(cssRule(css, ".key-end {"), "overflow-wrap: anywhere") && strings.Contains(cssRule(css, ".date-row .date-choice {"), "flex-wrap: wrap") &&
		!regexp.MustCompile(`(?i)yellow|amber|gold|orange|#f[0-9a-f]c[0-9a-f]0`).MatchString(newCSS) && !regexp.MustCompile(`(?i)width: *[4-9][0-9]{2}px`).MatchString(newCSS)
	labelled := strings.Contains(dc, `"aria-label": label + ": " + DATE_WORDS.choiceTip(f, order)`) && strings.Contains(dc, `type: "button"`) &&
		strings.Contains(body(sjs, "function renderAvatarList(v) {"), `"aria-label": NAME_WORDS.renameLabel(label), "data-tip": NAME_WORDS.renameTip(!!a.account),`) &&
		strings.Contains(body(pjs, "function nameBox(r, i) {"), `"aria-describedby": "vp-name-hint"`)
	return r.check("the new name and date parts fit 360 px and are labelled", fit && labelled,
		"they wrap with no fixed widths, the look's own colours only %v; buttons and boxes reached by keyboard, each with a label %v", fit, labelled)
}
