package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

// Export (v0.17.0) on the made-up logs.

type exportCount struct {
	Lines, Matches, Limit int
	Over                  bool
	File                  string
}

func (s *Server) exportGet(t *testing.T, q url.Values) (int, string, http.Header) {
	t.Helper()
	w := s.do("GET", "/api/export?"+q.Encode(), s.host(), true)
	return w.Code, w.Body.String(), w.Header()
}

func (s *Server) exportSize(t *testing.T, q url.Values) exportCount {
	t.Helper()
	q.Set("count", "1")
	code, body, _ := s.exportGet(t, q)
	q.Del("count")
	if code != http.StatusOK {
		t.Fatalf("count: %d %s", code, body)
	}
	var c exportCount
	if err := json.Unmarshal([]byte(body), &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestExportAPI(t *testing.T) {
	s := newTestServer(t)
	w := s.do("GET", "/api/search?q=lighthouse+AND+boots", s.host(), true)
	var res struct {
		Lines []struct {
			ID   int64
			Chat string
		}
	}
	json.Unmarshal(w.Body.Bytes(), &res)
	var id string
	for _, l := range res.Lines {
		if l.Chat == "Maple Fairweather" {
			id = strconv.FormatInt(l.ID, 10)
		}
	}
	if id == "" {
		t.Fatalf("no result in Maple's chat: %s", w.Body.String())
	}

	if w := s.do("GET", "/api/export?scope=day&id="+id, s.host(), false); w.Code != http.StatusForbidden {
		t.Errorf("export without the session: %d", w.Code)
	}

	// Around a line: the line marked, two lines either side.
	q := url.Values{"scope": {"around"}, "id": {id}, "context": {"5"}, "format": {"md"}}
	c := s.exportSize(t, q)
	if c.Lines < 2 || c.Lines > 11 || c.Matches != 1 || c.Over {
		t.Errorf("around size: %+v", c)
	}
	if c.File != "Keepsake export - Maple Fairweather - "+c.File[len(c.File)-13:] || !strings.HasSuffix(c.File, ".md") {
		t.Errorf("file name %q", c.File)
	}
	code, md, h := s.exportGet(t, q)
	if code != http.StatusOK || !strings.Contains(h.Get("Content-Disposition"), "attachment") || !strings.HasPrefix(h.Get("Content-Type"), "text/markdown") {
		t.Fatalf("around: %d %v", code, h)
	}
	if !strings.Contains(md, "# Maple Fairweather") || strings.Count(md, "★ **") != 1 || !strings.Contains(md, "lighthouse") ||
		!strings.Contains(md, "## 2026-11-14") || !strings.Contains(md, "*(Maple Fairweather-2026-11.txt, line ") {
		t.Errorf("around markdown:\n%s", md)
	}

	// The whole day, every format.
	q = url.Values{"scope": {"day"}, "id": {id}}
	day := s.exportSize(t, q)
	if day.Lines < c.Lines {
		t.Errorf("day %d lines, around %d", day.Lines, c.Lines)
	}
	for _, f := range []string{"md", "csv", "html"} {
		q.Set("format", f)
		code, body, h := s.exportGet(t, q)
		if code != http.StatusOK || !strings.HasSuffix(strings.Trim(h.Get("Content-Disposition"), `"`), "."+f) {
			t.Errorf("%s: %d %q", f, code, h.Get("Content-Disposition"))
		}
		if f == "csv" && (!strings.HasPrefix(body, "\uFEFFdate,time,speaker,text,chat,kind,source file,source line\r\n") || strings.Count(body, "\r\n") < day.Lines+1) {
			t.Errorf("csv:\n%s", body)
		}
		if f == "html" && (strings.Contains(body, "<script") || !strings.Contains(body, "lighthouse")) {
			t.Errorf("html:\n%s", body)
		}
	}

	// Initials only: no names anywhere, the title and file say Chat export.
	q.Set("names", "initials")
	q.Set("format", "md")
	c = s.exportSize(t, q)
	if !strings.HasPrefix(c.File, "Keepsake export - Chat export - ") {
		t.Errorf("initials file name %q", c.File)
	}
	_, body, h := s.exportGet(t, q)
	for _, name := range []string{"maple", "fairweather", "wren", "holloway"} {
		if strings.Contains(strings.ToLower(body), name) || strings.Contains(strings.ToLower(h.Get("Content-Disposition")), name) {
			t.Errorf("initials export still holds %q:\n%s", name, body)
		}
	}
	if !strings.Contains(body, "M.F.") || !strings.Contains(body, "# Chat export") {
		t.Errorf("initials export:\n%s", body)
	}
	// No source: no file names.
	q.Set("names", "full")
	q.Set("source", "0")
	if _, body, _ := s.exportGet(t, q); strings.Contains(body, ".txt") {
		t.Errorf("source left in:\n%s", body)
	}

	// All results of a search, with the same filters as the list.
	q = url.Values{"scope": {"results"}, "q": {"lighthouse"}, "context": {"0"}, "format": {"csv"}}
	c = s.exportSize(t, q)
	var count struct{ Total int }
	json.Unmarshal(s.do("GET", "/api/count?q=lighthouse", s.host(), true).Body.Bytes(), &count)
	if c.Lines != count.Total || c.Matches != count.Total || c.Over {
		t.Errorf("results with no context: %+v, the list counts %d", c, count.Total)
	}
	_, body, _ = s.exportGet(t, q)
	if strings.Count(body, ",match,") != count.Total || strings.Contains(body, ",context,") {
		t.Errorf("results csv:\n%s", body)
	}
	q.Set("context", "5")
	if c2 := s.exportSize(t, q); c2.Lines <= c.Lines || c2.Matches != count.Total {
		t.Errorf("results with context: %+v", c2)
	}
	if code, _, _ := s.exportGet(t, url.Values{"scope": {"results"}, "q": {"(boots"}}); code != http.StatusBadRequest {
		t.Errorf("a broken search should be refused: %d", code)
	}

	// The whole conversation, then From/To.
	q = url.Values{"scope": {"conversation"}, "with": {"im:" + "maple fairweather"}, "avatar": {"wren_holloway"}, "name": {"Maple Fairweather"}}
	conv := s.exportSize(t, q)
	if conv.Lines < day.Lines || conv.Over {
		t.Errorf("conversation: %+v (day %d)", conv, day.Lines)
	}
	q.Set("since", "2026-11-14")
	q.Set("until", "2026-11-14")
	if c := s.exportSize(t, q); c.Lines != day.Lines {
		t.Errorf("conversation From/To one day: %d lines, the day has %d", c.Lines, day.Lines)
	}

	// Over the limit: said, nothing exported, unless the newest are asked for.
	s.exportLimit = 3
	q.Del("since")
	q.Del("until")
	c = s.exportSize(t, q)
	if !c.Over || c.Limit != 3 || c.Lines != conv.Lines {
		t.Errorf("over the limit: %+v", c)
	}
	if code, body, _ := s.exportGet(t, q); code != http.StatusBadRequest || !strings.Contains(body, "more than 3 lines") {
		t.Errorf("over the limit export: %d %s", code, body)
	}
	q.Set("newest", "1")
	q.Set("format", "md")
	if c := s.exportSize(t, q); c.Over || c.Lines != 3 {
		t.Errorf("newest 3: %+v", c)
	}
	_, body, _ = s.exportGet(t, q)
	if !strings.Contains(body, "only the newest 3 lines") || strings.Count(body, "\n- ") != 3 {
		t.Errorf("newest 3:\n%s", body)
	}
	r := url.Values{"scope": {"results"}, "q": {"lighthouse"}, "context": {"0"}}
	if c := s.exportSize(t, r); !c.Over {
		t.Errorf("results over the limit: %+v", c)
	}
	s.exportLimit = 0

	// Mistakes in the address.
	for _, bad := range []url.Values{
		{"scope": {"everything"}},
		{"scope": {"day"}, "id": {id}, "format": {"exe"}},
		{"scope": {"day"}, "id": {id}, "context": {"7"}},
		{"scope": {"day"}, "id": {id}, "names": {"nick"}},
		{"scope": {"conversation"}},
	} {
		if code, _, _ := s.exportGet(t, bad); code != http.StatusBadRequest {
			t.Errorf("%v: %d", bad, code)
		}
	}
	if code, _, _ := s.exportGet(t, url.Values{"scope": {"day"}, "id": {"999999"}}); code != http.StatusNotFound {
		t.Errorf("unknown line: %d", code)
	}
}

// TestExportPage pins the Export window's words and the three ways in, and
// the button that reads new chat lines (v0.17.0).
func TestExportPage(t *testing.T) {
	html, js := page(t, "index.html"), page(t, "app.js")
	for _, want := range []string{
		`<span class="in-full">Check for new chats</span>`,
		`<button type="button" id="export-line" class="ghost accent pill small-btn"`, `>Export…</button>`,
		`<button type="button" id="conv-export" class="ghost accent pill small-btn"`, `>Export this chat…</button>`,
		`<input type="radio" name="export-format" value="md" checked> Markdown (.md)`,
		`<input type="radio" name="export-format" value="csv"> Spreadsheet (.csv)`,
		`<input type="radio" name="export-format" value="html"> Printable page (.html)`,
		`<option>0</option><option>5</option><option selected>10</option><option>20</option><option>50</option>`,
		`<input type="radio" name="export-names" value="full" checked> Full names`,
		`<input type="radio" name="export-names" value="initials"> Initials only`,
		`<input type="checkbox" id="export-source" checked> Include where each line came from (log file name and line number)`,
		"Exports contain private chats. Keepsake only makes the file where you choose to save it; it keeps no copy and sends nothing anywhere.",
		`<summary>Saving part of a chat</summary>`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("index.html lacks %q", want)
		}
	}
	inOrder(t, between(t, html, `<dialog id="export"`, "</dialog>"), `id="export-save"`, "Exports contain private chats.")
	for _, want := range []string{
		`{ id: "around", label: "Around this line", context: true`,
		`{ id: "day", label: "This whole day"`,
		`{ id: "conversation", label: "This whole conversation", range: true`,
		`label: "All results of this search", context: true, params: () => ({ ...q, scope: "results" })`,
		`"Export results…"`,
		`"Checking for new chats…"`,
		`"Checked for new chats " + ago(st.lastAt)`,
		`const EXPORT_LIMIT_WORDS = "100,000";`,
	} {
		if !strings.Contains(js, want) {
			t.Errorf("app.js lacks %q", want)
		}
	}
}
