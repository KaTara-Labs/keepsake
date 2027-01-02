package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"keepsake/internal/index"
)

// TestFriendsAndGroupsAPI checks the three read-only calls behind the
// Friends and Groups view, and that they need the session like any other.
func TestFriendsAndGroupsAPI(t *testing.T) {
	s := newTestServer(t)
	get := func(path string, q url.Values, v any) int {
		t.Helper()
		w := s.do("GET", path+"?"+q.Encode(), s.host(), true)
		if w.Code == http.StatusOK && v != nil {
			if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
				t.Fatal(err)
			}
		}
		return w.Code
	}
	if w := s.do("GET", "/api/people?list=friends", s.host(), false); w.Code != http.StatusForbidden {
		t.Errorf("people without the session: %d", w.Code)
	}

	var friends struct{ People []index.Person }
	if code := get("/api/people", url.Values{"list": {"friends"}}, &friends); code != http.StatusOK {
		t.Fatalf("people: %d", code)
	}
	var names []string
	for _, p := range friends.People {
		names = append(names, p.Name)
		if p.Type != "im" {
			t.Errorf("%s in Friends is a %s", p.Name, p.Type)
		}
	}
	if got := strings.Join(names, ", "); got != "Cobalt Quill, Maple Fairweather, Rowan Ellery, Wren Holloway, Zoë Ashgrove" {
		t.Errorf("friends = %s", got)
	}
	var groups, confs struct{ People []index.Person }
	get("/api/people", url.Values{"list": {"groups"}}, &groups)
	get("/api/people", url.Values{"list": {"conferences"}}, &confs)
	if len(groups.People) != 1 || len(confs.People) != 1 {
		t.Errorf("groups = %+v, conferences = %+v", groups.People, confs.People)
	}
	if code := get("/api/people", url.Values{"list": {"bogus"}}, nil); code != http.StatusBadRequest {
		t.Errorf("unknown list: %d", code)
	}

	var who index.Person
	for _, p := range friends.People {
		if p.Name == "Cobalt Quill" {
			who = p
		}
	}
	pick := url.Values{"withType": {who.Type}, "withKey": {who.Key}}
	var page index.ConvPage
	if code := get("/api/conversation", pick, &page); code != http.StatusOK || len(page.Lines) == 0 {
		t.Fatalf("conversation: %d, %d lines", code, len(page.Lines))
	}
	for _, l := range page.Lines {
		if l.Chat != "Cobalt Quill" || l.File == "" || l.Line == 0 {
			t.Errorf("conversation line from %s (%s line %d)", l.Chat, l.File, l.Line)
		}
	}
	var months struct{ Months []index.Month }
	get("/api/conversation/months", pick, &months)
	total := 0
	for _, m := range months.Months {
		total += m.Lines
	}
	if total != who.Lines {
		t.Errorf("months add up to %d, the list says %d", total, who.Lines)
	}
	if code := get("/api/conversation", url.Values{}, nil); code != http.StatusBadRequest {
		t.Errorf("conversation with no pick: %d", code)
	}

	// Our chat versus Everywhere through the search call.
	var our, every index.Page
	get("/api/search", pick, &our)
	q := url.Values{"everywhere": {"1"}}
	for k, v := range pick {
		q[k] = v
	}
	get("/api/search", q, &every)
	if len(our.Lines) != who.Lines || len(every.Lines) <= len(our.Lines) {
		t.Errorf("our chat %d lines (list %d), everywhere %d", len(our.Lines), who.Lines, len(every.Lines))
	}
	for _, l := range every.Lines {
		if l.Where == "" {
			t.Errorf("an Everywhere result has no label: %s", l.Chat)
		}
	}
	for _, l := range our.Lines {
		if l.Where != "" {
			t.Errorf("an Our chat result has a label")
		}
	}
}

// TestMentionsAPI checks the "maybe" groups of Everywhere (v0.11.4): the
// friend's first name is offered with its count, a group can be searched
// and counted by its word, an unknown group or one without Everywhere is
// refused, and groups have none.
func TestMentionsAPI(t *testing.T) {
	s := newTestServer(t)
	get := func(path string, q url.Values, v any) int {
		t.Helper()
		w := s.do("GET", path+"?"+q.Encode(), s.host(), true)
		if w.Code == http.StatusOK && v != nil {
			if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
				t.Fatal(err)
			}
		}
		return w.Code
	}
	var lists struct{ People []index.Person }
	get("/api/people", url.Values{"list": {"friends"}}, &lists)
	var who index.Person
	for _, p := range lists.People {
		if p.Name == "Cobalt Quill" {
			who = p
		}
	}
	q := url.Values{"everywhere": {"1"}, "row": {who.Key}}
	for _, m := range who.Members {
		q.Add("with", m.Type+":"+m.Key)
	}
	var res struct {
		Groups []struct {
			Kind, Word, Fold string
			Total            int
		}
		FirstName string
		Friend    bool
	}
	if code := get("/api/mentions", q, &res); code != http.StatusOK || !res.Friend || res.FirstName != "Cobalt" {
		t.Fatalf("mentions: %d %+v", code, res)
	}
	if len(res.Groups) != 1 || res.Groups[0].Kind != "first" || res.Groups[0].Fold != "cobalt" {
		t.Fatalf("groups: %+v", res.Groups)
	}
	g := url.Values{"group": {"cobalt"}}
	for k, v := range q {
		g[k] = v
	}
	var page index.Page
	var count index.Count
	if code := get("/api/search", g, &page); code != http.StatusOK {
		t.Fatalf("group search: %d", code)
	}
	get("/api/count", g, &count)
	if count.Total != len(page.Lines) || count.Total != res.Groups[0].Total {
		t.Errorf("group count %d, page %d, list %d", count.Total, len(page.Lines), res.Groups[0].Total)
	}
	g.Set("group", "nobody")
	if code := get("/api/search", g, nil); code != http.StatusBadRequest {
		t.Errorf("unknown group: %d", code)
	}
	g.Set("group", "cobalt")
	g.Del("everywhere")
	if code := get("/api/count", g, nil); code != http.StatusBadRequest {
		t.Errorf("group without Everywhere: %d", code)
	}
	var groups struct{ People []index.Person }
	get("/api/people", url.Values{"list": {"groups"}}, &groups)
	gq := url.Values{"everywhere": {"1"}, "row": {groups.People[0].Key}}
	if code := get("/api/mentions", gq, &res); code != http.StatusOK || res.Friend || len(res.Groups) != 0 {
		t.Errorf("a group's mentions: %d %+v", code, res)
	}
}

// TestWhoIsAPI: the menu on a name asks whose it is, with the session like
// any other call, and a name nobody has is no friend, not an error.
func TestWhoIsAPI(t *testing.T) {
	s := newTestServer(t)
	path := "/api/whois?" + url.Values{"name": {"Cobalt Quill"}}.Encode()
	if w := s.do("GET", path, s.host(), false); w.Code != http.StatusForbidden {
		t.Errorf("without the session: %d", w.Code)
	}
	for name, want := range map[string]string{"Cobalt Quill": "cobalt quill", "Nobody Atall": ""} {
		var out struct {
			Row  *index.Person
			From string
		}
		w := s.do("GET", "/api/whois?"+url.Values{"name": {name}}.Encode(), s.host(), true)
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != http.StatusOK {
			t.Fatalf("%s: %d, %v", name, w.Code, err)
		}
		if got := out.Row; out.From != name || (got == nil) != (want == "") || got != nil && got.Key != want {
			t.Errorf("%s: %s", name, w.Body)
		}
	}
}

// TestNameMenu (v1.2.9): every place that draws a speaker's name draws it
// with nameTag, which opens one menu by click, Enter and Space; the chat
// lines' own menu words; and a result is not a button around a button.
func TestNameMenu(t *testing.T) {
	js, travel, css := page(t, "app.js"), page(t, "travel.js"), page(t, "app.css")
	if a, b := strings.Count(js, `nameTag("`), strings.Count(travel, `nameTag("`); a != 3 || b != 1 {
		t.Errorf("names with a menu: %d in app.js, %d in travel.js", a, b)
	}
	tag := between(t, js, "function nameTag(", "\n}\n")
	for _, want := range []string{`if (!l.speaker || l.kind === "system") return`, `role: "button", tabindex: "0", "aria-haspopup": "menu"`,
		`(e.key === "Enter" || e.key === " ") && !e.repeat`} {
		if !strings.Contains(tag, want) {
			t.Errorf("nameTag: missing %s", want)
		}
	}
	items, at := between(t, js, "function nameMenuItems(l, who) {", "\n}\n"), 0
	for _, want := range []string{`if (friend) items.push({ text: "See profile"`, `if (from) items.push({ text: "Search what they said"`,
		`if (friend) items.push({ text: "Also called…"`, `items.push({ text: "Copy name"`} {
		i := strings.Index(items, want)
		if i < at {
			t.Errorf("the menu: %s is missing or out of order", want)
		}
		at = i
	}
	if strings.Contains(js, `el("button", { class: "card"`) || !strings.Contains(js, "card-open") || !strings.Contains(css, ".card-open") {
		t.Error("a result is a button with the name's button in it")
	}
}
