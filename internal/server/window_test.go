package server

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"keepsake/internal/instance"
)

func (s *Server) showRequest(method, host, key string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, instance.ShowPath, nil)
	r.Host = host
	if key != "" {
		r.Header.Set(instance.ShowHeader, key)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

// TestShowNeedsItsKey checks the one request allowed without the page's
// cookie: it needs the show key and the right Host, and only shows.
func TestShowNeedsItsKey(t *testing.T) {
	s := newTestServer(t)
	shown := 0
	s.OnShow = func() { shown++ }
	if w := s.showRequest("POST", s.host(), ""); w.Code != http.StatusForbidden {
		t.Errorf("no key: %d", w.Code)
	}
	if w := s.showRequest("POST", s.host(), "wrong"); w.Code != http.StatusForbidden {
		t.Errorf("wrong key: %d", w.Code)
	}
	if w := s.showRequest("POST", s.host(), s.token); w.Code != http.StatusForbidden {
		t.Errorf("the page token is not the show key: %d", w.Code)
	}
	if w := s.showRequest("GET", s.host(), s.ShowKey()); w.Code != http.StatusForbidden {
		t.Errorf("GET: %d", w.Code)
	}
	if w := s.showRequest("POST", "evil.example:"+strconv.Itoa(s.port), s.ShowKey()); w.Code != http.StatusForbidden {
		t.Errorf("wrong Host: %d", w.Code)
	}
	if shown != 0 {
		t.Fatalf("refused requests showed the app %d times", shown)
	}
	if w := s.showRequest("POST", s.host(), s.ShowKey()); w.Code != http.StatusNoContent {
		t.Errorf("right key: %d", w.Code)
	}
	if shown != 1 {
		t.Fatalf("shown %d times, want 1", shown)
	}
	if s.ShowKey() == "" || s.ShowKey() == s.token {
		t.Fatal("the show key must be its own secret")
	}
}

func TestQuit(t *testing.T) {
	s := newTestServer(t)
	if w := s.post("/api/quit", `{}`, "application/json"); w.Code != http.StatusNotFound {
		t.Errorf("without a quit handler: %d", w.Code)
	}
	quit := make(chan bool, 1)
	s.OnQuit = func() { quit <- true }
	r := httptest.NewRequest("POST", "/api/quit", strings.NewReader("{}"))
	r.Host = s.host()
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r) // no cookie
	if w.Code != http.StatusForbidden {
		t.Errorf("quit without the session: %d", w.Code)
	}
	if w := s.post("/api/quit", `{}`, "application/json"); w.Code != http.StatusOK {
		t.Errorf("quit: %d %s", w.Code, w.Body)
	}
	select {
	case <-quit:
	case <-time.After(time.Second):
		t.Fatal("Quit did not reach the app")
	}
}

// TestPageStartsInSavedLook checks the page is served already in the saved
// theme and text size, and that changing the theme tells the window. With
// no settings file the page, the status and Settings all say KaTara Labs
// (v0.13.5).
func TestPageStartsInSavedLook(t *testing.T) {
	s := newTestServer(t)
	page := func() string { return s.do("GET", "/", s.host(), true).Body.String() }
	if p := page(); !strings.Contains(p, `<html lang="en" data-text="normal" data-look="katara">`) {
		t.Errorf("default look not set: %.120s", p)
	}
	for _, path := range []string{"/api/status", "/api/settings"} {
		if b := s.do("GET", path, s.host(), true).Body.String(); !strings.Contains(b, `"theme":"katara"`) {
			t.Errorf("%s on a fresh start does not say KaTara Labs: %.200s", path, b)
		}
	}
	var told []string
	s.OnLook = func(theme string) { told = append(told, theme) }
	if w := s.post("/api/settings/prefs", `{"textSize":"large","theme":"light","noticeMB":1024,"warnMB":5120}`, "application/json"); w.Code != 200 {
		t.Fatalf("prefs: %d %s", w.Code, w.Body)
	}
	if p := page(); !strings.Contains(p, `<html lang="en" data-text="large" data-look="light">`) {
		t.Errorf("saved look not set: %.120s", p)
	}
	if w := s.post("/api/settings/prefs", `{"textSize":"large","theme":"plum","noticeMB":1024,"warnMB":5120}`, "application/json"); w.Code != 200 {
		t.Fatalf("prefs: %d %s", w.Code, w.Body)
	}
	if p := page(); !strings.Contains(p, `<html lang="en" data-text="large" data-look="plum">`) {
		t.Errorf("saved plum not kept: %.120s", p)
	}
	if w := s.post("/api/settings/prefs", `{"textSize":"large","theme":"katara","noticeMB":1024,"warnMB":5120}`, "application/json"); w.Code != 200 {
		t.Fatalf("prefs: %d %s", w.Code, w.Body)
	}
	if p := page(); !strings.Contains(p, `<html lang="en" data-text="large" data-look="katara">`) {
		t.Errorf("KaTara Labs look not set: %.120s", p)
	}
	if w := s.post("/api/settings/prefs", `{"textSize":"xlarge","theme":"system","noticeMB":1024,"warnMB":5120}`, "application/json"); w.Code != 200 {
		t.Fatalf("prefs: %d %s", w.Code, w.Body)
	}
	if p := page(); !strings.Contains(p, `<html lang="en" data-text="xlarge">`) {
		t.Errorf("system theme is left to the page: %.120s", p)
	}
	if strings.Join(told, ",") != "light,plum,katara,system" {
		t.Errorf("window told %v, want light, plum, katara, then system", told)
	}
	// A refused change does not tell the window.
	if w := s.post("/api/settings/prefs", `{"noticeMB":10,"warnMB":5}`, "application/json"); w.Code != 400 {
		t.Fatalf("bad prefs: %d", w.Code)
	}
	if len(told) != 4 {
		t.Errorf("window told about a refused change: %v", told)
	}
}
