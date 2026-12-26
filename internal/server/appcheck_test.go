package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"keepsake/internal/app"
	"keepsake/internal/appcheck"
	"keepsake/internal/version"
)

// TestAppCheckRequests: Settings' App updates over HTTP, against a made-up
// GitHub on this computer. Only the button asks; the release page opened
// is always the fixed one, whatever the reply says.
func TestAppCheckRequests(t *testing.T) {
	asked := 0
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		w.Write([]byte(`{"tag_name":"v9.0.0","html_url":"https://example.com/elsewhere","body":"<img src=x> notes"}`))
	}))
	defer hub.Close()
	c, err := appcheck.ForTest(hub.URL, version.Version)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	a, err := app.Open(app.Config{DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state"), AppChecker: c})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	s, err := New(a, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	act := func(action string, want int) (v app.AppCheckView, said string) {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/appcheck", strings.NewReader(`{"action":"`+action+`"}`))
		r.Host = s.host()
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(&http.Cookie{Name: cookieName, Value: s.token})
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: %d %s", action, w.Code, w.Body)
		}
		json.Unmarshal(w.Body.Bytes(), &v)
		return v, w.Body.String()
	}
	for _, target := range []string{"/", "/api/status", "/api/settings", "/api/appcheck"} {
		if w := s.do("GET", target, s.host(), true); w.Code != 200 || asked != 0 {
			t.Fatalf("GET %s: %d, asked %d times", target, w.Code, asked)
		}
	}
	if v, _ := act("on", 200); !v.Auto || asked != 0 {
		t.Error("the switch asked, or did not turn on")
	}
	if v, _ := act("off", 200); v.Auto {
		t.Error("the switch did not turn off")
	}
	v, _ := act("check", 200)
	if asked != 1 || v.Result == nil || v.Result.Version != "9.0.0" || v.Result.Words != "Version 9.0.0 is out. You have "+version.Version+"." || v.Result.Notes != "<img src=x> notes" {
		t.Errorf("check: asked %d times, %+v", asked, v.Result)
	}
	if _, said := act("open", 400); !strings.Contains(said, "Keepsake could not open your browser. The page is at "+appcheck.Page()) {
		t.Errorf("with no browser: %s", said)
	}
	opened := ""
	s.OnOpenPage = func(p string) error { opened = p; return nil }
	act("open", 200)
	if opened != "https://github.com/"+appcheck.Repo()+"/releases/latest" || asked != 1 {
		t.Errorf("opened %q", opened)
	}
	act("install", 400)

	// The notes only ever reach the page as text.
	js := page(t, "settings.js")
	if !strings.Contains(js, `$("app-notes").textContent = version ? r.notes || APP_WORDS.noNotes : "";`) || strings.Contains(js, ".innerHTML") {
		t.Error("release notes are not shown as plain text")
	}
}
