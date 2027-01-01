package server

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

// The switch through the page's own requests (v1.2.7).
func TestSearchModeSetting(t *testing.T) {
	s := newTestServer(t)
	mode := func() (m struct{ Mode string }) {
		t.Helper()
		var st struct {
			Search struct{ Mode string } `json:"search"`
		}
		if err := json.Unmarshal(s.do("GET", "/api/status", s.host(), true).Body.Bytes(), &st); err != nil {
			t.Fatal(err)
		}
		return st.Search
	}
	if m := mode(); m.Mode != "type" {
		t.Errorf("a small archive starts with %q", m.Mode)
	}
	if w := s.post("/api/settings/search", `{"mode":"enter"}`, "application/json"); w.Code != 200 || !strings.Contains(w.Body.String(), `"mode":"enter"`) {
		t.Errorf("choosing Enter: %d %s", w.Code, w.Body)
	}
	if m := mode(); m.Mode != "enter" {
		t.Errorf("after choosing Enter: %q", m.Mode)
	}
	if w := s.post("/api/settings/search", `{"mode":"never"}`, "application/json"); w.Code == 200 {
		t.Error("an unknown choice was taken")
	}
}

// fn is the source of one function of the page's script.
func fn(t *testing.T, js, head string) string {
	t.Helper()
	i := strings.Index(js, head)
	if i < 0 {
		t.Fatalf("no %q", head)
	}
	return js[i : i+strings.Index(js[i:], "\n}\n")]
}

// Typing stays calm: a letter only starts the wait again and drops lookups
// on their way, nothing is looked up or drawn by it, and with Enter it does
// nothing at all.
func TestCalmTyping(t *testing.T) {
	js := page(t, "app.js")
	if m := regexp.MustCompile(`const TYPE_WAIT = (\d+);`).FindStringSubmatch(js); m == nil || m[1] < "250" || m[1] > "300" || len(m[1]) != 3 {
		t.Errorf("the wait after the last letter is %v, want 250 to 300 ms", m)
	}
	for _, c := range []struct{ head, later string }{
		{"function quickTyped() {", "findTimer = setTimeout(typedNow, TYPE_WAIT);"},
		{"function nameTyped() {", "findTimer = setTimeout(lookName, TYPE_WAIT);"},
	} {
		src := fn(t, js, c.head)
		stop, drop, later := strings.Index(src, "if (!asYouType()) return;"), strings.Index(src, "dropLookups();"), strings.Index(src, c.later)
		if !strings.Contains(src, "clearTimeout(findTimer);") || stop < 0 || drop < stop || later < drop {
			t.Errorf("%s does not stop for Enter, drop the old lookups and wait, in that order:\n%s", c.head, src)
		}
		for _, no := range []string{"render", "loadPeople(", "runSearch(", "api("} {
			if strings.Contains(src, no) {
				t.Errorf("%s does %q for every letter", c.head, no)
			}
		}
	}
	if src := fn(t, js, "function dropLookups() {"); !strings.Contains(src, "peopleCtl.abort();") || !strings.Contains(src, "cancelSearch();") {
		t.Errorf("dropLookups: %s", src)
	}
	if src := fn(t, js, "async function loadPeople(quiet) {"); !strings.Contains(src, "if (peopleCtl) peopleCtl.abort();") || !strings.Contains(src, "signal: ctl.signal") {
		t.Error("a newer look at the lists does not drop the one before")
	}
}

// The switch, on the line right under the search box and in Settings: two
// choices in sight, their words, the tag and the note, hidden until the app
// says so. One function fills both places and one saves for both.
func TestSearchModePage(t *testing.T) {
	html, js := page(t, "index.html"), page(t, "settings.js")
	form := html[strings.Index(html, `<form id="search-form"`):]
	form = form[:strings.Index(form, "</form>")]
	line := strings.Index(form, `<div id="search-when"`)
	if box, pills := strings.Index(form, `id="q"`), strings.Index(form, `<div id="quick"`); box < 0 || line < box || pills < line {
		t.Fatal("the line is not right under the search box")
	}
	line2 := form[line : line+strings.Index(form[line:], "</div>")]
	for _, want := range []string{
		`>Search:</span>`,
		`<button type="button" class="when" data-when="type" aria-pressed="false" data-tip="Names that match appear while you type. Pick one, or press Enter to search every line.">as I type</button>`,
		`<button type="button" class="when" data-when="enter" aria-pressed="false" data-tip="Might feel less laggy on large chat histories.">when I press Enter</button>
      <span id="search-when-tag" class="gold-tag" hidden><span aria-hidden="true">★</span> Recommended setting</span>`,
		`<span id="search-when-note" class="muted" hidden>Switched to 'press Enter' because your archive is large. Change it any time.</span>`,
	} {
		if !strings.Contains(line2, want) {
			t.Errorf("the line under the search box lacks %q", want)
		}
	}
	if strings.Contains(line2[:strings.Index(line2, ">")], "hidden") {
		t.Error("the line under the search box can be hidden")
	}
	render, save := fn(t, js, "function renderSearchMode(m) {"), fn(t, js, "async function saveSearchMode(mode) {")
	if !strings.Contains(render, `b.setAttribute("aria-pressed", String(b.dataset.when === m.mode))`) || !strings.Contains(render, `r.checked = r.value === m.mode`) {
		t.Error("the two places are not filled together")
	}
	if !strings.Contains(save, "renderSearchMode(m);") || strings.Count(js, "=> saveSearchMode(") != 2 {
		t.Error("a press in one place does not save and show in both")
	}
	for _, want := range []string{
		`name="search-mode" value="type"`, `>Search as I type</span><span class="muted small">Names that match appear while you type. Pick one, or press Enter to search every line.</span>`,
		`name="search-mode" value="enter"`, `>Search when I press Enter <span id="search-tag" class="gold-tag" hidden><span aria-hidden="true">★</span> Recommended setting</span></span><span class="muted small">Might feel less laggy on large chat histories.</span>`,
		`<p id="search-note" class="muted small" hidden>Switched to 'press Enter' because your archive is large. Change it any time.</p>`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("index.html lacks %q", want)
		}
	}
	for _, want := range []string{`$("search-tag").hidden = $("search-when-tag").hidden = !m.recommend;`, `$("search-note").hidden = $("search-when-note").hidden = !m.switched;`} {
		if !strings.Contains(js, want) {
			t.Errorf("settings.js lacks %q", want)
		}
	}
	if !strings.Contains(page(t, "app.js"), "renderSearchMode(st.search)") {
		t.Error("the tag does not follow the status")
	}
}

// Both choices on the line read in every look, over the window and the glow
// behind it, and the one that is on is not told by its colour alone.
func TestSearchLineContrast(t *testing.T) {
	css := page(t, "app.css")
	for _, want := range []string{
		"\n.when, .when:hover { min-height: 24px; padding: 2px; border: 0; border-radius: 4px; background: none; color: var(--muted);",
		"\n.when:hover, .when:focus-visible { text-decoration: underline 1px;",
		"\n.when[aria-pressed=\"true\"] { color: var(--rose); font-weight: 700; text-decoration: underline 1px;",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("app.css lacks %q", want)
		}
	}
	for _, l := range looks {
		v := lookVars(t, css, l.from)
		for _, surface := range []string{"bg", "glow", "glow2"} {
			under := rgb(t, v[surface], [3]float64{})
			on, off := contrast(rgb(t, v["rose"], under), under), contrast(rgb(t, v["muted"], under), under)
			t.Logf("%s over --%s: on %.2f:1, off %.2f:1", l.name, surface, on, off)
			if on < 4.5 || off < 4.5 {
				t.Errorf("%s over --%s: the choice that is on is %.2f:1, the other %.2f:1", l.name, surface, on, off)
			}
		}
	}
}

// The pill for the lines says what a press looks for, shortened when long,
// and has the number only when it is for those words.
func TestLinesPill(t *testing.T) {
	html, js := page(t, "index.html"), page(t, "app.js")
	if !strings.Contains(html, `<span class="quick-words">Search lines</span><span class="quick-n"></span> <span aria-hidden="true">↵</span></button>`) || strings.Contains(html, "In chats") {
		t.Error("index.html: the pill does not say what it does")
	}
	if !strings.Contains(js, `"Search lines for '" + ([...typed].length > 20 ? [...typed].slice(0, 20).join("").trimEnd() + "…" : typed) + "'"`) {
		t.Error("app.js: the pill's words are not what was typed")
	}
	src := fn(t, js, "function renderQuick() {")
	for _, want := range []string{`state.query.q === quick.q;`, `known ? " · " + `, `FIND_WORDS.lines(quick.q)`} {
		if !strings.Contains(src, want) {
			t.Errorf("renderQuick lacks %q", want)
		}
	}
}

// The tag's gold reads on its tint in every look, over a panel and the
// window, and is used for nothing else.
func TestGoldTagContrast(t *testing.T) {
	css := page(t, "app.css")
	for _, l := range looks {
		v := lookVars(t, css, l.from)
		pg := rgb(t, v["bg"], [3]float64{})
		for _, surface := range []string{"bg", "bg2", "panel"} {
			tint := rgb(t, v["gold-bg"], rgb(t, v[surface], pg))
			r := contrast(rgb(t, v["gold"], tint), tint)
			t.Logf("%s over --%s: %.2f:1", l.name, surface, r)
			if r < 4.5 {
				t.Errorf("%s: the tag over --%s is %.2f:1", l.name, surface, r)
			}
		}
	}
	for _, line := range strings.Split(css, "\n") {
		if strings.Contains(line, "var(--gold") && !strings.HasPrefix(line, ".gold-tag {") {
			t.Errorf("gold is used outside the tag: %s", line)
		}
	}
}
