package selftest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/server"
	"keepsake/internal/settings"
	"keepsake/internal/travel"
)

// nearbyTierSteps checks "Who was really with me?" (v0.24.0) on an
// archive of its own ("nearbytiers"), all made up: one stay with people
// in each of the three groups of Also nearby (a private chat 40 minutes
// before, during, 12 minutes and 1 h 59 min after; private chats only on
// other days, or 2 h 5 min before; nobody), every name form nearby chat
// and IM file names use, a display name that is not the user name in
// brackets, a private chat of another avatar, a stay with strangers
// only, one with no nearby chat, and one with more lines than the window
// shows. Then Show nearby chat's window, With and "not with" left alone,
// that nothing is written, the time it takes, and the page's words.
func (r *run) nearbyTierSteps() {
	root := filepath.Join(r.dir, "nearbytiers")
	logs := filepath.Join(root, "logs")
	fsDir := filepath.Join(root, "firestorm")
	arch := filepath.Join(root, "archive")
	at := func(s string) time.Time { t, _ := time.Parse(time.RFC3339, s); return t }
	visit := func(t time.Time, title string) string {
		return fmt.Sprintf("{'date':d\"%s\",'global_pos':[r256128.00,r512064.00,r22.0],'slurl':'','title':'%s'}",
			t.UTC().Format(time.RFC3339), title)
	}
	// The stays: A (40 min, everyone), B (strangers only), C (no nearby
	// chat), D (320 lines), E (the last).
	tA, tB, tC := at("2026-06-10T18:00:00Z"), at("2026-06-10T18:40:00Z"), at("2026-06-12T18:00:00Z")
	tD, tE := at("2026-06-14T18:00:00Z"), at("2026-06-16T18:00:00Z")
	tp := filepath.Join(fsDir, "ivo_lark", travel.FileName)
	os.MkdirAll(filepath.Dir(tp), 0o755)
	if err := os.WriteFile(tp, []byte(strings.Join([]string{visit(tA, "Shop, Brindle Cove"), visit(tB, "Pier, Lantern Isle"),
		visit(tC, "Field, Tidewater Reach"), visit(tD, "Hall, Brindle Cove"), visit(tE, "Quay, Lantern Isle")}, "\n")+"\n"), 0o644); err != nil {
		r.check("make the nearby-groups logs", false, "%v", err)
		return
	}
	line := func(t time.Time, who, text string) string {
		return t.Local().Format("[2006/01/02 15:04:05]") + "  " + who + ": " + text
	}
	m := func(base time.Time, min, sec int) time.Time {
		return base.Add(time.Duration(min)*time.Minute + time.Duration(sec)*time.Second)
	}
	secret := "violet umbrella"
	near := []string{
		line(m(tA, -6, 0), "Marrow Gale", "too early"),
		line(m(tA, -4, 0), "Corin Ashby", "just before"),
		line(m(tA, 1, 0), "Ivo Lark", "hello all"),
		line(m(tA, 2, 0), "Hazel Vale", "hi"),
		line(m(tA, 3, 0), "Juno Star (juniper.larkspur)", "one"),
		line(m(tA, 4, 0), "Juno Star (juniper.larkspur)", "two"),
		line(m(tA, 5, 0), "Juno Star (juniper.larkspur)", "three"),
		line(m(tA, 6, 0), "Orrin Brook", "one"),
		line(m(tA, 6, 30), "Orrin Brook", "two"),
		line(m(tA, 7, 0), "TAMSIN reed", "hello"),
		line(m(tA, 8, 0), "Nell Pike", "hello"),
		line(m(tA, 9, 0), "Pella Dune", "hello"),
		line(m(tA, 10, 0), "Hazel Vale (wren.other)", "not the same Hazel"),
		line(m(tA, 11, 0), "Kip", "display name only"),
		line(m(tA, 12, 0), "Sable Wick", secret),
	}
	for i := 0; i < 50; i++ {
		near = append(near, line(m(tA, 13, i*30), "Lark Tumble", "chatter"))
	}
	near = append(near,
		line(m(tA, 39, 0), "Fen Odd", "once"),
		line(m(tB, 4, 0), "Quill Moor", "just after A"), // in A's window, B's stay
		line(m(tB, 6, 0), "Dace Finn", "too late for A"),
	)
	near = append(near, line(m(tD, 0, 10), "Ivo Lark", "busy here"))
	for i := 1; i < 320; i++ {
		near = append(near, line(m(tD, 0, 10+i*30), "Rook Hale", fmt.Sprintf("line %d", i)))
	}
	ims := map[string][]string{
		"ivo_lark/Hazel Vale.txt":       {line(m(tB, 12, 0), "Hazel Vale", "that was fun")}, // 12 min after A
		"ivo_lark/juniper.larkspur.txt": {line(m(tA, -40, 0), "Juno Star", "see you at the shop")},
		"ivo_lark/orrin_brook.txt":      {line(m(tA, 20, 0), "Orrin Brook", "over here")},
		"ivo_lark/Tamsin Reed.txt":      {line(at("2025-01-01T12:00:00Z"), "Tamsin Reed", "new year"), line(at("2025-03-03T12:00:00Z"), "Tamsin Reed", "spring")},
		"ivo_lark/Nell Pike.txt":        {line(m(tA, -125, 0), "Nell Pike", "much earlier")},
		"ivo_lark/Pella Dune.txt":       {line(m(tB, 119, 0), "Pella Dune", "late")},
		"ivo_lark/Kip Lowell.txt":       {line(m(tA, 15, 0), "Kip Lowell", "display name hole")},
		"mira_quell/Sable Wick.txt":     {line(m(tA, 15, 0), "Sable Wick", "another avatar")},
		"mira_quell/chat.txt":           {line(m(tA, 15, 0), "Sable Wick", "nearby for mira")},
		"ivo_lark/chat.txt":             near,
	}
	for name, ls := range ims {
		p := filepath.Join(logs, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(strings.Join(ls, "\n")+"\n"), 0o644); err != nil {
			r.check("make the nearby-groups logs", false, "%v", err)
			return
		}
		r.settle(p)
	}
	r.settle(tp)

	var logMu sync.Mutex
	var logBuf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(io.MultiWriter(prev, lockedWriter{&logMu, &logBuf}))
	defer log.SetOutput(prev)

	a, err := app.Open(app.Config{
		LogRoots: []string{logs}, DataDir: arch, StateDir: filepath.Join(root, "state"),
		DefaultDataDir: arch, DefaultLogRoots: []string{logs}, DefaultFirestormDir: fsDir,
		Settings: settings.Settings{AutoUpdate: "off"},
	})
	if err != nil {
		r.check("open the nearby-groups archive", false, "%v", err)
		return
	}
	defer a.Close()
	idle := func() {
		for deadline := time.Now().Add(2 * time.Minute); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if st, err := a.Status(); err == nil && !st.Running {
				return
			}
		}
	}
	a.StartUpdate(true)
	idle()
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
	var tv struct{ Travel struct{ Trips []travel.Trip } }
	get("/api/travel", url.Values{"limit": {"500"}}, &tv)
	key := map[time.Time]string{}
	for _, t := range tv.Travel.Trips {
		for _, x := range []time.Time{tA, tB, tC, tD, tE} {
			if t.At == x.UTC().Format(time.RFC3339) {
				key[x] = t.Key
			}
		}
	}
	type nearbyAnswer struct {
		Nearby []travel.Guess
		Chat   bool
	}
	nearby := func(k string) nearbyAnswer {
		var nb nearbyAnswer
		get("/api/travel/nearby", url.Values{"key": {k}}, &nb)
		return nb
	}
	tiers := func(nb nearbyAnswer) map[string][]string {
		out := map[string][]string{}
		for _, g := range nb.Nearby {
			out[g.Tier] = append(out[g.Tier], g.Name)
		}
		return out
	}
	why := func(nb nearbyAnswer, name string) string {
		for _, g := range nb.Nearby {
			if g.Name == name {
				return g.Why
			}
		}
		return "missing"
	}
	before := tree(arch)
	logsBefore := tree(logs)
	travelJSON := fileHash(travel.Path(arch, a.Computer.ID))

	// 321. The three groups of one stay, each person in one, with the
	// gap in plain words, and in order: groups, then most lines, then
	// name.
	nA := nearby(key[tA])
	g := tiers(nA)
	join := func(s []string) string { return strings.Join(s, "|") }
	r.check("travel nearby: three groups with reasons", len(key) == 5 && nA.Chat &&
		join(g[travel.TierTalked]) == "Juno Star (juniper.larkspur)|Orrin Brook|Hazel Vale|Pella Dune" &&
		join(g[travel.TierKnown]) == "Nell Pike|TAMSIN reed" &&
		join(g[travel.TierOther]) == "Lark Tumble|Fen Odd|Hazel Vale (wren.other)|Kip|Sable Wick" &&
		why(nA, "Juno Star (juniper.larkspur)") == "private chat with you 40 min before you arrived" &&
		why(nA, "Orrin Brook") == "private chat with you during your stay" &&
		why(nA, "Hazel Vale") == "private chat with you 12 min after you left" &&
		why(nA, "Pella Dune") == "private chat with you 1 h 59 min after you left" &&
		why(nA, "TAMSIN reed") == "you have private chats with them (last: 2025-03-03)" &&
		why(nA, "Nell Pike") == "you have private chats with them (last: 2026-06-10)" &&
		len(nA.Nearby) == 11,
		"%d trips, %d talked around then (40 min before, during, 12 min and 1 h 59 min after), %d chatted before (newest day; 2 h 5 min before is too early), %d others (50 lines first, then names), each once",
		len(key), len(g[travel.TierTalked]), len(g[travel.TierKnown]), len(g[travel.TierOther]))

	// 322. Name forms: user name in brackets with dots, upper case,
	// underscores and spaces match; a display name with another user
	// name in brackets and a display name alone never do.
	forms := 0
	for _, f := range []struct{ name, tier string }{
		{"Juno Star (juniper.larkspur)", travel.TierTalked}, {"Orrin Brook", travel.TierTalked}, {"TAMSIN reed", travel.TierKnown},
		{"Hazel Vale", travel.TierTalked}, {"Hazel Vale (wren.other)", travel.TierOther}, {"Kip", travel.TierOther},
	} {
		for _, x := range nA.Nearby {
			if x.Name == f.name && x.Tier == f.tier {
				forms++
			}
		}
	}
	r.check("travel nearby: name forms matched only for certain", forms == 6,
		"%d of 6 name forms right: user name with dots in brackets, underscores in the file name, other case, plain name; another user name in brackets and a display name alone stay with the others", forms)

	// 323. Only the trip's avatar's private chats count, and with that
	// avatar turned off nothing of its chats is read.
	sableOther := false
	for _, x := range nA.Nearby {
		sableOther = sableOther || (x.Name == "Sable Wick" && x.Tier == travel.TierOther)
	}
	_, errOff := a.UseAvatar("ivo_lark", false, "", time.Now())
	offGs, _, errNG := a.NearbyGuesses(key[tA])
	offTiered := 0
	for _, x := range offGs {
		if x.Tier != travel.TierOther {
			offTiered++
		}
	}
	_, errOn := a.UseAvatar("ivo_lark", true, "", time.Now())
	idle()
	back := tiers(nearby(key[tA]))
	r.check("travel nearby: only the trip's avatar, and not when it is off", sableOther && errOff == nil && errOn == nil && offTiered == 0 &&
		len(back[travel.TierTalked]) == 4,
		"another avatar's private chat leaves the person with the others; turned off: %d of %d people put in the first two groups (trip found: %v); on again: %d talked around then",
		offTiered, len(offGs), errNG == nil, len(back[travel.TierTalked]))

	// 324. A stay with strangers only, and one with no nearby chat.
	nB, nC := nearby(key[tB]), nearby(key[tC])
	gB := tiers(nB)
	r.check("travel nearby: strangers only, and no nearby chat", nB.Chat && join(gB[travel.TierOther]) == "Dace Finn|Quill Moor" && len(gB) == 1 &&
		!nC.Chat && len(nC.Nearby) == 0,
		"%d strangers all with the others; no nearby chat said honestly (%v)", len(gB[travel.TierOther]), nC.Chat)

	// 325. Show nearby chat: exactly 5 min before the arrival to 5 min
	// after the stay, oldest first, own lines and the first two groups
	// marked; more than 300 lines capped with the rest counted and the
	// first line not shown given for the reader; no chat said the same.
	var wA, wC, wD app.NearbyChat
	get("/api/travel/nearbychat", url.Values{"key": {key[tA]}}, &wA)
	get("/api/travel/nearbychat", url.Values{"key": {key[tC]}}, &wC)
	get("/api/travel/nearbychat", url.Values{"key": {key[tD]}}, &wD)
	speakers := map[string]bool{}
	marks := map[string]string{}
	for _, l := range wA.Lines {
		speakers[l.Speaker] = true
		if l.Mark != "" {
			marks[l.Speaker] = l.Mark
		}
	}
	firstA := len(wA.Lines) > 0 && wA.Lines[0].Speaker == "Corin Ashby"
	lastA := len(wA.Lines) > 0 && wA.Lines[len(wA.Lines)-1].Speaker == "Quill Moor"
	windowOK := wA.Total == 66 && len(wA.Lines) == 66 && wA.Rest == nil && firstA && lastA && !speakers["Marrow Gale"] && !speakers["Dace Finn"]
	marksOK := marks["Ivo Lark"] == "you" && marks["Hazel Vale"] == travel.TierTalked && marks["Juno Star (juniper.larkspur)"] == travel.TierTalked &&
		marks["TAMSIN reed"] == travel.TierKnown && marks["Lark Tumble"] == "" && marks["Hazel Vale (wren.other)"] == ""
	capOK := wD.Total == 320 && len(wD.Lines) == travel.ShowMax && wD.Rest != nil && wD.Rest.Text == "line 300" && wD.Lines[0].Mark == "you"
	r.check("travel show nearby chat: the window, marks and the cap", windowOK && marksOK && capOK && wC.Total == 0 && len(wC.Lines) == 0 && wC.Lines != nil,
		"%d lines from 5 min before to 5 min after (6 and 6 min out left out: %v), own lines and the first two groups marked: %v; %d of %d lines shown, the rest opens at the first not shown: %v; none for a stay without nearby chat",
		wA.Total, windowOK, marksOK, len(wD.Lines), wD.Total, capOK)

	// 326. Nothing is written: the archive (travel.json too) and the
	// original logs are the same after all of it, and the log has counts
	// and times only.
	logMu.Lock()
	logged := logBuf.String()
	logMu.Unlock()
	leaks := 0
	for _, x := range []string{"Hazel", "Juno", "juniper", "Tamsin", "TAMSIN", "Lark Tumble", "Rook", "Sable", secret, "Brindle"} {
		if strings.Contains(logged, x) {
			leaks++
		}
	}
	r.check("travel nearby and show nearby chat only read", same(before, tree(arch)) && same(logsBefore, tree(logs)) &&
		fileHash(travel.Path(arch, a.Computer.ID)) == travelJSON && leaks == 0 &&
		strings.Contains(logged, "travel: nearby chat shown for a stay: 300 of 320 lines,"),
		"%d archive files and %d original logs unchanged, travel.json unchanged, 10 names and texts checked, none in the log", len(before), len(logsBefore))

	// 327. With and "not with" are the user's: someone added or removed
	// is never listed again, by any group.
	post := func(body any) int {
		b, _ := json.Marshal(body)
		res, err := c.Post(base+"/api/travel/act", "application/json", bytes.NewReader(b))
		if err != nil {
			return 0
		}
		res.Body.Close()
		return res.StatusCode
	}
	acted := post(map[string]any{"action": "with", "key": key[tA], "person": "Hazel Vale"}) == http.StatusOK &&
		post(map[string]any{"action": "notwith", "key": key[tA], "person": "Lark Tumble"}) == http.StatusOK
	after := nearby(key[tA])
	gone := true
	for _, x := range after.Nearby {
		if x.Name == "Hazel Vale" || x.Name == "Lark Tumble" {
			gone = false
		}
	}
	ga := tiers(after)
	r.check("travel nearby: With and not with never shown", acted && gone && len(after.Nearby) == 9 &&
		join(ga[travel.TierTalked]) == "Juno Star (juniper.larkspur)|Orrin Brook|Pella Dune",
		"one added to With and one marked not with, both left out of every group; %d people still listed", len(after.Nearby))

	// 328. The time it takes, warm: the groups and the window for the
	// busiest stay, five times each.
	worst := time.Duration(0)
	for i := 0; i < 5; i++ {
		for _, p := range []string{"/api/travel/nearby", "/api/travel/nearbychat"} {
			start := time.Now()
			get(p, url.Values{"key": {key[tA]}}, nil)
			worst = max(worst, time.Since(start))
		}
	}
	r.check("travel nearby: quick when warm", worst < 300*time.Millisecond,
		"slowest of 10 warm answers %d ms (under 300 ms)", worst.Milliseconds())

	// 329. The page: the exact words, the window's parts (a dialog, so Esc
	// closes it; Close; the rest in the reader), the fold line unchanged,
	// nothing parsed as HTML, no clipboard and nothing sent, and colours
	// at least 4.5:1 in each look, on a narrow window too.
	var page, tjs, css string
	get("/", url.Values{}, &page)
	get("/travel.js", url.Values{}, &tjs)
	get("/app.css", url.Values{}, &css)
	show := body(tjs, "async function showNearbyChat(t, from) {")
	parts := 0
	for _, ok := range []bool{
		strings.Contains(tjs, `talked: "Talked to you around then",`), strings.Contains(tjs, `known: "You have chatted with them before",`),
		strings.Contains(tjs, `others: (n) => n === 1 ? "1 other who spoke nearby" : num(n) + " others who spoke nearby",`),
		strings.Contains(tjs, `"Show nearby chat");`), strings.Contains(page, `<h2 id="nc-title">Nearby chat during this stay</h2>`),
		strings.Contains(tjs, `"People who spoke in nearby chat while you were here. Keepsake never adds them to With by itself."`),
		strings.Contains(tjs, `const NEARBY_NONE = "No nearby chat was saved for this stay.";`),
		strings.Contains(page, `<dialog id="nearby-chat" aria-labelledby="nc-title" class="wide">`), strings.Contains(page, `id="nc-close"`),
		strings.Contains(tjs, `nearbyChatBtn(t, rk + ":nc-in")`) && strings.Contains(tjs, `nearbyChatBtn(t, rk + ":nc"),`),
		strings.Contains(tjs, `el("details", { class: "tr-nearby tr-others" },`),
		strings.Contains(show, `api("/api/travel/nearbychat", { key: t.key })`) && !strings.Contains(show, "clipboard") && !strings.Contains(show, "POST") &&
			!strings.Contains(show, "localStorage"),
		!strings.Contains(tjs, "innerHTML") && !strings.Contains(tjs, "insertAdjacentHTML"),
		strings.Contains(cssRule(css, ".nc-line {"), "overflow-wrap: anywhere") && strings.Contains(cssRule(css, ".tr-guess-more {"), "flex-wrap: wrap") &&
			strings.Contains(css, "dialog.wide { width: min(760px, calc(100vw - 32px)); }"),
	} {
		if ok {
			parts++
		}
	}
	low, looks := 99.0, 0
	for _, sel := range []string{":root {", `:root[data-look="light"] {`, `:root[data-look="katara"] {`} {
		v := func(name string) string {
			if c := cssVar(css, sel, name); c != "" {
				return c
			}
			return cssVar(css, ":root {", name)
		}
		worstHere := 99.0
		for _, under := range []string{v("--bg2"), v("--panel")} {
			for _, ink := range []string{v("--text"), v("--cream"), v("--muted")} {
				if ink == "" || under == "" {
					worstHere = 0
					continue
				}
				worstHere = math.Min(worstHere, contrast(ink, under))
			}
		}
		if worstHere >= 4.5 {
			looks++
		}
		low = math.Min(low, worstHere)
	}
	r.check("travel nearby: the page's words, window and contrast", parts == 14 && looks == 3,
		"%d of 14 parts found (the five exact words, the fold line, the window as a dialog with Close, the button inside and beside the fold, the others folded, only reads, no HTML parsed, wraps on a narrow window); words at least 4.5:1 in %d of 3 looks, worst %.1f:1", parts, looks, low)
}
