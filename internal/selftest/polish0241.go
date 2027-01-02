package selftest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/index"
	"keepsake/internal/server"
	"keepsake/internal/settings"
	"keepsake/internal/travel"
)

// polishSteps checks v0.24.1's four small polish items from the real-world
// checks, on an archive of its own ("polish0241"), all made up: two of the
// user's avatars (one turned off), a private chat, nearby chat with a
// system line, a teleport offer that makes a With guess, and a private
// chat of 3,000 lines for the reader's speed.
func (r *run) polishSteps() {
	root := filepath.Join(r.dir, "polish0241")
	logs := filepath.Join(root, "logs")
	arch := filepath.Join(root, "archive")
	wren, orla := filepath.Join(logs, "wren_holloway"), filepath.Join(logs, "orla_penhallow")
	os.MkdirAll(wren, 0o755)
	os.MkdirAll(orla, 0o755)
	at := time.Date(2026, 6, 1, 18, 0, 0, 0, time.UTC)
	stamp := func(d time.Duration) string { return at.Add(d).Local().Format("[2006/01/02 15:04]") }
	agent := "secondlife:///app/agent/0f3c1a2b-0000-4000-8000-00000000abcd/about"
	big := make([]string, 0, 3000)
	for i := 0; i < 3000; i++ {
		who := "Rook Hale"
		if i%2 == 1 {
			who = "Wren Holloway"
		}
		big = append(big, at.Add(-time.Duration(3000-i)*time.Minute).Local().Format("[2006/01/02 15:04]")+"  "+who+fmt.Sprintf(": line %d", i))
	}
	files := map[string]string{
		filepath.Join(wren, travel.FileName): fmt.Sprintf("{'date':d\"%s\",'global_pos':[r%d,r%d,r22],'slurl':'','title':'Mill, Ölmühle'}\n", at.Format(time.RFC3339), 256*4+120, 256*2+64),
		filepath.Join(wren, "chat.txt"): stamp(2*time.Minute) + "  Maple Fairweather: lanterns everywhere\n" +
			stamp(3*time.Minute) + "  Wren Holloway: lanterns are lovely\n" +
			stamp(4*time.Minute) + "  Orla Penhallow: my alt says lanterns too\n" +
			stamp(5*time.Minute) + "  Second Life: Wren Holloway lanterns system line\n",
		filepath.Join(wren, "Maple Fairweather.txt"): stamp(6*time.Minute) + "  Maple Fairweather: private lanterns\n" +
			stamp(7*time.Minute) + "  Wren Holloway: private lanterns back\n",
		filepath.Join(wren, "Zoë Ashgrove.txt"): stamp(-3*time.Minute) + "  Second Life: " + agent +
			" has offered to teleport you to their location (http://maps.secondlife.com/secondlife/%C3%96lm%C3%BChle/118/60/22): come along\n",
		filepath.Join(wren, "Rook Hale.txt"): strings.Join(big, "\n") + "\n",
		filepath.Join(orla, "chat.txt"):      stamp(8*time.Minute) + "  Orla Penhallow: lanterns from orla\n",
	}
	for p, text := range files {
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			r.check("make the v0.24.1 logs", false, "%v", err)
			return
		}
		r.settle(p)
	}
	a, err := app.Open(app.Config{
		LogRoots: []string{logs}, DataDir: arch, StateDir: filepath.Join(root, "state"),
		DefaultDataDir: arch, DefaultLogRoots: []string{logs},
		Settings: settings.Settings{AutoUpdate: "off"},
	})
	if err != nil {
		r.check("open the v0.24.1 archive", false, "%v", err)
		return
	}
	defer a.Close()
	a.StartUpdate(true)
	for deadline := time.Now().Add(2 * time.Minute); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if st, err := a.Status(); err == nil && !st.Running {
			break
		}
	}
	srv, err := server.New(a, 0)
	if err != nil {
		r.check("start the local server", false, "%v", err)
		return
	}
	go srv.Serve()
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Timeout: time.Minute}
	if res, err := c.Get(srv.URL()); err == nil {
		res.Body.Close()
	}
	base := strings.SplitN(srv.URL(), "/?", 2)[0]
	get := func(path string, q url.Values, v any) int {
		res, err := c.Get(base + path + "?" + q.Encode())
		if err != nil {
			return 0
		}
		defer res.Body.Close()
		if s, ok := v.(*string); ok {
			b, _ := io.ReadAll(res.Body)
			*s = string(b)
			return res.StatusCode
		}
		if res.StatusCode == http.StatusOK && v != nil {
			json.NewDecoder(res.Body).Decode(v)
		}
		return res.StatusCode
	}
	post := func(path string, body any) int {
		b, _ := json.Marshal(body)
		res, err := c.Post(base+path, "application/json", bytes.NewReader(b))
		if err != nil {
			return 0
		}
		res.Body.Close()
		return res.StatusCode
	}
	var page, ajs, tjs, css string
	get("/", url.Values{}, &page)
	get("/app.js", url.Values{}, &ajs)
	get("/travel.js", url.Values{}, &tjs)
	get("/app.css", url.Values{}, &css)
	looks := []string{":root {", `:root[data-look="light"] {`, `:root[data-look="katara"] {`}
	lookVar := func(sel, name string) string {
		if v := cssVar(css, sel, name); v != "" {
			return v
		}
		return cssVar(css, ":root {", name)
	}

	// 330. Settings, Checking for new chats by itself: the line is body
	// text at a readable size, its first words bold in the accent (never
	// pink or yellow), at least 4.5:1 in every look, wrapping.
	info := body(ajs, "function pillInfo(s, lines, settingsLine) {")
	parts := 0
	for _, ok := range []bool{
		strings.Contains(page, `<p id="auto-last" class="auto-last" hidden></p>`),
		strings.Contains(info, `el("b", { class: "auto-lead" }, lead)`) && strings.Contains(info, "said.slice(lead.length)"),
		strings.Contains(ajs, "const m = /^(.+?)(?= · |(?<=[.…:])(?: |$))/.exec(said);"),
		strings.Contains(cssRule(css, ".auto-last {"), "color: var(--text); font-size: 15px;") && strings.Contains(cssRule(css, ".auto-last {"), "overflow-wrap: anywhere"),
		strings.Contains(cssRule(css, ".auto-lead {"), "color: var(--accent-ink); font-weight: 700;"),
	} {
		if ok {
			parts++
		}
	}
	low, good := 99.0, 0
	for _, sel := range looks {
		worst := 99.0
		accent := lookVar(sel, "--accent-ink")
		for _, under := range []string{lookVar(sel, "--bg"), lookVar(sel, "--bg2"), lookVar(sel, "--panel")} {
			for _, ink := range []string{lookVar(sel, "--text"), accent} {
				worst = math.Min(worst, contrast(ink, under))
			}
		}
		if worst >= 4.5 && !isYellow(accent) && !strings.EqualFold(accent, lookVar(sel, "--pink")) && !strings.EqualFold(accent, lookVar(sel, "--attn")) {
			good++
		}
		low = math.Min(low, worst)
	}
	r.check("own lines: the Checking for new chats line stands out", parts == 5 && good == 3,
		"%d of 5 parts (the class, the bold lead, how the lead is cut, body text at 15 px that wraps, the accent); the accent, not pink or yellow, and the text at least 4.5:1 in %d of 3 looks, worst %.1f:1", parts, good, low)

	// 331. The user's own lines from the server: search results, the
	// reading pane (a line that is mine and the match) and the
	// conversation view, by either avatar, the turned-off one too; the
	// other person's lines in a private chat, and system lines, are plain.
	if post("/api/avatars/use", map[string]any{"name": "orla_penhallow", "on": false}) != http.StatusOK {
		r.check("own lines: turn an avatar off", false, "could not")
		return
	}
	mineOf := func(ls []index.Line) (mine, plain int, wrong bool) {
		for _, l := range ls {
			if l.Mine {
				mine++
				if l.Kind == "system" || (l.Speaker != "Wren Holloway" && l.Speaker != "Orla Penhallow") {
					wrong = true
				}
			} else {
				plain++
				if l.Kind != "system" && (l.Speaker == "Wren Holloway" || l.Speaker == "Orla Penhallow") {
					wrong = true
				}
			}
		}
		return
	}
	var res index.Page
	get("/api/search", url.Values{"q": {"lanterns"}, "limit": {"50"}}, &res)
	sm, sp, sw := mineOf(res.Lines)
	var anchor index.Line
	for _, l := range res.Lines {
		if l.Speaker == "Wren Holloway" && l.Chat == "Maple Fairweather" {
			anchor = l
		}
	}
	var ctx struct {
		Anchor        index.Line
		Before, After []index.Line
	}
	get("/api/context", url.Values{"id": {fmt.Sprint(anchor.ID)}, "q": {"lanterns"}}, &ctx)
	both := ctx.Anchor.Mine && len(ctx.Anchor.Parts) >= 2 && len(ctx.Before) == 1 && !ctx.Before[0].Mine
	var people struct{ People []index.Person }
	get("/api/people", url.Values{"list": {"friends"}}, &people)
	pick := map[string]index.Person{}
	for _, p := range people.People {
		pick[p.Name] = p
	}
	var conv index.ConvPage
	get("/api/conversation", url.Values{"withType": {pick["Maple Fairweather"].Type}, "withKey": {pick["Maple Fairweather"].Key}}, &conv)
	cm, cp, cw := mineOf(conv.Lines)
	r.check("own lines: marked in search, the reading pane and the conversation view", sm == 3 && sp == 3 && !sw && both && cm == 1 && cp == 1 && !cw,
		"search: %d mine and %d not of 6 (both avatars, the turned-off one too), wrong %v; a line both mine and the match %v; private chat: %d mine, %d the other person's, wrong %v",
		sm, sp, sw, both, cm, cp, cw)

	// 332. Show nearby chat: both of the user's avatars are "you".
	var tv struct{ Travel struct{ Trips []travel.Trip } }
	get("/api/travel", url.Values{"limit": {"50"}}, &tv)
	var trip travel.Trip
	for _, t := range tv.Travel.Trips {
		if t.At == at.Format(time.RFC3339) {
			trip = t
		}
	}
	var nc app.NearbyChat
	get("/api/travel/nearbychat", url.Values{"key": {trip.Key}}, &nc)
	var marks []string
	for _, l := range nc.Lines {
		marks = append(marks, fmt.Sprintf("%s=%s/%v", l.Speaker, l.Mark, l.Mine))
	}
	got := strings.Join(marks, ", ")
	r.check("own lines: both avatars are you in Show nearby chat", strings.Contains(got, "Wren Holloway=you/true") && strings.Contains(got, "Orla Penhallow=you/true") &&
		strings.Contains(got, "Maple Fairweather=talked/false") && strings.Contains(got, "Second Life=/false"),
		"%d lines: Wren and her other avatar marked you and mine, Maple and the system line not: %v", len(nc.Lines), !strings.Contains(got, "Maple Fairweather=you"))

	// 333. The page draws them: the accent name and a thin accent bar in
	// the readers and the nearby window, the name only in results, the
	// "you" tag kept and a hidden "(you)" where there is no tag, a line
	// that is mine and the match keeps its pink edge beside the bar, the
	// text not coloured, and at least 4.5:1 in every look.
	parts = 0
	for _, ok := range []bool{
		strings.Contains(ajs, `nameTag("span", "card-who" + (l.mine ? " mine" : ""), l, l.speaker)`) && strings.Contains(ajs, `function nameTag(tag, cls, l, text, you = !!l.mine) {`),
		strings.Contains(ajs, `(l.mine ? " mine" : "");`) && strings.Contains(ajs, `nameTag("span", "who" + (l.mine ? " mine" : ""), l, l.speaker)`),
		strings.Contains(ajs, `const mine = l.kind !== "system" && (me || !!l.mine);`) && strings.Contains(ajs, `l, who, mine && !me)`) && strings.Contains(ajs, `you ? youSaid() : null`),
		strings.Contains(ajs, `const YOU_SAID = " (you)";`) && strings.Contains(ajs, `el("span", { class: "visually-hidden" }, YOU_SAID)`),
		strings.Contains(tjs, `(l.mine || l.mark === "you" ? " mine" : "")`) && strings.Contains(tjs, `const NEARBY_MARKS = Object.freeze({ you: "you",`),
		strings.Contains(css, ".card-who.mine { color: var(--accent-ink); font-weight: 700; }") && !strings.Contains(css, ".card-who.mine { color: var(--accent-ink); font-weight: 700; border"),
		strings.Contains(css, ".row.mine { box-shadow: inset 3px 0 0 var(--accent-ink); }") && strings.Contains(css, ".row.anchor { background: var(--hit-row); border-left-color: var(--pink); }"),
		strings.Contains(css, ".msg.mine .msg-main { border-left: 3px solid var(--accent-ink); padding-left: 10px; }") && !strings.Contains(css, ".msg.self .msg-text"),
		strings.Contains(css, ".nc-line.mine { border-left-color: var(--accent-ink); }") && strings.Contains(css, ".nc-line.mine .nc-who { color: var(--accent-ink); }"),
	} {
		if ok {
			parts++
		}
	}
	low, good = 99.0, 0
	for _, sel := range looks {
		worst := 99.0
		accent := lookVar(sel, "--accent-ink")
		for _, under := range []string{lookVar(sel, "--bg"), lookVar(sel, "--bg2"), lookVar(sel, "--panel"), lookVar(sel, "--panel-hi"), lookVar(sel, "--hit-row")} {
			worst = math.Min(worst, contrast(accent, under))
		}
		if worst >= 4.5 && !isYellow(accent) && !strings.EqualFold(accent, lookVar(sel, "--pink")) {
			good++
		}
		low = math.Min(low, worst)
	}
	r.check("own lines: drawn with the accent name and bar", parts == 9 && good == 3,
		"%d of 9 parts (results name only, the reading pane, the conversation view, the hidden words, the nearby window's tag, no bar in results, mine and the match, the text not coloured, the window's bar); the accent at least 4.5:1 in %d of 3 looks, worst %.1f:1", parts, good, low)

	// 334. Change History names who a "not with" change was about, and
	// Undo of that line brings the person back as Maybe with.
	guessOf := func() (string, []string) {
		var v struct{ Travel struct{ Trips []travel.Trip } }
		get("/api/travel", url.Values{"limit": {"50"}}, &v)
		for _, t := range v.Travel.Trips {
			if t.Key == trip.Key {
				var g []string
				for _, x := range t.Guess {
					g = append(g, x.Name)
				}
				return strings.Join(g, ","), t.NotWith
			}
		}
		return "", nil
	}
	before, _ := guessOf()
	post("/api/travel/act", map[string]any{"action": "with", "key": trip.Key, "person": "Zoë Ashgrove"})
	post("/api/travel/trip", map[string]any{"key": trip.Key, "details": map[string]any{"with": []string{}}})
	var hist struct {
		Entries []struct {
			ID                     int
			Kind, Key, Store, To   string
			WithAdded, WithRemoved []string
		}
	}
	get("/api/sorting", url.Values{}, &hist)
	id, named := 0, false
	for _, e := range hist.Entries {
		if e.Store == "travel" && e.Kind == travel.KindNotWith && e.Key == trip.Key {
			id, named = e.ID, e.To == "added" && strings.Join(e.WithAdded, ",") == "Zoë Ashgrove" && len(e.WithRemoved) == 0
		}
	}
	gone, notWith := guessOf()
	post("/api/travel/act", map[string]any{"action": "undo", "id": id})
	back, notAfter := guessOf()
	r.check("Change History: names who was not with you, and Undo brings them back", before == "Zoë Ashgrove" && named && gone == "" &&
		strings.Join(notWith, ",") == "Zoë Ashgrove" && back == "Zoë Ashgrove" && len(notAfter) == 0,
		"guess before %v, the not-with line names her %v, gone after Remove %v, back as Maybe with after Undo %v",
		before == "Zoë Ashgrove", named, gone == "", back == "Zoë Ashgrove")

	// 335. Change History's words: with names, several names, the undo
	// side, and the general words kept for an entry with none.
	nw := body(ajs, "function notWithWords(e) {")
	parts = 0
	for _, ok := range []bool{
		strings.Contains(ajs, `case "tripnotwith": return notWithWords(e);`),
		strings.Contains(nw, `"Said " + peopleNames(not) + (not.length === 1 ? " was" : " were") + " not with you on " + trip`),
		strings.Contains(nw, `"guess about " + peopleNames(back) + " again"`) && strings.Contains(nw, `"Let Keepsake " + again + " on " + trip`),
		strings.Contains(nw, `{ added: "Said someone was not with you on ", removed: "Let Keepsake guess again who was with you on ", changed: "Changed who was not with you on " }[e.to] + trip`),
		strings.Contains(ajs, `return l.length <= 1 ? (l[0] || "") : l.slice(0, -1).join(", ") + " and " + l[l.length - 1];`),
	} {
		if ok {
			parts++
		}
	}
	r.check("Change History: the not-with words", parts == 5,
		"%d of 5 (the case, one or several names, the undo side, the old general words, “A, B and C”)", parts)

	// 336. The two rare pill messages stay about 6 s, or until the state
	// really changes; normal updates are not held.
	say := body(ajs, "function pillSay(short, words) {")
	parts = 0
	for _, ok := range []bool{
		strings.Contains(ajs, "const PILL_HOLD_MS = 6000;"),
		strings.Contains(say, "if (short === PILL.notStarted || short === PILL.notStopped) {") && strings.Contains(say, "setTimeout(() => { state.pillHold = null; renderStatus(); }, PILL_HOLD_MS);"),
		strings.Contains(body(ajs, "function renderStatus() {"), "if (pillHeld(st)) { renderCheckPanel(); return; }"),
		strings.Contains(body(ajs, "function pillHeld(st) {"), "if (Date.now() < h.until && pillState(st) === h.was) return true;"),
		strings.Contains(body(ajs, "function pillState(st) {"), "!!st.running") && strings.Contains(body(ajs, "function pillState(st) {"), "st.lastAt"),
		strings.Contains(say, `s.dataset.tip = words || short;`),
	} {
		if ok {
			parts++
		}
	}
	r.check("status pill: Check did not start and Could not stop stay readable", parts == 6,
		"%d of 6 (6 s, only those two, the pill waits, a real change ends it, a check starting or ending is a change, the full words in the hover text)", parts)

	// 337. The reader is still quick on a big chat with every line's mine
	// flag: a page of up to 2,000 lines (the view loads at most a month)
	// of a 3,000-line private chat, warm, five times.
	rook := url.Values{"withType": {pick["Rook Hale"].Type}, "withKey": {pick["Rook Hale"].Key}, "n": {"2000"}}
	var big2 index.ConvPage
	get("/api/conversation", rook, &big2)
	bm, _, bw := mineOf(big2.Lines)
	worst := time.Duration(0)
	for i := 0; i < 5; i++ {
		start := time.Now()
		get("/api/conversation", rook, nil)
		worst = max(worst, time.Since(start))
	}
	r.check("own lines: the reader is still quick on a big chat", len(big2.Lines) > 0 && bm > 0 && !bw && worst < 500*time.Millisecond,
		"%d lines, %d of them mine (wrong %v); slowest of 5 warm answers %d ms (under 500 ms)", len(big2.Lines), bm, bw, worst.Milliseconds())

	// v0.24.2's small fixes after the test of v0.24.1.
	// 338. An undone "not with" no longer counts as the list before: mark
	// the same person not with again after the Undo above, and Change
	// History names her (it said only "someone" before).
	post("/api/travel/act", map[string]any{"action": "with", "key": trip.Key, "person": "Zoë Ashgrove"})
	post("/api/travel/trip", map[string]any{"key": trip.Key, "details": map[string]any{"with": []string{}}})
	hist.Entries = nil
	get("/api/sorting", url.Values{}, &hist)
	again, lines := false, 0
	for _, e := range hist.Entries {
		if e.Store == "travel" && e.Kind == travel.KindNotWith && e.Key == trip.Key {
			lines++
			if e.ID != id {
				again = e.To == "added" && strings.Join(e.WithAdded, ",") == "Zoë Ashgrove" && len(e.WithRemoved) == 0
			}
		}
	}
	r.check("Change History: after an Undo, the next not-with line still names who", lines == 2 && again,
		"%d not-with lines, the new one names her %v", lines, again)

	// 339. A quiet hint under the search box: one line of its own, read
	// with the box, not a warning, and it wraps at 360 px.
	parts = 0
	for _, ok := range []bool{
		strings.Contains(page, `<p id="search-hint" class="muted small search-hint">Finds lines with all your words. Use OR to match any.</p>`),
		strings.Contains(page, `aria-describedby="search-hint"`),
		strings.Contains(css, ".search-hint { flex: 1 1 100%; margin: -6px 0 0 6px; min-width: 0; overflow-wrap: anywhere; }"),
	} {
		if ok {
			parts++
		}
	}
	r.check("search: a quiet hint under the box", parts == 3, "%d of 3 parts (the words, read with the box, its own line that wraps)", parts)

	// 340. No internal names in the page's own files as they ship.
	var named0 []string
	for _, f := range []string{"index.html", "app.js", "app.css", "travel.js", "settings.js", "welcome.js", "picker.js"} {
		text, err := server.WebFile(f)
		if err != nil || internalName.MatchString(text) {
			named0 = append(named0, f)
		}
	}
	r.check("no internal names in the page's files", len(named0) == 0, "%d files with one (or unreadable)", len(named0))
}

// internalName matches names used only while making Keepsake, which never
// ship (v0.24.2). Spelled with [ ] so the exe itself never holds them.
var internalName = regexp.MustCompile(`\b(?i:o[b]i|v[a]ult)\b`)
