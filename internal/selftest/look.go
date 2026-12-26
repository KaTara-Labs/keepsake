package selftest

import (
	"fmt"
	"html"
	"path/filepath"
	"strings"

	"keepsake/internal/app"
	"keepsake/internal/brand"
	"keepsake/internal/server"
	"keepsake/internal/settings"
	"keepsake/internal/version"
)

// lookSteps checks the app-wide look of v0.22.0 (T approved it in a
// mockup): the header with the brand's round seal, the website's
// atmosphere with flat lists, the quiet watermark in empty panels, the
// slim footer, the grimlins' waiting lines (only with real counts) and
// the small fixes from the v0.21.2 run. The page is read as written and
// as the server sends it; nothing is drawn, so sizes on screen are checked
// by hand (see the report for the code request).
func (r *run) lookSteps() {
	f := lookFiles()
	r.headerStep(f)
	r.atmosphereStep(f)
	r.watermarkStep(f)
	r.footerStep(f)
	r.grimlinsStep(f)
	r.privacyStep(f)
	r.bellLabelStep(f)
	r.folderHintStep(f)
}

// webFiles are the page's files as written.
type webFiles struct{ page, css, ajs, sjs string }

func lookFiles() webFiles {
	page, _ := server.WebFile("index.html")
	css, _ := server.WebFile("app.css")
	ajs, _ := server.WebFile("app.js")
	sjs, _ := server.WebFile("settings.js")
	return webFiles{page, css, ajs, sjs}
}

// served is the page as the server sends it, with the brand's words
// filled in.
func (r *run) served(name string) string {
	root := filepath.Join(r.dir, name)
	w, err := serve(app.Config{DataDir: filepath.Join(root, "archive"), StateDir: filepath.Join(root, "state"),
		Settings: settings.Settings{AutoUpdate: "off"}, ViewerBases: []string{filepath.Join(root, "no viewers")}})
	if err != nil {
		return ""
	}
	defer w.close()
	out := ""
	w.get("/", &out)
	return out
}

// headerStep: the header shows the round seal (art.png) at 54px with a
// glow in the look's pink and a two-line wordmark from the brand folder,
// not the small "KS" tile (logo.png, the exe's icon only); the Welcome
// guide's mark is the seal too.
func (r *run) headerStep(f webFiles) {
	in := brand.Get()
	page := r.served("look-header")
	head := between(page, `<header class="top">`, "</header>")
	ok := 0
	for _, good := range []bool{
		strings.Contains(head, `<img class="seal" src="/brand/art.png" width="54" height="54" alt="">`),
		strings.Contains(head, `<span class="brand-name">`+html.EscapeString(in.ShortName)+`</span><span class="brand-by">by `+html.EscapeString(in.Company)+`</span>`),
		!strings.Contains(page, "/brand/logo.png") && !strings.Contains(f.page, "/brand/logo.png"),
		strings.Contains(f.page, `<img class="welcome-mark" src="/brand/art.png"`),
		strings.Contains(f.css, ".brand .seal {\n  width: 54px; height: 54px;") &&
			strings.Contains(f.css, "filter: drop-shadow(0 0 12px color-mix(in srgb, var(--pink) 28%, transparent));"),
		strings.Contains(f.css, ".brand-name { font: 400 27px/1 var(--serif);") && strings.Contains(f.css, ".brand-by { font-size: 10.5px;"),
		strings.Contains(f.css, "min-height: 76px; padding: 11px 40px;"),
		strings.Contains(f.css, ".nav a.active {\n  color: var(--rose); background: var(--accent-bg);"),
		// The ids, words and labels tests and screen readers use are kept.
		strings.Contains(head, `id="nav-search" class="active" aria-current="page" data-tip="`) && strings.Contains(head, `id="bell"`) &&
			strings.Contains(head, `id="update"`) && strings.Contains(head, `id="status"`) && strings.Contains(head, `data-tip="About `+html.EscapeString(in.Name)+`"`),
	} {
		if good {
			ok++
		}
	}
	r.check("the header shows the round seal, not the small tile", page != "" && ok == 9,
		"%d of 9 (the seal at 54px with the pink glow, the name and \"by\" the company from the brand folder, no logo tile anywhere in the page, the guide's mark, the 76px bar, pill links, the ids kept); official pictures %v",
		ok, brand.Official)
}

// lookBlocks are the three looks' colour blocks in app.css.
var lookBlocks = []string{":root {", `:root[data-look="light"] {`, `:root[data-look="katara"] {`}

// atmosphereStep: the website's atmosphere in every look (two soft glows
// on the page, panels of translucent glass on a hairline with soft
// corners and no heavy shadow), lists that are flat with a divider and
// only the picked row glowing, and pill buttons with the accent's glow.
func (r *run) atmosphereStep(f webFiles) {
	looks := 0
	for _, from := range lookBlocks {
		b := between(f.css, from, "color-scheme:")
		if strings.Contains(b, "--glow:") && strings.Contains(b, "--glow2:") && strings.Contains(b, "--glass: rgba(") && strings.Contains(b, "--pick-bg: rgba(") {
			looks++
		}
	}
	rule := func(sel string) string { return between(f.css, "\n"+sel+" {", "}") }
	glass := 0
	for _, sel := range []string{".card-box", ".pane", ".people-box", ".cal-card", ".job", ".help-box", ".tr-rows"} {
		if b := rule(sel); strings.Contains(b, "var(--glass)") && strings.Contains(b, "var(--card-line)") && !strings.Contains(b, "box-shadow") {
			glass++
		}
	}
	ok := 0
	for _, good := range []bool{
		looks == 3,
		strings.Contains(f.css, "background: radial-gradient(ellipse at 12% 0%, var(--glow) 0%, transparent 42%), radial-gradient(ellipse at 92% 18%, var(--glow2) 0%, transparent 40%), var(--bg);"),
		strings.Contains(f.css, "background: radial-gradient(ellipse at 12% 0%, #193251 0%, transparent 42%), radial-gradient(ellipse at 92% 18%, #341c45 0%, transparent 40%), var(--bg);"),
		glass == 7,
		strings.Contains(rule(".card-box"), "border-radius: 22px;") && strings.Contains(rule(".pane"), "border-radius: 22px;"),
		strings.Contains(rule(".card"), "border: 0; background: transparent;") && strings.Contains(f.css, ".card + .card::before, .person-row + .person-row::before {"),
		strings.Contains(f.css, ".card[aria-current=\"true\"], .person[aria-pressed=\"true\"] {\n  background: var(--pick-bg);"),
		!strings.Contains(rule(".place-list li"), "border: 1px solid") && !strings.Contains(rule(".inbox-entry"), "border: 1px solid") && !strings.Contains(rule(".tr-row"), "border: 1px solid"),
		strings.Contains(rule(".primary"), "box-shadow: 0 0 24px color-mix(in srgb, var(--rose) 22%, transparent);"),
		strings.Contains(f.css, "#update {\n  min-height: 44px; padding: 0 22px; border-color: var(--rose); background: var(--accent-bg);"),
		!strings.Contains(rule(".welcome-card"), "box-shadow"),
	} {
		if good {
			ok++
		}
	}
	r.check("the website's atmosphere and flat lists", ok == 11,
		"%d of 11 (two glows in each of %d looks, %d of 7 panels glass on a hairline with no shadow, 22px big panels, rows flat with a divider, only the picked row glows, no card round Settings, history or trip rows, pill buttons with the accent's glow)", ok, looks, glass)
}

// watermarkStep: with nothing picked, the right panel shows the brand's
// seal as a centred, faint watermark that fills the panel and scales with
// it, with "Read in context" and the app's own words above it; the other
// empty states have the same quiet seal and keep their words.
func (r *run) watermarkStep(f webFiles) {
	pane := between(f.page, `<div id="pane-empty" class="pane-empty">`, "\n      </div>\n")
	mark := between(f.css, ".pane-mark, .empty-art {", "}")
	// Where the seal lands in a panel at two sizes, as the rule draws it:
	// padding in percent is a share of the width on every side, and
	// contain keeps it square and whole.
	fits := func(w, h float64) (side, left, top float64) {
		pad := .06 * w
		side = min(w-2*pad, h-2*pad)
		return side, (w - side) / 2, (h - side) / 2
	}
	wide, wl, wt := fits(1040, 700)
	narrow, nl, nt := fits(328, 360)
	centred := wl == 1040-wl-wide && wt == 700-wt-wide && nl == 328-nl-narrow && nt == 360-nt-narrow
	ok := 0
	for _, good := range []bool{
		strings.Contains(pane, `<img class="pane-mark" src="/brand/art.png" width="400" height="400" alt="" aria-hidden="true">`),
		strings.Contains(pane, `<p class="eyebrow" id="pane-empty-eyebrow">Read in context</p>`),
		strings.Contains(pane, `<p class="serif" id="pane-empty-title">Pick a result to read it in context.</p>`) &&
			strings.Contains(pane, `<p class="muted small" id="pane-empty-text">You will see the conversation around it and the original log file and line it came from.</p>`),
		strings.Contains(mark, "position: absolute; inset: 0; width: 100%; height: 100%; max-width: none; padding: 6%; box-sizing: border-box;") &&
			strings.Contains(mark, "object-fit: contain; object-position: center; opacity: .11; pointer-events: none;"),
		strings.Contains(f.css, "min-height: min(68vh, 700px);\n  padding: 48px 28px; text-align: center; overflow: hidden;") && strings.Contains(f.css, ".pane-empty { min-height: 360px;"),
		centred && wide > 560 && narrow > 280,
		strings.Contains(f.page, `<img class="empty-art" src="/brand/art.png" width="400" height="400" alt="" aria-hidden="true">`) &&
			strings.Contains(f.page, `<h2 id="empty-title" class="serif"></h2>`),
		strings.Contains(f.css, `background: url("/brand/art.png") center / contain no-repeat;`) && strings.Contains(f.css, ".tr-empty { position: relative; isolation: isolate;"),
		strings.Contains(f.css, ".pane-empty-words .eyebrow { color: var(--accent-ink); }") && strings.Contains(f.css, ".empty .muted { color: var(--text); }"),
	} {
		if good {
			ok++
		}
	}
	r.check("the empty panels show the seal as a centred watermark", ok == 9,
		"%d of 9 (the seal behind \"Read in context\" and the app's own words, the 6%% rule at .11, a panel as tall as the friends list, centred %v and filling %.0fpx of a 1040x700 panel and %.0fpx of a 328x360 one, the same seal in the other empty states, words in the body text over it)",
		ok, centred, wide, narrow)
}

// footerStep: a slim footer fixed at the bottom on a hairline, with the
// brand folder's "{short name} by {company}", a middle dot and the
// version, nothing about privacy, and room kept under the page so it
// never covers a button or the last row.
func (r *run) footerStep(f webFiles) {
	in := brand.Get()
	page := r.served("look-footer")
	foot := between(page, `<footer class="foot"`, "</footer>")
	css := between(f.css, ".foot {", "}")
	pad := func(rule string) int {
		b := between(f.css, rule, "}")
		var top, side, bottom int
		if i := strings.Index(b, "padding: "); i >= 0 {
			fmt.Sscanf(b[i:], "padding: %dpx %dpx %dpx", &top, &side, &bottom)
		}
		return bottom
	}
	low := strings.ToLower(foot)
	ok := 0
	for _, good := range []bool{
		strings.Contains(foot, `<span class="foot-name">`+html.EscapeString(in.ShortName)+" by "+html.EscapeString(in.Company)+`</span><span class="foot-dot" aria-hidden="true">·</span><span class="foot-ver">Version `+version.Version+`</span>`),
		!strings.Contains(low, "privacy") && !strings.Contains(low, "stay on this computer") && !strings.Contains(low, "online"),
		strings.Contains(f.page, "<footer class=\"foot\" aria-label=\"Version\"><span class=\"foot-name\">{{shortName}} by {{company}}</span>"),
		strings.Contains(css, "position: fixed; left: 0; right: 0; bottom: 0; z-index: 9; height: 40px;") && strings.Contains(css, "border-top: 1px solid var(--card-line);"),
		strings.Contains(f.css, ".foot-name { min-width: 0; overflow: hidden; text-overflow: ellipsis; font-family: var(--serif);"),
		// Room below the page: the wide and the narrow window.
		pad(".wrap { max-width: 1360px;") >= 40+40 && pad("  .wrap { padding: 16px") >= 40+24,
		strings.Contains(f.css, "html { scroll-padding-bottom: 56px; }"),
		strings.Contains(f.css, "header.top, .foot, #view-travel .avatars,"),
	} {
		if good {
			ok++
		}
	}
	r.check("the footer names the app and version, and covers nothing", page != "" && ok == 8,
		"%d of 8 (the brand folder's names, a middle dot and the version, nothing about privacy, fixed 40px on a hairline, a long name shortens, %dpx and %dpx kept clear below the page, focus scrolls clear of it, left out when printing)",
		ok, pad(".wrap { max-width: 1360px;"), pad("  .wrap { padding: 16px"))
}

// grimlinLines are the eight waiting lines (v0.22.0), as the page writes
// them with their counts.
var grimlinLines = []string{
	`"The grimlins have spotted " + num(p.done) + " log " + (p.done === 1 ? "file" : "files") + " and are lining them up."`,
	`"The grimlins are copying note " + num(p.done) + " of " + num(p.total) + " into the archive."`,
	`"The grimlins are filing " + num(p.done) + " " + (p.done === 1 ? "line" : "lines") + " so search is instant."`,
	`"The grimlins are carrying " + num(p.total) + " " + (p.total === 1 ? "file" : "files") + " in" +`,
	`"The grimlins are packing a second copy, " + num(p.done) + " of " + num(p.total) + " files."`,
	`"The grimlins are sweeping small files into neat piles."`,
	`"The grimlins are re-filing everything from your archive. Your chats are not touched."`,
	`const CAUGHT_UP = "All caught up. The grimlins have put down their pencils.";`,
}

// grimlinsStep: the grimlins speak only while the app waits on a job and
// only with real counts: each of the eight lines is behind its step's
// count, nothing is said while stopping or after a job ended, import's
// "skipping" clause needs a count of lines already there, and "All caught
// up" only follows a check that ended well, for a few seconds. Errors,
// "stopped", warnings, delete or reset and the health check keep their
// plain words.
func (r *run) grimlinsStep(f webFiles) {
	g := body(f.ajs, "function grimlinLine(p) {")
	lines := 0
	for _, l := range grimlinLines {
		if strings.Contains(f.ajs, l) {
			lines++
		}
	}
	guard := func(step, cond string) bool {
		c := between(g, `case "`+step+`":`, "\n    case ")
		if c == "" {
			c = between(g, `case "`+step+`":`, "\n  }")
		}
		return strings.Contains(c, cond)
	}
	status := body(f.ajs, "function renderStatus() {")
	iStop, iCaught := strings.Index(status, "} else if (st.last && st.last.stopped) {"), strings.Index(status, "bits[0] = CAUGHT_UP;")
	// "grimlins" is said only in these lines: never in the other scripts,
	// the status line's error and stopped words, or the job box's notes
	// (comments aside).
	code := func(src string) string {
		var out []string
		for _, l := range strings.Split(src, "\n") {
			if !strings.HasPrefix(strings.TrimSpace(l), "//") {
				out = append(out, l)
			}
		}
		return strings.Join(out, "\n")
	}
	elsewhere := strings.Count(code(f.ajs), "grimlins") - strings.Count(code(g), "grimlins") - 1 + strings.Count(code(f.sjs), "grimlins")
	ok := 0
	for _, good := range []bool{
		lines == 8,
		strings.Contains(g, `if (!p || p.stopping || p.step === "ended") return "";`),
		guard("finding", "reads && p.done > 0") && guard("reading", "reads && p.total > 0 && p.done > 0"),
		guard("indexing", `!(p.done > 0) || !/^Building the search index/.test(p.label || "")`) && guard("indexing", `if (p.job === "rebuild")`),
		guard("importing", `p.job === "import" && p.total > 0`) && guard("importing", `(state.importHave > 0 ? " and skipping the ones you already have." : ".")`),
		guard("copying", `p.job === "backup" && p.total > 0`) && guard("merging", `p.job === "tidy" && p.total > 0`),
		!strings.Contains(g, `"check"`) && !strings.Contains(g, `"reset"`) && !strings.Contains(g, `"move"`) && !strings.Contains(g, "error"),
		iStop > 0 && iCaught > iStop && strings.Contains(body(f.ajs, "function caughtUp(st, before) {"), "!l.error && !l.stopped && !(l.problems && l.problems.length) && !l.held && !l.pending"),
		strings.Contains(f.ajs, "const CAUGHT_UP_MS = 6000;") && strings.Contains(f.ajs, "setTimeout(renderStatus, CAUGHT_UP_MS + 50);"),
		strings.Contains(f.sjs, "state.importHave = imp.have || 0;") && !strings.Contains(f.sjs, "grimlins are"),
		strings.Contains(f.page, `<p class="job-grim" hidden></p>`) && strings.Contains(f.ajs, `q("job-grim").hidden = !grim || !!first;`),
		elsewhere == 0,
	} {
		if good {
			ok++
		}
	}
	r.check("the grimlins speak only while waiting, and only with real counts", ok == 12,
		"%d of 12 (%d of 8 lines, each behind its step's count, none while stopping or after a job, not for a health check, delete, reset or move, \"All caught up\" only after a clean check and only for a few seconds, the import's clause only with a count, %s of the word anywhere else)",
		ok, lines, plural(elsewhere, "use"))
}

// privacyStep: About's "Your privacy" is a collapsed section like the
// two beside it, with the same words, and the link in the About box opens
// it, scrolls to it (clear of the header) and moves focus to its title.
func (r *run) privacyStep(f webFiles) {
	served := r.served("privacy")
	sec := between(served, `<details id="privacy"`, "</details>")
	link := body(f.sjs, `$("privacy-link").addEventListener("click", (e) => {`)
	openSection := body(f.sjs, "function openSectionFor(target, how) {")
	ok := 0
	for _, good := range []bool{
		strings.HasPrefix(sec, `<details id="privacy" class="help-box card-box">`+"\n      "+`<summary id="h-privacy">Your privacy</summary>`),
		!strings.Contains(between(served, `<details id="privacy"`, ">"), "open") && !strings.Contains(served, `<section class="card-box" id="privacy"`),
		strings.Count(sec, "<li>") == 10 && strings.Contains(sec, "<li><b>Everything stays on your computer.</b>") && strings.Contains(sec, "The same, in more detail, is in PRIVACY.md with the source code."),
		strings.Index(served, `<details id="find-help"`) < strings.Index(served, `<details id="privacy"`) && strings.Index(served, `<details id="privacy"`) < strings.Index(served, `<details id="format-help"`),
		strings.Contains(served, `<a href="#settings/about" id="privacy-link">Your privacy</a>`),
		// v0.23.3: through the one helper every jump into Settings uses,
		// which opens, scrolls (block start) and focuses.
		strings.Contains(link, `openSectionFor("privacy", { focus: $("h-privacy") });`) && strings.Contains(openSection, `d.open = true;`) &&
			strings.Contains(openSection, `scrollToSection(t);`) && strings.Contains(f.sjs, `at.scrollIntoView({ block: "start" });`) && strings.Contains(openSection, `f.focus({ preventScroll: true });`),
		strings.Contains(f.css, "#privacy { scroll-margin-top: 96px; }"),
	} {
		if good {
			ok++
		}
	}
	r.check("Your privacy is collapsed and its link opens it", ok == 7,
		"%d of 7 (a closed section titled Your privacy between the other two, its 10 points and closing line unchanged, the link opens it, scrolls to it clear of the header and focuses its title)", ok)
}

// bellLabelStep: the bell's nearby-chat notice names an Aurora account
// by its label ("Aurora account 2" since v0.23.1), as Settings does: the
// page takes the app's labels before it draws any notice, and a key-named
// folder with no label yet is Aurora's, never a bare "Account", and never
// shows its key.
func (r *run) bellLabelStep(f webFiles) {
	rs := body(f.ajs, "async function refreshStatus() {")
	iLabels, iBell := strings.Index(rs, "state.avatarLabels = st.avatarLabels || {};"), strings.Index(rs, "showNearbyBanner(st.last);")
	av := body(f.ajs, "function avLabel(name) {")
	ok := 0
	for _, good := range []bool{
		iLabels > 0 && iBell > iLabels && strings.Count(rs, "state.avatarLabels =") == 1,
		strings.Contains(av, `ACCOUNT_KEY.test(name) ? "Aurora account" : name`) && !strings.Contains(f.ajs, `"Account (key ending "`) && !strings.Contains(f.ajs, `"Aurora account (key ending "`),
		strings.Contains(body(f.ajs, "function nearbyWords(who, where) {"), "list.map(avLabel)"),
	} {
		if good {
			ok++
		}
	}
	r.check("the bell names an Aurora account as Settings does", ok == 3,
		"%d of 3 (the labels are taken before the first notice, an unlabelled key folder says Aurora account, the nearby-chat words use them)", ok)
}

// folderHintStep: in Find my chat logs myself, a short muted hint sits
// under the greyed Add button until the button is on, or until a look's
// own words say why it is off.
func (r *run) folderHintStep(f webFiles) {
	served := r.served("hint")
	row := between(served, `<button type="button" id="manual-add"`, "</dialog>")
	ok := 0
	for _, good := range []bool{
		strings.Contains(row, "</div>\n    "+`<p id="manual-add-hint" class="muted small manual-hint">Look at a folder first.</p>`),
		strings.Contains(f.sjs, `$("manual-add-hint").hidden = !$("manual-add").disabled || $("manual-result").childElementCount > 0;`),
		strings.Contains(f.sjs, `new MutationObserver(manualHint).observe($("manual-add"), { attributes: true, attributeFilter: ["disabled"] });`) &&
			strings.Contains(f.sjs, `new MutationObserver(manualHint).observe($("manual-result"), { childList: true });`),
		strings.Contains(f.css, ".manual-hint { margin: 6px 0 0; text-align: right; }"),
	} {
		if good {
			ok++
		}
	}
	r.check("Find my chat logs myself says to look at a folder first", ok == 4,
		"%d of 4 (the muted hint under the Add button, shown while it is off and nothing has been looked at, hidden once it is on)", ok)
}

// between is the text of s from the first from to the next to after it,
// or "" when either is missing.
func between(s, from, to string) string {
	i := strings.Index(s, from)
	if i < 0 {
		return ""
	}
	j := strings.Index(s[i:], to)
	if j < 0 {
		return ""
	}
	return s[i : i+j]
}
