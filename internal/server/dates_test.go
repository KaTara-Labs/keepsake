package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/index"
	"keepsake/internal/parser"
	"keepsake/internal/region"
)

// newDatesServer serves the made-up logs in other date styles
// (testdata/dates), read once.
func newDatesServer(t *testing.T) (*Server, *app.App, string) {
	t.Helper()
	logs, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "dates"))
	a, err := app.Open(app.Config{LogRoots: []string{logs}, DataDir: t.TempDir(), StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.StartUpdate(true)
	appIdle(t, a)
	s, err := New(a, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, a, logs
}

func appIdle(t *testing.T, a *app.App) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; {
		st, _ := a.Status()
		if !st.Running {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("update did not finish")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func getDates(t *testing.T, s *Server) app.DatesView {
	t.Helper()
	var v app.DatesView
	w := s.do("GET", "/api/dates", s.host(), true)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil {
		t.Fatalf("GET /api/dates: %d %s", w.Code, w.Body.String())
	}
	return v
}

func TestDayMonthQuestion(t *testing.T) {
	s, a, logs := newDatesServer(t)
	v := getDates(t, s)
	if len(v.Folders) != 1 {
		t.Fatalf("folders: %+v", v.Folders)
	}
	f := v.Folders[0]
	if !f.Ask || f.Lines != 3 || f.Sample != "03/04/2026" || f.DayFirst != "3 April 2026" || f.MonthFirst != "March 4, 2026" || f.By != "" || !strings.HasPrefix(f.NoticeID, "dates-") {
		t.Fatalf("an ambiguous folder should ask: %+v", f)
	}
	if strings.Contains(f.NoticeID, "/") {
		t.Errorf("a notice id holds a path: %q", f.NoticeID)
	}

	answer := func(order string) {
		t.Helper()
		b, _ := json.Marshal(map[string]string{"folder": logs, "order": order, "via": "bell"})
		if w := s.post("/api/dates/order", string(b), "application/json"); w.Code != 200 {
			t.Fatalf("answer %s: %d %s", order, w.Code, w.Body.String())
		}
		appIdle(t, a)
	}

	// "I am not sure" keeps the lines without a date and stops asking.
	answer("unsure")
	if f := getDates(t, s).Folders[0]; f.Ask || f.Answer != "unsure" || f.By != "" {
		t.Errorf("after not sure: %+v", f)
	}

	// An answer dates the lines, and is kept in Change History.
	answer("mdy")
	f = getDates(t, s).Folders[0]
	if f.Ask || f.Answer != "mdy" || f.By != "answer" || f.Order != "mdy" {
		t.Errorf("after the answer: %+v", f)
	}
	if un, _ := a.Index().UnsettledDates(); len(un) != 1 || un[0].Order != parser.OrderMDY {
		t.Errorf("the index does not read it month first: %+v", un)
	}
	if got := dayOfLine(t, a, "hi Moss"); got != "2026-03-04 inferred" {
		t.Errorf("hi Moss is dated %q after the answer, want 2026-03-04 inferred", got)
	}
	var h struct {
		Entries []struct {
			ID    int    `json:"id"`
			Store string `json:"store"`
			Kind  string `json:"kind"`
			To    string `json:"to"`
		} `json:"entries"`
	}
	json.Unmarshal(s.do("GET", "/api/sorting", s.host(), true).Body.Bytes(), &h)
	id := 0
	for _, e := range h.Entries {
		if e.Store == "dates" && e.Kind == app.KindDateOrder && e.To == "mdy" {
			id = e.ID
		}
	}
	if id == 0 {
		t.Fatalf("the answer is not in Change History: %+v", h.Entries)
	}

	// Undo goes back to "I am not sure".
	if w := s.post("/api/dates/undo", `{"id":`+itoa(id)+`}`, "application/json"); w.Code != 200 {
		t.Fatalf("undo: %d %s", w.Code, w.Body.String())
	}
	appIdle(t, a)
	if f := getDates(t, s).Folders[0]; f.Answer != "unsure" || f.By != "" || f.Ask {
		t.Errorf("after undo: %+v", f)
	}
	if got := dayOfLine(t, a, "hi Moss"); got != " unknown" {
		t.Errorf("hi Moss is dated %q after undo, want no date", got)
	}

	// Nonsense is refused.
	if w := s.post("/api/dates/order", `{"folder":"/nowhere","order":"dmy"}`, "application/json"); w.Code == 200 {
		t.Error("an unknown folder was accepted")
	}
	if w := s.post("/api/dates/order", `{"folder":`+quote(logs)+`,"order":"ydm"}`, "application/json"); w.Code == 200 {
		t.Error("an unknown order was accepted")
	}

	// A computer that writes the day first settles it: no question.
	defer region.Override(region.Info{Order: parser.OrderDMY})()
	if f := getDates(t, s).Folders[0]; f.Ask || f.By != "answer" && f.By != "region" {
		t.Errorf("with a day-first region: %+v", f)
	}
}

func TestPageKnowsTheRegion(t *testing.T) {
	s := newTestServer(t)
	defer region.Override(region.Info{Locale: "en-GB", Order: parser.OrderDMY, Hour12Known: true})()
	if p := s.do("GET", "/", s.host(), true).Body.String(); !strings.Contains(p, ` data-region="en-GB" data-order="dmy" data-hour12="0">`) {
		t.Errorf("region not on the page: %.160s", p)
	}
}

// dayOfLine searches for a line the way the page does and gives its day
// and date source.
func dayOfLine(t *testing.T, a *app.App, text string) string {
	t.Helper()
	p, _, err := a.Index().Search(context.Background(), `"`+text+`"`, index.Filters{}, 0, 10)
	if err != nil || len(p.Lines) != 1 {
		t.Fatalf("search %q: %v, %d lines", text, err, len(p.Lines))
	}
	return p.Lines[0].Day + " " + p.Lines[0].DateSource
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func quote(s string) string { b, _ := json.Marshal(s); return string(b) }

// v0.23.1: Dates in your chats lists every chat log folder, always, with
// why its dates read as they do. Automatic takes the answer away; Day
// first and Month first re-date only the lines the folder's own chats do
// not settle; each is in Change History with Undo; the archive never
// changes.
func TestDatesAlwaysListed(t *testing.T) {
	dates, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "dates"))
	logs, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "logs"))
	data := t.TempDir()
	a, err := app.Open(app.Config{LogRoots: []string{logs, dates}, DataDir: data, StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.StartUpdate(true)
	appIdle(t, a)
	archive := treeHashes(t, data)
	folder := func(root string) app.DateFolder {
		t.Helper()
		v, err := a.DateOrders()
		if err != nil || len(v.Folders) != 2 {
			t.Fatalf("folders: %v %+v", err, v.Folders)
		}
		for _, f := range v.Folders {
			if f.Folder == root {
				return f
			}
		}
		t.Fatalf("%s is not listed", filepath.Base(root))
		return app.DateFolder{}
	}
	if f := folder(logs); f.Why != "files" || f.Ask || f.Lines != 0 || f.Answer != "" || f.DayFirst == "" {
		t.Fatalf("a settled folder: %+v", f)
	}
	if f := folder(dates); f.Why != "open" || !f.Ask {
		t.Fatalf("an unsettled folder: %+v", f)
	}
	settled := dayOfLine(t, a, "noon now")
	set := func(root, order string) {
		t.Helper()
		if _, err := a.SetDateOrder(root, order, "", time.Now()); err != nil {
			t.Fatal(err)
		}
		appIdle(t, a)
	}
	set(dates, "dmy")
	if f := folder(dates); f.Why != "answer" || f.Answer != "dmy" || f.Ask {
		t.Fatalf("day first: %+v", f)
	}
	if got := dayOfLine(t, a, "hi Moss"); got != "2026-04-03 inferred" {
		t.Errorf("hi Moss is dated %q with day first", got)
	}
	if dayOfLine(t, a, "noon now") != settled {
		t.Error("a line its own file settles was re-dated")
	}
	set(dates, "auto")
	if f := folder(dates); f.Why != "open" || f.Answer != "" || !f.Ask {
		t.Fatalf("automatic: %+v", f)
	}
	if got := dayOfLine(t, a, "hi Moss"); got != " unknown" {
		t.Errorf("hi Moss is dated %q with automatic", got)
	}
	// Automatic again changes nothing and writes nothing.
	if ch, err := a.SetDateOrder(dates, "auto", "", time.Now()); err != nil || ch.Changed {
		t.Fatalf("%+v %v", ch, err)
	}
	// Undo Automatic: day first is back.
	h, _ := a.SortingHistory()
	id := 0
	for _, e := range h.Entries {
		if e.Store == "dates" && e.To == "auto" {
			id = e.ID
		}
	}
	if id == 0 {
		t.Fatal("Automatic is not in Change History")
	}
	if _, err := a.UndoDateOrder(id, false, time.Now()); err != nil {
		t.Fatal(err)
	}
	appIdle(t, a)
	if f := folder(dates); f.Answer != "dmy" || f.Why != "answer" {
		t.Fatalf("after undo: %+v", f)
	}
	// A settled folder can be set too; its lines stay as they are.
	set(logs, "mdy")
	if f := folder(logs); f.Why != "files" || f.Answer != "mdy" || dayOfLine(t, a, "noon now") != settled {
		t.Fatalf("a settled folder set to month first: %+v", f)
	}
	if after := treeHashes(t, data); !sameHashes(archive, after) {
		t.Fatal("the archive changed")
	}
}

// treeHashes is every archive file's SHA-256, by path, leaving out the
// search index (which answers re-date on purpose).
func treeHashes(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() || strings.Contains(filepath.ToSlash(p), "/index") || strings.HasPrefix(fi.Name(), "index") {
			return nil
		}
		b, _ := os.ReadFile(p)
		sum := sha256.Sum256(b)
		out[p] = hex.EncodeToString(sum[:])
		return nil
	})
	return out
}

func sameHashes(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return len(a) > 0
}
