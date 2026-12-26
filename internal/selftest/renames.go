package selftest

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/url"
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

// The made-up Aurora account of the v0.23.2 steps. Not a real avatar's
// key; it ends in 3ff23, as in the example.
const renameKey = "4e5f6071-8293-4dae-9f10-2b3c4d53ff23"

// hexRun is 16 or more hex digits in a row: a key with its dashes taken
// out, or any other long id.
var hexRun = regexp.MustCompile(`[0-9a-fA-F]{16,}`)

// renameSteps checks v0.23.2: the picker puts an account's folders under
// one heading with one name box; the key's ending ("ending in 3ff23")
// shows AccountEndLen characters, never the whole key, and only where
// there is room; any avatar can be given a name Keepsake shows, from the
// chip, Settings and the bell, and go back to its original name; the
// rules for a name; chat text, exports and filters keep the original;
// Change History words and Undo / Redo for names; the Change History
// button beside the bell on every tab with its tally; avatar on/off
// entries hold no key; and the new parts fit 360 px. Made-up files only,
// in the self-test's own folder.
func (r *run) renameSteps() bool {
	root := filepath.Join(r.dir, "renames")
	base := filepath.Join(root, "base")
	fs := filepath.Join(base, "Firestorm_x64")
	accounts := filepath.Join(base, "Aurora", "AuroraViewer", "config", "accounts")
	write := func(p, text string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
		r.settle(p)
	}
	write(filepath.Join(fs, "bubba_jones343", "Ivy Tamsin.txt"), "[2026/12/05 10:00] Bubba Jones: quokkarename hello\r\n[2026/12/05 10:01] Ivy Tamsin: quokkarename hi\r\n")
	write(filepath.Join(fs, "wren_holloway", "Pell Avery.txt"), "[2026/12/05 11:00] Pell Avery: quokkarenamew yes\r\n")
	write(filepath.Join(accounts, renameKey, "chat_logs", "secondlife", "Juno Brightwell.txt"), "[2026/12/06 10:00] Juno Brightwell: quokkarenamea lights\r\n")
	write(filepath.Join(accounts, renameKey, "chat_logs", "osgrid", "Juno Brightwell.txt"), "[2026/12/06 11:00] Juno Brightwell: quokkarenamea quiet\r\n")

	var logMu sync.Mutex
	var logBuf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(io.MultiWriter(prev, lockedWriter{&logMu, &logBuf}))
	defer log.SetOutput(prev)

	data, state := filepath.Join(root, "archive"), filepath.Join(root, "state")
	cfg := app.Config{LogRoots: []string{fs}, DataDir: data, DefaultDataDir: data, StateDir: state, ViewerBases: []string{base}, Locked: map[string]string{},
		Settings: settings.Settings{AutoUpdate: "off", LogRoots: []string{fs}, LogRootsChosen: true}}
	w, err := serve(cfg)
	if err != nil {
		return r.check("open an install for renaming", false, "%v", err)
	}
	defer w.close()
	w.post("/api/update", map[string]any{}, nil)
	w.idle()
	page, _ := server.WebFile("index.html")
	css, _ := server.WebFile("app.css")
	ajs, _ := server.WebFile("app.js")
	pjs, _ := server.WebFile("picker.js")
	sjs, _ := server.WebFile("settings.js")
	tjs, _ := server.WebFile("travel.js")
	type status struct {
		Changes      int
		AvatarLabels map[string]string
		Accounts     map[string]app.AccountInfo
		NewAvatars   []app.NewAvatar
	}
	var st status

	// 1. The picker's Aurora step: the account's two grid folders are two
	// rows with one group (its ref), drawn under ONE heading with ONE name
	// box; Settings, Chats and Find my chat logs myself group the same way.
	var au app.PickStep
	var auRaw string
	w.get("/api/picker?look=1", nil)
	w.post("/api/picker/look", map[string]string{"viewer": "aurora"}, &au)
	w.post("/api/picker/look", map[string]string{"viewer": "aurora"}, &auRaw)
	groups := map[string]int{}
	for _, row := range au.Rows {
		groups[row.Group]++
	}
	pr := body(pjs, "function pickerRows(st, ticks, changed, prefix, names) {")
	fg := body(ajs, "function folderGroups(rows) {")
	gh := body(ajs, "function groupHead(r, count, id, ...more) {")
	rl := body(sjs, "function renderLogs(v) {")
	grouped := len(au.Rows) == 2 && len(groups) == 1 && groups[viewers.Ref(renameKey)] == 2 &&
		strings.Contains(fg, `const k = r.kind === "folder" && r.group ? r.group : null;`) &&
		strings.Contains(pr, `for (const g of folderGroups(st.rows)) {`) &&
		strings.Contains(pr, `groupHead(r, g.items.length, prefix + "-head-" + i, names && r.account ? nameBox(r, i) : null)`) &&
		strings.Contains(pr, `el("ul", { class: "vp-folders"`) && !strings.Contains(body(pjs, "function nameBox(r, i) {"), "named.has") &&
		strings.Contains(gh, `count > 1 ? el("span", { class: "muted small vp-head-count" }, num(count) + " folders") : null`) &&
		strings.Contains(rl, `folderGroups(f.folders).flatMap((g) => {`) && strings.Contains(rl, `groupHead(r, g.items.length, "logs-head-" + n + "-" + i)`) &&
		strings.Contains(sjs, `pickerRows(st, manual.ticks, manualCanAdd, "manual-r")`) &&
		strings.Contains(page, `Aurora's lists each account once, as a heading`)
	r.check("the picker groups an account's folders under one heading and one box", grouped,
		"%s of one account under one heading, with “2 folders” and one Name this account box; Settings, Chats and Find my chat logs myself group the same way", plural(len(au.Rows), "folder row"))

	// 2. "ending in …": AccountEndLen characters, lower-case, the one
	// number filled into the page; never the whole key.
	end := viewers.KeyEnd(renameKey)
	var served string
	w.get("/", &served)
	endOK := len(au.Rows) == 2 && au.Rows[0].KeyEnd == end && len(end) == viewers.AccountEndLen && strings.HasSuffix(renameKey, end) && end == strings.ToLower(end) &&
		!strings.Contains(auRaw, renameKey) && !hexRun.MatchString(strings.ReplaceAll(auRaw, "-", "")) &&
		strings.Contains(page, `<meta name="account-end-len" content="{{accountEndLen}}">`) &&
		strings.Contains(served, `<meta name="account-end-len" content="`+itoa(viewers.AccountEndLen)+`">`) &&
		strings.Contains(body(ajs, "function keyEnd(end) {"), `return end ? "ending in " + String(end).toLowerCase() : "";`) &&
		strings.Contains(gh, `r.keyEnd ? el("span", { class: "acct-end", id: id + "-end" }, keyEnd(r.keyEnd)) : null`) &&
		strings.Contains(sjs, `el("span", { class: "acct-end", id: "av-end-" + n }, keyEnd(a.keyEnd))`) &&
		strings.Contains(body(ajs, "function renameAvatar(name, opts) {"), `keyEnd(info.keyEnd)`)
	r.check("“ending in” shows the constant's length and never the whole key", endOK,
		"“ending in %s” (%d characters, viewers.AccountEndLen, filled into the page) in the picker's heading, Settings and the Rename window; the whole key in no answer", end, viewers.AccountEndLen)

	// Add the account, so it is read like the Firestorm avatars.
	w.post("/api/picker/add", map[string]any{"viewer": "aurora", "ticked": refs(au.Rows), "unticked": []string{}}, nil)
	w.idle()
	w.get("/api/status", &st)
	startChanges := st.Changes

	// 3. Compact places show the name or label only, the ending in the
	// hover tip: the Your avatar chips, the labels the page gets (filters,
	// the bell, Travel, Calendar), and Change History.
	rd := body(ajs, "function renderAvatars(list) {")
	compact := true
	for _, v := range st.AvatarLabels {
		compact = compact && !strings.Contains(v, end) && !strings.Contains(v, "ending in")
	}
	compact = compact && st.AvatarLabels[renameKey] != "" && strings.Contains(rd, `}, a.label);`) && strings.Contains(rd, `"data-tip": tip,`) &&
		strings.Contains(body(ajs, "const NAME_WORDS"), `chipTip: (label, info) => [label, info.own ? NAME_WORDS.knownAs(info.default) : "", keyEnd(info.keyEnd)]`) &&
		!strings.Contains(tjs, "keyEnd(") && !strings.Contains(body(ajs, "function showAvatarBanner(st) {"), "keyEnd(") &&
		!strings.Contains(body(ajs, "function describe(e) {"), "keyEnd(")
	r.check("compact places show no ending", compact,
		"the Your avatar chips, filters, the bell, Travel, Calendar and Change History say the name or label only; the ending is in the chip's hover tip")

	// 4. Any avatar can be renamed: a Firestorm avatar from the chip's
	// Rename, from Settings and from the bell; the page offers the
	// right-click Rename on every avatar, Settings' Rename button (v0.23.3,
	// in place of the pencil and Settings' box) and the bell's box.
	var c1, c2, c3 app.LabelChange
	code1 := w.post("/api/avatars/label", map[string]string{"ref": "bubba_jones343", "label": "Pretty  Princess", "via": "chip"}, &c1)
	code2 := w.post("/api/avatars/label", map[string]string{"ref": "wren_holloway", "label": "Wren in Bloom", "via": ""}, &c2)
	code3 := w.post("/api/avatars/label", map[string]string{"ref": "wren_holloway", "label": "Wren at Sea", "via": "bell"}, &c3)
	st = status{}
	w.get("/api/status", &st)
	var avs app.AvatarsView
	w.get("/api/avatars", &avs)
	bubba := app.AvatarRow{}
	for _, a := range avs.Avatars {
		if a.Name == "bubba_jones343" {
			bubba = a
		}
	}
	anyOK := code1 == http.StatusOK && c1.Label == "Pretty Princess" && code2 == http.StatusOK && code3 == http.StatusOK && c3.Label == "Wren at Sea" &&
		st.AvatarLabels["bubba_jones343"] == "Pretty Princess" && st.AvatarLabels["wren_holloway"] == "Wren at Sea" &&
		st.Accounts["bubba_jones343"].Own == "Pretty Princess" && st.Accounts["bubba_jones343"].Default == "bubba_jones343" && !st.Accounts["bubba_jones343"].Account &&
		bubba.Label == "Pretty Princess" && bubba.Own == "Pretty Princess" && bubba.Default == "bubba_jones343" && !bubba.Account
	// v0.23.3: no pencil after the chip; Settings' row has one Rename
	// button opening the same window, for every avatar.
	pageAny := strings.Contains(rd, `if (a.name) chip.addEventListener("contextmenu"`) && !strings.Contains(rd, `if (id === "avatars" && a.name) {`) &&
		!strings.Contains(rd, "ACCOUNT_KEY.test(a.name)") &&
		strings.Contains(sjs, `onclick: () => renameAvatar(a.name, { via: "", info: a, done: (r) => renamedHere(r, a.name) }) }, NAME_WORDS.rename);`) &&
		strings.Contains(ajs, `name: { ref: a.name, own: a.own || "", def: a.default || "", account: !!a.account },`) &&
		strings.Contains(ajs, `accountNameField("bell-name-" + n.id, n.name.ref, n.name.own, () => { bell.sig = ""; }, n.name.def, "bell", n.name.account)`) &&
		strings.Contains(ajs, `showAs: "Show this avatar as",`) && strings.Contains(ajs, `box: "Name this account",`) &&
		strings.Contains(ajs, `onlyShows: "Only changes what Keepsake shows. Your chats and files are never changed.",`) &&
		strings.Contains(pjs, `names && r.account ? nameBox(r, i) : null`)
	r.check("any avatar can be renamed from the chip, Settings and the bell", anyOK && pageAny,
		"Firestorm avatars renamed from the chip, Settings and the bell, shown everywhere, the original kept as “known as” (%v); the chip's right-click Rename, Settings' Rename button and the bell's box on every avatar, Name this account for accounts only, the picker's box for accounts only (%v)", anyOK, pageAny)

	// 5. Back to the original name: the window's button sends an empty
	// name; typing the original name, in any case, does the same.
	var back1, back2 app.LabelChange
	b1 := w.post("/api/avatars/label", map[string]string{"ref": "wren_holloway", "label": "", "via": "chip"}, &back1)
	w.post("/api/avatars/label", map[string]string{"ref": "wren_holloway", "label": "Wren at Sea", "via": "chip"}, nil)
	b2 := w.post("/api/avatars/label", map[string]string{"ref": "wren_holloway", "label": "WREN_HOLLOWAY", "via": "chip"}, &back2)
	ren := body(ajs, "function renameAvatar(name, opts) {")
	backOK := b1 == http.StatusOK && back1.Label == "wren_holloway" && back1.Own == "" && b2 == http.StatusOK && back2.Label == "wren_holloway" && back2.Own == "" && back2.Changed &&
		strings.Contains(page, `<button type="button" id="rename-original" class="ghost pill small-btn" data-tip="Show the name from your chat logs again.">Back to the original name</button>`) &&
		strings.Contains(ajs, `$("rename-original").addEventListener("click", () => $("rename").close("original"));`) &&
		strings.Contains(ren, `nameAccount(name, how === "original" ? "" : input.value, via)`) &&
		strings.Contains(ren, `$("rename-known").textContent = [NAME_WORDS.knownAs(def), keyEnd(info.keyEnd)].filter(Boolean).join(", ");`)
	r.check("Back to the original name", backOK,
		"the window's Back to the original name, an empty name and the original name typed again (any case) all show the avatar's own name again, with “known as” beside a given name")

	// 6. Names refused: another avatar's shown name, another avatar's own
	// name, markup, 61 characters, "Aurora account 3".
	refused := 0
	for _, bad := range [][2]string{{"wren_holloway", "pretty princess"}, {"bubba_jones343", "wren_holloway"}, {"bubba_jones343", "<b>Bubba</b>"},
		{"bubba_jones343", strings.Repeat("b", 61)}, {"bubba_jones343", "Aurora account 3"}} {
		if w.post("/api/avatars/label", map[string]string{"ref": bad[0], "label": bad[1], "via": "chip"}, nil) == http.StatusBadRequest {
			refused++
		}
	}
	dup := w.post("/api/avatars/label", map[string]string{"ref": renameKey, "label": "Pretty Princess"}, nil)
	sixty := w.post("/api/avatars/label", map[string]string{"ref": renameKey, "label": strings.Repeat("j", 60)}, nil)
	w.post("/api/avatars/label", map[string]string{"ref": renameKey, "label": ""}, nil)
	r.check("refused names", refused == 5 && dup == http.StatusBadRequest && sixty == http.StatusOK,
		"%d of 5 refused (another avatar's shown name, another avatar's own name, markup, 61 characters, “Aurora account 3”); 60 characters taken", refused)

	// 7. Chat text and exports keep the original: a search's lines and an
	// export's file never hold the name given.
	var search string
	w.get("/api/search?"+url.Values{"q": {"quokkarename"}}.Encode(), &search)
	var csv, md string
	w.get("/api/export?"+url.Values{"scope": {"results"}, "q": {"quokkarename"}, "context": {"0"}, "format": {"csv"}}.Encode(), &csv)
	w.get("/api/export?"+url.Values{"scope": {"results"}, "q": {"quokkarename"}, "context": {"0"}, "format": {"md"}}.Encode(), &md)
	textOK := strings.Contains(search, "Bubba Jones") && strings.Contains(search, `"bubba_jones343"`) && !strings.Contains(search, "Pretty Princess") &&
		strings.Contains(csv, "Bubba Jones") && strings.Contains(md, "Bubba Jones") && !strings.Contains(csv+md, "Pretty Princess")
	r.check("chat text and exports keep the original", textOK,
		"the lines found still say who wrote them as written, and the CSV and Markdown exports never hold the name given")

	// 8. Filtering by a renamed avatar still works: by its id (its own
	// name), as before the name was given; the name given is no id.
	count := func(avatar string) int {
		var n struct{ Total int }
		w.get("/api/count?"+url.Values{"q": {"quokkarename"}, "avatar": {avatar}}.Encode(), &n)
		return n.Total
	}
	byID, byLabel := count("bubba_jones343"), count("Pretty Princess")
	filterOK := byID == 2 && byLabel == 0 && strings.Contains(rd, `onclick: () => { state.avatar = a.name; renderAvatars(state.avatars); avatarChanged(); },`)
	r.check("filtering by a renamed avatar still works", filterOK,
		"%s for “Pretty Princess” by its id, as before; the chip sends the id, never the name shown", plural(byID, "line"))

	// 9. Change History: each name, worded with names (never a key), with
	// Undo and Redo; the filter Avatar names.
	var h app.History
	w.get("/api/sorting", &h)
	var first app.HistoryEntry
	names, keyShown := 0, 0
	for _, e := range h.Entries {
		if e.Store != "names" {
			continue
		}
		names++
		if e.Name == "bubba_jones343" && e.To == "Pretty Princess" && e.From == "" {
			first = e
		}
		if strings.Contains(e.Name+e.From+e.To, renameKey[:8]) || hexRun.MatchString(e.Name) {
			keyShown++
		}
	}
	u := w.post("/api/avatars/label/undo", map[string]any{"id": first.ID}, nil)
	st = status{} // a fresh map: decoding into the old one would keep its keys
	w.get("/api/status", &st)
	undone := st.AvatarLabels["bubba_jones343"] == ""
	rd2 := w.post("/api/avatars/label/undo", map[string]any{"id": first.ID, "redo": true}, nil)
	st = status{}
	w.get("/api/status", &st)
	redone := st.AvatarLabels["bubba_jones343"] == "Pretty Princess"
	histWords := strings.Contains(ajs, `: e.to ? "Renamed “" + e.name + "” to “" + e.to + "”"`) && strings.Contains(page, `<option value="names">Avatar names</option>`) &&
		strings.Contains(ajs, `|| e.store === kind;`) && strings.Contains(ajs, `names: "avatar names "`)
	r.check("Change History wording and Undo / Redo for renames", first.ID > 0 && first.Via == "chip" && keyShown == 0 && u == http.StatusOK && undone && rd2 == http.StatusOK && redone && histWords,
		"%s, each “Renamed “bubba_jones343” to “Pretty Princess”” and the like, no key (%d); undo back to the original %v, redo %v; the filter Avatar names (account names too) %v",
		plural(names, "name change"), keyShown, undone, redone, histWords)

	// 10. The Change History button: beside the bell in the top bar, so on
	// every tab; its words and number follow each new entry, Undo and
	// Redo too; opening Change History does not clear it; Esc and focus.
	w.post("/api/avatars/use", map[string]any{"name": renameKey, "on": false}, nil)
	w.post("/api/avatars/use", map[string]any{"name": renameKey, "on": true}, nil)
	w.idle()
	var before, after status
	w.get("/api/status", &before)
	var h2 app.History
	w.get("/api/sorting", &h2)
	w.get("/api/sorting", &h2)
	w.get("/api/status", &after)
	// Written since the account was added: 3 names (step 4), 3 (step 5),
	// 60 characters taken and cleared (step 6), 1 undo and 1 redo (step
	// 9), and 2 avatar switches.
	wantChanges := startChanges + 3 + 3 + 2 + 2 + 2
	top := page[strings.Index(page, `<header class="top">`):strings.Index(page, `</header>`)]
	btn := top[strings.Index(top, `class="bell-wrap"`):]
	rc := body(ajs, "function renderChanges(n) {")
	oi := body(ajs, "function openInbox(kind) {")
	buttonOK := strings.Contains(btn, `<button type="button" id="history-btn" class="ghost pill bell history-btn" aria-label="Change History, no changes this session" data-tip="Change History, no changes this session">`) &&
		strings.Contains(top, `<div class="top-icons">`) && strings.Contains(ajs, `$("history-btn").addEventListener("click", openInbox);`) &&
		strings.Contains(ajs, `const CHANGES_CLEAR_ON_OPEN = false;`) && strings.Contains(rc, `b.setAttribute("aria-label", words);`) && strings.Contains(rc, `b.setAttribute("data-tip", words);`) &&
		strings.Contains(rc, `c.hidden = shown <= 0;`) && strings.Contains(ajs, `n > 0 ? "Change History, " + (n === 1 ? "1 change" : num(n) + " changes") + " this session" : "Change History, no changes this session"`) &&
		strings.Contains(ajs, `renderChanges(st.changes || 0);`) && strings.Contains(ajs, `if (typeof h.changes === "number") renderChanges(h.changes);`) &&
		strings.Contains(oi, `$("inbox").onclose = () => { if (back && back.focus && document.contains(back)) back.focus(); };`) &&
		strings.Contains(page, `<dialog id="inbox" aria-labelledby="inbox-title" class="wide">`) && strings.Count(page, `<dialog id="inbox"`) == 1
	tallyOK := before.Changes == wantChanges && after.Changes == wantChanges && h2.Changes == wantChanges
	r.check("the Change History button is on every tab, and its tally follows new entries", buttonOK && tallyOK,
		"beside the bell in the top bar, one window for every opener, Esc closes and focus goes back (%v); %s this session, Undo and Redo counted, the same after opening Change History twice (%v)",
		buttonOK, plural(after.Changes, "change"), tallyOK)

	// 11. Avatar on/off entries: the answer names an account by its label,
	// and holds no key and no 16+ hex run; the page words use the label.
	var raw string
	w.get("/api/sorting", &raw)
	var hr struct{ Entries []app.HistoryEntry }
	json.Unmarshal([]byte(raw), &hr)
	switches, hexes := 0, 0
	for _, e := range hr.Entries {
		if e.Store != "avatars" {
			continue
		}
		switches++
		b, _ := json.Marshal(e)
		if hexRun.MatchString(string(b)) || hexRun.MatchString(strings.ReplaceAll(e.Name, "-", "")) || strings.Contains(string(b), renameKey) {
			hexes++
		}
	}
	noHex := switches >= 2 && hexes == 0 && !strings.Contains(raw, renameKey) && !hexRun.MatchString(strings.ReplaceAll(raw, "-", "")) &&
		strings.Contains(body(ajs, "function describe(e) {"), `(e.to === "on" ? YOUR_AVATAR.turnedOn : YOUR_AVATAR.turnedOff)(avLabel(e.name || ""))`)
	r.check("no 16+ hex run on the page for on/off entries", noHex,
		"%s of an Aurora account, named by its label; no key and no run of 16 or more hex digits in Change History's answer (%d)", plural(switches, "switch"), hexes)

	// 12. avatar-labels.json stays readable by v0.21.2 onward: version 2,
	// labels holds the names in effect, numbers kept.
	b, _ := os.ReadFile(filepath.Join(state, "avatar-labels.json"))
	var lf struct {
		Version int               `json:"version"`
		Labels  map[string]string `json:"labels"`
		Numbers map[string]int    `json:"numbers"`
		Entries []struct {
			Key, Name string
		} `json:"entries"`
	}
	fileOK := json.Unmarshal(b, &lf) == nil && lf.Version == 2 && lf.Labels["bubba_jones343"] == "Pretty Princess" && lf.Numbers[renameKey] > 0 && len(lf.Entries) > 0
	for _, e := range lf.Entries {
		fileOK = fileOK && !(viewers.IsAccount(e.Key) && e.Name != "")
	}
	r.check("names are kept in avatar-labels.json, readable by older versions", fileOK,
		"version 2, labels with every name in effect, numbers kept, %s; an account's entry never holds its key twice", plural(len(lf.Entries), "entry"))

	// 13. 360 px: the button is an icon beside the bell, kept with it; the
	// heading, its folders and the Rename window wrap; look colours only.
	newCSS := cssRule(css, ".history-count {") + cssRule(css, ".top-icons {") + cssRule(css, ".vp-head {") + cssRule(css, ".vp-folders {") + cssRule(css, ".acct-end {") + cssRule(css, ".place-list li.vp-group {")
	fits := strings.Contains(cssRule(css, ".top-icons {"), "display: inline-flex") && strings.Contains(cssRule(css, ".top-icons {"), "flex: none") &&
		strings.Contains(cssRule(css, "#status {"), "flex: none; width: 204px;") && strings.Contains(cssRule(css, ".history-count {"), "background: var(--band)") &&
		!strings.Contains(cssRule(css, ".history-count {"), "var(--pink)") && !strings.Contains(cssRule(css, ".history-count {"), "var(--danger)") &&
		strings.Contains(cssRule(css, ".vp-head {"), "flex-wrap: wrap") && strings.Contains(cssRule(css, ".vp-head {"), "min-width: 0") &&
		strings.Contains(cssRule(css, ".acct-end {"), "overflow-wrap: anywhere") && strings.Contains(cssRule(css, ".place-list li.vp-group {"), "overflow-wrap: anywhere") &&
		strings.Contains(css, "#merge, #ask, #rename { width: min(560px, calc(100vw - 32px)); }") && strings.Contains(cssRule(css, ".rename-acts {"), "flex-wrap: wrap") &&
		!regexp.MustCompile(`(?i)yellow|amber|gold|orange|#f[0-9a-f]c[0-9a-f]0`).MatchString(newCSS) && !regexp.MustCompile(`(?i)width: *[4-9][0-9]{2}px`).MatchString(newCSS)
	labelled := strings.Contains(page, `<svg class="bell-icon" viewBox="0 0 24 24" width="20" height="20" aria-hidden="true" focusable="false"><path d="M4.5 12a7.5`) &&
		strings.Contains(page, `<label for="rename-input" id="rename-label" class="small"></label>`) && strings.Contains(page, `<dialog id="rename" aria-labelledby="rename-title" aria-describedby="rename-text">`) &&
		strings.Contains(page, `<span id="history-count" class="history-count" aria-hidden="true" hidden></span>`)
	fitOK := r.check("the new parts fit 360 px and are labelled", fits && labelled,
		"the button an icon kept beside the bell, the heading and its folders wrapping, no fixed widths, the look's own quiet colours (%v); every new control named for screen readers (%v)", fits, labelled)

	// 14. Counts only in the log.
	logMu.Lock()
	logged := logBuf.String()
	logMu.Unlock()
	leaks := 0
	for _, s := range []string{renameKey, end, "Pretty Princess", "Wren at Sea", "Wren in Bloom", "bubba_jones343", base} {
		if strings.Contains(logged, s) {
			leaks++
		}
	}
	return r.check("renames log counts only", leaks == 0 && strings.Contains(logged, "avatars named"),
		"keys, their endings, names given, avatars' own names and paths checked, %d in the log", leaks) && fitOK
}

// itoa is a small whole number in digits.
func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}
