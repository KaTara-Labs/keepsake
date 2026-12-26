package selftest

import (
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"keepsake/internal/app"
	"keepsake/internal/server"
	"keepsake/internal/settings"
)

// fixSteps checks part E of v0.21.1: Undo of a Not now asks again at once,
// and the Help words about what Keepsake can and can't find.
func (r *run) fixSteps() bool {
	root := filepath.Join(r.dir, "fixes")
	logs := filepath.Join(root, "logs")
	put := func(rel, text string) {
		p := filepath.Join(logs, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
		r.settle(p)
	}
	put("wren_holloway/Cobalt Quill.txt", "[2026/11/10 20:00]  Cobalt Quill: a lantern by the quay\n")
	data := filepath.Join(root, "archive")
	w, err := serve(app.Config{LogRoots: []string{logs}, DataDir: data, StateDir: filepath.Join(root, "state"),
		Settings: settings.Settings{AutoUpdate: "off", LogRoots: []string{logs}, LogRootsChosen: true}})
	if err != nil {
		return r.check("open the fixes archive", false, "%v", err)
	}
	defer w.close()
	check := func() { w.post("/api/update", nil, nil); w.idle() }
	asked := func() int {
		var st struct{ NewAvatars []struct{ Name string } }
		w.get("/api/status", &st)
		return len(st.NewAvatars)
	}
	check()
	put("nell_quarry/Juno Brightwell.txt", "[2026/11/12 10:00]  Juno Brightwell: marmalade on the quay\n")
	check()
	before := asked()
	w.post("/api/avatars/use", map[string]any{"name": "nell_quarry", "on": false, "via": "notnow"}, nil)
	check() // a check in between used to forget the folder until the next one
	var hist struct {
		Entries []struct {
			ID         int
			Store, Via string
		}
	}
	w.get("/api/sorting", &hist)
	id := 0
	for _, e := range hist.Entries {
		if e.Store == "avatars" && e.Via == "notnow" {
			id = e.ID
		}
	}
	undo := w.post("/api/avatars/undo", map[string]any{"id": id}, nil)
	afterUndo := asked()
	redo := w.post("/api/avatars/undo", map[string]any{"id": id, "redo": true}, nil)
	r.check("Undo of Not now asks again at once", before == 1 && id > 0 && undo == http.StatusOK && afterUndo == 1 && redo == http.StatusOK && asked() == 0 &&
		r.count(w, "marmalade") == 0, "the bell asks again straight after Undo, with no check in between, and not after Redo; nothing read")

	// The Help words.
	page, _ := server.WebFile("index.html")
	ajs, _ := server.WebFile("app.js")
	leftover := "Turning an avatar off hides it in Search, its lists and everywhere you pick an avatar. A few pages that show what Keepsake already saved (the Calendar's anniversaries and guesses, the Travel list and Stats, Show profile) can still include it, because those are made from your whole archive."
	list := func(start string) string {
		i := strings.Index(page, start)
		if i < 0 {
			return "missing " + start
		}
		s := page[i:]
		s = s[strings.Index(s, "<li>"):strings.Index(s, "</ol>")]
		return strings.Join(strings.Fields(s), " ")
	}
	ia, iff, ip := strings.Index(page, `id="h-about"`), strings.Index(page, `<details id="find-help"`), strings.Index(page, `id="privacy"`)
	parts := 0
	for _, ok := range []bool{
		strings.Contains(ajs, `leftover: "`+leftover+`"`),
		strings.Contains(page, `<p id="avatars-leftover" class="muted small" data-words="leftover"></p>`),
		strings.Contains(page, `<p id="avatars-help-leftover" data-words="leftover"></p>`),
		ia >= 0 && ia < iff && iff < ip && strings.Contains(page, "<summary>What Keepsake can and can't find</summary>\n      <p><b>Our grimlins"),
		list(`<ol id="find-checklist">`) == list(`<details id="welcome-checklist"`) && strings.Count(list(`<ol id="find-checklist">`), "<li>") == 8,
		strings.Contains(page, `<p id="empty-source" class="muted small" hidden>No results. Keepsake only has what your viewer saved.</p>`),
		strings.Contains(ajs, `$("empty-source").hidden = firstRun;`),
		strings.Contains(page, `<p id="tr-computers" class="muted small">Each computer's viewer only knows its own teleports.</p>`),
	} {
		if ok {
			parts++
		}
	}
	return r.check("Help: what Keepsake can and can't find", parts == 8,
		"%d of 8: the leftover pages note in Help and Your avatars, the section near the top of Help with the same checklist as the guide, the empty-search line and the Travel note", parts)
}

// mergeFixSteps checks the three fixes made on v0.21.1 before it was
// merged: Settings' Imported chats list (a name clash with the guide's
// code stopped Settings before it was drawn), the Start button's text in
// every look, and the empty-search line.
func (r *run) mergeFixSteps() bool {
	root := filepath.Join(r.dir, "mergefix")
	logs := filepath.Join(root, "logs")
	other := filepath.Join(root, "other computer")
	put := func(dir, rel, text string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
		r.settle(p)
	}
	put(logs, "wren_holloway/Cobalt Quill.txt", "[2026/11/10 20:00]  Cobalt Quill: a lantern by the quay\n")
	put(other, "wren_holloway/Juno Brightwell.txt", "[2026/10/05 18:00]  Juno Brightwell: marmalade for everyone\n")
	data := filepath.Join(root, "archive")
	w, err := serve(app.Config{LogRoots: []string{logs}, DataDir: data, StateDir: filepath.Join(root, "state"),
		Settings: settings.Settings{AutoUpdate: "off", LogRoots: []string{logs}, LogRootsChosen: true}})
	if err != nil {
		return r.check("open the merge fixes archive", false, "%v", err)
	}
	defer w.close()
	w.post("/api/update", nil, nil)
	w.idle()

	page, _ := server.WebFile("index.html")
	ajs, _ := server.WebFile("app.js")
	sjs, _ := server.WebFile("settings.js")
	css, _ := server.WebFile("app.css")
	scripts := map[string]string{}
	for _, f := range server.PageScripts {
		scripts[f], _ = server.WebFile(f)
	}

	// 1. An archive with 1 import: /api/settings lists it, and the page's
	// way to the table is sound. No name is declared in two page scripts
	// (welcome.js's renderPlaces replaced Settings' own and threw before
	// Imported chats), each Settings part is drawn on its own, Imported
	// chats is one of them, and it shows the table for one row or more.
	run := w.post("/api/import/run", map[string]string{"path": other}, nil)
	w.idle()
	var sv struct {
		Imports []struct{ Lines, Files int }
	}
	w.get("/api/settings", &sv)
	clashes := server.GlobalClashes(scripts)
	load := body(sjs, "async function loadSettings(")
	parts := body(sjs, "function settingsParts(")
	render := body(sjs, "function renderImports(")
	pageOK := 0
	for _, ok := range []bool{
		len(clashes) == 0,
		strings.Contains(load, "for (const draw of parts) {\n    try { draw(); } catch (e) { failed++; }\n  }"),
		strings.Contains(load, `console.warn("Settings: " + failed + " of " + parts.length + " parts could not be shown");`),
		strings.Contains(parts, "() => renderPlaces(v),") && strings.Contains(parts, "() => renderImports(v),"),
		strings.Contains(render, `$("imports-none").hidden = list.length > 0;`) && strings.Contains(render, `$("imports-wrap").hidden = !list.length;`),
		strings.Contains(page, `id="imports-none"`) && strings.Contains(page, `id="imports-wrap"`),
	} {
		if ok {
			pageOK++
		}
	}
	rows, lines := len(sv.Imports), 0
	if rows == 1 {
		lines = sv.Imports[0].Lines
	}
	r.check("Settings shows Imported chats", run == http.StatusOK && rows == 1 && lines == 1 && pageOK == 6,
		"an archive with %s: /api/settings lists %s (%s); the way to the table %d of 6 (%s declared in two page scripts, each Settings part drawn on its own, Imported chats shows the table)",
		plural(1, "import"), plural(rows, "row"), plural(lines, "line"), pageOK, plural(len(clashes), "name"))

	// 2. The Start button (.primary) in every look: its text on both ends
	// of its gradient at 4.5:1 or more, and a solid colour under the
	// gradient so a checker that reads background-color sees one the text
	// is on.
	worst, looks := 99.0, 0
	for _, sel := range []string{":root {", `:root[data-look="light"] {`, `:root[data-look="katara"] {`} {
		ink, a, b := cssVar(css, sel, "--on-rose"), cssVar(css, sel, "--rose"), cssVar(css, sel, "--rose-end")
		if ink == "" || a == "" || b == "" {
			continue
		}
		looks++
		worst = math.Min(worst, math.Min(contrast(ink, a), contrast(ink, b)))
	}
	solid := strings.Contains(css, ".primary { border: 0; background: linear-gradient(135deg, var(--rose), var(--rose-end)) var(--rose-end); color: var(--on-rose);")
	r.check("the Start button is readable in every look", looks == 3 && worst >= 4.5 && solid,
		"%d of 3 looks, lowest text contrast on the button %s:1 (4.5 at least), a solid colour under the gradient %v",
		looks, strconv.FormatFloat(math.Floor(worst*100)/100, 'f', 2, 64), solid)

	// 3. The empty-search line: a made-up word no chat holds finds
	// nothing on an archive that has chats, and the page shows the line
	// for every such search (said by the case, not by the title's words),
	// never on the first run.
	var st struct{ Stats struct{ Lines int } }
	w.get("/api/status", &st)
	none := r.count(w, "zzqxnothingword")
	empty := body(ajs, "function renderEmpty(")
	emptyOK := strings.Contains(empty, "const firstRun = !!st && (!st.stats.lines || copying);") &&
		strings.Contains(empty, `$("empty-source").hidden = firstRun;`) && !strings.Contains(empty, `title !== "Nothing found"`) &&
		strings.Contains(empty, "if (!firstRun && !noMatches) { box.hidden = true; return; }")
	return r.check("the empty-search line for every search with no matches", st.Stats.Lines > 0 && none == 0 && emptyOK,
		"%s in the archive, %d found for a made-up word; the line shown for every no-match search when chats exist, never on the first run: %v",
		plural(st.Stats.Lines, "line"), none, emptyOK)
}

// cssVar is a colour variable (#rrggbb) set in the CSS block that starts
// with sel, or "".
func cssVar(css, sel, name string) string {
	i := strings.Index(css, "\n"+sel)
	if i < 0 && strings.HasPrefix(css, sel) {
		i = 0
	}
	if i < 0 {
		return ""
	}
	block := css[i:]
	if j := strings.Index(block, "\n}"); j >= 0 {
		block = block[:j]
	}
	m := regexp.MustCompile(regexp.QuoteMeta(name) + `:\s*(#[0-9a-fA-F]{6}|#[0-9a-fA-F]{3})\b`).FindStringSubmatch(block)
	if m == nil {
		return ""
	}
	return m[1]
}

// contrast is the WCAG contrast ratio of two #rgb or #rrggbb colours.
func contrast(a, b string) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func luminance(hex string) float64 {
	h := strings.TrimPrefix(hex, "#")
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	var c [3]float64
	for i := range c {
		var v int
		fmt.Sscanf(h[2*i:2*i+2], "%02x", &v)
		x := float64(v) / 255
		if x <= 0.04045 {
			x /= 12.92
		} else {
			x = math.Pow((x+0.055)/1.055, 2.4)
		}
		c[i] = x
	}
	return 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2]
}
