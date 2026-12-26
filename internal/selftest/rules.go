package selftest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/server"
	"keepsake/internal/settings"
)

// rulesSteps checks the Rules page (v0.13.0) through the local web
// server, the way the page asks: the preview of a rule matches what
// saving it does; the "Al into Allie" example in both orders, with the
// grey note on the rule that catches nothing; a built-in rule turned off
// and back on with Undo; "Why is this here?"; and, once every change is
// undone, exactly the rows there were before any rule. It uses an archive
// of its own, in a "rules" folder, with made-up logs. Only counts are
// reported.
func (r *run) rulesSteps() bool {
	root := filepath.Join(r.dir, "rules")
	logs := filepath.Join(root, "logs")
	files := map[string]string{
		"Al.txt":           "Al: hello",
		"Allie.txt":        "Allie: hi",
		"Bea.txt":          "Bea: hey",
		"Lantern Club.txt": "Juno Brightwell: a club chat in an IM file",
		"(___)_(___).txt":  "(___)_(___): a system notice",
		// v0.13.2: a group chat, for the exact copy of a built-in rule.
		"Moth Guild (group).txt": "Juno Brightwell: a group line",
	}
	for _, n := range []string{"Ada Quill", "Bram Oakes", "Cleo Marsh"} {
		files[n+".txt"] = n + ": one"
		files[n+"-Attic Box.txt"] = n + ": copy"
	}
	for name, line := range files {
		p := filepath.Join(logs, "wren_holloway", name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(fmt.Sprintf("[2026/11/1%d 20:00]  %s\n", len(name)%10, line)), 0o644); err != nil {
			return r.check("make the Rules logs", false, "%v", err)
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
		return r.check("open the Rules archive", false, "%v", err)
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
	get := func(path string, q url.Values, v any) error {
		res, err := c.Get(base + path + "?" + q.Encode())
		if err != nil {
			return err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return fmt.Errorf("%s answered %d", path, res.StatusCode)
		}
		return json.NewDecoder(res.Body).Decode(v)
	}
	post := func(path string, body map[string]any, v any) int {
		b, _ := json.Marshal(body)
		res, err := c.Post(base+path, "application/json", bytes.NewReader(b))
		if err != nil {
			return 0
		}
		defer res.Body.Close()
		if v != nil {
			json.NewDecoder(res.Body).Decode(v)
		}
		return res.StatusCode
	}
	type name struct{ Name, Reason string }
	type row struct {
		Key, Name, Place string
		Lines            int
		Names            []name
	}
	// where is every log name's tab and row, over every tab.
	where := func() map[string]string {
		m := map[string]string{}
		for _, tab := range []string{"friends", "conferences", "groups", "system", "hidden"} {
			var out struct{ People []row }
			get("/api/people", url.Values{"list": {tab}}, &out)
			for _, p := range out.People {
				for _, n := range p.Names {
					m[n.Name] = tab + " / " + p.Name
				}
			}
		}
		return m
	}
	rowKey := func(raw string) string {
		var out struct{ People []row }
		get("/api/people", url.Values{"list": {"friends"}}, &out)
		for _, p := range out.People {
			if p.Name == raw {
				return p.Key
			}
		}
		return ""
	}
	type ruleLine struct {
		ID, Note, Name string
		N, Chats       int
		On             bool
		CopySpec       map[string]any
	}
	page := func() (user, builtin []ruleLine) {
		var out struct{ User, Builtin []ruleLine }
		get("/api/rules", nil, &out)
		return out.User, out.Builtin
	}
	lastID := func() int {
		var h struct{ Entries []struct{ ID int } }
		get("/api/sorting", nil, &h)
		if len(h.Entries) == 0 {
			return 0
		}
		return h.Entries[0].ID
	}
	start := where()
	nextName := func() string {
		var out struct{ NextName string }
		get("/api/rules", nil, &out)
		return out.NextName
	}

	// Preview, then save: the same chats change. The rule takes the plain
	// name the page offers a new rule (v0.13.1).
	offered := nextName()
	attic := map[string]any{"match": "ends", "text": "-Attic Box", "do": "merge", "name": offered}
	var pv struct {
		Chats int
		Items []struct{ Name, To, Into string }
	}
	okPv := post("/api/rules/preview", map[string]any{"action": "rule", "rule": attic}, &pv) == http.StatusOK
	okSave := post("/api/sorting", map[string]any{"action": "rule", "rule": attic}, nil) == http.StatusOK
	after := where()
	matched := okPv && okSave && pv.Chats == len(pv.Items)
	changed := 0
	for n, w := range after {
		if start[n] != w {
			changed++
		}
	}
	for _, it := range pv.Items {
		if after[it.Name] != it.To+" / "+it.Into {
			matched = false
		}
	}
	r.check("rule preview equals the result", matched && changed == pv.Chats && pv.Chats == 3,
		"the preview listed %s, and saving changed the same %s", plural(pv.Chats, "chat"), plural(changed, "chat"))
	named, _ := page()
	then := nextName()
	r.check("a new rule gets a plain name", offered == "Rule 1" && len(named) == 1 && named[0].Name == "Rule 1" && then == "Rule 2",
		"a new rule starts as %q, and the next one as %q", offered, then)

	// The example, both orders.
	allie, bea := rowKey("Allie"), rowKey("Bea")
	var r1, r2 struct{ Added []struct{ Key string } }
	post("/api/sorting", map[string]any{"action": "rule", "rule": map[string]any{"match": "equals", "text": "Al", "do": "merge", "into": allie}}, &r1)
	post("/api/sorting", map[string]any{"action": "rule", "rule": map[string]any{"match": "equals", "text": "Al", "do": "merge", "into": bea}}, &r2)
	user, _ := page()
	first := where()["Al"] == "friends / Allie" && len(user) == 3 && user[2].Chats == 0 && user[2].Note == "Catches nothing: rule 2 already took these."
	ids := []string{}
	for _, u := range user {
		ids = append(ids, u.ID)
	}
	moved := len(ids) == 3 && post("/api/sorting", map[string]any{"action": "ruleorder", "keys": []string{ids[0], ids[2], ids[1]}}, nil) == http.StatusOK
	user, _ = page()
	second := moved && where()["Al"] == "friends / Bea" && user[2].Note == "Catches nothing: rule 2 already took these."
	r.check("rules run top to bottom", first && second,
		"“Al into Allie” first puts Al in Allie and the rule below it catches nothing; dragged the other way, Al goes into Bea")

	// "Why is this here?"
	var why struct {
		Tab    string
		Joined []string
	}
	get("/api/why", url.Values{"key": {bea}}, &why)
	r.check("why is this here", why.Tab == "Built-in: IMs are friends." && len(why.Joined) == 1 && strings.HasPrefix(why.Joined[0], "Your rule 2 merged"),
		"one sentence for the tab and one for the merged name")

	// A built-in rule off, then Undo.
	notice := func() string { return strings.SplitN(where()["(___)_(___)"], " / ", 2)[0] }
	okOff := post("/api/sorting", map[string]any{"action": "ruleoff", "key": "builtin:symbols-only", "to": "off"}, nil) == http.StatusOK
	off := notice()
	okUndo := post("/api/sorting", map[string]any{"action": "undo", "id": lastID()}, nil) == http.StatusOK
	r.check("built-in rule off and Undo", okOff && okUndo && off == "friends" && notice() == "system",
		"turned off, the system notice shows in Friends; Undo in Change History puts it back in System")

	// v0.13.2: a built-in rule offers a copy only when a rule of the
	// user's does exactly the same. Each offered copy, with the built-in
	// turned off, leaves every row where it was; then both are undone.
	_, builtins := page()
	copies, exact, noCopy := 0, true, true
	for _, b := range builtins {
		if b.ID == "builtin:symbols-only" || b.ID == "builtin:group-token" || b.ID == "builtin:person" {
			noCopy = noCopy && b.CopySpec == nil
		}
		if b.CopySpec == nil {
			continue
		}
		copies++
		before := where()
		okOff := post("/api/sorting", map[string]any{"action": "ruleoff", "key": b.ID, "to": "off"}, nil) == http.StatusOK
		offID := lastID()
		okAdd := post("/api/sorting", map[string]any{"action": "rule", "rule": b.CopySpec}, nil) == http.StatusOK
		addID := lastID()
		same := reflect.DeepEqual(where(), before)
		post("/api/sorting", map[string]any{"action": "undo", "id": addID}, nil)
		post("/api/sorting", map[string]any{"action": "undo", "id": offID}, nil)
		exact = exact && okOff && okAdd && same && reflect.DeepEqual(where(), before)
	}
	r.check("built-in copies are exact", copies == 3 && exact && noCopy,
		"%s offer a copy, each giving the same rows with the built-in turned off; the others offer none", plural(copies, "built-in rule"))

	// Undo everything: the rows there were before any rule.
	for id := lastID(); id > 0; id-- {
		post("/api/sorting", map[string]any{"action": "undo", "id": id}, nil)
	}
	user, _ = page()
	r.check("no rules, same rows as before", len(user) == 0 && reflect.DeepEqual(where(), start),
		"%s compared after undoing every change", plural(len(start), "log name"))
	r.check("chat logs untouched by rules", same(logsBefore, tree(logs)), "%s compared byte for byte", plural(len(logsBefore), "file"))
	return true
}
