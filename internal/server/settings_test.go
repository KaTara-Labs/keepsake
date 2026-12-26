package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/pickfolder"
)

func (s *Server) post(target, body, contentType string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", target, strings.NewReader(body))
	r.Host = s.host()
	r.Header.Set("Content-Type", contentType)
	r.AddCookie(&http.Cookie{Name: cookieName, Value: s.token})
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func TestSettingsScreen(t *testing.T) {
	s := newTestServer(t)
	w := s.do("GET", "/api/settings", s.host(), true)
	if w.Code != 200 {
		t.Fatalf("settings: %d %s", w.Code, w.Body)
	}
	var v struct {
		Places []struct {
			Key      string
			Bytes    int64
			BackedUp bool
		}
		Computers []struct{ ID string }
		Lines     int
	}
	json.Unmarshal(w.Body.Bytes(), &v)
	if len(v.Places) != 4 || v.Places[0].Key != "data" || !v.Places[0].BackedUp || v.Places[1].BackedUp || v.Places[1].Bytes == 0 {
		t.Errorf("places: %+v", v.Places)
	}
	if len(v.Computers) != 1 || v.Lines == 0 {
		t.Errorf("computers %+v, lines %d", v.Computers, v.Lines)
	}
}

func TestSettingsWritesNeedJSON(t *testing.T) {
	s := newTestServer(t)
	if w := s.post("/api/settings/prefs", "textSize=large", "application/x-www-form-urlencoded"); w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("a form post should be refused, got %d", w.Code)
	}
	if w := s.post("/api/settings/prefs", `{"textSize":"large","theme":"light","noticeMB":1024,"warnMB":5120}`, "application/json"); w.Code != 200 {
		t.Errorf("prefs: %d %s", w.Code, w.Body)
	}
	if w := s.post("/api/settings/prefs", `{"noticeMB":10,"warnMB":5}`, "application/json"); w.Code != 400 {
		t.Errorf("bad levels should be a 400, got %d", w.Code)
	}
	if w := s.post("/api/move", `{"what":"index","to":"relative"}`, "application/json"); w.Code != 400 || !strings.Contains(w.Body.String(), "whole path") {
		t.Errorf("bad move: %d %s", w.Code, w.Body)
	}
	if w := s.post("/api/reveal-folder", `{"key":"/etc"}`, "application/json"); w.Code != 400 {
		t.Errorf("only Keepsake's own folders can be shown, got %d", w.Code)
	}
}

func TestMoveWarnsAboutCloud(t *testing.T) {
	s := newTestServer(t)
	to := filepath.Join(t.TempDir(), "OneDrive", "idx")
	os.MkdirAll(filepath.Dir(to), 0o755)
	w := s.post("/api/move", `{"what":"index","to":`+jsonString(to)+`}`, "application/json")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"cloud":"OneDrive"`) || strings.Contains(w.Body.String(), `"started":true`) {
		t.Fatalf("want a warning and no move: %s", w.Body)
	}
	w = s.post("/api/move", `{"what":"index","to":`+jsonString(to)+`,"allowCloud":true}`, "application/json")
	if !strings.Contains(w.Body.String(), `"started":true`) {
		t.Fatalf("confirmed move should start: %s", w.Body)
	}
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if st, _ := s.app.Status(); !st.Running {
			if st.Job == nil || !st.Job.OK {
				t.Fatalf("move: %+v", st.Job)
			}
			return
		}
	}
	t.Fatal("move did not finish")
}

func TestFolderPicker(t *testing.T) {
	s := newTestServer(t)
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, "Alpha"), 0o755)
	os.WriteFile(filepath.Join(dir, "file.txt"), nil, 0o644)
	w := s.do("GET", "/api/folders?path="+urlQuery(dir), s.host(), true)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"Alpha"`) || strings.Contains(w.Body.String(), "file.txt") {
		t.Errorf("folders: %d %s", w.Code, w.Body)
	}
}

func jsonString(s string) string { b, _ := json.Marshal(s); return string(b) }
func urlQuery(s string) string   { return url.QueryEscape(s) }

// The Browse buttons ask the program to open the system folder window and
// get the chosen path back. The window itself is checked by hand; here a
// stand-in plays it.
func TestPickFolder(t *testing.T) {
	s := newTestServer(t)
	chosen := filepath.Join(t.TempDir(), "Chat logs")
	var gotTitle, gotStart string
	answer := func(path string, err error) {
		s.pick = func(title, start string) (string, error) { gotTitle, gotStart = title, start; return path, err }
	}

	answer(chosen, nil)
	w := s.post("/api/pick-folder", `{"purpose":"log","start":"C:\\Users\\someone"}`, "application/json")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"path":`+jsonString(chosen)) {
		t.Errorf("chosen folder: %d %s", w.Code, w.Body)
	}
	if gotTitle != "Choose a Firestorm chat log folder" || gotStart != `C:\Users\someone` {
		t.Errorf("window got %q starting at %q", gotTitle, gotStart)
	}
	for _, purpose := range []string{"data", "index", "identity"} {
		if w := s.post("/api/pick-folder", `{"purpose":"`+purpose+`"}`, "application/json"); w.Code != 200 {
			t.Errorf("%s: %d", purpose, w.Code)
		}
	}

	answer("", pickfolder.ErrCancelled)
	if w := s.post("/api/pick-folder", `{"purpose":"log"}`, "application/json"); !strings.Contains(w.Body.String(), `"cancelled":true`) {
		t.Errorf("cancel: %s", w.Body)
	}
	answer("", pickfolder.ErrUnavailable)
	if w := s.post("/api/pick-folder", `{"purpose":"log"}`, "application/json"); !strings.Contains(w.Body.String(), `"unavailable":true`) {
		t.Errorf("no system window should tell the page to use its own list: %s", w.Body)
	}
	answer("", pickfolder.ErrBusy)
	if w := s.post("/api/pick-folder", `{"purpose":"log"}`, "application/json"); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "already open") {
		t.Errorf("busy: %d %s", w.Code, w.Body)
	}
	if w := s.post("/api/pick-folder", `{"purpose":"../etc"}`, "application/json"); w.Code != 400 {
		t.Errorf("unknown purpose should be refused, got %d", w.Code)
	}
	if w := s.post("/api/pick-folder", `purpose=log`, "application/x-www-form-urlencoded"); w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("only JSON, so other sites cannot post here: %d", w.Code)
	}
}

// The Settings tab in use is remembered on this computer; only the four
// known tabs are accepted.
func TestSettingsTabRemembered(t *testing.T) {
	s := newTestServer(t)
	tab := func() string {
		var v struct{ Tab string }
		json.Unmarshal(s.do("GET", "/api/settings", s.host(), true).Body.Bytes(), &v)
		return v.Tab
	}
	if got := tab(); got != "chats" {
		t.Errorf("first tab: %q", got)
	}
	if w := s.post("/api/settings/tab", `{"tab":"storage"}`, "application/json"); w.Code != 200 {
		t.Fatalf("set tab: %d %s", w.Code, w.Body)
	}
	if got := tab(); got != "storage" {
		t.Errorf("remembered tab: %q", got)
	}
	if w := s.post("/api/settings/tab", `{"tab":"../x"}`, "application/json"); w.Code != 400 {
		t.Errorf("unknown tab should be a 400, got %d", w.Code)
	}
	if got := tab(); got != "storage" {
		t.Errorf("a refused tab should change nothing: %q", got)
	}
}

// The Firestorm pictures are part of the program and served as images.
func TestFirestormPictures(t *testing.T) {
	s := newTestServer(t)
	for _, p := range []string{"/firestorm-privacy.svg", "/firestorm-directories.svg"} {
		w := s.do("GET", p, s.host(), true)
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "image/svg+xml") || !strings.Contains(w.Body.String(), "<svg") {
			t.Errorf("%s: %d %q", p, w.Code, w.Header().Get("Content-Type"))
		}
	}
	page := s.do("GET", "/", s.host(), true).Body.String()
	for _, want := range []string{`src="/firestorm-privacy.svg"`, `src="/firestorm-directories.svg"`, "Illustration only: wording and layout can differ slightly between Firestorm versions.", `role="tablist"`} {
		if !strings.Contains(page, want) {
			t.Errorf("page is missing %q", want)
		}
	}
}

// waitIdle waits for the running job to end and returns the status.
func waitIdle(t *testing.T, s *Server) app.Status {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if st, _ := s.app.Status(); !st.Running {
			return st
		}
	}
	t.Fatal("job did not finish")
	return app.Status{}
}

func TestCheckAndBackupEndpoints(t *testing.T) {
	s := newTestServer(t)
	if w := s.post("/api/check", `{}`, "application/json"); w.Code != 200 || !strings.Contains(w.Body.String(), `"started":true`) {
		t.Fatalf("check: %d %s", w.Code, w.Body)
	}
	if st := waitIdle(t, s); st.Job == nil || st.Job.Job != "check" || !st.Job.OK || st.Job.Check.Intact != st.Job.Check.Files {
		t.Fatalf("check result: %+v", st.Job)
	}
	if w := s.post("/api/backup", `{}`, "application/json"); w.Code != 400 || !strings.Contains(w.Body.String(), "choose a backup folder") {
		t.Errorf("backup with no folder: %d %s", w.Code, w.Body)
	}
	data := s.app.Config().DataDir
	if w := s.post("/api/backup/folder", `{"path":`+jsonString(data)+`}`, "application/json"); w.Code != 400 || !strings.Contains(w.Body.String(), "archive folder") {
		t.Errorf("the archive folder must be refused: %d %s", w.Code, w.Body)
	}
	cloud := filepath.Join(t.TempDir(), "OneDrive", "kb")
	os.MkdirAll(filepath.Dir(cloud), 0o755)
	if w := s.post("/api/backup/folder", `{"path":`+jsonString(cloud)+`}`, "application/json"); !strings.Contains(w.Body.String(), `"cloud":"OneDrive"`) || strings.Contains(w.Body.String(), `"saved":true`) {
		t.Errorf("want a cloud warning and nothing saved: %s", w.Body)
	}
	dst := filepath.Join(t.TempDir(), "kb")
	if w := s.post("/api/backup/folder", `{"path":`+jsonString(dst)+`}`, "application/json"); !strings.Contains(w.Body.String(), `"saved":true`) {
		t.Fatalf("folder: %s", w.Body)
	}
	if w := s.post("/api/backup", `{}`, "application/json"); w.Code != 200 {
		t.Fatalf("backup: %d %s", w.Code, w.Body)
	}
	if st := waitIdle(t, s); st.Job == nil || st.Job.Job != "backup" || !st.Job.OK || st.Backup.Due {
		t.Fatalf("backup result: %+v %+v", st.Job, st.Backup)
	}
	if w := s.post("/api/backup/every", `{"every":"14d"}`, "application/json"); w.Code != 200 {
		t.Errorf("every: %d %s", w.Code, w.Body)
	}
	if w := s.post("/api/backup/every", `{"every":"hourly"}`, "application/json"); w.Code != 400 {
		t.Errorf("an unknown choice must be refused: %d", w.Code)
	}
	if w := s.post("/api/backup/every", "every=7d", "application/x-www-form-urlencoded"); w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("a form post must be refused: %d", w.Code)
	}
	// Not posted to reveal-folder: that would open a Finder window.
	if p, ok := s.app.Folder("backup", 0); !ok || p != dst {
		t.Errorf("the backup folder is one of Keepsake's own: %q %v", p, ok)
	}
}

// Delete all data over the page's API: the preview lists files, a wrong
// word or a form post deletes nothing, and the typed word starts it.
func TestResetNeedsTheWord(t *testing.T) {
	s := newTestServer(t)
	w := s.do("GET", "/api/reset?level=everything", s.host(), true)
	var v struct{ Files int }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil || v.Files == 0 {
		t.Fatalf("preview: %d %s", w.Code, w.Body)
	}
	if w := s.do("GET", "/api/reset?level=all", s.host(), true); w.Code != 400 {
		t.Errorf("unknown level: %d", w.Code)
	}
	if w := s.post("/api/reset", "level=everything&word=Delete", "application/x-www-form-urlencoded"); w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("a form post should be refused, got %d", w.Code)
	}
	for _, word := range []string{"", "delete", "DELETE"} {
		if w := s.post("/api/reset", `{"level":"index","word":"`+word+`"}`, "application/json"); w.Code != 400 {
			t.Errorf("word %q: %d %s", word, w.Code, w.Body)
		}
	}
	if w := s.post("/api/reset", `{"level":"index","word":"Delete"}`, "application/json"); w.Code != 200 {
		t.Errorf("typed word: %d %s", w.Code, w.Body)
	}
	// Let the delete and the rebuild after it finish before the test's
	// folders are removed.
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if st, err := s.app.Status(); err == nil && !st.Running {
			return
		}
	}
	t.Error("the delete did not finish")
}
