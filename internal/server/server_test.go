package server

import (
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/brand"
	"keepsake/internal/version"
)

// newTestServer starts the app on the made-up logs and waits for the first
// update to finish.
func newTestServer(t *testing.T) *Server {
	t.Helper()
	logs, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "logs"))
	a, err := app.Open(app.Config{LogRoots: []string{logs}, DataDir: t.TempDir(), StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.StartUpdate(true)
	for deadline := time.Now().Add(10 * time.Second); ; {
		st, _ := a.Status()
		if !st.Running {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("update did not finish")
		}
		time.Sleep(20 * time.Millisecond)
	}
	s, err := New(a, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func (s *Server) do(method, target, host string, cookie bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, nil)
	r.Host = host
	if cookie {
		r.AddCookie(&http.Cookie{Name: cookieName, Value: s.token})
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func (s *Server) host() string { return "127.0.0.1:" + strconv.Itoa(s.port) }

func TestAccessChecks(t *testing.T) {
	s := newTestServer(t)
	if w := s.do("GET", "/api/status", "evil.example:"+strconv.Itoa(s.port), true); w.Code != http.StatusForbidden {
		t.Errorf("wrong Host should be refused, got %d", w.Code)
	}
	if w := s.do("GET", "/api/status", s.host(), false); w.Code != http.StatusForbidden {
		t.Errorf("missing session should be refused, got %d", w.Code)
	}
	if w := s.do("GET", "/?t=wrong", s.host(), false); w.Code != http.StatusForbidden {
		t.Errorf("wrong token should be refused, got %d", w.Code)
	}
	w := s.do("GET", "/?t="+s.token, s.host(), false)
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Set-Cookie"), "SameSite=Strict") {
		t.Errorf("token should be swapped for a strict cookie: %d %q", w.Code, w.Header().Get("Set-Cookie"))
	}
	if w := s.do("GET", "/", "localhost:"+strconv.Itoa(s.port), true); w.Code != http.StatusOK {
		t.Errorf("page should load with the session, got %d", w.Code)
	}
}

func TestSearchAndReadingPane(t *testing.T) {
	s := newTestServer(t)
	w := s.do("GET", "/api/search?q=lighthouse+AND+boots", s.host(), true)
	var res struct {
		More  bool
		Lines []struct {
			ID   int64
			File string
			Line int
		}
	}
	json.Unmarshal(w.Body.Bytes(), &res)
	if len(res.Lines) != 2 || res.More {
		t.Fatalf("want 2 results, got %s", w.Body.String())
	}
	w = s.do("GET", "/api/count?q=lighthouse+AND+boots", s.host(), true)
	var count struct{ Total, Chats int }
	json.Unmarshal(w.Body.Bytes(), &count)
	if count.Total != 2 || count.Chats != 2 {
		t.Fatalf("want 2 results in 2 chats counted, got %s", w.Body.String())
	}
	w = s.do("GET", "/api/search?q=lighthouse&limit=2", s.host(), true)
	var page struct {
		More  bool
		Lines []json.RawMessage
	}
	json.Unmarshal(w.Body.Bytes(), &page)
	if len(page.Lines) != 2 || !page.More {
		t.Fatalf("a full page should say there are more: %s", w.Body.String())
	}

	id := strconv.FormatInt(res.Lines[0].ID, 10)
	w = s.do("GET", "/api/context?n=2&q=lighthouse&id="+id, s.host(), true)
	var ctx struct {
		Before, After []json.RawMessage
		Sources       []struct {
			File   string
			OnDisk bool
		}
	}
	json.Unmarshal(w.Body.Bytes(), &ctx)
	if len(ctx.Before) != 2 || len(ctx.After) != 2 || len(ctx.Sources) == 0 || !ctx.Sources[0].OnDisk {
		t.Errorf("unexpected context: %s", w.Body.String())
	}

	w = s.do("GET", "/api/raw?download=1&avatar=wren_holloway&file="+strings.ReplaceAll(res.Lines[0].File, " ", "%20"), s.host(), true)
	want, _ := os.ReadFile(filepath.Join("..", "..", "testdata", "logs", "wren_holloway", res.Lines[0].File))
	if w.Body.String() != string(want) || !strings.Contains(w.Header().Get("Content-Disposition"), "attachment") {
		t.Errorf("raw download should be the original bytes as an attachment")
	}

	if w := s.do("GET", "/api/search?q=(boots", s.host(), true); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "not closed") {
		t.Errorf("query mistakes should be explained: %d %s", w.Code, w.Body.String())
	}
}

func TestRevealOnlyKnownFiles(t *testing.T) {
	s := newTestServer(t)
	r := httptest.NewRequest("POST", "/api/reveal", strings.NewReader(`{"Avatar":"wren_holloway","File":"../../../etc/passwd"}`))
	r.Host = s.host()
	r.AddCookie(&http.Cookie{Name: cookieName, Value: s.token})
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusNotFound {
		t.Errorf("a path outside the log folders must not be revealed, got %d", w.Code)
	}
}

func TestSaveName(t *testing.T) {
	for in, want := range map[string]string{
		"Maple Fairweather-2026-11.txt": "Maple Fairweather-2026-11.txt",
		"conversation.log":              "conversation.log.txt",
		`..\..\a:b.txt`:                 "a_b.txt",
	} {
		if got := saveName(in); got != want {
			t.Errorf("saveName(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestBrand checks the page carries the brand folder's words, with no
// placeholder left unfilled, and that only the two brand pictures are
// served (and only with the session).
func TestBrand(t *testing.T) {
	s := newTestServer(t)
	in := brand.Get()
	page := s.do("GET", "/", s.host(), true).Body.String()
	for _, want := range []string{"<title>" + html.EscapeString(in.Name) + "</title>", html.EscapeString(in.Copyright), "Version " + version.Version, `id="tab-about"`,
		// v0.22.0: the header and the guide show the round seal; the
		// small logo tile is the exe's icon only.
		`<img class="seal" src="/brand/art.png"`, `<span class="brand-name">` + html.EscapeString(in.ShortName) + `</span><span class="brand-by">by ` + html.EscapeString(in.Company) + `</span>`} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Contains(page, `src="/brand/logo.png"`) {
		t.Error("the page still shows the logo tile")
	}
	if i := strings.Index(page, "{{"); i >= 0 {
		t.Errorf("unfilled brand word: %q", page[i:min(len(page), i+30)])
	}
	for _, f := range []string{brand.Logo, brand.Art} {
		w := s.do("GET", "/brand/"+f, s.host(), true)
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/png" {
			t.Errorf("%s: %d %s", f, w.Code, w.Header().Get("Content-Type"))
		}
		if w := s.do("GET", "/brand/"+f, s.host(), false); w.Code != http.StatusForbidden {
			t.Errorf("%s without the session: %d", f, w.Code)
		}
	}
	if w := s.do("GET", "/brand/"+brand.FileName, s.host(), true); w.Code != http.StatusNotFound && w.Code != http.StatusMethodNotAllowed {
		t.Errorf("brand.json should not be served, got %d", w.Code)
	}
}
