package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Tidy up (v0.18.0): what the page remembers, the HTML export's looks and
// the page's new parts.

func (s *Server) pageGot(t *testing.T) (open bool, seen []string) {
	t.Helper()
	var v struct {
		FiltersOpen bool     `json:"filtersOpen"`
		NoticesSeen []string `json:"noticesSeen"`
	}
	w := s.do("GET", "/api/page", s.host(), true)
	if w.Code != 200 {
		t.Fatalf("page: %d %s", w.Code, w.Body)
	}
	json.Unmarshal(w.Body.Bytes(), &v)
	return v.FiltersOpen, v.NoticesSeen
}

func TestPageSettings(t *testing.T) {
	s := newTestServer(t)
	if open, seen := s.pageGot(t); open || len(seen) != 0 {
		t.Fatalf("defaults: %v %v", open, seen)
	}
	if w := s.post("/api/page", `{"filtersOpen":true,"noticesSeen":["tidy","backup-none","tidy"]}`, "application/json"); w.Code != 200 {
		t.Fatalf("set: %d %s", w.Code, w.Body)
	}
	open, seen := s.pageGot(t)
	if !open || strings.Join(seen, ",") != "backup-none,tidy" {
		t.Errorf("kept: %v %v", open, seen)
	}
	// Leaving one out changes only the other.
	s.post("/api/page", `{"filtersOpen":false}`, "application/json")
	if open, seen := s.pageGot(t); open || len(seen) != 2 {
		t.Errorf("filters only: %v %v", open, seen)
	}
	for _, bad := range []string{`{"noticesSeen":["Mira Quell"]}`, `{"noticesSeen":["../x"]}`, `{"noticesSeen":["` + strings.Repeat("a", 41) + `"]}`,
		`{"noticesSeen":["a","b","c","d","e","f","g","h","i","j","k","l","m","n","o","p","q","r","s","t","u"]}`} {
		if w := s.post("/api/page", bad, "application/json"); w.Code != 400 {
			t.Errorf("%s: %d", bad, w.Code)
		}
	}
	if _, seen := s.pageGot(t); len(seen) != 2 {
		t.Errorf("a refused list changed the seen list: %v", seen)
	}
	if w := s.post("/api/page", `{"noticesSeen":[]}`, "application/json"); w.Code != 200 {
		t.Fatalf("empty: %d", w.Code)
	}
	if _, seen := s.pageGot(t); len(seen) != 0 {
		t.Errorf("empty list kept: %v", seen)
	}
	if w := s.post("/api/page", `{"filtersOpen":true}`, "text/plain"); w.Code == 200 {
		t.Error("a non-JSON post was taken")
	}
}

func TestExportLooks(t *testing.T) {
	s := newTestServer(t)
	q := url.Values{"scope": {"results"}, "q": {"lantern"}, "format": {"html"}}
	for look, colour := range map[string]string{"katara": "#0e1626", "plum": "#22112a", "light": "#fffaf8", "plain": "", "": ""} {
		q.Set("look", look)
		code, body, _ := s.exportGet(t, q)
		if code != http.StatusOK {
			t.Fatalf("%s: %d %s", look, code, body)
		}
		low := strings.ToLower(body)
		for _, bad := range []string{"<script", "http:", "https:", "src=", "url(", "@import", "<link"} {
			if strings.Contains(low, bad) {
				t.Errorf("%s: has %q", look, bad)
			}
		}
		if !strings.Contains(body, "@media print") || !strings.Contains(body, "Content-Security-Policy") {
			t.Errorf("%s: print styles or CSP missing", look)
		}
		screen := strings.Index(body, "@media screen")
		if (colour == "") != (screen < 0) || (colour != "" && !strings.Contains(body[screen:], colour)) {
			t.Errorf("%s: look not drawn as chosen", look)
		}
	}
	q.Set("look", "neon")
	if code, _, _ := s.exportGet(t, q); code != http.StatusBadRequest {
		t.Errorf("unknown look: %d", code)
	}
}

// TestTidyUpPage pins v0.18.0's parts of the page: the bell, Filters, the
// buttons that were text links, and the Export window's new words.
func TestTidyUpPage(t *testing.T) {
	html, js, css := page(t, "index.html"), page(t, "app.js"), page(t, "app.css")
	for _, want := range []string{
		`id="bell" class="ghost pill bell" aria-haspopup="dialog" aria-expanded="false" aria-controls="bell-panel" aria-label="Notifications, none"`,
		`<p id="bell-empty" class="muted small bell-empty">Nothing new.</p>`,
		`id="filters-toggle" class="ghost pill small-btn filters-toggle" aria-expanded="false"`, `<div id="filters" hidden>`,
		`<button type="button" id="cancel" class="ghost pill small-btn">Cancel</button>`,
		`<button type="button" id="hidden-back" class="ghost pill small-btn">Back to the tabs</button>`,
		`<button type="button" id="with-aka" class="ghost pill small-btn" hidden`,
		`<button type="button" id="openraw" class="ghost pill small-btn" data-tip="`,
		`<button type="button" id="reveal" class="ghost pill small-btn" data-tip="`,
		`<a id="saveraw" class="ghost pill small-btn btn-link" data-tip="Save this log as a .txt file. You choose where." href="#" download>Save a copy as .txt</a>`,
		`<button type="button" id="backup-show" class="ghost pill small-btn" hidden`,
		`<button type="button" id="size-reset" class="ghost pill small-btn"`,
		`<input type="radio" name="export-look" value="mine" checked> My current look`,
		`<input type="radio" name="export-look" value="plain"> Plain, for printing`,
		"Initials replaces full names. A name written inside a message may stay.",
		"Opens in Excel or Google Sheets. No spreadsheet program? Choose Markdown or HTML.",
		`id="rezbanner"`, `id="building"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("index.html lacks %q", want)
		}
	}
	for _, gone := range []string{`id="sizebanner"`, `id="nearbybanner"`, `id="backupbanner"`, `id="tidybanner"`, `id="same-banner"`} {
		if strings.Contains(html, gone) {
			t.Errorf("index.html still has %s", gone)
		}
	}
	// The bell sits left of Check for new chats.
	inOrder(t, html, `id="bell"`, `id="update"`)
	for _, want := range []string{
		`" since you last opened Keepsake"`, `"Notifications, " + fresh + " new"`,
		`window.showSaveFilePicker({ id: "keepsake-save", startIn: "documents", suggestedName: name`,
		`if (e.name === "AbortError") return { cancelled: true };`,
		`"Saved as " + r.saved + "."`,
	} {
		if !strings.Contains(js, want) {
			t.Errorf("app.js lacks %q", want)
		}
	}
	// The pulse is short and never drawn when the computer asks for less
	// motion.
	if !strings.Contains(css, ".bell.pulse { animation: bellpulse 1.2s ease-in-out 3; }") ||
		!strings.Contains(css, "@media (prefers-reduced-motion: reduce) { .bell.pulse { animation: none; } }") {
		t.Error("the bell's pulse is not short, or ignores reduced motion")
	}
	if strings.Contains(js, "innerHTML") {
		t.Error("app.js uses innerHTML")
	}
}

// TestAccentContrast (v0.18.1): in every look the accent buttons' text is
// at least 4.5:1 on their tint, resting and hovered, over the window, a
// panel and a raised panel (the bell's notices sit on a panel), and their
// border is at least 3:1 on each.
func TestAccentContrast(t *testing.T) {
	css := page(t, "app.css")
	for _, from := range []string{":root {", `:root[data-look="light"] {`, `:root[data-look="katara"] {`} {
		v := look(t, css, from)
		pg := rgb(t, v["bg"], [3]float64{})
		for _, surface := range []string{"bg", "bg2", "panel", "panel-hi"} {
			under := rgb(t, v[surface], pg)
			for _, c := range []struct{ bg, ink string }{{"accent-bg", "accent-ink"}, {"accent-bg-hi", "accent-ink-hi"}} {
				if v[c.bg] == "" || v[c.ink] == "" {
					t.Fatalf("%s does not set --%s and --%s", from, c.bg, c.ink)
				}
				tint := rgb(t, v[c.bg], under)
				if r := contrast(rgb(t, v[c.ink], tint), tint); r < 4.5 {
					t.Errorf("%s: --%s on --%s over --%s is %.2f:1", from, c.ink, c.bg, surface, r)
				}
				if r := contrast(rgb(t, v["rose"], tint), under); r < 3 {
					t.Errorf("%s: accent border over --%s is %.2f:1", from, surface, r)
				}
			}
		}
	}
}

// TestTidyUpTwoPage pins v0.18.1's parts of the page: which buttons are
// accent, windows that keep the scroll, and the raw window's Save button.
func TestTidyUpTwoPage(t *testing.T) {
	html, js, css := page(t, "index.html"), page(t, "app.js"), page(t, "app.css")
	for _, want := range []string{
		`<button type="button" id="raw-save" class="ghost pill small-btn"`,
		`<p id="raw-save-msg" class="small muted saved-line" role="status" hidden></p>`,
		`id="export-line" class="ghost accent pill small-btn"`,
		`id="conv-export" class="ghost accent pill small-btn"`,
		`<button type="submit" class="primary pill" data-tip="Find these words in your chats. Pressing Enter does the same.">Search</button>`,
		`<button type="button" id="export-save" class="primary pill small-btn">Save…</button>`,
		"and the search filters (folded again)",
		// Cancel, dismiss and navigation stay plain ghost pills.
		`<button type="button" id="export-cancel" class="ghost pill small-btn">`,
		`<button type="button" id="raw-close" class="ghost pill small-btn" data-tip="Close this log and go back.">Close</button>`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("index.html lacks %q", want)
		}
	}
	if strings.Contains(html, `<a id="raw-save"`) {
		t.Error("the raw window's Save is still a link")
	}
	for _, want := range []string{
		`class: "ghost accent pill small-btn export-results"`,
		`(a.primary ? "ghost accent" : "ghost") + " pill small-btn btn-link"`,
		`$("raw-save").addEventListener("click", saveRawWindow);`,
		`const page = { filtersOpen: false, travelPinnedFolded: false };`,
		`$("filters").hidden = !page.filtersOpen;`,
	} {
		if !strings.Contains(js, want) {
			t.Errorf("app.js lacks %q", want)
		}
	}
	for _, want := range []string{
		"html:has(dialog[open]) { overflow: hidden; scrollbar-gutter: stable; }",
		"overflow: auto; overscroll-behavior: contain;", // the bell panel
		"#raw[open] { display: flex; flex-direction: column; overflow: hidden; }",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("app.css lacks %q", want)
		}
	}
	if strings.Contains(js, "innerHTML") {
		t.Error("app.js uses innerHTML")
	}
}
