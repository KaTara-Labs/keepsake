package server

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"keepsake/internal/profiles"
)

// TestProfileAPI (v0.14.0): Show profile's two read-only calls, on the
// made-up logs, behind the session like every other call.
func TestProfileAPI(t *testing.T) {
	s := newTestServer(t)
	if w := s.do("GET", "/api/profile?key=maple+fairweather", s.host(), false); w.Code != http.StatusForbidden {
		t.Errorf("profile without the session: %d", w.Code)
	}
	var p struct {
		Profile struct {
			Name string
			Talk struct {
				TalkingDays int
				FirstTalk   string
			}
			Cover struct{ Lines, Placed, Percent int }
		}
		Ms *int64
	}
	var charts struct {
		Profile struct {
			Talk struct {
				Months   []struct{ Month string }
				Calendar struct {
					From  string
					Lines []int
				}
			}
		}
	}
	w := s.do("GET", "/api/profile?"+url.Values{"key": {"maple fairweather"}}.Encode(), s.host(), true)
	if w.Code != http.StatusOK {
		t.Fatalf("profile: %d %s", w.Code, w.Body)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	// v0.14.1: the chart data comes with the numbers.
	json.Unmarshal(w.Body.Bytes(), &charts)
	if m := charts.Profile.Talk.Months; len(m) != 18 || m[17].Month != "2026-11" || charts.Profile.Talk.Calendar.From == "" || len(charts.Profile.Talk.Calendar.Lines) == 0 {
		t.Errorf("chart data = %+v", charts.Profile.Talk)
	}
	if p.Profile.Name != "Maple Fairweather" || p.Profile.Talk.TalkingDays != 2 || p.Profile.Talk.FirstTalk != "2026-10-30" || p.Ms == nil {
		t.Errorf("profile = %+v", p)
	}
	if w := s.do("GET", "/api/profile?key=midnight+market", s.host(), true); w.Code != http.StatusBadRequest {
		t.Errorf("a group's profile: %d", w.Code)
	}

	var a struct {
		Answer struct {
			Button string
			Cards  []struct {
				Day   string
				Lines []struct{ ID int64 }
			}
			Empty string
		}
	}
	w = s.do("GET", "/api/profile/ask?"+url.Values{"key": {"maple fairweather"}, "button": {"first"}}.Encode(), s.host(), true)
	if w.Code != http.StatusOK {
		t.Fatalf("ask: %d %s", w.Code, w.Body)
	}
	json.Unmarshal(w.Body.Bytes(), &a)
	if a.Answer.Button != "first" || len(a.Answer.Cards) != 1 || a.Answer.Cards[0].Day != "2026-10-30" || a.Answer.Cards[0].Lines[0].ID == 0 {
		t.Errorf("ask = %+v", a)
	}
	w = s.do("GET", "/api/profile/ask?"+url.Values{"key": {"maple fairweather"}, "q": {"what is the weather"}}.Encode(), s.host(), true)
	json.Unmarshal(w.Body.Bytes(), &a)
	if w.Code != http.StatusOK || a.Answer.Button != "" || !strings.HasPrefix(a.Answer.Empty, "I don't know how to answer that yet.") {
		t.Errorf("unknown question: %d %+v", w.Code, a)
	}
}

// TestShowProfilePage (v0.14.0): Show profile is on a Friends row's menu,
// after Move to… and Hide and before More, and beside the chat view's
// ⋯ Menu, for friends only. The page holds the info box in the agreed words, the
// Ask line with its four buttons, and draws only in theme colours.
func TestShowProfilePage(t *testing.T) {
	js := page(t, "app.js")
	items := between(t, js, "function rowMenuItems(p) {", "\n}\n")
	inOrder(t, items, `label: "Move to…"`, `"Hide from lists`, `"Show profile"`, `label: "More"`, `"Merge into…"`)
	if !strings.Contains(items, `if (p.place === "friends") items.push({ text: "Show profile", tip: MENU_TIPS.profile, run: () => openProfile(p) });`) {
		t.Error("Show profile is not limited to friend rows")
	}
	if !strings.Contains(js, `$("conv-profile").hidden = p.place !== "friends";`) {
		t.Error("the chat view's Show profile button is not limited to friends")
	}
	html := page(t, "index.html")
	head := between(t, html, `<div class="conv-acts">`, `</div>`)
	inOrder(t, head, `id="conv-menu"`, `id="conv-profile"`, "Show profile")

	dlg := between(t, html, `<dialog id="profile"`, `</dialog>`)
	for _, want := range []string{
		"These numbers are only as good as the chat logs Keepsake has. Logs can be missing, from before you started saving them, split across computers, or not saved on some days, so treat this as a friendly guide, not the whole truth.",
		"Only direct messages (IMs) are counted: groups, conferences and nearby chat are not.",
		"These numbers work best when your viewer writes timestamps in the chat logs. Without them Keepsake cannot tell what day or time something was said.",
	} {
		if !strings.Contains(dlg, want) {
			t.Errorf("the info box lacks %q", want)
		}
	}
	// v0.14.1: the info box moved into "How much of the logs counted",
	// behind "Why it is a guide", after the stats.
	inOrder(t, dlg, `id="profile-ask"`, `data-ask="first">First time we talked`,
		`data-ask="mention">First time anyone mentioned them`, `data-ask="last">Last time we talked`,
		`data-ask="rezday">Rezday / birthday mentions`, `id="profile-stats"`, `id="profile-why" class="pf-fold profile-info" hidden`)
	if !strings.Contains(js, `"Ask about " + rowTitle(row) + "... try “when did we first meet”"`) {
		t.Error("the Ask line does not name the friend")
	}
	if !strings.Contains(js, `"Possible: check the line.`) {
		t.Error("evidence cards lack the short disclaimer")
	}
	if !strings.Contains(js, `"No logs here (`) || strings.Contains(js, "you did not talk") {
		t.Error("a stretch with no logs is not worded as missing logs")
	}

	// The page's security policy refuses style attributes: sizes are set
	// through the DOM.
	if strings.Contains(js, `style: "`) {
		t.Error("an element is given a style attribute, which the page's security policy refuses")
	}
	// Only theme variables in the profile's styles, so every look draws it.
	css := between(t, page(t, "app.css"), "/* Show profile (v0.14.0)", "@media (max-width: 560px)")
	if m := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b|rgba?\(`).FindString(regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(css, "")); m != "" {
		t.Errorf("the profile styles use a fixed colour %s", m)
	}
}

// TestProfilePageDesign (v0.14.1): Show profile is the agreed profile
// page: a header card with the first letter in a ring, the name, the
// talking dates and Show chat / Close; Ask the logs; four big numbers;
// five charts drawn as plain SVG, each with words for screen readers; the
// coverage ring with the full list and the info box behind two links.
// Nothing is a dead control. (v0.15.0 adds the camera, the tags and "Your
// notes": see TestProfileMineDesign.)
func TestProfilePageDesign(t *testing.T) {
	html := page(t, "index.html")
	js := page(t, "app.js")
	dlg := between(t, html, `<dialog id="profile"`, `</dialog>`)
	inOrder(t, dlg, `class="pf-pic"><span id="profile-initial" aria-hidden="true">`, `>Friend profile<`, `id="profile-title" class="pf-name"`,
		`id="profile-since"`, `id="profile-chat"`, ">Show chat<", `id="profile-close"`, ">Close<",
		">Ask the logs<", `id="profile-ask"`, `class="primary pf-ask-go">Ask<`, `id="profile-answer"`,
		`id="profile-stats"`, `id="profile-ring"`, "How much of the logs counted", `id="profile-cover-line"`,
		"Only direct messages count. It works best when your viewer writes timestamps.",
		`aria-controls="profile-left">See what was left out<`, `aria-controls="profile-why">Why it is a guide<`,
		`id="profile-left" class="pf-fold" hidden`, `id="profile-why"`)
	if strings.Contains(strings.ToLower(dlg), "coming soon") {
		t.Error("the profile page has a coming-soon box")
	}
	prof := between(t, js, "// ---------- the profile page (v0.14.1)", "// askProfile answers")
	for _, gone := range []string{"Use this", "Add tag", "camera", "wins", "winner"} {
		if strings.Contains(prof, gone) {
			t.Errorf("the profile page's code says %q", gone)
		}
	}
	// The four tiles, in order, with their words.
	inOrder(t, prof, `"days talked", "every day you both spoke"`, `"day streak", fmtRange(t.longest.from, t.longest.to)`,
		`"of your friends"`, `"you talk with " + who + " more than this many"`, `"quiet days, then back", "the longest pause ended "`)
	// The five charts, each an SVG with role "img" and words, or a split
	// bar with its shares in words.
	inOrder(t, prof, "function monthCard(", `"Days you talked, month by month", chartSvg(`,
		"function hourCard(", `"When you talk", chartSvg(`,
		"function weekCard(", `"Your week", chartSvg(`,
		"function calendarCard(", `"Every day you talked, last " + weeks + " weeks", chartSvg(`,
		"function linesCard(", `"Who does the talking"`, "function helloCard(", `"Who says hello first"`)
	if !strings.Contains(prof, `svg("svg", { viewBox: "0 0 " + w + " " + h, class: "pf-chart", role: "img", "aria-label": label }`) {
		t.Error("a chart is not an image with words for screen readers")
	}
	if !strings.Contains(prof, `el("div", { class: "pf-split", role: "img", "aria-label": words + " " + unit })`) {
		t.Error("a split bar has no words for screen readers")
	}
	// Never colour alone: the calendar's longest streak is round, the
	// busiest bar has its number, and every chart has a caption.
	for _, want := range []string{`svg("circle", { cx: x + 6, cy: y + 6, r: 6, class: "pc-streak" }`, `class: "pc-best-label" }, num(most))`, `["k-hi k-round", "your longest streak"]`} {
		if !strings.Contains(prof, want) {
			t.Errorf("the charts lack %s", want)
		}
	}
	if n := strings.Count(prof, "pfCaption("); n < 6 {
		t.Errorf("only %d chart captions", n)
	}
	// No chart library and nothing fetched: the page loads only its own
	// scripts.
	for _, m := range regexp.MustCompile(`<script[^>]*src="([^"]+)"`).FindAllStringSubmatch(html, -1) {
		if m[1] != "app.js" && m[1] != "settings.js" && !strings.HasPrefix(m[1], "/") {
			t.Errorf("the page loads %s", m[1])
		}
	}
	// No emoji: the ✦ is a typographic glyph, as on the KaTara Labs site.
	for _, s := range []string{dlg, prof} {
		for _, r := range s {
			if r >= 0x1F000 || (r >= 0x2600 && r <= 0x27BF && r != '✦') {
				t.Errorf("the profile page has the emoji %q", r)
			}
		}
	}

	// Every look sets the page's colours, and they are clear on a card: the
	// main chart colour at least 3:1 (WCAG's rule for chart marks); the
	// highlight colour, the tile numbers and the words at least 4.5:1, as
	// the highlight also writes small labels ("best month").
	css := page(t, "app.css")
	for _, from := range []string{":root {", `:root[data-look="light"] {`, `:root[data-look="katara"] {`} {
		vars := look(t, css, from)
		card := rgb(t, vars["panel"], rgb(t, vars["bg"], [3]float64{}))
		for _, v := range []string{"card-line", "chart", "chart-hi"} {
			if vars[v] == "" {
				t.Fatalf("%s does not set --%s", from, v)
			}
		}
		for v, min := range map[string]float64{"chart": 3, "chart-hi": 4.5, "rose": 4.5, "attn": 4.5, "lav": 4.5, "cream": 4.5, "text": 4.5, "muted": 4.5} {
			if r := contrast(rgb(t, vars[v], card), card); r < min {
				t.Errorf("%s --%s on a card is %.2f:1, want at least %.1f:1", from, v, r, min)
			}
		}
	}
	if kl := look(t, css, `:root[data-look="katara"] {`); kl["card-line"] != "#26334c" || kl["chart"] != "#62e4ec" || kl["chart-hi"] != "#fa77b4" {
		t.Errorf("KaTara Labs' profile colours are not the website's: %v", kl)
	}
}

// TestProfileMineAPI (v0.15.0): the picture and notes calls, behind the
// session like every other call. A picture's bytes are the body; it is
// served back by its name; the list rows carry it; notes up to the limit
// fit in one request; Remove and Undo go through /api/profile/mine.
func TestProfileMineAPI(t *testing.T) {
	s := newTestServer(t)
	var buf bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 40, 30))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	png.Encode(&buf, img)

	post := func(target, ct string, body []byte, cookie bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", target, bytes.NewReader(body))
		r.Host = s.host()
		r.Header.Set("Content-Type", ct)
		if cookie {
			r.AddCookie(&http.Cookie{Name: cookieName, Value: s.token})
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w
	}
	key := url.Values{"key": {"maple fairweather"}}.Encode()
	if w := post("/api/profile/picture?"+key, "application/octet-stream", buf.Bytes(), false); w.Code != http.StatusForbidden {
		t.Errorf("picture without the session: %d", w.Code)
	}
	if w := post("/api/profile/picture?"+key, "multipart/form-data", buf.Bytes(), true); w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("picture as a form: %d", w.Code)
	}
	if w := post("/api/profile/picture?"+key, "application/octet-stream", []byte("not a picture"), true); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "PNG, JPEG or GIF picture (other kinds are not supported yet)") {
		t.Errorf("a bad file: %d %s", w.Code, w.Body)
	}
	if w := post("/api/profile/picture?"+key, "application/octet-stream", make([]byte, profiles.MaxSource+1), true); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "15 MB") {
		t.Errorf("a huge file: %d %s", w.Code, w.Body)
	}
	if w := post("/api/profile/picture?"+key, "application/octet-stream", buf.Bytes(), true); w.Code != http.StatusOK {
		t.Fatalf("picture: %d %s", w.Code, w.Body)
	}
	var p struct {
		Profile struct {
			Mine struct {
				Picture string
				Notes   struct{ Notes string }
			}
		}
	}
	w := s.do("GET", "/api/profile?"+key, s.host(), true)
	json.Unmarshal(w.Body.Bytes(), &p)
	name := p.Profile.Mine.Picture
	if name == "" {
		t.Fatalf("no picture: %s", w.Body)
	}
	w = s.do("GET", "/api/profile/picture/"+name, s.host(), true)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/png" || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("serve: %d %v", w.Code, w.Header())
	}
	for _, bad := range []string{"../profiles.json", "x.png", strings.Repeat("a", 64) + ".png"} {
		if w := s.do("GET", "/api/profile/picture/"+url.PathEscape(bad), s.host(), true); w.Code != http.StatusNotFound {
			t.Errorf("served %q: %d", bad, w.Code)
		}
	}
	var people struct {
		People []struct{ Key, Picture string }
	}
	json.Unmarshal(s.do("GET", "/api/people?list=friends", s.host(), true).Body.Bytes(), &people)
	shown := 0
	for _, r := range people.People {
		if r.Picture != "" {
			shown++
			if r.Key != "maple fairweather" || r.Picture != name {
				t.Errorf("row %+v", r)
			}
		}
	}
	if shown != 1 {
		t.Errorf("%d rows with a picture", shown)
	}

	// Notes of 4,000 characters (each two bytes) fit in one request.
	long := strings.Repeat("é", 4000)
	body, _ := json.Marshal(map[string]any{"key": "maple fairweather", "notes": map[string]any{"notes": long, "tags": []string{"lighthouse"}}})
	if w := post("/api/profile/notes", "application/json", body, true); w.Code != http.StatusOK {
		t.Fatalf("notes: %d %s", w.Code, w.Body)
	}
	body, _ = json.Marshal(map[string]any{"key": "maple fairweather", "notes": map[string]any{"notes": long + "é"}})
	if w := post("/api/profile/notes", "application/json", body, true); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "too long") {
		t.Errorf("notes over the limit: %d %s", w.Code, w.Body)
	}
	p.Profile.Mine.Picture, p.Profile.Mine.Notes.Notes = "", ""
	json.Unmarshal(s.do("GET", "/api/profile?"+key, s.host(), true).Body.Bytes(), &p)
	if p.Profile.Mine.Notes.Notes != long {
		t.Error("the notes were not saved whole")
	}

	// The Inbox Archive lists both saves; Undo and Remove work.
	var h struct {
		Entries []struct {
			ID          int
			Kind, Store string
			To, Name    string
			Undone      bool
		}
	}
	json.Unmarshal(s.do("GET", "/api/sorting", s.host(), true).Body.Bytes(), &h)
	if len(h.Entries) != 2 || h.Entries[0].Kind != "notes" || h.Entries[1].Kind != "picture" || h.Entries[1].Store != "profiles" || h.Entries[1].To != "added" {
		t.Fatalf("Change History: %+v", h.Entries)
	}
	act := func(v map[string]any) int {
		b, _ := json.Marshal(v)
		return post("/api/profile/mine", "application/json", b, true).Code
	}
	if c := act(map[string]any{"action": "undo", "id": h.Entries[0].ID}); c != http.StatusOK {
		t.Errorf("undo: %d", c)
	}
	if c := act(map[string]any{"action": "removepicture", "key": "maple fairweather"}); c != http.StatusOK {
		t.Errorf("remove: %d", c)
	}
	if c := act(map[string]any{"action": "removepicture", "key": "maple fairweather"}); c != http.StatusBadRequest {
		t.Errorf("remove twice: %d", c)
	}
	if c := act(map[string]any{"action": "explode"}); c != http.StatusBadRequest {
		t.Errorf("unknown action: %d", c)
	}
	p.Profile.Mine.Picture, p.Profile.Mine.Notes.Notes = "", ""
	json.Unmarshal(s.do("GET", "/api/profile?"+key, s.host(), true).Body.Bytes(), &p)
	if p.Profile.Mine.Picture != "" || p.Profile.Mine.Notes.Notes != "" {
		t.Errorf("after undo and remove: %+v", p.Profile.Mine)
	}
}

// TestProfileMineDesign (v0.15.0): the camera on the picture, the saved
// rezday and tags as chips under the name, and the dashed "Your notes"
// card (Rezday, How we met, Notes, Tags, Save and Cancel, the calm line),
// in theme colours only; Use this on a possible rezday; leaving with
// changes not saved asks first; no field cuts text by itself.
func TestProfileMineDesign(t *testing.T) {
	html := page(t, "index.html")
	js := page(t, "app.js")
	css := page(t, "app.css")
	dlg := between(t, html, `<dialog id="profile"`, `</dialog>`)
	inOrder(t, dlg, `class="pf-pic"`, `id="profile-cam" class="pf-cam"`, `accept="image/png,image/jpeg,image/gif"`, `id="profile-title"`,
		`id="profile-chips"`, `id="profile-stats"`, `class="pf-card pf-mine"`, ">Yours<",
		"Saved in your archive and included in backups, with Undo. Keepsake never changes your chat logs.",
		">Rezday<", `id="pm-rezday"`, ">How we met<", `id="pm-met"`, ">Notes<", `id="pm-notes"`, ">Tags<", `id="pm-tags"`, "+ Add tag",
		`id="pm-save" class="primary pf-btn">Save<`, `id="pm-cancel" class="ghost pf-btn">Cancel<`, `id="profile-ring"`)
	if strings.Contains(dlg, "maxlength") {
		t.Error("a field cuts text by itself (maxlength)")
	}
	for _, want := range []string{
		`.pf-mine { border-style: dashed;`, `.pf-eyebrow.pf-yours { color: var(--chart-hi); }`, `.pf-cam:disabled { visibility: hidden; }`,
	} {
		if !strings.Contains(css, want) {
			t.Errorf("app.css lacks %s", want)
		}
	}
	for _, want := range []string{
		`c.rezdays.length > 1 ? "Use " + d : "Use this"`, `"Yours: " + own`, `"Filled in from the logs. Press Save to keep it."`,
		`"Typed by you, so it wins over the logs."`, `function leaveProfile(go) {`, `if (!mineDirty()) return;`,
		`"Added a picture for "`, `"Changed notes for "`, `e.store === "profiles" ? mineAct({ action, id: e.id })`,
		`p.picture ? el("img", { class: "circle pic", src: picURL(p.picture), alt: "" })`,
	} {
		if !strings.Contains(js, want) {
			t.Errorf("app.js lacks %s", want)
		}
	}
	if !strings.Contains(html, `id="leave-title">Leave without saving?<`) {
		t.Error("no box asks before leaving with changes not saved")
	}
	// The notes are never written into the Inbox Archive's words.
	desc := between(t, js, "function describe(e) {", "\n}\n")
	if strings.Contains(desc, "e.notes") || strings.Contains(desc, "rezday") {
		t.Error("Change History shows the notes themselves")
	}
	// Only theme variables, and the "Yours" pink and the over-the-limit
	// pink read clearly on a card in every look; the dashed edge shows at
	// least as clearly as a card's own edge.
	part := between(t, css, `/* The friend's picture and "Your notes" (v0.15.0)`, "/* Ask the logs. */")
	if m := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b|rgba?\(`).FindString(regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(part, "")); m != "" {
		t.Errorf("the notes styles use a fixed colour %s", m)
	}
	for _, from := range []string{":root {", `:root[data-look="light"] {`, `:root[data-look="katara"] {`} {
		vars := look(t, css, from)
		card := rgb(t, vars["panel"], rgb(t, vars["bg"], [3]float64{}))
		for v, min := range map[string]float64{"chart-hi": 4.5, "attn": 4.5, "muted": 4.5} {
			r := contrast(rgb(t, vars[v], card), card)
			t.Logf("%s --%s on a card %.2f:1", from, v, r)
			if r < min {
				t.Errorf("%s --%s on a card is %.2f:1, want at least %.1f:1", from, v, r, min)
			}
		}
		if dashed, edge := contrast(rgb(t, vars["line"], card), card), contrast(rgb(t, vars["card-line"], card), card); dashed < edge {
			t.Errorf("%s the dashed edge (%.2f:1) is fainter than a card's edge (%.2f:1)", from, dashed, edge)
		}
		// The camera's icon on its button.
		cam := rgb(t, vars["rose"], card)
		if r := contrast(rgb(t, hex6(vars["on-rose"]), cam), cam); r < 3 {
			t.Errorf("%s camera icon %.2f:1", from, r)
		} else {
			t.Logf("%s camera icon %.2f:1", from, r)
		}
	}
}

// hex6 writes a three-digit colour (#fff) with six digits.
func hex6(c string) string {
	if len(c) == 4 && c[0] == '#' {
		return "#" + string([]byte{c[1], c[1], c[2], c[2], c[3], c[3]})
	}
	return c
}
