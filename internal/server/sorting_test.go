package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"keepsake/internal/index"
)

// TestSortingAPI moves a row, checks the tabs follow, undoes it through
// the Inbox Archive, and checks the history and the refusals.
func TestSortingAPI(t *testing.T) {
	s := newTestServer(t)
	list := func(name string) (rows []index.Person, counts map[string]int) {
		t.Helper()
		w := s.do("GET", "/api/people?"+url.Values{"list": {name}}.Encode(), s.host(), true)
		var v struct {
			People []index.Person
			Counts map[string]int
		}
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v.People, v.Counts
	}
	decide := func(body string) int {
		t.Helper()
		return s.post("/api/sorting", body, "application/json").Code
	}
	friends, counts := list("friends")
	if counts["friends"] != len(friends) || counts["groups"] != 1 {
		t.Fatalf("counts %v", counts)
	}
	row := friends[0]
	if code := decide(`{"action":"move","key":"` + row.Key + `","to":"groups"}`); code != http.StatusOK {
		t.Fatalf("move: %d", code)
	}
	groups, _ := list("groups")
	moved := false
	for _, g := range groups {
		if g.Key == row.Key && g.Chosen {
			moved = true
		}
	}
	if !moved {
		t.Fatalf("row did not move: %+v", groups)
	}
	if again, _ := list("friends"); len(again) != len(friends)-1 {
		t.Error("a row is in two tabs")
	}

	var h struct {
		Entries []struct {
			ID      int
			Kind    string
			Current bool
			Undone  bool
		}
	}
	w := s.do("GET", "/api/sorting", s.host(), true)
	json.Unmarshal(w.Body.Bytes(), &h)
	if len(h.Entries) != 1 || !h.Entries[0].Current {
		t.Fatalf("history %+v", h)
	}
	// What the Undo box says (v0.99.7) only reads: nothing changes by it.
	var pv struct{ Changes, Stays []string }
	w = s.do("GET", "/api/sorting/undo?id=1", s.host(), true)
	json.Unmarshal(w.Body.Bytes(), &pv)
	if w.Code != http.StatusOK || len(pv.Changes) != 1 || !strings.Contains(pv.Changes[0], row.Name) || !strings.Contains(pv.Changes[0], "Friends") {
		t.Errorf("undo preview: %d %+v", w.Code, pv)
	}
	if again, _ := list("friends"); len(again) != len(friends)-1 {
		t.Error("the undo preview changed something")
	}
	if w := s.do("GET", "/api/sorting/undo?id=99", s.host(), true); w.Code != http.StatusBadRequest {
		t.Errorf("preview of an unknown change: %d", w.Code)
	}
	if w := s.do("GET", "/api/sorting/undo?id=1", s.host(), false); w.Code != http.StatusForbidden {
		t.Errorf("undo preview without the session: %d", w.Code)
	}
	if code := decide(`{"action":"undo","id":1}`); code != http.StatusOK {
		t.Fatalf("undo: %d", code)
	}
	if back, _ := list("friends"); len(back) != len(friends) {
		t.Error("undo did not put the row back")
	}
	if code := decide(`{"action":"undo","id":1}`); code != http.StatusBadRequest {
		t.Errorf("undo twice: %d", code)
	}
	if code := decide(`{"action":"redo","id":1}`); code != http.StatusOK {
		t.Errorf("redo: %d", code)
	}

	// Refusals: unknown tab, unknown row, merging a conference.
	confs, _ := list("conferences")
	for _, body := range []string{
		`{"action":"move","key":"` + row.Key + `","to":"nowhere"}`,
		`{"action":"move","key":"no such row","to":"groups"}`,
		`{"action":"merge","key":"` + confs[0].Key + `","to":"` + friends[1].Key + `"}`,
		`{"action":"merge","key":"` + friends[1].Key + `","to":"` + confs[0].Key + `"}`,
		`{"action":"rename","key":"` + friends[1].Key + `","to":"x"}`,
		`{"action":"computer","to":"ab"}`,
	} {
		if code := decide(body); code != http.StatusBadRequest {
			t.Errorf("%s: %d", body, code)
		}
	}
	if w := s.do("GET", "/api/sorting", s.host(), false); w.Code != http.StatusForbidden {
		t.Errorf("history without the session: %d", w.Code)
	}
	if w := s.post("/api/sorting", `{"action":"undo","id":1}`, "text/plain"); w.Code == http.StatusOK {
		t.Error("a non-JSON post was taken")
	}
}
