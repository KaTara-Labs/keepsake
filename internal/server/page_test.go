package server

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// page reads one of the embedded page files.
func page(t *testing.T, name string) string {
	t.Helper()
	b, err := webFiles.ReadFile("web/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// between is the text of s from the first from to the next to after it.
func between(t *testing.T, s, from, to string) string {
	t.Helper()
	i := strings.Index(s, from)
	if i < 0 {
		t.Fatalf("%q not found", from)
	}
	j := strings.Index(s[i:], to)
	if j < 0 {
		t.Fatalf("%q not found after %q", to, from)
	}
	return s[i : i+j]
}

// inOrder fails unless each word appears in s, in the given order.
func inOrder(t *testing.T, s string, words ...string) {
	t.Helper()
	at := 0
	for _, w := range words {
		i := strings.Index(s[at:], w)
		if i < 0 {
			t.Fatalf("%q missing or out of order", w)
		}
		at += i + len(w)
	}
}

// TestRowMenu (v0.12.0): one menu code path holds every per-row action, in
// the agreed order; Also called… is on it for friends only; the chat view's ⋯ Menu
// button opens that same menu; the old Also called… links still work.
func TestRowMenu(t *testing.T) {
	js := page(t, "app.js")
	items := between(t, js, "function rowMenuItems(p) {", "\n}\n")
	inOrder(t, items, `label: "Move to…"`, `"Hide from lists`, `"Merge into…"`, `"Unmerge (`, `"Names in this row…"`, `"Also called…"`, `"Change History…"`)
	if !strings.Contains(items, `if (p.place === "friends") items.push({ text: "Also called…", tip: MENU_TIPS.aka, run: () => openAka(p) })`) {
		t.Error("Also called… is not limited to friend rows")
	}
	if strings.Count(js, "rowMenuItems(") != 2 { // the definition and openRowMenu
		t.Error("the row menu is built in more than one place")
	}
	for _, want := range []string{
		`$("conv-menu").addEventListener("click", () => { if (state.pick) openRowMenu(state.pick, $("conv-menu")); })`,
		`$("with-aka").addEventListener("click", () => openAka())`,
		`$("conv-aka").addEventListener("click", () => openAka())`,
	} {
		if !strings.Contains(js, want) {
			t.Errorf("missing %s", want)
		}
	}
	html := page(t, "index.html")
	head := between(t, html, `<div class="conv-head">`, `<div id="conv-lines"`)
	if !strings.Contains(head, `id="conv-menu"`) || !strings.Contains(head, "⋯ Menu") {
		t.Error("no ⋯ Menu button in the chat view's head")
	}
	if !strings.Contains(page(t, "app.css"), "#conv .conv-head { position: sticky;") {
		t.Error("the chat view's head is not sticky")
	}
	if !strings.Contains(html, "Everything you can do with a row is on its ⋯ menu") {
		t.Error("help text does not name the menu as the main place")
	}
}

// TestSameBox (v0.99.7): the "Same chat?" box has a tick for each
// possible match, ticked at first only for a clear copy, and its two
// buttons. It opens by itself only for matches never asked about, and
// never over another box, during a check or while the user types.
func TestSameBox(t *testing.T) {
	js, html := page(t, "app.js"), page(t, "index.html")
	box := between(t, html, `<dialog id="same"`, "</dialog>")
	if strings.Count(box, "<button") != 2 || !strings.Contains(box, ">Group the ticked ones</button>") || !strings.Contains(box, ">Ask me later</button>") {
		t.Error("the box does not have its two buttons")
	}
	if !strings.Contains(js, "const sameTicked = (m) => sameTicks.has(m.id) ? sameTicks.get(m.id) : m.clear;") {
		t.Error("only clear copies should start ticked")
	}
	offer := between(t, js, "function offerSame() {", "\n}\n")
	if !strings.Contains(offer, "if (!same.fresh || ") || !strings.Contains(offer, "if (sameMayOpen()) openSame();") {
		t.Error("the box does not wait for a new match and a quiet moment")
	}
	may := between(t, js, "function sameMayOpen() {", "\n}\n")
	for _, want := range []string{"st.running", "firstCopying(st)", `document.querySelector("dialog[open]")`, `classList.contains("welcome-on")`, `"rowmenu", "bell-panel", "check-panel"`, "lastTyped", "a.value"} {
		if !strings.Contains(may, want) {
			t.Errorf("the box may open although: %s", want)
		}
	}
	if !strings.Contains(between(t, js, "function wireSame() {", "\n}\n"), `addEventListener("cancel", (e) => { e.preventDefault(); laterSame(); });`) {
		t.Error("Esc is not Ask me later")
	}
}

// TestUndoAsksFirst (v0.99.7): every Undo in Change History, and Remove in
// the list of computers, first says what will happen; its groups by day
// cover every change.
func TestUndoAsksFirst(t *testing.T) {
	js, html := page(t, "app.js"), page(t, "index.html")
	row := between(t, js, "function historyRow(e) {", "\n}\n")
	if !strings.Contains(row, "onclick: () => askUndo(e) }") || strings.Contains(row, `historyAct("undo"`) {
		t.Error("an Undo is done without asking")
	}
	if strings.Contains(js, `decide({ action: "undo"`) || strings.Count(js, `historyAct("undo"`) != 1 {
		t.Error("another way to Undo without asking")
	}
	if !strings.Contains(between(t, js, "async function loadComputers() {", "\n}\n"), "askUndo({") {
		t.Error("Remove does not ask first")
	}
	box := between(t, html, `<dialog id="undo-box"`, "</dialog>")
	for _, want := range []string{"What will happen", "What stays", ">Cancel</button>", ">Undo</button>", "Your chat logs are not changed."} {
		if !strings.Contains(box, want) {
			t.Errorf("the Undo box has no %q", want)
		}
	}
	when := between(t, js, "const HISTORY_WHEN = Object.freeze([", "\n]);")
	at := 0
	for _, name := range []string{"Today", "Yesterday", "2 days ago", "A week ago", "Last month", "Older"} {
		i := strings.Index(when, `name: "`+name+`"`)
		if i < at {
			t.Errorf("group %q missing or out of order", name)
		}
		at = i
	}
	if !strings.Contains(when, "days: Infinity") || strings.Count(when, "open: true") != 3 {
		t.Error("the oldest changes have no group, or the wrong groups start open")
	}
}

// TestRuleEditorFixedSize (v0.13.1: "a solid feel, not a web page that
// changes as boxes change"): the Add a rule / Edit rule window has the
// same size in every state. Its size is fixed in the style sheet, every
// field and message is in the page from the start (none is hidden or
// added later), and the code that follows a change only enables,
// disables or fills those fields; the only part that changes its content
// is the preview, which has a fixed height and scrolls inside. Save and
// Cancel sit outside anything that scrolls, and the focus is only set
// when the window opens.
func TestRuleEditorFixedSize(t *testing.T) {
	html := page(t, "index.html")
	box := between(t, html, `<dialog id="rule-edit"`, "</dialog>")
	if strings.Contains(box, " hidden") {
		t.Error("a part of the window starts hidden, so it would appear later")
	}
	inOrder(t, box, `id="rule-edit-title"`, `class="rule-fields"`, `id="rule-copy-note"`, `id="rule-match"`, `id="rule-text"`,
		`id="rule-type"`, `id="rule-do"`, `id="rule-pick"`, `id="rule-into"`, `id="rule-title"`,
		`id="rule-result"`, `id="rule-sentence"`, `id="rule-preview"`, `id="rule-error"`, `class="pick-row end rule-buttons"`, `id="rule-cancel"`, `id="rule-save"`)
	fields := between(t, box, `class="rule-fields"`, `id="rule-result"`)
	if strings.Contains(fields, "rule-buttons") {
		t.Error("Save and Cancel are inside the part that scrolls")
	}

	css := page(t, "app.css")
	rules := between(t, css, "#rule-edit { width:", "#rule-builtin {")
	for _, want := range []string{
		"#rule-edit { width: min(680px, calc(100vw - 32px)); height: min(680px, calc(100vh - 48px)); max-height: none; overflow: hidden; }",
		".rule-fields { flex: 1 1 auto; min-height: 0; overflow-y: auto; scrollbar-gutter: stable; }",
		".rule-result { box-sizing: border-box; flex: none; height: 190px;",
		".rule-copy-note { box-sizing: border-box; height: 3.6em;",
		".rule-copy-note:empty { visibility: hidden; }",
		".rule-line { display: flex; flex-wrap: nowrap; gap: 8px; align-items: center; height: 44px;",
		".rule-error { box-sizing: border-box; flex: none; height: 2.6em;",
		".rule-into { flex: 1 1 0; min-width: 0; height: 40px; line-height: 40px; font-weight: 600; white-space: nowrap; overflow: hidden;",
		".rule-line #rule-pick { flex: none; width: 7.5em; }",
	} {
		if !strings.Contains(rules, want) {
			t.Errorf("style: missing %s", want)
		}
	}
	for _, bad := range []string{"display: none", "transition", "animation", "flex-wrap: wrap", "max-height: 32vh"} {
		if strings.Contains(rules, bad) {
			t.Errorf("style: %q can change the window's layout", bad)
		}
	}

	js := page(t, "app.js")
	for _, f := range []string{"openRuleEditor(r, copy)", "ruleSpec()", "ruleFormChanged()", "previewRule()", "saveRuleEdit()"} {
		body := between(t, js, "function "+f+" {", "\n}\n")
		for _, bad := range []string{".hidden", ".style", ".remove(", ".prepend(", ".append(", "insertAdjacent", "classList.add(", "scrollIntoView"} {
			if strings.Contains(body, bad) {
				t.Errorf("%s uses %s, which can move things in the window", f, bad)
			}
		}
		if n := strings.Count(body, "replaceChildren("); n > 0 && strings.Count(body, `box.replaceChildren(`) != n {
			t.Errorf("%s changes the content of something other than the preview", f)
		}
		if f != "openRuleEditor(r, copy)" && strings.Contains(body, ".focus(") {
			t.Errorf("%s moves the focus", f)
		}
	}
	changed := between(t, js, "function ruleFormChanged() {", "\n}\n")
	if !strings.Contains(changed, `$("rule-pick").disabled = !pick;`) {
		t.Error("Pick… is not disabled in its place when it does not apply")
	}
}

// TestControlsThemed (v0.13.2): no text field, dropdown or checkbox in
// the page or its windows is left to the browser's grey look. Every kind
// of control the page has (in index.html or made by its scripts) is named
// in the theme's control rules, which draw it with the theme colours; any
// other rule that styles a control uses theme colours too.
func TestControlsThemed(t *testing.T) {
	css := page(t, "app.css")
	themed := between(t, css, "/* Form controls in the theme (v0.13.2).", "dialog .ghost:disabled {")
	base := between(t, themed, ":where(input:not([type])", "}")
	for _, want := range []string{"background-color: var(--field);", "color: var(--text);", "border: 1px solid var(--field-line);", "border-radius: 8px;", "min-height: 40px;"} {
		if !strings.Contains(base, want) {
			t.Errorf("the base control rule lacks %s", want)
		}
	}
	for _, want := range []string{
		"[type=\"date\"]):focus, select:focus, textarea:focus { border-color: var(--rose);",
		"select, .field select, .inline select {\n  -webkit-appearance: none; appearance: none;",
		"linear-gradient(45deg, transparent 50%, var(--rose) 50%)",
		"input[type=\"checkbox\"], input[type=\"radio\"] {\n  -webkit-appearance: none; appearance: none;",
		"background-color: var(--field); border: 1.5px solid var(--muted);",
		"input[type=\"checkbox\"]:checked, input[type=\"radio\"]:checked { background-color: var(--rose);",
		"select option, select optgroup { background-color: var(--field); color: var(--text); }",
	} {
		if !strings.Contains(themed, want) {
			t.Errorf("theme rules: missing %q", want)
		}
	}
	if !strings.Contains(css, "dialog .ghost:disabled { opacity: 1; color: var(--muted); background: var(--band); border-color: var(--field-line); border-style: dashed;") {
		t.Error("a greyed button in a window is not drawn in the theme")
	}

	// Every look draws its controls with its own colours (v0.13.4: three).
	for _, from := range []string{":root {", `:root[data-look="light"] {`, `:root[data-look="katara"] {`} {
		vars := look(t, css, from)
		for _, v := range []string{"field", "field-line", "band", "text", "muted", "rose", "on-rose"} {
			if vars[v] == "" {
				t.Errorf("%s does not set --%s for its controls", from, v)
			}
		}
	}

	// Every control the page has, by kind.
	kinds := map[string]bool{}
	html := page(t, "index.html")
	for _, tag := range regexp.MustCompile(`<(input|select|textarea)\b[^>]*>`).FindAllStringSubmatch(html, -1) {
		kind := tag[1]
		if kind == "input" {
			kind = "text"
			if m := regexp.MustCompile(`\btype="([a-z]+)"`).FindStringSubmatch(tag[0]); m != nil {
				kind = m[1]
			}
		}
		kinds[kind] = true
	}
	for _, js := range []string{"app.js", "settings.js"} {
		src := page(t, js)
		for _, m := range regexp.MustCompile(`el\("(input|select|textarea)", \{[^}]*?type: "([a-z]+)"`).FindAllStringSubmatch(src, -1) {
			kinds[m[2]] = true
		}
		for _, m := range regexp.MustCompile(`el\("(select|textarea)"`).FindAllStringSubmatch(src, -1) {
			kinds[m[1]] = true
		}
	}
	if len(kinds) < 4 {
		t.Fatalf("found only %v", kinds)
	}
	for kind := range kinds {
		var sel string
		switch kind {
		case "select", "textarea":
			sel = kind
		case "checkbox", "radio":
			sel = `input[type="` + kind + `"]`
		default:
			sel = `input[type="` + kind + `"]`
		}
		if !strings.Contains(base, sel) && !strings.Contains(themed, sel+",") && !strings.Contains(themed, ", "+sel+" {") {
			t.Errorf("a %s control has no theme style", kind)
		}
	}

	// Any other rule that colours a control uses the theme's colours.
	for _, rule := range regexp.MustCompile(`(?m)^[^{}\n]*\b(input|select|textarea)\b[^{}\n]*\{[^}]*\}`).FindAllString(css, -1) {
		for _, m := range regexp.MustCompile(`background(?:-color)?:\s*([^;]+);`).FindAllStringSubmatch(rule, -1) {
			if !strings.Contains(m[1], "var(--") && m[1] != "none" && m[1] != "transparent" {
				t.Errorf("a control rule uses a colour outside the theme: %s", rule)
			}
		}
	}
}

// look is the colour variables one look sets, by name.
func look(t *testing.T, css, from string) map[string]string {
	t.Helper()
	block := between(t, css, from, "color-scheme:")
	vars := map[string]string{}
	for _, m := range regexp.MustCompile(`--([a-z0-9-]+):\s*([^;]+);`).FindAllStringSubmatch(block, -1) {
		vars[m[1]] = strings.TrimSpace(m[2])
	}
	return vars
}

// rgb reads #rrggbb or rgba(r, g, b, a), laid over the colour under it.
func rgb(t *testing.T, c string, under [3]float64) [3]float64 {
	t.Helper()
	if strings.HasPrefix(c, "#") && len(c) == 7 {
		var out [3]float64
		for i := range out {
			v, err := strconv.ParseUint(c[1+2*i:3+2*i], 16, 8)
			if err != nil {
				t.Fatalf("colour %q: %v", c, err)
			}
			out[i] = float64(v) / 255
		}
		return out
	}
	m := regexp.MustCompile(`^rgba\((\d+),\s*(\d+),\s*(\d+),\s*([.\d]+)\)$`).FindStringSubmatch(c)
	if m == nil {
		t.Fatalf("colour %q is not one the test can read", c)
	}
	a, _ := strconv.ParseFloat(m[4], 64)
	var out [3]float64
	for i := range out {
		v, _ := strconv.ParseFloat(m[1+i], 64)
		out[i] = v/255*a + under[i]*(1-a)
	}
	return out
}

// contrast is the WCAG contrast ratio of two colours.
func contrast(a, b [3]float64) float64 {
	lum := func(c [3]float64) float64 {
		var l [3]float64
		for i, v := range c {
			if v <= 0.04045 {
				l[i] = v / 12.92
			} else {
				l[i] = math.Pow((v+0.055)/1.055, 2.4)
			}
		}
		return 0.2126*l[0] + 0.7152*l[1] + 0.0722*l[2]
	}
	x, y := lum(a)+0.05, lum(b)+0.05
	return math.Max(x, y) / math.Min(x, y)
}

// The dark look's form controls stand out from the window at least as
// clearly as the light look's (v0.13.3), and the light look is unchanged.
func TestFieldContrast(t *testing.T) {
	css := page(t, "app.css")
	dark, light := look(t, css, ":root {"), look(t, css, `:root[data-look="light"] {`)
	for _, v := range []string{"field", "field-line", "band"} {
		if dark[v] == "" || light[v] == "" {
			t.Fatalf("--%s is not set in both looks", v)
		}
	}
	// The light look keeps the colours it had before.
	if light["field"] != light["panel"] || light["field-line"] != light["line"] || light["band"] != light["soft-bg"] {
		t.Errorf("the light look's controls changed: %v", light)
	}
	ratios := func(vars map[string]string) (field, border, text, placeholder, band float64) {
		win := rgb(t, vars["bg2"], [3]float64{})
		f := rgb(t, vars["field"], win)
		return contrast(f, win), contrast(rgb(t, vars["field-line"], win), win),
			contrast(rgb(t, vars["text"], f), f), contrast(rgb(t, vars["muted"], f), f),
			contrast(rgb(t, vars["band"], win), win)
	}
	df, db, dt, dp, dband := ratios(dark)
	lf, _, _, _, lband := ratios(light)
	t.Logf("dark: field %.2f, border %.2f, text %.2f, placeholder %.2f, band %.2f; light: field %.2f, band %.2f", df, db, dt, dp, dband, lf, lband)
	if db < 3 {
		t.Errorf("dark field border on the window is %.2f:1, want at least 3:1", db)
	}
	if df < lf || df < 1.25 {
		t.Errorf("dark field surface on the window is %.2f:1, light is %.2f:1", df, lf)
	}
	if dband < lband {
		t.Errorf("dark preview band on the window is %.2f:1, light is %.2f:1", dband, lband)
	}
	if dt < 4.5 || dp < 4.5 {
		t.Errorf("dark field text %.2f:1, placeholder %.2f:1, want at least 4.5:1", dt, dp)
	}
	// Every control rule draws with the new variables, not the old ones.
	themed := between(t, css, "/* Form controls in the theme (v0.13.2).", "dialog .ghost:disabled {")
	for _, rule := range []string{".field input, .field select, .inline select {", ".qbox {"} {
		r := between(t, css, rule, "}")
		if !strings.Contains(r, "var(--field)") || !strings.Contains(r, "var(--field-line)") {
			t.Errorf("%s does not use the field colours", rule)
		}
	}
	if strings.Contains(themed, "var(--panel)") || strings.Contains(themed, "border: 1px solid var(--line)") {
		t.Error("a themed control still uses the window colours")
	}
	for _, rule := range []string{".rule-sentence {", ".rule-copy-note {"} {
		if !strings.Contains(between(t, css, rule, "}"), "var(--band)") {
			t.Errorf("%s is not drawn as a band", rule)
		}
	}
}

// The KaTara Labs look (v0.13.4) sets every colour the dark look sets, so
// nothing falls through to plum, and every pair of colours that is read
// together is clear enough: text at least 4.5:1, control edges 3:1.
func TestKataraLook(t *testing.T) {
	css := page(t, "app.css")
	dark, kl := look(t, css, ":root {"), look(t, css, `:root[data-look="katara"] {`)
	for v, c := range dark {
		if strings.HasPrefix(c, "#") || strings.HasPrefix(c, "rgba(") {
			if kl[v] == "" {
				t.Errorf("KaTara Labs does not set --%s, so it would show plum's", v)
			}
		}
	}
	// The website's own colours.
	for v, want := range map[string]string{"bg": "#080d1b", "panel": "#111a2d", "text": "#d3dcf0", "muted": "#99a8c4",
		"cream": "#eef3ff", "rose": "#62e4ec", "rose2": "#a1f7fa", "on-rose": "#071421", "pink": "#fa77b4", "attn": "#fa77b4"} {
		if kl[v] != want {
			t.Errorf("--%s is %s, the website's is %s", v, kl[v], want)
		}
	}
	pg := rgb(t, kl["bg"], [3]float64{})
	win := rgb(t, kl["bg2"], pg)
	c := func(name string, fore, back string, under [3]float64, min float64) {
		b := rgb(t, kl[back], under)
		r := contrast(rgb(t, kl[fore], b), b)
		t.Logf("%-34s %5.2f:1", name, r)
		if r < min {
			t.Errorf("%s is %.2f:1, want at least %.1f:1", name, r, min)
		}
	}
	c("text on the page", "text", "bg", pg, 4.5)
	c("text on the window", "text", "bg2", win, 4.5)
	c("text on a field", "text", "field", win, 4.5)
	c("headings on a field", "cream", "field", win, 4.5)
	c("muted text on a panel", "muted", "panel", pg, 4.5)
	c("placeholder on a field", "muted", "field", win, 4.5)
	c("links (accent) on the window", "rose", "bg2", win, 4.5)
	c("links (accent) on the page", "rose", "bg", pg, 4.5)
	c("primary-button text on its fill", "on-rose", "rose", win, 4.5)
	c("search-hit text on its fill", "on-rose", "pink", win, 4.5)
	c("search-hit row text", "cream", "hit-row", pg, 4.5)
	c("disabled control text on its band", "muted", "band", win, 4.5)
	c("attention (warnings) on the window", "attn", "bg2", win, 4.5)
	c("names (lav) on a panel", "lav", "panel", pg, 4.5)
	c("field border on the window", "field-line", "bg2", win, 3)
	c("checkbox edge on a field", "muted", "field", win, 3)
	c("field surface on the window", "field", "bg2", win, 1.25)
	c("preview band on the window", "band", "bg2", win, 1.15)
	c("scroll bar on the page", "sb-thumb", "bg", pg, 3)
	// The background may glow and show a faint grid, but nothing moves.
	bg := between(t, css, `:root[data-look="katara"] body {`, "/* The site's primary button")
	for _, bad := range []string{"animation", "transition", "url("} {
		if strings.Contains(bg, bad) {
			t.Errorf("the KaTara Labs background uses %s", bad)
		}
	}
	if !strings.Contains(bg, "z-index: -1; pointer-events: none;") {
		t.Error("the grid is not behind the page")
	}
	// The theme can be chosen in Settings, and Match my computer never
	// picks it.
	if !strings.Contains(page(t, "index.html"), `data-v="katara" data-tip="Midnight navy with cyan and pink, like the KaTara Labs website.">KaTara Labs</button>`) {
		t.Error("Settings has no KaTara Labs choice")
	}
	if !strings.Contains(page(t, "settings.js"), `dataset.look = lookNow.theme === "katara" ? "katara" : light ? "light" : "plum";`) {
		t.Error("the page does not switch to KaTara Labs")
	}
	// v0.13.5: with no theme the page starts in KaTara Labs, and the look
	// the server stamped on the page wins over one this browser kept, so
	// nothing else flashes up first.
	js := page(t, "settings.js")
	for _, want := range []string{
		`let lookNow = { theme: "katara", text: "normal" };`,
		`lookNow = { theme: theme || "katara", text: text || "normal" };`,
		`const saved = root.dataset.text ? { theme: root.dataset.look || "system", text: root.dataset.text }`,
	} {
		if !strings.Contains(js, want) {
			t.Errorf("settings.js is missing %s", want)
		}
	}
	if strings.Contains(js, `"plum", text: "normal"`) || strings.Contains(js, `theme || "plum"`) {
		t.Error("the page still starts in plum")
	}
}

// Every built-in rule's row has its tag, from the same check as the
// popup's Copy button (v0.13.3).
func TestBuiltinTags(t *testing.T) {
	js := page(t, "app.js")
	row := between(t, js, "function builtinTags(b) {", "\n}\n")
	for _, want := range []string{"builtinCanCopy(b)", `"Copy available"`, `"On/off only"`, `"Turned off"`, `"rule-tag copy"`, `"rule-tag fixed"`} {
		if !strings.Contains(row, want) {
			t.Errorf("the tags lack %s", want)
		}
	}
	open := between(t, js, "function openBuiltin(b) {", "\n}\n")
	if !strings.Contains(open, "const canCopy = builtinCanCopy(b);") {
		t.Error("the popup does not use the same check as the tag")
	}
	if n := len(regexp.MustCompile(`!!?\w+\.copySpec`).FindAllString(js, -1)); n != 1 {
		t.Errorf("whether a built-in can be copied is decided in %d places, want only builtinCanCopy", n)
	}
	inOrder(t, between(t, js, "function builtinRow(b) {", "\n}\n"), `class: "grow"`, `class: "rule-tags"`, `class: "rule-lock"`)
	css := page(t, "app.css")
	if !strings.Contains(css, ".rule-tag.copy { color: var(--rose);") || !strings.Contains(between(t, css, ".rule-tag {", "}"), "color: var(--muted)") {
		t.Error("the tags are not themed")
	}
}

// The "can't be undone" box (v0.21.0) reads clearly in every look: its
// ink at least 4.5:1 on the box, its edge at least 3:1 on the window, a
// panel and the box itself, so the box stands out without its colour.
// Its first sentence is bold, and the rule draws with its own colours.
func TestWarnBoxContrast(t *testing.T) {
	css := page(t, "app.css")
	plum := look(t, css, ":root {")
	for _, l := range []struct{ name, from string }{
		{"Plum", ":root {"}, {"Rose", `:root[data-look="light"] {`}, {"KaTara Labs", `:root[data-look="katara"] {`},
	} {
		vars := look(t, css, l.from)
		for k, v := range plum {
			if vars[k] == "" {
				vars[k] = v
			}
		}
		for _, v := range []string{"warn-bg", "warn-line", "warn-ink"} {
			if look(t, css, l.from)[v] == "" {
				t.Fatalf("%s does not set --%s", l.name, v)
			}
		}
		pg := rgb(t, vars["bg"], [3]float64{})
		win := rgb(t, vars["bg2"], pg)
		panel := rgb(t, vars["panel"], pg)
		box := rgb(t, vars["warn-bg"], win)
		line := rgb(t, vars["warn-line"], box)
		ink, edgeWin, edgePanel, edgeBox := contrast(rgb(t, vars["warn-ink"], box), box), contrast(line, win), contrast(line, panel), contrast(line, box)
		t.Logf("%s: ink %.2f, edge on window %.2f, on panel %.2f, on box %.2f", l.name, ink, edgeWin, edgePanel, edgeBox)
		if ink < 4.5 {
			t.Errorf("%s: warning ink is %.2f:1 on its box, want at least 4.5:1", l.name, ink)
		}
		if edgeWin < 3 || edgePanel < 3 || edgeBox < 3 {
			t.Errorf("%s: warning edge is %.2f:1 / %.2f:1 / %.2f:1, want at least 3:1", l.name, edgeWin, edgePanel, edgeBox)
		}
	}
	rule := between(t, css, ".keep-warn {", "}")
	for _, v := range []string{"var(--warn-bg)", "var(--warn-line)", "var(--warn-ink)", "solid"} {
		if !strings.Contains(rule, v) {
			t.Errorf(".keep-warn does not use %s", v)
		}
	}
	if !strings.Contains(between(t, css, ".keep-warn strong {", "}"), "font-weight: 700") {
		t.Error("the warning's first sentence is not bold")
	}
}

// TestFriendTitle (v0.99.8): a friend's chat title is written from the
// names on the messages, as text, on one line; other tabs, a name the user
// chose and a chat with no such message keep the row's title, and the list
// never uses it.
func TestFriendTitle(t *testing.T) {
	js, css := page(t, "app.js"), page(t, "app.css")
	f := between(t, js, "function friendTitle(p) {", "\n}\n")
	for _, want := range []string{"f && f.name && f.user", "!p.renamed", `p.place === "friends" || p.place === "hidden"`, "h.textContent = rowTitle(p); return;"} {
		if !strings.Contains(f, want) {
			t.Errorf("friendTitle: missing %s", want)
		}
	}
	if strings.Count(js, "friendTitle(") != 2 || strings.Count(js, "state.friend = null;") != 1 {
		t.Error("the name is used outside the chat's title, or not cleared for the next chat")
	}
	rule := between(t, css, ".conv-head h1.conv-friend {", "}")
	if !strings.Contains(rule, "white-space: nowrap;") || !strings.Contains(rule, "overflow: hidden;") {
		t.Error("a long name can push what is under it")
	}
}

// TestSameChatWords (v0.99.8): the question is about friends and groups.
func TestSameChatWords(t *testing.T) {
	for _, name := range []string{"index.html", "app.js", "settings.js", "picker.js", "travel.js", "welcome.js"} {
		if strings.Contains(page(t, name), "Same person") {
			t.Errorf("%s still says Same person?", name)
		}
	}
	if !strings.Contains(page(t, "index.html"), "These names might be the same friend or group. Tick the ones that are: they become one row, under the main name.") {
		t.Error("the line under the title")
	}
}
