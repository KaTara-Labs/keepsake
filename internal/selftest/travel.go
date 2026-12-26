package selftest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log"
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

// travelSteps checks the Travel page (v0.19.0) through the local web
// server, the way the page asks, on an archive of its own ("travel"): a
// made-up Firestorm folder with a teleport_history.txt (accents, commas,
// a decorated title, a line that can't be read, a line twice, times at
// both clock changes), made-up "Teleport completed from" lines in nearby
// chat, a second read of the same file (nothing new), a pruned file
// (nothing lost), notes and pictures with Undo, the export's safety, that
// Firestorm's folder is never written to and that the log has counts only.
// Then (v0.19.0 amendments) the Pinned group, the day groups and the
// page's new parts.
func (r *run) travelSteps() bool {
	root := filepath.Join(r.dir, "travel")
	logs := filepath.Join(root, "logs")
	fsDir := filepath.Join(root, "firestorm")
	tpFile := filepath.Join(fsDir, "ivo_lark", travel.FileName)
	at := func(s string) time.Time { t, _ := time.Parse(time.RFC3339, s); return t }
	visit := func(t time.Time, x, y, z float64, title string) string {
		return fmt.Sprintf("{'date':d\"%s\",'global_pos':[r%.2f,r%.2f,r%.1f],'slurl':'','title':'%s'}",
			t.UTC().Format(time.RFC3339), x, y, z, strings.ReplaceAll(title, "'", `\'`))
	}
	v1, v2, v3 := at("2026-03-28T18:00:00Z"), at("2026-03-29T00:40:00Z"), at("2026-03-29T09:00:00Z")
	v4, v5, v6, v7 := at("2026-10-25T00:40:00Z"), at("2026-10-25T12:00:00Z"), at("2026-10-25T12:00:30Z"), at("2026-11-02T18:41:12Z")
	v8 := at("2026-11-20T20:00:00Z")
	lines := []string{
		visit(v1, 256128, 512064, 22.5, "Café Lumière, Brindle Cove"),
		visit(v2, 257000.75, 511900.2, 40, "Moss, Fern & Co, Ltd, Ölmühle"), // the spring clock change
		"this is not a line Firestorm writes",
		visit(v3, 1024, 2048, 30, "~~ http://example.invalid/shop ~~ <b>Shop</b>, Tidewater Reach"),
		visit(v4, 300, 300, 10, "Harbour Steps, Lantern Isle"), // the autumn clock change
		visit(v5, 310, 300, 10, "Quay, Lantern Isle"),
		visit(v6, 320, 300, 10, "Quay Two, Lantern Isle"), // 30 s later: a chat line can't tell them apart
		visit(v7, 256100, 512100, 25, "Star Garden, Brindle Cove"),
	}
	lines = append(lines, lines[len(lines)-1]) // the same trip twice
	if err := os.MkdirAll(filepath.Dir(tpFile), 0o755); err != nil {
		return r.check("make the Travel logs", false, "%v", err)
	}
	if err := os.WriteFile(tpFile, []byte(strings.Join(lines, "\r\n")+"\r\n"), 0o644); err != nil {
		return r.check("make the Travel logs", false, "%v", err)
	}
	// Nearby chat, in this computer's local time as Firestorm writes it.
	stamp := func(t time.Time, sec bool) string {
		if sec {
			return t.Local().Format("[2006/01/02 15:04:05]")
		}
		return t.Local().Format("[2006/01/02 15:04]")
	}
	from := func(region string, x, y, z int) string {
		return fmt.Sprintf("Second Life: Teleport completed from http://maps.secondlife.com/secondlife/%s/%d/%d/%d", url.PathEscape(region), x, y, z)
	}
	chat := strings.Join([]string{
		stamp(v1, false) + "  " + from("Gale Point", 10, 20, 30),               // to the minute only
		stamp(v2.Add(20*time.Second), true) + "  " + from("Old Town", 1, 2, 3), // spring change
		stamp(v4.Add(15*time.Second), true) + "  " + from("Nightjar Fen", 4, 5, 6),
		stamp(v5.Add(15*time.Second), true) + "  " + from("Copperfield", 7, 8, 9), // two arrivals fit: no guess
		stamp(v7.Add(10*time.Second), true) + "  " + from("Mistral Bay", 128, 128, 22),
		stamp(v7.Add(time.Minute), true) + "  Maple Fairweather: welcome to the garden",
	}, "\n") + "\n"
	chatFile := filepath.Join(logs, "ivo_lark", "chat.txt")
	os.MkdirAll(filepath.Dir(chatFile), 0o755)
	if err := os.WriteFile(chatFile, []byte(chat), 0o644); err != nil {
		return r.check("make the Travel logs", false, "%v", err)
	}
	r.settle(chatFile)
	r.settle(tpFile)

	// Keepsake's log lines from here on are kept, to check they hold
	// counts only.
	var logMu sync.Mutex
	var logBuf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(io.MultiWriter(prev, lockedWriter{&logMu, &logBuf}))
	defer log.SetOutput(prev)

	state := filepath.Join(root, "state")
	a, err := app.Open(app.Config{
		LogRoots: []string{logs}, DataDir: filepath.Join(root, "archive"), StateDir: state,
		DefaultDataDir: filepath.Join(root, "archive"), DefaultLogRoots: []string{logs},
		DefaultFirestormDir: fsDir,
		Settings:            settings.Settings{AutoUpdate: "off"},
	})
	if err != nil {
		return r.check("open the Travel archive", false, "%v", err)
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
		return r.check("start the local server", false, "%v", err)
	}
	go srv.Serve()
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Timeout: time.Minute}
	if res, err := c.Get(srv.URL()); err != nil || res.StatusCode != http.StatusOK {
		return r.check("open the page", false, "%v", err)
	} else {
		res.Body.Close()
	}
	base := strings.SplitN(srv.URL(), "/?", 2)[0]
	get := func(path string, q url.Values, v any) int {
		res, err := c.Get(base + path + "?" + q.Encode())
		if err != nil {
			return 0
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK || v == nil {
			return res.StatusCode
		}
		if s, ok := v.(*string); ok {
			b, _ := io.ReadAll(res.Body)
			*s = string(b)
			return res.StatusCode
		}
		json.NewDecoder(res.Body).Decode(v)
		return res.StatusCode
	}
	post := func(path string, q url.Values, ct string, body []byte, v any) int {
		target := base + path
		if q != nil {
			target += "?" + q.Encode()
		}
		res, err := c.Post(target, ct, bytes.NewReader(body))
		if err != nil {
			return 0
		}
		defer res.Body.Close()
		if v != nil {
			json.NewDecoder(res.Body).Decode(v)
		}
		return res.StatusCode
	}
	postJSON := func(path string, body any, v any) int {
		b, _ := json.Marshal(body)
		return post(path, nil, "application/json", b, v)
	}
	type view struct {
		Travel struct {
			Trips       []travel.Trip
			Total       int
			All         int
			Bad         int
			Groups      []travel.Group
			Today       string
			Pinned      []travel.Trip
			PinnedTotal int
		}
	}
	list := func(q url.Values) view {
		var v view
		if q == nil {
			q = url.Values{}
		}
		q.Set("limit", "500")
		get("/api/travel", q, &v)
		return v
	}
	byTime := func(v view, t time.Time) *travel.Trip {
		for i := range v.Travel.Trips {
			if v.Travel.Trips[i].At == t.UTC().Format(time.RFC3339) {
				return &v.Travel.Trips[i]
			}
		}
		return nil
	}

	// 1. The first read: 7 trips (the line twice kept once), 1 line that
	// can't be read, places with accents and commas split right, the
	// decorated title kept as plain text.
	start := time.Now()
	v := list(nil)
	took := time.Since(start)
	t1, t2, t3 := byTime(v, v1), byTime(v, v2), byTime(v, v3)
	r.check("travel reads Firestorm's teleport list", v.Travel.Total == 7 && v.Travel.Bad == 1 && t1 != nil && t2 != nil && t3 != nil &&
		t1.Parcel == "Café Lumière" && t1.Region == "Brindle Cove" && t2.Parcel == "Moss, Fern & Co, Ltd" && t2.Region == "Ölmühle" &&
		strings.Contains(t3.Parcel, "<b>Shop</b>") && v.Travel.Trips[0].At == v7.Format(time.RFC3339),
		"%s (the line written twice kept once), %s that could not be read, newest first, accents and commas kept, %d ms",
		plural(v.Travel.Total, "trip"), plural(v.Travel.Bad, "line"), took.Milliseconds())

	// 2. Where each hop started, from nearby chat: matched at both clock
	// changes and to the minute, the encoded name decoded, and nothing
	// shown where two arrivals fit one line.
	matched := 0
	for _, t := range v.Travel.Trips {
		if t.From != nil && t.From.How == "chat" {
			matched++
		}
	}
	t4, t5, t6, t7 := byTime(v, v4), byTime(v, v5), byTime(v, v6), byTime(v, v7)
	r.check("travel origins from nearby chat", matched == 4 && t1.From != nil && t2.From != nil && t2.From.Region == "Old Town" &&
		t4 != nil && t4.From != nil && t7 != nil && t7.From != nil && t7.From.Region == "Mistral Bay" && t7.From.HasPos &&
		t5 != nil && t5.From == nil && t6 != nil && t6.From == nil && t3.From == nil,
		"%d of %d matched (at both clock changes and to the minute), 0 shown where 2 arrivals were 30 s apart",
		matched, v.Travel.Total)

	// 3. Read again: nothing new. Then Firestorm prunes its list: the
	// trips it dropped stay, and the new one is added.
	before := tree(fsDir)
	trav := func() int {
		f, _, _ := travel.Open(filepath.Join(root, "archive"), a.Computer.ID).Read()
		return len(f.Seen["ivo_lark"])
	}
	again := list(nil)
	kept := trav()
	pruned := strings.Join([]string{visit(v6, 320, 300, 10, "Quay Two, Lantern Isle"), visit(v7, 256100, 512100, 25, "Star Garden, Brindle Cove"),
		visit(v8, 512, 512, 20, "Saffron Hollow")}, "\n") + "\n"
	os.WriteFile(tpFile, []byte(pruned), 0o644)
	r.settle(tpFile)
	fsAfterPrune := tree(fsDir)
	after := list(nil)
	r.check("travel keeps what Firestorm drops", again.Travel.Total == 7 && kept == 7 && after.Travel.Total == 8 && trav() == 8 && len(before) == 1,
		"a second read added nothing; after Firestorm's list was cut to 3, all 7 trips stay and the 1 new one is added (%s)", plural(trav(), "trip"))

	// 4. Notes: saved, searchable in Travel, kept in Change History and
	// undone and redone there. A typed "From" wins over chat.
	key7, key2 := t7.Key, t2.Key
	det := map[string]any{"name": "Harbour night", "notes": "=SUM(A1) under the lanterns", "tags": []string{"date night"}, "with": []string{"Maple Fairweather"}}
	saved := postJSON("/api/travel/trip", map[string]any{"key": key7, "details": det, "pinned": true}, nil)
	typed := postJSON("/api/travel/trip", map[string]any{"key": key2, "details": map[string]any{"origin": "Copperfield"}}, nil)
	found := list(url.Values{"q": {"lanterns"}})
	pinned := list(url.Values{"pinned": {"1"}})
	t2b := byTime(list(nil), v2)
	var hist struct {
		Entries []struct {
			ID    int
			Kind  string
			Key   string
			Store string
		}
	}
	get("/api/sorting", url.Values{}, &hist)
	tripID, travelEntries := 0, 0
	for _, e := range hist.Entries {
		if e.Store == "travel" {
			travelEntries++
			if e.Kind == travel.KindTrip && e.Key == key7 {
				tripID = e.ID
			}
		}
	}
	r.check("travel notes saved and searchable", saved == http.StatusOK && typed == http.StatusOK && found.Travel.Total == 1 && pinned.Travel.Total == 1 &&
		t2b != nil && t2b.From != nil && t2b.From.How == "you" && t2b.From.Region == "Copperfield" && travelEntries >= 3,
		"1 trip found by its notes, 1 pinned, a typed From used instead of the chat's, %s in Change History", plural(travelEntries, "trip change"))
	undo := postJSON("/api/travel/act", map[string]any{"action": "undo", "id": tripID}, nil)
	gone := list(url.Values{"q": {"lanterns"}}).Travel.Total
	redo := postJSON("/api/travel/act", map[string]any{"action": "redo", "id": tripID}, nil)
	back := list(url.Values{"q": {"lanterns"}}).Travel.Total
	r.check("travel notes undo and redo", undo == http.StatusOK && redo == http.StatusOK && gone == 0 && back == 1,
		"Undo took the notes away (%d found), Redo brought them back (%d found)", gone, back)

	// 5. Pictures: kept whole (shape kept, longest side 1280), at most
	// 2 a trip, and Undo brings the old ones back.
	pic := func(w, h int, shade uint8) []byte {
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				img.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(y), shade, 255})
			}
		}
		var b bytes.Buffer
		png.Encode(&b, img)
		return b.Bytes()
	}
	var added struct{ Added []travel.Entry }
	p1 := post("/api/travel/picture", url.Values{"key": {key7}}, "application/octet-stream", pic(1600, 900, 40), &added)
	first := ""
	if n := len(added.Added); n > 0 && len(added.Added[n-1].Pictures) > 0 {
		first = added.Added[n-1].Pictures[0]
	}
	w, h := 0, 0
	if f, err := os.Open(filepath.Join(root, "archive", "notebooks", a.Computer.ID, "pictures", first)); err == nil && first != "" {
		if cfg, _, err := image.DecodeConfig(f); err == nil {
			w, h = cfg.Width, cfg.Height
		}
		f.Close()
	}
	p2 := post("/api/travel/picture", url.Values{"key": {key7}}, "application/octet-stream", pic(600, 900, 90), nil)
	p3 := post("/api/travel/picture", url.Values{"key": {key7}}, "application/octet-stream", pic(300, 300, 140), nil)
	two := len(byTime(list(nil), v7).Pictures)
	get("/api/sorting", url.Values{}, &hist)
	picID := 0
	for _, e := range hist.Entries {
		if e.Store == "travel" && e.Kind == travel.KindPictures && e.ID > picID {
			picID = e.ID
		}
	}
	postJSON("/api/travel/act", map[string]any{"action": "undo", "id": picID}, nil)
	one := len(byTime(list(nil), v7).Pictures)
	r.check("travel pictures", p1 == http.StatusOK && p2 == http.StatusOK && p3 != http.StatusOK && w == 1280 && h == 720 && two == 2 && one == 1,
		"kept at %dx%d (shape kept), a third refused, Undo left %s", w, h, plural(one, "picture"))

	// 6. Chats around then: the nearest line, or honestly none.
	var near struct {
		Line *struct{ Day, Time string }
		None bool
	}
	get("/api/travel/around", url.Values{"key": {key7}}, &near)
	nearOK := near.Line != nil
	near.Line, near.None = nil, false
	get("/api/travel/around", url.Values{"key": {t3.Key}}, &near)
	r.check("travel chats around then", nearOK && near.None, "a trip with chat nearby opens a line; one with none says so")

	// 7. Export: a formula is guarded in CSV, Initials changes the people,
	// the HTML has no link and no script.
	var csv, csvInit, html, md string
	get("/api/travel/export", url.Values{"scope": {"all"}, "format": {"csv"}}, &csv)
	get("/api/travel/export", url.Values{"scope": {"pinned"}, "format": {"csv"}, "names": {"initials"}}, &csvInit)
	get("/api/travel/export", url.Values{"scope": {"all"}, "format": {"html"}, "look": {"plum"}}, &html)
	get("/api/travel/export", url.Values{"scope": {"all"}, "format": {"md"}}, &md)
	rows := strings.Count(csv, "\r\n") - 1
	r.check("travel export is safe", rows == 8 && strings.Contains(csv, "'=SUM(A1)") && !strings.Contains(csv, ",=SUM") &&
		strings.Contains(csvInit, "M.F.") && !strings.Contains(csvInit, "Maple Fairweather") &&
		!strings.Contains(strings.ToLower(html), "<a ") && !strings.Contains(strings.ToLower(html), "<script") && strings.Contains(html, "&lt;b&gt;Shop") &&
		strings.Contains(md, "`http://maps.secondlife.com/secondlife/"),
		"%s in CSV with the formula guarded, Initials applied, HTML with no link or script, map links as plain text", plural(rows, "trip"))

	// 8. Firestorm's folder was only read: nothing written there since the
	// test cut its list, and travel.json keeps a last good copy.
	_, bakErr := os.Stat(travel.Path(filepath.Join(root, "archive"), a.Computer.ID) + ".bak")
	r.check("travel never writes to Firestorm's folder", same(fsAfterPrune, tree(fsDir)) && bakErr == nil,
		"%s in Firestorm's folder unchanged, travel.json has its .bak copy", plural(len(fsAfterPrune), "file"))

	// 9. The log has counts only: no place, avatar, person or note.
	logMu.Lock()
	logged := logBuf.String()
	logMu.Unlock()
	leaks := 0
	for _, s := range []string{"Brindle", "Ölmühle", "Lantern Isle", "Mistral", "Copperfield", "ivo_lark", "Ivo Lark", "Maple", "lanterns", "Harbour night", root, "256128", "maps.secondlife"} {
		if strings.Contains(logged, s) {
			leaks++
		}
	}
	r.check("travel logs counts only", leaks == 0 && strings.Contains(logged, "travel: read "), "13 names and places checked, none in the log")

	// 10. Stats leave out stays over 24 hours (2026-12-05): 3 of the 7
	// known stays are longer and are counted apart.
	var st struct{ Stats travel.Stats }
	get("/api/travel/stats", url.Values{}, &st)
	s := st.Stats
	longest, quickest := 0, -1
	if len(s.Longest) > 0 {
		longest = s.Longest[0].Sec
	}
	if len(s.Quickest) > 0 {
		quickest = s.Quickest[0].Sec
	}
	r.check("travel stats leave out stays over a day", s.Trips == 8 && s.LongOut == 3 && len(s.Longest) == 3 && longest == 40800 && quickest == 30,
		"%s, %s over 24 hours not counted, longest counted %d min, quickest %d s", plural(s.Trips, "trip"), plural(s.LongOut, "stay"), longest/60, quickest)

	// 11. Pinned goes to the top (2026-12-06): the pinned trip is in
	// the Pinned group and still in its own day; the group follows the
	// search; "Pinned places" (?pinned=1) lists only it, with no group on
	// top; the group's fold is kept only while folded.
	top := list(nil)
	inDay := byTime(top, v7) != nil
	missed := list(url.Values{"q": {"Saffron"}})
	only := list(url.Values{"pinned": {"1"}})
	var ps struct {
		Folded bool `json:"travelPinnedFolded"`
	}
	fold := postJSON("/api/page", map[string]bool{"travelPinnedFolded": true}, &ps)
	folded, inFile := ps.Folded, strings.Contains(readFile(filepath.Join(state, settings.FileName)), `"travelPinnedFolded": true`)
	postJSON("/api/page", map[string]bool{"travelPinnedFolded": false}, &ps)
	noKey := !strings.Contains(readFile(filepath.Join(state, settings.FileName)), "travelPinnedFolded")
	r.check("travel pinned group on top", top.Travel.PinnedTotal == 1 && len(top.Travel.Pinned) == 1 && top.Travel.Pinned[0].Key == key7 && inDay &&
		missed.Travel.PinnedTotal == 0 && only.Travel.Total == 1 && len(only.Travel.Pinned) == 0 && fold == http.StatusOK && folded && inFile && !ps.Folded && noKey,
		"1 pinned trip on top and still in its day, none when the search leaves it out, Pinned places lists only it, the fold kept only while folded")

	// 12. Day groups: the headers count every trip (not only the page),
	// each trip is in a listed group, and the group goes by this
	// computer's calendar day: a second either side of midnight, and on
	// both sides of this computer's clock changes (a 23 or 25 hour day).
	sum := 0
	listed := map[string]bool{}
	for _, g := range top.Travel.Groups {
		sum += g.Count
		listed[g.Key] = true
	}
	inGroups := len(top.Travel.Groups) > 0 && top.Travel.Groups[0].Open
	for _, t := range top.Travel.Trips {
		inGroups = inGroups && listed[t.Group]
	}
	groupAt := func(at, now time.Time) string {
		trips, _ := travel.Build(map[string][]travel.Visit{"ivo_lark": {{At: at.UTC(), Title: "Quay, Lantern Isle"}}}, []string{"ivo_lark"}, travel.State{}, nil, time.Local)
		travel.GroupTrips(trips, travel.Today(now, time.Local), false)
		return trips[0].Group
	}
	local := func(y int, m time.Month, d, h, mi, sec int) time.Time {
		return time.Date(y, m, d, h, mi, sec, 0, time.Local)
	}
	wrong := 0
	for _, c := range []struct {
		at, now time.Time
		want    string
	}{
		{local(2026, 12, 5, 23, 59, 59), local(2026, 12, 6, 0, 0, 30), travel.GroupYesterday},
		{local(2026, 12, 6, 0, 0, 1), local(2026, 12, 6, 0, 0, 30), travel.GroupToday},
		{local(2026, 11, 30, 12, 0, 0), local(2026, 12, 6, 0, 0, 30), "d:2026-11-30"},
		{local(2026, 11, 29, 23, 59, 0), local(2026, 12, 6, 0, 0, 30), "m:2026-11"},
	} {
		if groupAt(c.at, c.now) != c.want {
			wrong++
		}
	}
	changes := 0
	for _, x := range clockChanges(2026) {
		changes++
		// x is the first local day of a clock change: 23 or 25 hours long.
		y, m, d := x.Date()
		if groupAt(local(y, m, d, 0, 30, 0), local(y, m, d+1, 0, 10, 0)) != travel.GroupYesterday ||
			groupAt(local(y, m, d-1, 23, 30, 0), local(y, m, d, 23, 0, 0)) != travel.GroupYesterday ||
			groupAt(local(y, m, d, 0, 30, 0), local(y, m, d, 23, 59, 0)) != travel.GroupToday {
			wrong++
		}
	}
	rule := fmt.Sprint(travel.OpenGroups([]int{3, 5, 30, 10, 20}, false), travel.OpenGroups([]int{100, 2}, false), travel.OpenGroups([]int{100, 2}, true))
	r.check("travel day groups", sum == top.Travel.Total && inGroups && wrong == 0 && rule == "[true true true true false] [true false] [true true]",
		"%s counting all %s, midnight and %s on this computer checked, %d wrong; groups open until about %d trips show",
		plural(len(top.Travel.Groups), "group"), plural(sum, "trip"), plural(changes, "clock change"), wrong, travel.OpenRows)

	// 13. The page's new parts: the Pinned places toggle (no checkbox),
	// Change History on Travel opening trip changes, the one-line rows'
	// icon buttons drawn as SVG, folding headers, and nothing parsed as
	// HTML.
	var page, tjs, ajs string
	get("/", url.Values{}, &page)
	get("/travel.js", url.Values{}, &tjs)
	get("/app.js", url.Values{}, &ajs)
	parts := 0
	for _, ok := range []bool{
		strings.Contains(page, `id="tr-pinned" class="ghost pill small-btn tr-pinned-btn" aria-pressed="false"`), !strings.Contains(page, `type="checkbox" id="tr-pinned"`),
		strings.Contains(page, `id="tr-history"`), strings.Contains(tjs, `openInbox("travel")`), strings.Contains(page, `<option value="travel">Trips</option>`),
		strings.Contains(tjs, `"aria-expanded"`), strings.Contains(tjs, `class: "tr-icon", "aria-label": label, "data-tip": tip`),
		strings.Contains(tjs, `"Copied"`), strings.Contains(ajs, "createElementNS(SVG_NS"), strings.Contains(tjs, `Math.min(TR_PAGE, left)`),
		!strings.Contains(tjs, "innerHTML") && !strings.Contains(tjs, "insertAdjacentHTML") && !strings.Contains(tjs, "fetch(\"http"),
	} {
		if ok {
			parts++
		}
	}
	r.check("travel page parts", parts == 11, "%d of 11 parts found: Pinned places toggle, Change History (trips), icon buttons with names, folding groups, no HTML parsed", parts)

	// 14. "Maybe with" (v0.19.1): made-up IM files with both offer
	// shapes. Zoë offered a teleport to the garden 3 min before the
	// arrival, near the spot (twice: one clue); Cobalt to Lantern Isle but
	// far from where the avatar landed (in the older wording); Bram long before, and to another
	// region; Juno was sent an offer during the Tidewater stay; Rowan's
	// offer has no map link. The message after an offer must never reach
	// the page, travel.json or the log.
	agent := "secondlife:///app/agent/0f3c1a2b-0000-4000-8000-00000000abcd/about"
	// The real wording (checked in real logs, 2026-12-06): "has offered to
	// teleport you to their location (<map link>): <message>". gotOld is
	// the older wording, still read.
	link := func(region string, x, y int) string {
		return "(http://maps.secondlife.com/secondlife/" + url.PathEscape(region) + fmt.Sprintf("/%d/%d/25): ", x, y)
	}
	got := func(t time.Time, region string, x, y int, msg string) string {
		return stamp(t, false) + "  Second Life: " + agent + " has offered to teleport you to their location " + link(region, x, y) + msg
	}
	gotOld := func(t time.Time, region string, x, y int, msg string) string {
		return stamp(t, false) + "  Second Life: " + agent + " has offered you a teleport to " + region + " " + link(region, x, y) + msg
	}
	sentTo := func(t time.Time) string { return stamp(t, false) + "  Second Life: Teleport offer sent to " + agent }
	secret := "secret lantern party"
	ims := map[string][]string{
		"Zoë Ashgrove.txt": {got(v7.Add(-3*time.Minute), "Brindle Cove", 102, 98, secret), got(v7.Add(-3*time.Minute), "Brindle Cove", 102, 98, secret),
			stamp(v7.Add(-2*time.Minute), false) + "  Zoë Ashgrove: on my way"},
		"Cobalt Quill.txt":    {gotOld(v5.Add(-2*time.Minute), "Lantern Isle", 200, 200, "come along")},
		"Bram Oakes.txt":      {got(v8.Add(-2*time.Hour), "Saffron Hollow", 0, 0, "much earlier"), got(v8.Add(-1*time.Minute), "Copperfield", 9, 9, "somewhere else")},
		"Juno Brightwell.txt": {sentTo(v3.Add(20 * time.Minute))},
		"Rowan Ellery.txt":    {stamp(v8.Add(-1*time.Minute), false) + "  Second Life: " + agent + " has offered to teleport you to their location:"},
	}
	for name, ls := range ims {
		p := filepath.Join(logs, "ivo_lark", name)
		os.WriteFile(p, []byte(strings.Join(ls, "\n")+"\n"), 0o644)
		r.settle(p)
	}
	// Nearby chat during the Tidewater stay: Willow spoke, and the avatar
	// itself (never a guess).
	if f, err := os.OpenFile(chatFile, os.O_APPEND|os.O_WRONLY, 0); err == nil {
		fmt.Fprintf(f, "%s  Willow Tern: lovely shop\n%s  Ivo Lark: isn't it\n", stamp(v3.Add(5*time.Minute), false), stamp(v3.Add(6*time.Minute), false))
		f.Close()
	}
	r.settle(chatFile)
	update := func() {
		a.StartUpdate(true)
		time.Sleep(50 * time.Millisecond)
		for deadline := time.Now().Add(2 * time.Minute); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if st, err := a.Status(); err == nil && !st.Running {
				break
			}
		}
	}
	update()
	guessOf := func(t *travel.Trip) string {
		if t == nil {
			return "missing"
		}
		var out []string
		for _, g := range t.Guess {
			out = append(out, g.Name+"="+g.Level)
		}
		return strings.Join(out, ",")
	}
	var raw string
	get("/api/travel", url.Values{"limit": {"500"}}, &raw)
	wv := list(nil)
	g7, g5, g3, g8, g1 := byTime(wv, v7), byTime(wv, v5), byTime(wv, v3), byTime(wv, v8), byTime(wv, v1)
	clues := 0
	if g7 != nil && len(g7.Guess) == 1 {
		clues = len(g7.Guess[0].Evidence)
	}
	travelJSON := readFile(travel.Path(filepath.Join(root, "archive"), a.Computer.ID))
	r.check("travel with guesses from offers", guessOf(g7) == "Zoë Ashgrove=high" && clues == 1 && guessOf(g5) == "Cobalt Quill=medium" &&
		guessOf(g3) == "Juno Brightwell=medium" && guessOf(g8) == "" && guessOf(g1) == "" &&
		!strings.Contains(raw, secret) && !strings.Contains(raw, "0f3c1a2b") && !strings.Contains(travelJSON, "Zoë") && !strings.Contains(travelJSON, secret),
		"High for an offer near the spot (the real wording, sent twice: 1 clue), Medium far from it (the older wording) and for an offer sent during a stay, none long before, to another region or without a place; no message or link sent to the page or kept")

	// 15. Add, Remove and Undo: Zoë becomes the user's own entry; Cobalt's
	// guess is removed and stays removed when the logs change and the
	// guesses are worked out again; Undo brings it back.
	actOK := postJSON("/api/travel/act", map[string]any{"action": "with", "key": g7.Key, "person": "Zoë Ashgrove"}, nil) == http.StatusOK &&
		postJSON("/api/travel/act", map[string]any{"action": "notwith", "key": g5.Key, "person": "Cobalt Quill"}, nil) == http.StatusOK
	zf := filepath.Join(logs, "ivo_lark", "Zoë Ashgrove.txt")
	if f, err := os.OpenFile(zf, os.O_APPEND|os.O_WRONLY, 0); err == nil {
		fmt.Fprintf(f, "%s\n", got(v7.Add(-1*time.Minute), "Brindle Cove", 101, 99, "again"))
		f.Close()
	}
	r.settle(zf)
	update()
	wv = list(nil)
	s7, s5 := byTime(wv, v7), byTime(wv, v5)
	settled := s7 != nil && strings.Join(s7.Details.With, ",") == "Maple Fairweather,Zoë Ashgrove" && len(s7.Guess) == 0 && s5 != nil && len(s5.Guess) == 0
	get("/api/sorting", url.Values{}, &hist)
	notID := 0
	for _, e := range hist.Entries {
		if e.Store == "travel" && e.Kind == travel.KindNotWith {
			notID = e.ID
		}
	}
	postJSON("/api/travel/act", map[string]any{"action": "undo", "id": notID}, nil)
	back5 := guessOf(byTime(list(nil), v5))
	r.check("travel with add, remove and undo", actOK && settled && notID > 0 && back5 == "Cobalt Quill=medium",
		"an added guess is the user's own entry and a removed one stays removed after the logs changed; Undo in Change History brings the guess back")

	// 16. Also nearby: who spoke during the stay, not the avatar itself,
	// not someone already in With, and honestly nothing when no nearby
	// chat was saved.
	var nb struct {
		Nearby []travel.Guess
		Chat   bool
	}
	nearby := func(key string) string {
		nb.Nearby, nb.Chat = nil, false
		get("/api/travel/nearby", url.Values{"key": {key}}, &nb)
		var out []string
		for _, g := range nb.Nearby {
			out = append(out, g.Name+"="+g.Level)
		}
		return fmt.Sprint(strings.Join(out, ","), "/", nb.Chat)
	}
	n3, n7, n8 := nearby(g3.Key), nearby(g7.Key), nearby(g8.Key)
	r.check("travel also nearby", n3 == "Willow Tern=low/true" && n7 == "/true" && n8 == "/false",
		"1 person who spoke during the stay (Low), the avatar itself and people in With left out, no nearby chat said honestly")

	// 17. Stats and export: people counted apart (added and guessed);
	// Initials changes guessed names too; the log has counts only.
	st.Stats = travel.Stats{}
	get("/api/travel/stats", url.Values{}, &st)
	ppl := map[string][2]int{}
	for _, p := range st.Stats.People {
		ppl[p.Name] = [2]int{p.Yours, p.Guessed}
	}
	var wcsv, wmd string
	get("/api/travel/export", url.Values{"scope": {"all"}, "format": {"csv"}, "names": {"initials"}}, &wcsv)
	get("/api/travel/export", url.Values{"scope": {"all"}, "format": {"md"}}, &wmd)
	logMu.Lock()
	logged = logBuf.String()
	logMu.Unlock()
	wleaks := 0
	for _, x := range []string{"Zoë", "Ashgrove", "Cobalt", "Juno", "Willow", "Rowan", secret, "0f3c1a2b"} {
		if strings.Contains(logged, x) {
			wleaks++
		}
	}
	r.check("travel with stats, export and log", ppl["Maple Fairweather"] == [2]int{1, 0} && ppl["Zoë Ashgrove"] == [2]int{1, 0} && ppl["Juno Brightwell"] == [2]int{0, 1} &&
		ppl["Cobalt Quill"] == [2]int{0, 1} && st.Stats.WithYours == 1 && st.Stats.WithGuess == 2 &&
		strings.Contains(wcsv, "maybe with (guessing using logs)") && strings.Contains(wcsv, "J.B.") && !strings.Contains(wcsv, "Juno") &&
		strings.Contains(wmd, "Maybe with (guessing using logs): Juno Brightwell") &&
		wleaks == 0 && strings.Contains(logged, "teleport lines from IM logs: 1 offers sent, 6 offers to you, 1 with no place"),
		"%d people counted (added and guessed apart), guesses marked in exports and changed by Initials, 8 names and texts checked, none in the log", len(st.Stats.People))

	// 18. The page's "Maybe with" parts: marked "guessing using logs",
	// Why? with the clues, Also nearby, the Count guesses switch, the
	// Edit dialog's guesses, and still nothing parsed as HTML.
	get("/", url.Values{}, &page)
	get("/travel.js", url.Values{}, &tjs)
	wparts := 0
	for _, ok := range []bool{
		strings.Contains(tjs, `const GUESS_LABEL = "guessing using logs"`), strings.Contains(tjs, `"Why?"`), strings.Contains(tjs, `"/api/travel/nearby"`),
		strings.Contains(tjs, `action: "with"`) || strings.Contains(tjs, `guessAct("with"`), strings.Contains(tjs, `guessAct("notwith"`),
		strings.Contains(page, `id="ts-guesses" class="ghost pill small-btn tr-pinned-btn on" aria-pressed="true"`), strings.Contains(page, `id="te-guess"`),
		strings.Contains(tjs, `"Most trips with …"`), strings.Contains(tjs, `"Who you travel with"`),
		!strings.Contains(tjs, "innerHTML") && !strings.Contains(tjs, "insertAdjacentHTML"),
	} {
		if ok {
			wparts++
		}
	}
	r.check("travel with page parts", wparts == 10, "%d of 10 parts found: guessing using logs, Why?, Also nearby, Add and Remove, Count guesses, the Edit dialog's guesses, the two Stats cards, no HTML parsed", wparts)

	// 19. Offers the user sent, guessed smarter (v0.19.1 amendments 2), on
	// A real case with made-up names: an offer to Hazel at the end of a
	// 2-minute stay (no guess there: too short to join), again a minute
	// after arriving at a shop where the stay lasted 34 minutes (High,
	// "offered twice"), and Hazel wrote back a minute later (said in
	// Why?, the level unchanged); an offer to Pip 20 minutes into the stay
	// stays Medium. The link ends in /completename.
	w1, w2 := at("2026-12-01T17:30:20Z"), at("2026-12-01T17:32:10Z")
	w3 := w2.Add(34 * time.Minute)
	os.WriteFile(tpFile, []byte(pruned+strings.Join([]string{visit(w1, 768, 768, 20, "Corner, Brindle Cove"),
		visit(w2, 1100, 2100, 30, "Shop, Tidewater Reach"), visit(w3, 330, 300, 10, "Quay Three, Lantern Isle")}, "\n")+"\n"), 0o644)
	r.settle(tpFile)
	sentTo2 := func(t time.Time) string {
		return stamp(t, false) + "  Second Life: Teleport offer sent to secondlife:///app/agent/0f3c1a2b-0000-4000-8000-00000000abcd/completename"
	}
	gossip := "secret shop gossip"
	for name, ls := range map[string][]string{
		"Hazel Wren.txt": {sentTo2(w1), sentTo2(w2.Add(50 * time.Second)), stamp(w2.Add(50*time.Second), false) + "  Ivo Lark: you can go back, I will wait",
			stamp(w2.Add(110*time.Second), false) + "  Hazel Wren: " + gossip},
		"Pip Marlowe.txt": {sentTo2(w2.Add(20 * time.Minute))},
	} {
		p := filepath.Join(logs, "ivo_lark", name)
		os.WriteFile(p, []byte(strings.Join(ls, "\n")+"\n"), 0o644)
		r.settle(p)
	}
	update()
	raw = ""
	get("/api/travel", url.Values{"limit": {"500"}}, &raw)
	wv = list(nil)
	h1, h2 := byTime(wv, w1), byTime(wv, w2)
	hwhy := ""
	if h2 != nil && len(h2.Guess) > 0 {
		hwhy = h2.Guess[0].Why
	}
	logMu.Lock()
	logged = logBuf.String()
	logMu.Unlock()
	r.check("travel with offers you sent", h1 != nil && guessOf(h1) == "" && guessOf(h2) == "Hazel Wren=high,Pip Marlowe=medium" &&
		hwhy == "you sent them a teleport offer 1 min after you arrived (offered twice) and stayed 33 min more; they wrote to you 1 min later" &&
		strings.Contains(raw, `"offers":2`) && strings.Contains(raw, `"wrote":1`) && !strings.Contains(raw, gossip) && !strings.Contains(raw, "go back") &&
		strings.Contains(logged, "(offers you sent: 1 early, 1 repeated, 1 with a reply)") && !strings.Contains(logged, "Hazel") && !strings.Contains(logged, "Pip"),
		"an offer 2 min before leaving gives no guess; 1 min after arriving with 34 min there: High, offered twice, they wrote 1 min later (Why? only); 20 min in: Medium; no IM text sent to the page; counts only in the log")
	return true
}

// readFile is a file's text, or "" when it cannot be read.
func readFile(path string) string {
	b, _ := os.ReadFile(path)
	return string(b)
}

// clockChanges are the first local days of the year's clock changes on
// this computer (none where the clocks never change), found by looking
// for a day that is not 24 hours long.
func clockChanges(year int) []time.Time {
	var out []time.Time
	for d := time.Date(year, 1, 1, 0, 0, 0, 0, time.Local); d.Year() == year; d = d.AddDate(0, 0, 1) {
		if next := d.AddDate(0, 0, 1); next.Sub(d) != 24*time.Hour {
			out = append(out, d)
		}
	}
	return out
}

// lockedWriter lets the log write to a buffer the test reads.
type lockedWriter struct {
	mu *sync.Mutex
	b  *bytes.Buffer
}

func (w lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}
