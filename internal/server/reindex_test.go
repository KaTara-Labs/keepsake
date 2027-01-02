package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// With nothing to ask, the page hears so, also when it says Not now once
// more (from a second window), and an unknown answer is refused. What the questions are is tested with the app
// (internal/app/reindex_test.go) and in the self-test.
func TestIndexQuestion(t *testing.T) {
	s := newTestServer(t)
	if w := s.do("GET", "/api/index", s.host(), true); w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"index":null}` {
		t.Errorf("no question: got %d %s", w.Code, w.Body)
	}
	if w := s.do("GET", "/api/index", s.host(), false); w.Code != http.StatusForbidden {
		t.Errorf("without a session: got %d", w.Code)
	}
	for body, want := range map[string]int{`{"do":"later"}`: http.StatusOK, `{"do":"something"}`: 0, `{}`: 0} {
		r := httptest.NewRequest("POST", "/api/index", strings.NewReader(body))
		r.Host = s.host()
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(&http.Cookie{Name: cookieName, Value: s.token})
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if (w.Code == http.StatusOK) != (want == http.StatusOK) {
			t.Errorf("%s: answered %s", body, w.Body)
		}
	}
}

// The question comes before the rest of the page: its script is the first
// after app.js.
func TestIndexQuestionFirst(t *testing.T) {
	page, err := WebFile("index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(page, "<script src=\"/app.js\" defer></script>\n<script src=\"/reindex.js\" defer></script>\n") {
		t.Error("reindex.js should load right after app.js")
	}
}
