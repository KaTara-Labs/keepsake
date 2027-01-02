package selftest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"

	"keepsake/internal/server"
	"keepsake/internal/sorting"
)

// nameSteps checks first names and nicknames in Everywhere (v0.11.4)
// through the local web server, the way the page asks for them: the
// first-name group holds whole words only and none of the sure results, a
// nickname gets a group of its own, too short a nickname and a group's
// nickname are refused, the "Don't match first name" switch works, and
// each change is in the Inbox Archive. It leaves the nickname in place,
// so the later steps can check that Reset settings keeps it and Delete
// everything removes it. Only counts are reported.
func (r *run) nameSteps() bool {
	srv, err := server.New(r.a, 0)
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
	post := func(body map[string]any) int {
		b, _ := json.Marshal(body)
		res, err := c.Post(base+"/api/sorting", "application/json", bytes.NewReader(b))
		if err != nil {
			return 0
		}
		res.Body.Close()
		return res.StatusCode
	}
	type row struct {
		Key, Name string
		Members   []struct{ Type, Key string }
	}
	find := func(list, name string) (row, bool) {
		var out struct{ People []row }
		get("/api/people", url.Values{"list": {list}}, &out)
		for _, p := range out.People {
			if p.Name == name {
				return p, true
			}
		}
		return row{}, false
	}
	friend, ok := find(sorting.Friends, "Cobalt Quill")
	group, okG := find(sorting.Groups, "Tea Garden")
	if !ok || !okG {
		return r.check("first names: find the rows", false, "friend %v, group %v", ok, okG)
	}
	pick := url.Values{"everywhere": {"1"}, "row": {friend.Key}}
	for _, m := range friend.Members {
		pick.Add("with", m.Type+":"+m.Key)
	}
	groups := func() []mentionGroup {
		var out struct{ Groups []mentionGroup }
		if err := get("/api/mentions", pick, &out); err != nil {
			return nil
		}
		return out.Groups
	}
	search := func(extra url.Values) (ids map[int64]bool, err error) {
		q := url.Values{"limit": {"200"}}
		for k, v := range pick {
			q[k] = v
		}
		for k, v := range extra {
			q[k] = v
		}
		var res struct{ Lines []struct{ ID int64 } }
		err = get("/api/search", q, &res)
		ids = map[int64]bool{}
		for _, l := range res.Lines {
			ids[l.ID] = true
		}
		return ids, err
	}

	g := groups()
	sure, errS := search(nil)
	first, errF := search(url.Values{"group": {"cobalt"}})
	overlap := 0
	for id := range first {
		if sure[id] {
			overlap++
		}
	}
	r.check("first name found as a whole word", len(g) == 1 && g[0].Kind == "first" && g[0].Total == 2 && len(first) == 2 && overlap == 0 && errS == nil && errF == nil,
		"%s, %d first-name lines (a longer word left out), none of them among the %d sure results", plural(len(g), "group"), len(first), len(sure))

	okAdd := post(map[string]any{"action": "nickname", "key": friend.Key, "name": friend.Name, "to": "Coby"})
	short := post(map[string]any{"action": "nickname", "key": friend.Key, "name": friend.Name, "to": "~"})
	onGroup := post(map[string]any{"action": "nickname", "key": group.Key, "name": group.Name, "to": "Teaties"})
	g = groups()
	r.check("nickname gets its own group", okAdd == http.StatusOK && len(g) == 2 && g[0].Kind == "nickname" && g[0].Total == 1 && g[1].Kind == "first",
		"%s: the nickname first (%d line), then the first name", plural(len(g), "group"), totalOf(g, 0))
	r.check("a nickname of only signs and a group's nickname refused", short == http.StatusBadRequest && onGroup == http.StatusBadRequest,
		"answers %d and %d", short, onGroup)

	// v0.12.0: the nickname shows as typed; typing it again with other
	// capitals keeps one nickname and shows the new spelling.
	lower := post(map[string]any{"action": "nickname", "key": friend.Key, "name": friend.Name, "to": "coby"})
	gLower := groups()
	again := post(map[string]any{"action": "nickname", "key": friend.Key, "name": friend.Name, "to": "Coby"})
	g = groups()
	r.check("nickname shows as typed, one per spelling", lower == http.StatusOK && again == http.StatusOK && len(gLower) == 2 && gLower[0].Word == "coby" &&
		len(g) == 2 && g[0].Word == "Coby" && g[0].Fold == "coby" && g[0].Total == 1,
		"%s after retyping it in small letters and back, matching unchanged (%d line)", plural(len(g), "group"), totalOf(g, 0))

	on := post(map[string]any{"action": "nofirst", "key": friend.Key, "name": friend.Name, "to": "on"})
	gOff := groups()
	off := post(map[string]any{"action": "nofirst", "key": friend.Key, "name": friend.Name, "to": ""})
	gBack := groups()
	r.check("Don't match first name switch", on == http.StatusOK && off == http.StatusOK && len(gOff) == 1 && gOff[0].Kind == "nickname" && len(gBack) == 2,
		"%s with the switch on, %s with it off again", plural(len(gOff), "group"), plural(len(gBack), "group"))

	var h struct{ Entries []struct{ Kind string } }
	get("/api/sorting", nil, &h)
	kinds := map[string]int{}
	for _, e := range h.Entries {
		kinds[e.Kind]++
	}
	r.check("nicknames and the switch are in Change History", kinds[sorting.KindNickname] == 3 && kinds[sorting.KindNoFirst] == 2,
		"nickname entries %d, switch entries %d", kinds[sorting.KindNickname], kinds[sorting.KindNoFirst])
	return r.passed == r.steps
}

// mentionGroup is one name group as /api/mentions gives it.
type mentionGroup struct {
	Kind, Word, Fold string
	Total            int
}

func totalOf(g []mentionGroup, i int) int {
	if i < len(g) {
		return g[i].Total
	}
	return 0
}

// nicknames lists the nicknames of the friend the self-test gives one.
func (r *run) nicknames() string {
	l, err := r.a.Lists("")
	if err != nil {
		return "error"
	}
	for _, p := range l.Rows {
		if p.Name == "Cobalt Quill" {
			return strings.Join(p.Nicknames, ",")
		}
	}
	return ""
}
