package server

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// TestCalendarAPI (v0.16.0): the Calendar and the banner, behind the
// session like every other call, on the made-up logs.
func TestCalendarAPI(t *testing.T) {
	s := newTestServer(t)
	if w := s.do("GET", "/api/calendar?year=2027&month=10", s.host(), false); w.Code != http.StatusForbidden {
		t.Errorf("calendar without the session: %d", w.Code)
	}
	var v struct {
		Calendar struct {
			Year, Month int
			Today       string
			Friends     int
			Entries     []struct {
				Kind, Key, Name, Date string
				Years                 int
			}
			Unread []struct{ Name string }
			People map[string]struct{ Name, Place string }
		}
		Ms *int64
	}
	w := s.do("GET", "/api/calendar?year=2027&month=10", s.host(), true)
	if w.Code != http.StatusOK {
		t.Fatalf("calendar: %d %s", w.Code, w.Body)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	c := v.Calendar
	found := false
	for _, e := range c.Entries {
		if e.Kind == "anniversary" && e.Key == "maple fairweather" && e.Date == "2027-10-30" && e.Years == 1 {
			found = true
		}
	}
	if c.Year != 2027 || c.Month != 10 || c.Friends == 0 || !found || c.People["maple fairweather"].Place != "friends" || c.Unread == nil || v.Ms == nil {
		t.Errorf("calendar = %+v", v)
	}
	if w := s.do("GET", "/api/calendar?year=2027&month=13", s.host(), true); w.Code != http.StatusBadRequest {
		t.Errorf("month 13: %d", w.Code)
	}

	// The banner and its two settings.
	var b struct {
		Show          bool
		Rezdays       []struct{ Name, When string }
		Anniversaries int
	}
	if w := s.do("GET", "/api/calendar/banner", s.host(), true); w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &b) != nil || b.Rezdays == nil {
		t.Errorf("banner: %d %s", w.Code, w.Body)
	}
	for _, a := range []string{"nottoday", "off", "on"} {
		if w := s.post("/api/calendar/banner", `{"action":"`+a+`"}`, "application/json"); w.Code != http.StatusOK {
			t.Errorf("%s: %d %s", a, w.Code, w.Body)
		}
	}
	if w := s.post("/api/calendar/banner", `{"action":"explode"}`, "application/json"); w.Code != http.StatusBadRequest {
		t.Errorf("unknown action: %d", w.Code)
	}
	if w := s.post("/api/calendar/banner", "action=off", "application/x-www-form-urlencoded"); w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("not JSON: %d", w.Code)
	}
	var st struct{ RezdayBanner bool }
	w = s.do("GET", "/api/settings", s.host(), true)
	if json.Unmarshal(w.Body.Bytes(), &st) != nil || !st.RezdayBanner {
		t.Errorf("settings after on: %s", w.Body)
	}
	// Not today was pressed: nothing shows again today.
	if w := s.do("GET", "/api/calendar/banner", s.host(), true); json.Unmarshal(w.Body.Bytes(), &b) != nil || b.Show {
		t.Errorf("banner after Not today: %s", w.Body)
	}
}

// TestCalendarPage (v0.16.0, v0.16.1): the Calendar is a page in the top
// bar between Search and Settings (#calendar), not a tab beside Friends,
// Conferences and Groups, with the same Avatar picker as Search; the page, key, footnote, warning bar, banner and
// Settings switch hold the agreed words; the three kinds differ by edge and mark
// as well as colour; the grid scrolls inside its box; no emoji.
func TestCalendarPage(t *testing.T) {
	html, js, css := page(t, "index.html"), page(t, "app.js"), page(t, "app.css")
	nav := between(t, html, `<nav class="nav" aria-label="Sections">`, "</nav>")
	inOrder(t, nav, `<a href="#search" id="nav-search"`, ">Search</a>", `<a href="#calendar" id="nav-calendar"`, ">Calendar</a>", `<a href="#settings" id="nav-settings"`, ">Settings</a>")
	tabs := between(t, html, `<div class="ptabs" role="group" aria-label="Left panel">`, "</div>")
	inOrder(t, tabs, `id="tab-friends"`, `id="tab-conferences"`, `id="tab-groups"`, `id="tab-results"`)
	if strings.Contains(tabs, "Calendar") || strings.Contains(html, "tab-calendar") {
		t.Error("the Calendar is still in the Friends, Conferences and Groups row")
	}
	view := between(t, html, `<div id="view-calendar" hidden>`, "<!-- Settings, in four tabs.")
	inOrder(t, view, `<div id="cal-avatars" role="group" data-words-label="pick">`, `<div id="cal-box" class="cal">`)
	inOrder(t, html, `<div id="view-search">`, `<div id="view-calendar" hidden>`, `<div id="view-settings" class="settings" hidden>`)
	cal := view[strings.Index(view, `<div id="cal-box" class="cal">`):]
	for _, want := range []string{
		`<h2 class="cal-title">Rezdays and anniversaries</h2>`,
		"<b>This calendar only shows the rezdays Keepsake knows about.</b> To add one, open a friend's profile and fill in <b>Your notes → Rezday</b>.",
		"Dates found in your chat logs are marked so you can tell them apart (see the key below).",
		`aria-label="Previous month"`, `aria-label="Next month"`, `id="cal-today" class="ghost pill small-btn">Today</button>`,
		"<b>Yours</b>", "<b>Anniversary*</b>", "<b>Guess from chat ?</b>",
		"Someone mentioned a date in chat, like “my rezday is March 5”.",
		"Not a real date: Keepsake only guessed it from the words.",
		`<span class="cal-star" aria-hidden="true">*</span> Based on chat logs available, could be off.`,
		">Coming up</h3>", ">Couldn't read these</h3>", "Open the profile to fix the spelling.",
		`<div class="cal-scroll">`,
	} {
		if !strings.Contains(cal, want) {
			t.Errorf("the Calendar lacks %q", want)
		}
	}
	inOrder(t, cal, "cal-warn", "cal-month", "cal-grid", "cal-key", "cal-foot", "Coming up", "Couldn't read these")
	banner := between(t, html, `<div id="rezbanner"`, "</div>\n  </div>")
	for _, want := range []string{"Rezdays this week:", ">Open Calendar</button>", ">Not today</button>"} {
		if !strings.Contains(banner, want) {
			t.Errorf("the banner lacks %q", want)
		}
	}
	if !strings.Contains(html, `<input type="checkbox" id="rezbanner-on"> Show the rezday banner when Keepsake opens</label>`) {
		t.Error("Settings has no rezday banner switch")
	}
	if !strings.Contains(page(t, "settings.js"), "look, size levels, the rezday banner (back on), the search filters (folded again)") {
		t.Error("the Reset settings box does not list the rezday banner")
	}
	// Kinds: edge style and mark, not colour alone.
	for _, want := range []string{
		".k-yours.chip-cal { border: 1px solid var(--cal-yours);",
		".k-anniv.chip-cal { border: 1px solid var(--cal-anniv);",
		".k-guess.chip-cal { border: 1px dashed var(--cal-guess);",
		// v0.17.0: no sideways scroll; a narrow month card draws compact
		// marks that keep the kind's edge and sign, and the key matches.
		".cal-scroll { margin-top: 16px; }",
		".cal-main { flex: 999 1 640px; min-width: 0; container: calmonth / inline-size; }",
		"@container calmonth (max-width: 639px) {",
		".chip-cal .chip-name { display: none; }",
		".cal-grid .chip-cal { pointer-events: none; }",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("app.css lacks %q", want)
		}
	}
	for _, want := range []string{
		`yours: { cls: "k-yours", word: "Yours", mark: ""`,
		`anniversary: { cls: "k-anniv", word: "Anniversary*", mark: "*"`,
		`guess: { cls: "k-guess", word: "Guess ?", mark: "?"`,
		"const CAL_DAY_CHIPS = 2;",
		`"+" + (es.length - shown), el("span", { class: "cal-more-words" }, " more")`,
		// v0.17.0: the loading line and the error with Try again.
		`"Couldn't open the Calendar: " + e.message`,
		`"Try again")`,
		"const CAL_LOADING_MS = 250;",
		`start.setUTCDate(1 - first.getUTCDay()); // Sunday first`,
		`["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"]`,
		"Nobody has a date this month.",
		"No friends yet.",
		// #calendar is the Calendar's address; one Avatar choice for both pages.
		`const calendar = view === "calendar";`,
		// v0.19.0: Travel is a fourth page beside them.
		`["nav-search", !settings && !calendar && !travel], ["nav-calendar", calendar], ["nav-travel", travel], ["nav-settings", settings]`,
		`if (location.hash !== "#calendar") location.hash = "#calendar";`,
		`for (const id of ["avatars", "cal-avatars", "travel-avatars"])`,
	} {
		if !strings.Contains(js, want) {
			t.Errorf("app.js lacks %q", want)
		}
	}
	if strings.Contains(css, "min-width: 660px") || strings.Contains(between(t, css, ".cal-scroll {", "}"), "overflow-x") {
		t.Error("the month still scrolls sideways in a narrow window")
	}
	if !strings.Contains(html, `<p id="cal-loading" class="muted cal-loading" role="status" hidden>Looking through your chats for dates…</p>`) {
		t.Error("no loading line for the first Calendar open")
	}
	// One chip when a day has more than two.
	if !strings.Contains(js, "const shown = es.length > CAL_DAY_CHIPS ? 1 : es.length;") {
		t.Error("a day with three entries does not show one chip and +N more")
	}
	// The banner never shows a guess: the page draws only what the app
	// sends, and the app sends rezdays and a count.
	bannerJS := between(t, js, "async function loadRezBanner() {", "\n}\n")
	if strings.Contains(bannerJS, "guess") {
		t.Error("the banner code mentions guesses")
	}
	// No emoji anywhere in the new parts.
	for _, s := range []string{cal, banner, between(t, js, "// ---------- the Calendar and the rezday banner (v0.16.0) ----------", "function showView() {")} {
		for _, r := range s {
			if r >= 0x1F000 || (r >= 0x2600 && r <= 0x27BF && r != '✦') {
				t.Errorf("the Calendar has the emoji %q", r)
			}
		}
	}
	if regexp.MustCompile(`coming soon`).MatchString(strings.ToLower(cal)) {
		t.Error("the Calendar says coming soon")
	}
}

// TestCalendarContrast (v0.16.0): in every look, the three kinds' text
// (names on their chips, the * and ? marks, the kind words in Coming up)
// is at least 4.5:1, and their edges at least 3:1 on a day.
func TestCalendarContrast(t *testing.T) {
	css := page(t, "app.css")
	for _, from := range []string{":root {", `:root[data-look="light"] {`, `:root[data-look="katara"] {`} {
		v := look(t, css, from)
		pg := rgb(t, v["bg"], [3]float64{})
		day := rgb(t, v["bg2"], pg)
		card := rgb(t, v["panel"], pg)
		check := func(name string, fore string, back [3]float64, min float64) {
			r := contrast(rgb(t, fore, back), back)
			t.Logf("%s %-34s %5.2f:1", from, name, r)
			if r < min {
				t.Errorf("%s: %s is %.2f:1, want at least %.1f:1", from, name, r, min)
			}
		}
		for _, k := range []string{"yours", "anniv", "guess"} {
			col := v["cal-"+k]
			if col == "" {
				t.Fatalf("%s does not set --cal-%s", from, k)
			}
			chip := day
			if bg := v["cal-"+k+"-bg"]; bg != "" {
				chip = rgb(t, bg, day)
			}
			check(k+" name on its chip", v["cream"], chip, 4.5)
			check(k+" mark on its chip", col, chip, 4.5)
			check(k+" word on a card", col, card, 4.5)
			check(k+" edge on a day", col, day, 3)
		}
		// The warning bar (the accent's tint on the page, gold until
		// v0.21.1) and the footnote.
		warn := rgb(t, v["accent-bg"], pg)
		check("warning text", v["cream"], warn, 4.5)
		check("warning second sentence", v["muted"], warn, 4.5)
		check("today's number", hex6(v["on-rose"]), rgb(t, v["rose"], day), 4.5)
		check("other-month day number", v["muted"], pg, 4.5)
	}
}
