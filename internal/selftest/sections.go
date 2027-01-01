package selftest

import (
	"bytes"
	"encoding/json"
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
)

// settingsSections are the Settings sections that fold (v0.23.3), by
// tab: the short name each has in its ids (h-<k>, sec-<k>, sum-<k>,
// badge-<k>) and in an address (#settings/<tab>/<k>).
var settingsSections = []struct {
	tab  string
	keys []string
}{
	{"chats", []string{"logs", "avatars", "dates", "import", "firestorm", "auto", "search", "sorting"}},
	{"storage", []string{"places", "backup", "parcels", "tidy", "size", "computers", "imports", "danger"}},
	{"look", []string{"display", "rezbanner"}},
	{"troubleshooting", []string{"trouble", "setup", "health"}},
	{"about", []string{"about", "app", "debug"}},
}

// aboutHelp are About's Help boxes, folding already, which sit beside its
// section and follow Open all and Close all.
var aboutHelp = []string{"find-help", "privacy", "why-no-ai", "format-help", "export-help", "picker-help", "avatars-help", "import-help", "parcels-help", "travel-help"}

// sectionLinks are every way into Settings with a section (v0.23.3 item
// B6): the address, and the source file that holds it.
var sectionLinks = []struct{ hash, file string }{
	{"#settings/storage/size", "app.js"},              // the bell: the archive is getting big
	{"#settings/storage/backup", "app.js"},            // the bell: Set up a backup / Back up now
	{"#settings/storage/parcels", "app.js"},           // the bell: the drop-off folder could not be used
	{"#settings/storage/tidy", "app.js"},              // the bell: Tidy archive
	{"#settings/chats/logs", "app.js"},                // the bell: Choose another; the status line's Add one in Settings
	{"#settings/storage/imports", "settings.js"},      // the bell: Show imports
	{"#settings/chats/firestorm", "travel.js"},        // the bell: Travel's Open Settings
	{"#settings/troubleshooting/setup", "welcome.js"}, // leaving the first-run guide
	{"#settings/about/app", "settings.js"},            // the bell: What changed, in a new version
	{"#settings/chats/viewers-look", "index.html"},    // Run setup again's Look for viewers again
}

// sectionSteps checks v0.23.3: the pencil after every avatar chip is gone,
// with Rename on the chip's right-click menu and its tip; Settings' avatar
// rows have one Rename button opening the same window; every Settings
// section on the five tabs folds down to its header like the Help boxes,
// starts folded, says one plain line and shows a quiet badge while
// folded; Open all and Close all; every jump into Settings opens its
// section; a result written in a folded section opens it; the Danger zone
// starts folded every visit; the open sections are kept with the page's
// choices and are no change; keyboard, screen readers, 360 px and the
// three looks; the log counts only. Made-up files only, in the
// self-test's own folder.
func (r *run) sectionSteps() bool {
	root := filepath.Join(r.dir, "sections")
	logs := filepath.Join(root, "logs")
	write := func(p, text string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
		r.settle(p)
	}
	write(filepath.Join(logs, "wren_holloway", "Cobalt Quill.txt"), "[2026/12/10 10:00]  Cobalt Quill: quokkafold the lantern\n")
	write(filepath.Join(logs, "orla_penhallow", "Rowan Ellery.txt"), "[2026/12/10 11:00]  Rowan Ellery: quokkafold the harbour\n")

	var logMu sync.Mutex
	var logBuf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(io.MultiWriter(prev, lockedWriter{&logMu, &logBuf}))
	defer log.SetOutput(prev)

	data, state := filepath.Join(root, "archive"), filepath.Join(root, "state")
	cfg := app.Config{LogRoots: []string{logs}, DataDir: data, DefaultDataDir: data, StateDir: state, Locked: map[string]string{},
		ViewerBases: []string{filepath.Join(root, "no viewers")},
		Settings:    settings.Settings{AutoUpdate: "off", LogRoots: []string{logs}, LogRootsChosen: true}}
	w, err := serve(cfg)
	if err != nil {
		return r.check("open an install for the folding sections", false, "%v", err)
	}
	defer w.close()
	w.post("/api/update", map[string]any{}, nil)
	w.idle()
	page, _ := server.WebFile("index.html")
	css, _ := server.WebFile("app.css")
	ajs, _ := server.WebFile("app.js")
	sjs, _ := server.WebFile("settings.js")
	tjs, _ := server.WebFile("travel.js")
	wjs, _ := server.WebFile("welcome.js")
	files := map[string]string{"index.html": page, "app.js": ajs, "settings.js": sjs, "travel.js": tjs, "welcome.js": wjs}
	var served string
	w.get("/", &served)
	view := between(served, `<div id="view-settings"`, "<!-- The footer")
	rd := body(ajs, "function renderAvatars(list) {")
	ren := body(ajs, "function renameAvatar(name, opts) {")
	ral := body(sjs, "function renderAvatarList(v) {")
	osf := body(sjs, "function openSectionFor(target, how) {")
	heads := body(sjs, "function renderSectionHeads() {")

	// 1. No pencil on any avatar chip: Search, Calendar and Travel's rows
	// are drawn by one function, chips only.
	noPencil := strings.Contains(rd, `for (const id of ["avatars", "cal-avatars", "travel-avatars"]) {`) && strings.Contains(rd, "      box.append(chip);\n") &&
		!strings.Contains(rd, "✎") && !strings.Contains(rd, "seg-rename") && !strings.Contains(rd, "seg-acct") && !strings.Contains(rd, `"av-rename-"`) &&
		!strings.Contains(css, ".seg-rename") && !strings.Contains(served, "seg-rename") && !strings.Contains(between(page, `id="avatars-help-rename"`, "</li>"), "✎")
	r.check("no pencil on any avatar chip on Search, Calendar and Travel", noPencil,
		"the three Your avatar rows are names only, drawn by one function; no pencil, its style or its words left in the page or Help")

	// 2. Right-click > Rename stays on every chip, and its tip says so,
	// with an Aurora account's ending kept; a rename through it works.
	var ch app.LabelChange
	code := w.post("/api/avatars/label", map[string]string{"ref": "orla_penhallow", "label": "Orla by the Sea", "via": "chip"}, &ch)
	rightClick := code == http.StatusOK && ch.Label == "Orla by the Sea" &&
		strings.Contains(rd, `if (a.name) chip.addEventListener("contextmenu", (e) => { e.preventDefault(); openMenu([{ text: NAME_WORDS.rename + "…", tip: NAME_WORDS.renameTip(!!info.account), run: () => renameAvatar(a.name) }], chip, e); });`) &&
		strings.Contains(rd, `const tip = a.name ? NAME_WORDS.chipTip(a.label, info) : YOUR_AVATAR.allTip;`) && strings.Contains(rd, `"data-tip": tip,`) &&
		strings.Contains(ajs, `chipTip: (label, info) => [label, info.own ? NAME_WORDS.knownAs(info.default) : "", keyEnd(info.keyEnd)].filter(Boolean).join(", ") + "\n" + NAME_WORDS.rightClick,`) &&
		strings.Contains(ajs, `rightClick: "Right-click to rename",`)
	r.check("right-click Rename still works and the chip's tip says so", rightClick,
		"Rename… on every chip's right-click menu; the tip is the name, “known as …” and an account's “ending in …”, then “Right-click to rename” on a line of its own; a rename from a chip saved")

	// 3. Settings' avatar rows: the name, the small print, the switch and
	// ONE Rename button, which opens the same window with the same rules,
	// beside Also known as… (v1.2.3).
	var cs app.LabelChange
	codeS := w.post("/api/avatars/label", map[string]string{"ref": "wren_holloway", "label": "Wren in Bloom", "via": ""}, &cs)
	var avs app.AvatarsView
	w.get("/api/avatars", &avs)
	known := false
	for _, a := range avs.Avatars {
		known = known || (a.Name == "wren_holloway" && a.Own == "Wren in Bloom" && a.Default == "wren_holloway")
	}
	rows := codeS == http.StatusOK && cs.Label == "Wren in Bloom" && known &&
		strings.Count(ral, "NAME_WORDS.rename);") == 1 && strings.Count(ral, `el("button"`) == 2 &&
		strings.Contains(ral, "onclick: () => openOwnNames(a) }, OWN_NAMES.button)") && // Also known as… (v1.2.3)
		strings.Contains(ral, `onclick: () => renameAvatar(a.name, { via: "", info: a, done: (r) => renamedHere(r, a.name) }) }, NAME_WORDS.rename);`) &&
		strings.Contains(ral, `" Use this avatar"`) && strings.Contains(ral, `NAME_WORDS.knownAs(a.default)`) &&
		!strings.Contains(ral, "accountNameField(") && !strings.Contains(ral, "acct-name") &&
		strings.Contains(ren, `$("rename-title").textContent = NAME_WORDS.renameTitle(account);`) && strings.Contains(ren, `$("rename-hint").textContent = NAME_WORDS.rules(def);`) &&
		strings.Contains(ajs, `renameTitle: (account) => account ? "Name this account" : "Show this avatar as",`) &&
		strings.Contains(ajs, `accountNameField("bell-name-" + n.id`) // the bell's box stays
	r.check("Settings avatar rows: name, switch and one Rename button", rows,
		"each row: its name, “known as …” when renamed, Use this avatar, Also known as… and one Rename button opening the Rename window (Name this account or Show this avatar as, the same rules); saved from Settings, the bell's box kept")

	// 4. Every section on the five tabs folds and starts folded: a
	// <details> inside its card, the h2 in the summary row.
	folds, keys := 0, 0
	for _, tb := range settingsSections {
		panel := panelOf(view, tb.tab)
		for _, k := range tb.keys {
			keys++
			sec := between(panel, `aria-labelledby="h-`+k+`"`, "\n    </section>")
			if strings.Contains(sec, "\n      <details class=\"sec\" id=\"sec-"+k+"\">\n      <summary class=\"sec-head\"><h2 id=\"h-"+k+"\"") &&
				strings.HasSuffix(sec, "\n      </details>") && strings.Contains(panel, `<section class="card-box set-sec`) {
				folds++
			}
		}
	}
	openOnes := regexp.MustCompile(`<details class="sec"[^>]* open`).FindAllString(view, -1)
	helpOpen := 0
	for _, h := range aboutHelp {
		if strings.Contains(between(view, `<details id="`+h+`"`, ">"), "open") {
			helpOpen++
		}
	}
	inner := true
	for _, d := range [][2]string{{"logs", "firestorm-help"}, {"sorting", "computers-adv"}, {"backup", "restore-help"}, {"tidy", "tidy-help"}} {
		inner = inner && strings.Contains(between(view, `<details class="sec" id="sec-`+d[0]+`">`, "\n    </section>"), `<details id="`+d[1]+`" class="help-box">`)
	}
	allH2 := strings.Count(view, `<h2 id="h-`) == strings.Count(view, `<summary class="sec-head"><h2 id="h-`)
	r.check("every Settings section on all five tabs folds and starts folded", folds == keys && keys == 24 && len(openOnes) == 0 && helpOpen == 0 && inner && allH2,
		"%d of %d sections fold (a details in its card, its h2 in the summary row), none open in the page, About's %d Help boxes folded too; the boxes inside a section stay as they were (%v)",
		folds, keys, len(aboutHelp), inner)

	// 5. Each folded section's one line: from counts and settings, put on
	// the page as text; no key, path, name or chat line is read for it.
	sums, entries := 0, 0
	for _, tb := range settingsSections {
		for _, k := range tb.keys {
			if strings.Contains(view, `<span class="sec-sum" id="sum-`+k+`">`) {
				sums++
			}
			if k == "about" || strings.Contains(heads, "\n    "+k+": { sum: ") {
				entries++
			}
		}
	}
	// The two folders the lines look at, Firestorm's own and the backup
	// folder, are only asked whether there is one ("!!f.path",
	// "!!b.folder"), never shown. The two lists of names below feed only
	// the warnings inside an open section (v0.99.7).
	words := strings.NewReplacer("!!f.path", "", "!!b.folder", "", "W.folder", "",
		"const gone = logs.filter((l) => !l.exists).map((l) => shownPath(l.path));", "",
		"const newAvatars = avatars.filter((a) => a.new).map((a) => a.label || avLabel(a.name));", "").Replace(heads + body(sjs, "const SECTION_WORDS = Object.freeze({"))
	forbidden := len(regexp.MustCompile(`\.(path|ref|name|sample|folder|text|sub|label)\b|keyEnd|innerHTML`).FindAllString(words, -1))
	oneLine := sums == 24 && entries == 24 && forbidden == 0 && strings.Contains(heads, `if (sum) sum.textContent = h.sum || "";`) && strings.Contains(heads, `const what = now.map((x) => x.what).join(", ");`) &&
		strings.Contains(view, `<span class="sec-sum" id="sum-about">Version `) && strings.Contains(sjs, `logs: (viewers, folders) => folders ? SECTION_WORDS.count(viewers, "viewer", "viewers") + ", " + SECTION_WORDS.count(folders, "folder", "folders")`) &&
		strings.Contains(sjs, `danger: "Be careful in here",`) && strings.Contains(cssRule(css, ".sec-sum {"), "overflow-wrap: anywhere")
	r.check("each folded section shows a one-line summary, no key, no path", oneLine,
		"%d of 24 summary lines, each filled as text from counts and settings (“2 viewers, 3 folders”, “Not set up”, “Be careful in here”…); %d uses of a path, key, name or chat text", sums, forbidden)

	// 6. Something waiting shows a quiet badge on its folded section: a
	// new avatar folder (made up here) and no backup yet.
	write(filepath.Join(logs, "ivy_tamsin", "Pell Avery.txt"), "[2026/12/11 10:00]  Pell Avery: quokkafold hello\n")
	w.post("/api/update", map[string]any{}, nil)
	w.idle()
	var sv app.SettingsView
	w.get("/api/settings", &sv)
	newAv := false
	for _, a := range sv.Avatars.Avatars {
		newAv = newAv || (a.Name == "ivy_tamsin" && a.New)
	}
	badgeCSS := cssRule(css, ".badge.sec-badge {")
	badges := newAv && sv.Backup.Due && sv.Lines > 0 &&
		strings.Contains(heads, `fresh: [newAvatars.length ? { what: W.avatar.what, says: W.avatar.says(newAvatars) } : null] },`) &&
		strings.Contains(heads, `backup: { sum: W.backup(!!b.folder, b.last), check: [b.due && v.lines > 0 ? {`) &&
		strings.Contains(heads, `badge.hidden = !now.length;`) && strings.Contains(sjs, `newBadge: (what) => "New: " + what,`) && strings.Contains(sjs, `checkBadge: (what) => "Check: " + what,`) &&
		strings.Contains(sjs, `backupDue: { none: "no backup yet",`) && strings.Contains(sjs, `avatar: { what: "avatar found",`) &&
		strings.Contains(css, ".sec-sum:empty, .sec[open] > .sec-head .sec-sum, .sec[open] > .sec-head .sec-badge { display: none; }") &&
		strings.Contains(badgeCSS, "background: var(--band)") && !regexp.MustCompile(`var\(--(pink|danger|attn|warn)`).MatchString(badgeCSS) &&
		!regexp.MustCompile(`(?i)yellow|amber|gold|orange`).MatchString(badgeCSS)
	r.check("a folded section with something waiting shows a quiet badge", badges,
		"a new avatar folder gives Your avatars “New: avatar found”, no backup gives Keep your originals “Check: no backup yet”, both while folded, in the look's band colour (not the bell's pink, nothing yellow)")

	// 6b (v0.99.7). A badge is a button that opens its section at its
	// warning, and the warning is the first thing in the section.
	buttons, tops, warned := strings.Count(view, `class="badge sec-badge"`), 0, 0
	for _, k := range []string{"logs", "avatars", "dates", "firestorm", "backup", "parcels", "tidy", "size", "health"} {
		sec := between(view, `<details class="sec" id="sec-`+k+`">`, "\n    </section>")
		if i := strings.Index(sec, "</summary>"); i > 0 && strings.HasPrefix(strings.TrimSpace(sec[i+len("</summary>"):]), `<div id="warn-`+k+`" class="note sec-warn"`) {
			tops++
		}
		if regexp.MustCompile(`(?m)^    ` + k + `: \{[^\n]*\n?[^\n]*(check|fresh): \[`).MatchString(heads) {
			warned++
		}
	}
	open := body(sjs, "function openBadge(k) {")
	plain := strings.Count(view, `<button type="button" class="badge sec-badge" id="badge-`)
	r.check("a badge opens its section at the warning, which is at the top", buttons == 24 && plain == 24 && tops == 9 && warned == 9 &&
		strings.Contains(open, `openSectionFor("sec-" + k, { focus: at && !at.hidden ? at : true });`) && strings.Contains(sjs, "openBadge("),
		"%d of 24 badges are buttons; %d of the 9 sections that can show one have the warning first, and %d fill it", plain, tops, warned)

	// 7. Open all and Close all at the top of every tab.
	bars := 0
	for _, tb := range settingsSections {
		panel := panelOf(view, tb.tab)
		bar := between(panel, `<div class="sec-all"`, "</div>")
		if strings.HasPrefix(strings.TrimSpace(panel[strings.Index(panel, ">")+1:]), `<div class="sec-all" role="group"`) &&
			strings.Contains(bar, `<button type="button" class="link small" id="open-all-`+tb.tab+`" data-all="open" aria-label="Open all sections on `) &&
			strings.Contains(bar, `<button type="button" class="link small" id="close-all-`+tb.tab+`" data-all="close" aria-label="Close all sections on `) {
			bars++
		}
	}
	allWired := strings.Contains(sjs, `for (const b of document.querySelectorAll(".sec-all [data-all]")) {`) &&
		strings.Contains(sjs, `for (const d of panelSections(b.closest(".tab-panel"))) d.open = open;`) &&
		strings.Contains(sjs, `return [...panel.querySelectorAll(":scope > section.set-sec > details.sec, :scope > details.help-box")];`)
	r.check("Open all and Close all on every Settings tab", bars == 5 && allWired,
		"%d of 5 tabs open with Open all and Close all, plain labelled buttons, for that tab's sections (on About, its Help boxes too)", bars)

	// 8. Every way into Settings with a target opens its section: the
	// addresses below, #firestorm, the Help links and the Rename window.
	linked := 0
	for _, l := range sectionLinks {
		parts := strings.Split(l.hash, "/")
		target := parts[2]
		exists := strings.Contains(view, `id="sec-`+target+`"`) || strings.Contains(view, `id="`+target+`"`)
		if exists && strings.Contains(files[l.file], l.hash+`"`) {
			linked++
		}
	}
	showView := body(ajs, "function showView() {")
	helpers := strings.Contains(showView, `const [view, tab, section] = location.hash.slice(1).split("/");`) &&
		strings.Contains(showView, `showSettingsTab(tab || null, help, section || null);`) &&
		strings.Contains(body(sjs, "function showSettingsTab(tab, help, section) {"), `if (target) openSectionFor(target, { focus: true, again: true });`) &&
		strings.Contains(body(sjs, "function showSettingsTab(tab, help, section) {"), `openSectionFor("firestorm-help", { focus: true, again: true });`) &&
		strings.Contains(sjs, `openSectionFor("privacy", { focus: $("h-privacy") });`) && strings.Contains(sjs, `whenSettingsShown(() => openSectionFor("avatars-help", { focus: true }));`) &&
		strings.Contains(sjs, `const t = $(id) || $("format-help");`) && strings.Contains(ajs, `whenSettingsShown(() => openSectionFor("export-help", { focus: true }));`) &&
		strings.Contains(osf, `for (let d = t.closest("details"); d; d = d.parentElement ? d.parentElement.closest("details") : null) d.open = true;`) &&
		strings.Contains(osf, `if (panel && panel.hidden && TABS.includes(tab)) selectTab(tab, !!how.save);`)
	// No jump into Settings goes around the helper: the only scrolls left
	// in settings.js are the helper's, the message line's and, in their own
	// windows, the format copy's, the two reading boxes' and the add
	// problem's (v0.99.3); Settings' Help boxes are opened only by it
	// (and the nearby warning, which opens the Firestorm help in place).
	scrolls := strings.Count(sjs, "scrollIntoView(")
	opens := regexp.MustCompile(`\$\("[a-z-]+"\)\.open = true`).FindAllString(sjs+ajs, -1)
	r.check("every deep link into Settings opens its section", linked == len(sectionLinks) && helpers && scrolls == 6 && len(opens) == 1,
		"%d of %d addresses (%s) name a section or control that is there, plus #firestorm, Your privacy, More about avatars, the format and export help, all through openSectionFor (%v); besides its own, %d scrolls (the message line, four inside windows) and %d direct open (the nearby warning's Firestorm help, in place)",
		linked, len(sectionLinks), linkList(), helpers, scrolls-1, len(opens))

	// 9. A result written in a folded section opens it; the message line
	// sits above every section, so it is never folded away.
	msgAt := strings.Index(view, `<p id="set-msg"`)
	firstSec := strings.Index(view, `<section class="card-box set-sec`)
	messages := msgAt > 0 && msgAt < firstSec && !strings.Contains(between(view, `<details class="sec"`, `<p id="set-msg"`), "set-msg") &&
		strings.Contains(sjs, `openSectionFor("check-result", { scroll: false });`) &&
		strings.Contains(body(sjs, "async function renamedHere(r, name) {"), `message(NAME_WORDS.saved(r));`)
	r.check("a message from a folded section opens it", messages,
		"the line for good news sits above every section; a health check's result written in its section opens it; a name saved from a row is said at the top")

	// 10. The Danger zone starts folded every visit and is never kept
	// open: coming into Settings folds it, and the server drops it.
	var pg app.PageState
	codeD := w.post("/api/page", map[string]any{"settingsOpen": []string{"sec-danger", "sec-backup"}}, &pg)
	danger := codeD == http.StatusOK && len(pg.SettingsOpen) == 1 && pg.SettingsOpen[0] == "sec-backup" &&
		strings.Contains(sjs, `const SEC = Object.freeze({ danger: "sec-danger" });`) &&
		strings.Contains(body(sjs, "function settingsEntered() {"), `if (d) d.open = false;`) &&
		strings.Contains(showView, `if (settings && !wasSettings && window.settingsEntered) settingsEntered();`) &&
		strings.Contains(sjs, `if (keep.has(d.id) && d.id !== SEC.danger) d.open = true;`) &&
		strings.Contains(sjs, `return allSections().filter((d) => d.open && d.id !== SEC.danger).map((d) => d.id);`)
	r.check("the Danger zone starts folded every visit", danger,
		"folded each time Settings is opened from another view, never kept open by the page or the server (asked to keep it, the server kept only the other section)")

	// 11. Open sections are kept with the page's other choices: the
	// settings file, through /api/page; no change in Change History.
	var before, after struct{ Changes int }
	w.get("/api/status", &before)
	var kept app.PageState
	codeK := w.post("/api/page", map[string]any{"settingsOpen": []string{"sec-logs", "privacy", "sec-logs"}}, &kept)
	var again app.PageState
	w.get("/api/page", &again)
	w.get("/api/status", &after)
	b, _ := os.ReadFile(filepath.Join(state, settings.FileName))
	var file struct {
		SettingsOpen []string `json:"settingsOpen"`
	}
	json.Unmarshal(b, &file)
	refused := 0
	for _, bad := range [][]string{{"../settings"}, {"Sec-Logs"}, {"sec logs"}, make([]string, 41)} {
		if bad[0] == "" {
			for i := range bad {
				bad[i] = "sec-x"
			}
		}
		if w.post("/api/page", map[string]any{"settingsOpen": bad}, nil) == http.StatusBadRequest {
			refused++
		}
	}
	keptOK := codeK == http.StatusOK && strings.Join(kept.SettingsOpen, ",") == "privacy,sec-logs" && strings.Join(again.SettingsOpen, ",") == "privacy,sec-logs" &&
		strings.Join(file.SettingsOpen, ",") == "privacy,sec-logs" && before.Changes == after.Changes && refused == 4 &&
		strings.Contains(ajs, `if (window.applyOpenSections) applyOpenSections(page.settingsOpen);`) &&
		strings.Contains(sjs, `body: JSON.stringify({ settingsOpen: openIds() })`) && strings.Contains(sjs, `if (!secState.loaded) { secState.early = true; return; }`)
	r.check("open sections are kept with the page's choices", keptOK,
		"kept in the settings file through /api/page, read back the same, once each; %d of 4 bad lists refused; no Change History entry (%d before, %d after)", refused, before.Changes, after.Changes)

	// 12. Keyboard and screen readers: a real summary (Tab, Enter, Space,
	// its open state given by the browser), the h2 kept, a focus ring;
	// a jump puts the keyboard on the section's header.
	keyboard := !strings.Contains(view, `<summary class="sec-head" tabindex`) && !strings.Contains(view, `<summary class="sec-head" role`) &&
		!strings.Contains(between(view, `<summary class="sec-head">`, "</summary>"), "aria-expanded") &&
		strings.Contains(css, ".sec-head:focus-visible { outline: 2px solid var(--rose); outline-offset: 4px; }") &&
		strings.Contains(osf, `const f = how.focus === true ? (t.matches("details") ? t.querySelector(":scope > summary") : t) : how.focus;`) &&
		strings.Contains(osf, `if (f && f.focus) f.focus({ preventScroll: true });`) &&
		strings.Contains(ren, `if (back && back.focus && document.contains(back)) back.focus();`) &&
		strings.Contains(body(sjs, "async function renamedHere(r, name) {"), "again.focus();") &&
		strings.Count(view, `<summary class="sec-head"><h2 id="h-`) == 24
	r.check("section headers work by keyboard and screen reader", keyboard,
		"each header a summary (Tab, Enter and Space; open or closed told by the browser), its h2 kept for screen readers, a focus ring; a jump moves the keyboard to the header; the Rename window gives focus back as before")

	// 13. 360 px and the three looks: the header wraps, nothing has a
	// fixed width, the colours are the look's own, and nothing moves.
	newCSS := cssRule(css, ".sec-head {") + cssRule(css, ".sec-head::before {") + cssRule(css, ".sec-head h2, .card-box .sec-head h2 {") + cssRule(css, ".sec-sum {") +
		cssRule(css, ".badge.sec-badge {") + cssRule(css, ".sec-all {") + cssRule(css, ".help-box > summary::before {")
	looks := 0
	for _, l := range []string{":root {", `:root[data-look="light"] {`, `:root[data-look="katara"] {`} {
		rule := cssRule(css, l)
		if strings.Contains(rule, "--rose:") && strings.Contains(rule, "--band:") && strings.Contains(rule, "--field-line:") {
			looks++
		}
	}
	fits := strings.Contains(cssRule(css, ".sec-head {"), "grid-template-columns: 1.2em minmax(0, 1fr) auto;") &&
		strings.Contains(cssRule(css, ".sec-head h2, .card-box .sec-head h2 {"), "overflow-wrap: anywhere") && strings.Contains(cssRule(css, ".sec-all {"), "flex-wrap: wrap") &&
		strings.Contains(body(sjs, "function scrollToSection(t) {"), `getComputedStyle(head).position === "sticky"`) &&
		!regexp.MustCompile(`(?i)yellow|amber|gold|orange|#[0-9a-f]{3,6}\b`).MatchString(newCSS) && !regexp.MustCompile(`(?i)width: *[4-9][0-9]{2}px`).MatchString(newCSS) &&
		!strings.Contains(newCSS, "transition") && !strings.Contains(newCSS, "animation")
	r.check("the folding sections fit 360 px in all three looks", fits && looks == 3,
		"the header a grid that wraps, no fixed widths, a jump clear of the sticky header however tall; only the look's own colours, in %d of 3 looks; no motion", looks)

	// 14. Counts only in the log: nothing about the sections, the names
	// given or the folders.
	logMu.Lock()
	logged := logBuf.String()
	logMu.Unlock()
	leaks := 0
	for _, s := range []string{"sec-logs", "sec-backup", "sec-danger", "privacy", "settingsOpen", "Orla by the Sea", "Wren in Bloom", "ivy_tamsin", logs} {
		if strings.Contains(logged, s) {
			leaks++
		}
	}
	return r.check("folding sections log counts only", leaks == 0,
		"section ids, names given, avatars' folders and paths checked: %d in the log", leaks)
}

// panelOf is one Settings tab's panel in the page, up to the next tab's.
func panelOf(view, tab string) string {
	i := strings.Index(view, `<div id="panel-`+tab+`"`)
	if i < 0 {
		return ""
	}
	p := view[i:]
	if j := strings.Index(p[1:], `<div id="panel-`); j >= 0 {
		return p[:j+1]
	}
	return p
}

// linkList names the addresses checked, for the report.
func linkList() string {
	out := make([]string, len(sectionLinks))
	for i, l := range sectionLinks {
		out[i] = strings.TrimPrefix(l.hash, "#settings/")
	}
	return strings.Join(out, ", ")
}
