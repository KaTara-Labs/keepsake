package selftest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/server"
	"keepsake/internal/settings"
	"keepsake/internal/sorting"
)

// sameSteps checks the v0.11.2 "Same chat?" suggestions through the
// local web server. They use an archive of their own, in a "same-person"
// folder inside the self-test folder, so the steps before and after (which
// compare search results byte for byte) are not changed by it. Made-up
// logs: five people with copies from a computer the archive does not know,
// the brief's four-name example, a user name and a legacy name of one
// person, and a "Resident" pair. Only counts are reported.
func (r *run) sameSteps() bool {
	root := filepath.Join(r.dir, "same-person")
	logs := filepath.Join(root, "logs")
	files := map[string]string{
		"Alta.txt":                              "Alta: plain",
		"Alta - Computer1.txt":                  "Alta: from computer one",
		"Alta.resident.txt":                     "Alta: user name file",
		"Alta.resident - computer mac onyx.txt": "Alta: mac copy",
		"marlow.finch.txt":                      "Marlow Finch: dotted",
		"Marlow Finch.txt":                      "Marlow Finch: spaced",
		"Ivo.txt":                               "Ivo: hi",
		"Ivo Resident.txt":                      "Ivo: hi again",
	}
	for _, n := range []string{"Ada Quill", "Bram Oakes", "Cleo Marsh", "Dax Penn", "Eli Fern"} {
		files[n+".txt"] = n + ": one"
		files[n+"-Attic Box.txt"] = n + ": copy"
	}
	for name, line := range files {
		p := filepath.Join(logs, "wren_holloway", name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		// Plain and copy lines share their months, as real copies do.
		if err := os.WriteFile(p, []byte(fmt.Sprintf("[2026/11/1%d 20:00]  %s\n", len(name)%10, line)), 0o644); err != nil {
			return r.check("make the Same chat? logs", false, "%v", err)
		}
		r.settle(p)
	}
	logsBefore := tree(logs)
	a, err := app.Open(app.Config{
		LogRoots: []string{logs}, DataDir: filepath.Join(root, "archive"), StateDir: filepath.Join(root, "state"),
		DefaultDataDir: filepath.Join(root, "archive"), DefaultLogRoots: []string{logs},
		Settings: settings.Settings{AutoUpdate: "off"},
	})
	if err != nil {
		return r.check("open the Same chat? archive", false, "%v", err)
	}
	defer a.Close()
	a.StartUpdate(true)
	for deadline := time.Now().Add(5 * time.Minute); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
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
	type card struct {
		ID, Kind, Sure string
		Chats          int
	}
	cards := func() map[string]card {
		var out struct{ Cards []card }
		res, err := c.Get(base + "/api/suggestions")
		if err == nil {
			json.NewDecoder(res.Body).Decode(&out)
			res.Body.Close()
		}
		m := map[string]card{}
		for _, x := range out.Cards {
			m[x.ID] = x
		}
		return m
	}
	post := func(path string, body map[string]any) int {
		b, _ := json.Marshal(body)
		res, err := c.Post(base+path, "application/json", bytes.NewReader(b))
		if err != nil {
			return 0
		}
		res.Body.Close()
		return res.StatusCode
	}
	rows := func() (n int, copies map[string]int) {
		var out struct {
			People []struct {
				Name   string
				Raw    []string
				Merged []struct{ Key string }
			}
		}
		res, err := c.Get(base + "/api/people?list=friends")
		if err == nil {
			json.NewDecoder(res.Body).Decode(&out)
			res.Body.Close()
		}
		copies = map[string]int{}
		for _, p := range out.People {
			copies[p.Name] = len(p.Raw)
		}
		return len(out.People), copies
	}
	// The box itself (v0.99.7): main names, each with its possible matches.
	type match struct {
		ID    string
		Clear bool
	}
	box := func() (m []match, fresh int) {
		var out struct {
			Groups []struct{ Rows []match }
			Fresh  int
		}
		res, err := c.Get(base + "/api/suggestions")
		if err == nil {
			json.NewDecoder(res.Body).Decode(&out)
			res.Body.Close()
		}
		for _, g := range out.Groups {
			m = append(m, g.Rows...)
		}
		return m, out.Fresh
	}
	const (
		tail   = "tail:atticbox"
		alta   = "people:alta|alta - computer1|alta.resident|alta.resident - computer mac onyx"
		ivo    = "people:ivo|ivo resident"
		sorted = "sorting.json"
	)

	n0, copies := rows()
	cs := cards()
	r.check("Same chat? suggestions found", len(cs) == 3 && cs[tail].Sure == sorting.VeryLikely && cs[tail].Chats == 5 &&
		cs[alta].Sure == sorting.Maybe && cs[ivo].Sure == sorting.Maybe && copies["Marlow Finch"] == 2,
		"%s (one copy tail on 5 chats, Very likely; two people, Maybe); a user name and a legacy name are one row by themselves; nothing saved yet",
		plural(len(cs), "card"))

	all, fresh := box()
	ticked := 0
	for _, m := range all {
		if m.Clear {
			ticked++
		}
	}
	okLater := post("/api/suggestions", map[string]any{"action": "later"}) == http.StatusOK
	still, asked := box()
	nLater, _ := rows()
	r.check("the Same chat? box opens once, and Ask me later decides nothing", len(all) == 9 && fresh == 9 && ticked == 7 && okLater && len(still) == 9 && asked == 0 && nLater == n0,
		"%d possible matches, %d of them clear copies and ticked; after Ask me later they wait in the bell, %d would open the box again, and no row changed", len(all), ticked, asked)

	okNo := post("/api/suggestions", map[string]any{"action": "no", "id": ivo}) == http.StatusOK
	_, again := cards()[ivo]
	gone := post("/api/suggestions", map[string]any{"action": "no", "id": ivo}) == http.StatusBadRequest
	r.check("a No is remembered", okNo && !again && gone, "the card is not asked again and is in Change History")

	okAll := post("/api/suggestions", map[string]any{"action": "yesall"}) == http.StatusOK
	n1, copies := rows()
	cs = cards()
	_, tailLeft := cs[tail]
	_, maybeLeft := cs[alta]
	r.check("Yes to all “Very likely”", okAll && !tailLeft && maybeLeft && n1 == n0-5 && copies["Ada Quill"] == 2,
		"%s became %s; a Maybe was not covered", plural(n0, "row"), plural(n1, "row"))

	var h struct {
		Entries []struct {
			ID   int
			Kind string
			Via  string
		}
	}
	if res, err := c.Get(base + "/api/sorting"); err == nil {
		json.NewDecoder(res.Body).Decode(&h)
		res.Body.Close()
	}
	okUndo := len(h.Entries) == 2 && h.Entries[0].Kind == sorting.KindComputer && h.Entries[0].Via == "suggestion" &&
		post("/api/sorting", map[string]any{"action": "undo", "id": h.Entries[0].ID}) == http.StatusOK
	n2, _ := rows()
	_, tailBack := cards()[tail]
	r.check("Undo from Change History", okUndo && n2 == n0 && tailBack, "the copies are their own rows again and the card is back")

	okYes := post("/api/suggestions", map[string]any{"action": "yes", "id": alta}) == http.StatusOK
	n3, _ := rows()
	_, altaLeft := cards()[alta]
	r.check("Yes on a friend", okYes && n3 == n0-3 && !altaLeft, "four rows became one")

	// A damaged sorting.json refuses an answer and is left as it is.
	path := filepath.Join(root, "archive", "notebooks", a.Computer.ID, sorted)
	good, _ := os.ReadFile(path)
	os.WriteFile(path, []byte("{ damaged"), 0o644)
	refused := post("/api/suggestions", map[string]any{"action": "yes", "id": tail}) == http.StatusBadRequest
	b, _ := os.ReadFile(path)
	os.WriteFile(path, good, 0o644)
	r.check("a damaged sorting file refuses answers", refused && string(b) == "{ damaged", "nothing saved over it, nothing lost")

	// Group the ticked ones: every match must be ticked or not; the ones
	// left out are remembered as not the same.
	left, _ := box()
	var yes, no []string
	for i, m := range left {
		if i == 0 {
			no = append(no, m.ID)
		} else {
			yes = append(yes, m.ID)
		}
	}
	half := post("/api/suggestions", map[string]any{"action": "group", "yes": yes}) == http.StatusBadRequest
	okGroup := post("/api/suggestions", map[string]any{"action": "group", "yes": yes, "no": no}) == http.StatusOK
	n4, _ := rows()
	after, _ := box()
	r.check("Group the ticked ones", len(left) == 5 && half && okGroup && n4 == n3-4 && len(after) == 0,
		"4 of %d joined, the unticked one stays its own row and is not asked about again; an answer that leaves one out is refused", len(left))

	r.check("chat logs untouched by answers", same(logsBefore, tree(logs)), "%s compared byte for byte", plural(len(logsBefore), "file"))
	return r.passed == r.steps
}
