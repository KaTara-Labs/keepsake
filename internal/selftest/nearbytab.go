package selftest

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"keepsake/internal/app"
	"keepsake/internal/settings"
)

// nearbyTabSteps (v0.99.15), on an archive of its own: each avatar's nearby
// chat is one row in the Nearby tab, a search in it finds every mention
// there and nowhere else, and the tabs have a row to themselves.
func (r *run) nearbyTabSteps() bool {
	const key = "7a8b9c0d-1e2f-4a3b-8c4d-5e6f7a8b9c0d"
	root := filepath.Join(r.dir, "nearby-tab")
	logs := filepath.Join(root, "logs")
	for name, text := range map[string]string{
		"wren_holloway/chat.txt": "[2026/11/01 10:01]  Rowan Ellery: evening all\n" +
			"[2026/11/01 10:02]  Maple Fairweather: is Rowan about?\n" +
			"[2026/11/01 10:03]  Maple Fairweather: nice lanterns\n",
		"wren_holloway/Rowan Ellery.txt": "[2026/11/02 10:01]  Rowan Ellery: Rowan here\n",
		key + "/chat-2026-12-03.txt":     "[2026/12/03 10:05] Rowan Ellery: such a glow\r\n",
		key + "/chat-2026-12-04.txt":     "[2026/12/04 10:05] Juniper Vale: thanks rowan\r\n[2026/12/04 10:06] Juniper Vale: goodnight\r\n",
	} {
		p := filepath.Join(logs, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			return r.check("make the nearby logs", false, "%v", err)
		}
		r.settle(p)
	}
	before := rcTree(logs)
	data := filepath.Join(root, "archive")
	w, err := serve(app.Config{LogRoots: []string{logs}, DataDir: data, DefaultDataDir: data, StateDir: filepath.Join(root, "state"),
		Locked: map[string]string{}, Settings: settings.Settings{AutoUpdate: "off"}})
	if err != nil {
		return r.check("open the nearby archive", false, "%v", err)
	}
	defer w.close()
	w.a.StartUpdate(true)
	w.idle()

	type row struct {
		Key, Name string
		Lines     int
		Members   []struct{ Type, Key, Avatar string }
	}
	list := func(which string) (rows []row) {
		var out struct{ People []row }
		w.get("/api/people?list="+which, &out)
		return out.People
	}
	rows := list("nearby")
	named := len(rows) == 2 && strings.HasSuffix(rows[0].Name, "'s nearby chat") && !strings.Contains(rows[0].Name, key) &&
		rows[0].Lines == 3 && rows[1].Name == "Wren Holloway's nearby chat" && rows[1].Lines == 3
	r.check("nearby chat has its own tab, one row per avatar", named && len(list("system")) == 0,
		"%d rows in Nearby (an account with daily files is one, its key not shown), %d in System", len(rows), len(list("system")))

	counts, here := map[string]int{}, true
	for i := range 2 * len(rows) {
		p, words := rows[i/2], []string{"rowan", "rowan OR from:rowan"}[i%2]
		q := url.Values{"q": {words}}
		for _, m := range p.Members {
			q.Add("with", m.Type+":"+m.Avatar+"/"+m.Key)
		}
		var found struct {
			Lines []struct{ Avatar, ChatType string }
		}
		w.get("/api/search?"+q.Encode(), &found)
		counts[p.Name+" / "+words] = len(found.Lines)
		for _, l := range found.Lines {
			here = here && l.ChatType == "nearby" && len(p.Members) == 1 && strings.EqualFold(l.Avatar, p.Members[0].Avatar)
		}
	}
	mentions, all := 0, 0
	for k, n := range counts {
		if strings.HasSuffix(k, "/ rowan") {
			mentions += n
		} else {
			all += n
		}
	}
	r.check("a name searched in a Nearby row finds every line there", len(counts) == 4 && mentions == 2 && all == 4 && here,
		"%d lines name them in two rows, %d with what they said (from:); only from the row picked: %v", mentions, all, here)

	hid, back, refused := false, false, false
	if len(rows) == 2 {
		w.post("/api/sorting", map[string]string{"action": "move", "key": rows[1].Key, "to": "hidden"}, nil)
		hid = len(list("nearby")) == 1 && len(list("hidden")) == 1
		w.post("/api/sorting", map[string]string{"action": "move", "key": rows[1].Key, "to": "auto"}, nil)
		back = len(list("nearby")) == 2 && len(list("hidden")) == 0
		refused = w.post("/api/sorting", map[string]string{"action": "move", "key": "rowan ellery", "to": "nearby"}, nil) != 200
	}
	r.check("a Nearby row hides and comes back", hid && back && refused && rcTree(logs) == before,
		"hidden alone: %v; back: %v; other chats cannot be moved to Nearby: %v; the chat logs unchanged: %v", hid, back, refused, rcTree(logs) == before)

	f := lookFiles()
	tabs := between(f.page, `<div class="ptabs"`, "</div>")
	order := true
	at := -1
	for _, t := range []string{"friends", "conferences", "groups", "system", "nearby", "results"} {
		i := strings.Index(tabs, `id="tab-`+t+`"`)
		order, at = order && i > at, i
	}
	count := between(f.page, `<div class="count-row">`, "\n  </div>")
	menu := strings.Contains(count, `id="tabs-menu"`) && strings.Index(count, `id="summary"`) < strings.Index(count, `id="tabs-menu"`)
	return r.check("the tabs have one row, with the ⋯ menu above them", order && menu && !strings.Contains(tabs, "tabs-menu"),
		"Nearby after System, Results last: %v; the ⋯ button at the end of the line count: %v", order, menu)
}
