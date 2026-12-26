package selftest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"

	"keepsake/internal/server"
)

// friendsAndGroups checks the Friends and Groups view through the real
// local web server, the way the page asks for it: the lists follow the
// avatar picker, a friend two avatars IM'd is one row, their conversation
// is woven from both avatars, and Our chat and Everywhere find the right
// lines. Only counts are reported.
func (r *run) friendsAndGroups() bool {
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
	get := func(path string, q url.Values, v any) (time.Duration, error) {
		start := time.Now()
		res, err := c.Get(base + path + "?" + q.Encode())
		if err != nil {
			return 0, err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return 0, fmt.Errorf("%s answered %d", path, res.StatusCode)
		}
		return time.Since(start), json.NewDecoder(res.Body).Decode(v)
	}
	type person struct {
		Type, Key, Name string
		Avatars         []string
		Lines           int
	}
	list := func(which, avatar string) ([]person, time.Duration, error) {
		var out struct{ People []person }
		took, err := get("/api/people", url.Values{"list": {which}, "avatar": {avatar}}, &out)
		return out.People, took, err
	}
	names := func(ps []person) string {
		var n []string
		for _, p := range ps {
			n = append(n, p.Name)
		}
		return strings.Join(n, ",")
	}

	friends, took, err := list("friends", "")
	var shared person
	for _, p := range friends {
		if p.Name == "Cobalt Quill" {
			shared = p
		}
	}
	r.check("friends list (all avatars)", err == nil && names(friends) == "Cobalt Quill,Rowan Ellery" && len(shared.Avatars) == 2,
		"%s, the friend both avatars IM'd is one row with both avatars' lines (%d); nearby chat and groups left out; %d ms", plural(len(friends), "row"), shared.Lines, took.Milliseconds())
	one, _, err1 := list("friends", "wren_holloway")
	other, _, err2 := list("friends", "orla_penhallow")
	groups, _, err3 := list("groups", "")
	r.check("lists follow the avatar picker", err1 == nil && err2 == nil && names(one) == "Cobalt Quill" && names(other) == "Cobalt Quill,Rowan Ellery",
		"one avatar %s, the other %s", plural(len(one), "friend"), plural(len(other), "friend"))
	r.check("groups list", err3 == nil && names(groups) == "Tea Garden", "%s (group chats only; conferences have their own tab)", plural(len(groups), "row"))

	pick := url.Values{"withType": {shared.Type}, "withKey": {shared.Key}}
	var conv struct {
		Lines []struct {
			Avatar, File, Sortkey string
			ID                    int64
			Line                  int
		}
		Older, Newer bool
	}
	_, err = get("/api/conversation", pick, &conv)
	avatars := map[string]bool{}
	linked := true
	for _, l := range conv.Lines {
		avatars[l.Avatar] = true
		linked = linked && l.File != "" && l.Line > 0
	}
	r.check("conversation woven from both avatars", err == nil && len(conv.Lines) == shared.Lines && len(avatars) == 2 && linked,
		"%s from %s, each with its log file and line", plural(len(conv.Lines), "line"), plural(len(avatars), "avatar"))

	count := func(extra url.Values) (int, map[string]int, error) {
		q := url.Values{"limit": {"200"}}
		for k, v := range pick {
			q[k] = v
		}
		for k, v := range extra {
			q[k] = v
		}
		var res struct {
			Lines []struct{ Where string }
		}
		_, err := get("/api/search", q, &res)
		where := map[string]int{}
		for _, l := range res.Lines {
			where[l.Where]++
		}
		return len(res.Lines), where, err
	}
	our, _, errA := count(nil)
	every, where, errB := count(url.Values{"everywhere": {"1"}})
	r.check("Our chat and Everywhere", errA == nil && errB == nil && our == shared.Lines && where["chat"] == our && where["said"] > 0 && where["mention"] > 0 && every == our+where["said"]+where["mention"],
		"our chat %d lines; everywhere %d (%d their chat, %d said elsewhere, %d naming them)", our, every, where["chat"], where["said"], where["mention"])
	return r.passed == r.steps
}
