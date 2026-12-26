package server

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/travel"
)

// The Trips list's day groups and Pinned group (v0.19.0 amendments):
// headers count every trip the filters keep, not only the page; the
// Pinned group follows the filters, shows 10 until asked for all, and is
// left out on later pages and while the list shows pinned trips only.

func newTravelServer(t *testing.T, trips int) *Server {
	t.Helper()
	logs := t.TempDir()
	av := filepath.Join(logs, "ivo_lark")
	os.MkdirAll(av, 0o755)
	os.WriteFile(filepath.Join(av, "chat.txt"), []byte("[2026/01/02 10:00]  Maple Fairweather: hello\n"), 0o644)
	var lines []string
	now := time.Now()
	for i := range trips {
		at := now.Add(-time.Duration(i) * 9 * time.Hour) // about 2.7 trips a day, back about two months
		lines = append(lines, fmt.Sprintf("{'date':d\"%s\",'global_pos':[r%d,r300,r10],'slurl':'','title':'Berth-%03d, Lantern Isle'}",
			at.UTC().Format(time.RFC3339), 256+i, i))
	}
	os.WriteFile(filepath.Join(av, travel.FileName), []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	a, err := app.Open(app.Config{LogRoots: []string{logs}, DataDir: t.TempDir(), StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.StartUpdate(true)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if st, _ := a.Status(); !st.Running {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("update did not finish")
		}
	}
	s, err := New(a, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

type travelPage struct {
	Travel app.TravelView `json:"travel"`
}

func (s *Server) travelGet(t *testing.T, q string) app.TravelView {
	t.Helper()
	w := s.do("GET", "/api/travel?"+q, s.host(), true)
	if w.Code != 200 {
		t.Fatalf("%s: %d %s", q, w.Code, w.Body)
	}
	var v travelPage
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v.Travel
}

func TestTravelGroupsAndPinned(t *testing.T) {
	s := newTravelServer(t, 160)
	v := s.travelGet(t, "limit=100")
	if v.Total != 160 || len(v.Trips) != 100 {
		t.Fatalf("total %d, page %d", v.Total, len(v.Trips))
	}
	sum, open := 0, 0
	keys := map[string]bool{}
	for i, g := range v.Groups {
		sum += g.Count
		keys[g.Key] = true
		if g.Open {
			open++
		}
		if i == 0 && !g.Open {
			t.Error("the first group starts folded")
		}
	}
	if sum != 160 {
		t.Errorf("groups count %d trips, want all 160 (not only the page)", sum)
	}
	if open == len(v.Groups) || open == 0 {
		t.Errorf("%d of %d groups open: the rule folds the older ones", open, len(v.Groups))
	}
	for _, tr := range v.Trips {
		if !keys[tr.Group] {
			t.Fatalf("trip in group %q, which is not listed", tr.Group)
		}
	}
	if v.Today == "" || v.PinnedTotal != 0 || len(v.Pinned) != 0 {
		t.Errorf("today %q, pinned %d", v.Today, v.PinnedTotal)
	}
	// The second page carries the same group counts.
	v2 := s.travelGet(t, "limit=100&offset=100")
	if len(v2.Trips) != 60 || len(v2.Groups) != len(v.Groups) || v2.Groups[len(v2.Groups)-1].Count != v.Groups[len(v.Groups)-1].Count {
		t.Errorf("page 2: %d trips, %d groups", len(v2.Trips), len(v2.Groups))
	}

	// Pin 12: the first page's Pinned group holds 10, newest first.
	for _, tr := range v.Trips[3:15] {
		if w := s.post("/api/travel/act", `{"action":"pin","key":"`+tr.Key+`"}`, "application/json"); w.Code != 200 {
			t.Fatalf("pin: %d %s", w.Code, w.Body)
		}
	}
	p := s.travelGet(t, "limit=100")
	if p.PinnedTotal != 12 || len(p.Pinned) != travel.PinnedShown || p.Pinned[0].Key != v.Trips[3].Key || !p.Pinned[0].Pinned {
		t.Errorf("pinned group: %d of %d", len(p.Pinned), p.PinnedTotal)
	}
	if p.Total != 160 {
		t.Errorf("pinned trips left the dated list: %d", p.Total)
	}
	if all := s.travelGet(t, "limit=100&pinnedAll=1"); len(all.Pinned) != 12 {
		t.Errorf("show all pinned: %d", len(all.Pinned))
	}
	if later := s.travelGet(t, "limit=100&offset=100"); len(later.Pinned) != 0 {
		t.Errorf("page 2 has a pinned group: %d", len(later.Pinned))
	}
	// Pinned places (?pinned=1) is the list itself: no group on top.
	only := s.travelGet(t, "limit=100&pinned=1")
	if only.Total != 12 || len(only.Pinned) != 0 || only.PinnedTotal != 0 {
		t.Errorf("pinned only: total %d, group %d", only.Total, len(only.Pinned))
	}
	for _, g := range only.Groups {
		if !g.Open {
			t.Errorf("a filter is on, so group %s should be open", g.Key)
		}
	}
	// The group follows the search.
	q := s.travelGet(t, "limit=100&q="+v.Trips[3].Parcel)
	if q.PinnedTotal != 1 || len(q.Pinned) != 1 {
		t.Errorf("search: %d pinned", q.PinnedTotal)
	}
	// And the dates.
	if d := s.travelGet(t, "limit=100&since=2000-01-01&until=2000-12-31"); d.Total != 0 || d.PinnedTotal != 0 || len(d.Groups) != 0 {
		t.Errorf("dates: %d trips, %d pinned, %d groups", d.Total, d.PinnedTotal, len(d.Groups))
	}
}

// TestTravelPinnedFolded: the Pinned group's fold is kept only when
// folded, and Reset settings puts it back.
func TestTravelPinnedFolded(t *testing.T) {
	s := newTestServer(t)
	var v struct {
		Folded bool `json:"travelPinnedFolded"`
	}
	get := func() bool {
		w := s.do("GET", "/api/page", s.host(), true)
		json.Unmarshal(w.Body.Bytes(), &v)
		return v.Folded
	}
	if get() {
		t.Fatal("folded by default")
	}
	if w := s.post("/api/page", `{"travelPinnedFolded":true}`, "application/json"); w.Code != 200 {
		t.Fatalf("set: %d %s", w.Code, w.Body)
	}
	if !get() {
		t.Error("not kept")
	}
	if open, _ := s.pageGot(t); open {
		t.Error("folding Pinned opened the search filters")
	}
	if w := s.post("/api/page", `{"travelPinnedFolded":false}`, "application/json"); w.Code != 200 || get() {
		t.Error("unfolding not kept")
	}
}
