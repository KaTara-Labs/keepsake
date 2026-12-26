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

// splitSteps checks v0.11.3 through the local web server: "Names in this
// row" (the badge's count, each name's reason), Split off (a copy from a
// Yes, the automatic user-name join), the refusals (main name, last name,
// conferences, a damaged sorting.json), Undo, and the rare copy tails (a
// tail on two chats is a "Maybe" card that "Yes to all" never covers; a
// people card's follow-up joins a group copy). They use an archive of
// their own, in a "split" folder, with made-up logs. Only counts are
// reported.
func (r *run) splitSteps() bool {
	root := filepath.Join(r.dir, "split")
	logs := filepath.Join(root, "logs")
	files := map[string]string{
		"marlow.finch.txt":                  "Marlow Finch: dotted",
		"Marlow Finch.txt":                  "Marlow Finch: spaced",
		"Fia Lund.txt":                      "Fia Lund: plain",
		"Fia Lund-Kite Den.txt":             "Fia Lund: a rare copy",
		"Moth Guild (group)-Kite Den.txt":   "Juno Brightwell: an orphan group copy",
		"Gus Hale.txt":                      "Gus Hale: plain",
		"Gus Hale-Moon Pod.txt":             "Gus Hale: copy",
		"Lantern Club (group).txt":          "Juno Brightwell: lantern",
		"Lantern Club (group)-Moon Pod.txt": "Juno Brightwell: lantern copy",
		"Ada Quill Conference hash02ada434-79f3-4c11-9e2a-0000000000aa.txt": "Ada Quill: a conference",
	}
	for _, n := range []string{"Ada Quill", "Bram Oakes", "Cleo Marsh", "Dax Penn", "Eli Fern"} {
		files[n+".txt"] = n + ": one"
		files[n+"-Attic Box.txt"] = n + ": copy"
	}
	for name, line := range files {
		p := filepath.Join(logs, "wren_holloway", name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(fmt.Sprintf("[2026/11/1%d 20:00]  %s\n", len(name)%10, line)), 0o644); err != nil {
			return r.check("make the Split off logs", false, "%v", err)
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
		return r.check("open the Split off archive", false, "%v", err)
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
	post := func(path string, body map[string]any) int {
		b, _ := json.Marshal(body)
		res, err := c.Post(base+path, "application/json", bytes.NewReader(b))
		if err != nil {
			return 0
		}
		res.Body.Close()
		return res.StatusCode
	}
	type name struct {
		Name, Key, Reason string
		Lines             int
		Learnt, Split     bool
	}
	type row struct {
		Key, Name, Place string
		Lines            int
		Names            []name
	}
	list := func(tab string) []row {
		var out struct{ People []row }
		if res, err := c.Get(base + "/api/people?list=" + tab); err == nil {
			json.NewDecoder(res.Body).Decode(&out)
			res.Body.Close()
		}
		return out.People
	}
	find := func(tab, n string) (row, bool) {
		for _, p := range list(tab) {
			if p.Name == n {
				return p, true
			}
		}
		return row{}, false
	}
	nameOf := func(p row, raw string) (name, bool) {
		for _, n := range p.Names {
			if n.Name == raw {
				return n, true
			}
		}
		return name{}, false
	}
	type card struct {
		ID, Sure string
		Chats    int
		Also     []struct {
			ID    string
			Chats int
		}
	}
	cards := func() map[string]card {
		var out struct{ Cards []card }
		if res, err := c.Get(base + "/api/suggestions"); err == nil {
			json.NewDecoder(res.Body).Decode(&out)
			res.Body.Close()
		}
		m := map[string]card{}
		for _, x := range out.Cards {
			m[x.ID] = x
		}
		return m
	}
	lastID := func() (int, string) {
		var h struct {
			Entries []struct {
				ID   int
				Kind string
			}
		}
		if res, err := c.Get(base + "/api/sorting"); err == nil {
			json.NewDecoder(res.Body).Decode(&h)
			res.Body.Close()
		}
		if len(h.Entries) == 0 {
			return 0, ""
		}
		return h.Entries[0].ID, h.Entries[0].Kind
	}

	// Rare copy tails: "-Moon Pod" is on two plain rows, "-Kite Den" on one.
	cs := cards()
	moon, gus := cs["tail:moonpod"], cs["people:fia lund|fia lund-kite den"]
	r.check("a tail on two chats is a Maybe card", moon.Sure == sorting.Maybe && moon.Chats == 2 && cs["tail:atticbox"].Sure == sorting.VeryLikely,
		"%s; the 5-chat tail is still Very likely", plural(len(cs), "card"))
	okAll := post("/api/suggestions", map[string]any{"action": "yesall"}) == http.StatusOK
	_, moonLeft := cards()["tail:moonpod"]
	r.check("Yes to all leaves the Maybe cards", okAll && moonLeft, "the 2-chat tail card is still there")

	okGus := len(gus.Also) == 1 && gus.Also[0].ID == "tail:kiteden" && gus.Also[0].Chats == 1 &&
		post("/api/suggestions", map[string]any{"action": "yes", "id": gus.ID}) == http.StatusOK &&
		post("/api/suggestions", map[string]any{"action": "alsoyes", "id": "tail:kiteden"}) == http.StatusOK
	moth, mothOK := find("groups", "Moth Guild")
	r.check("the follow-up merges the other chats", okGus && mothOK && moth.Lines == 1,
		"Yes on a people card, then Yes to “Also merge the other chat”: the group copy shows without its ending")

	// Names in this row.
	ada, _ := find("friends", "Ada Quill")
	attic, _ := nameOf(ada, "Ada Quill-Attic Box")
	marlow, _ := find("friends", "Marlow Finch")
	dotted, _ := nameOf(marlow, "marlow.finch")
	fia, _ := find("friends", "Fia Lund")
	kite, _ := nameOf(fia, "Fia Lund-Kite Den")
	single := 0
	for _, p := range list("friends") {
		if len(p.Names) == 1 && !p.Names[0].Split {
			single++
		}
	}
	conf := list("conferences")
	confOK := len(conf) == 1 && len(conf[0].Names) == 1 && !conf[0].Names[0].Split
	r.check("Names in this row", len(ada.Names) == 2 && attic.Reason == "copy" && attic.Learnt && attic.Split && attic.Lines == 1 &&
		dotted.Reason == "names" && kite.Reason == "answered" && single > 0 && confOK,
		"reasons right (copy from a Yes, user name join, a Yes on a card); %s with one name and the conference offer no Split off", plural(single, "row"))

	refusedMain := post("/api/sorting", map[string]any{"action": "split", "key": ada.Key, "to": ada.Names[0].Key}) == http.StatusBadRequest
	refusedConf := len(conf) == 1 && post("/api/sorting", map[string]any{"action": "split", "key": conf[0].Key, "to": conf[0].Names[0].Key}) == http.StatusBadRequest
	r.check("Split off refuses the main name and conferences", refusedMain && refusedConf, "nothing saved")

	n0 := len(list("friends"))
	okSplit := post("/api/sorting", map[string]any{"action": "split", "key": ada.Key, "to": attic.Key}) == http.StatusOK
	id, kind := lastID()
	okSplit2 := post("/api/sorting", map[string]any{"action": "split", "key": marlow.Key, "to": dotted.Key}) == http.StatusOK
	own, ownOK := find("friends", "Ada Quill-Attic Box")
	_, again := cards()["people:ada quill|ada quill-attic box"]
	refusedLast := ownOK && post("/api/sorting", map[string]any{"action": "split", "key": own.Key, "to": own.Names[0].Key}) == http.StatusBadRequest
	r.check("Split off", okSplit && okSplit2 && ownOK && len(list("friends")) == n0+2 && kind == sorting.KindSplit && !again && refusedLast,
		"%s became %s; in Change History; not suggested again; a row's last name stays", plural(n0, "row"), plural(n0+2, "row"))

	okUndo := post("/api/sorting", map[string]any{"action": "undo", "id": id}) == http.StatusOK
	back, _ := find("friends", "Ada Quill")
	_, gone := find("friends", "Ada Quill-Attic Box")
	r.check("Undo joins it again", okUndo && len(back.Names) == 2 && !gone, "one row again")

	path := filepath.Join(root, "archive", "notebooks", a.Computer.ID, "sorting.json")
	good, _ := os.ReadFile(path)
	os.WriteFile(path, []byte("{ damaged"), 0o644)
	refused := post("/api/sorting", map[string]any{"action": "split", "key": back.Key, "to": attic.Key}) == http.StatusBadRequest
	b, _ := os.ReadFile(path)
	os.WriteFile(path, good, 0o644)
	r.check("a damaged sorting file refuses Split off", refused && string(b) == "{ damaged", "nothing saved over it, nothing lost")

	r.check("chat logs untouched by Split off", same(logsBefore, tree(logs)), "%s compared byte for byte", plural(len(logsBefore), "file"))
	return r.passed == r.steps
}
