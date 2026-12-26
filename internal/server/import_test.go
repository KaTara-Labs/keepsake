package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/archive"
)

// Import chats (v0.20.0) end to end on made-up logs: the preview counts
// and writes nothing, the import runs as a job whose result is in the
// status, its lines are found by search, Settings lists the import and
// not as a computer, a second import adds nothing, and Delete everything
// lists the import with the rest of the archive.
func TestImportChats(t *testing.T) {
	logs, other, data := t.TempDir(), t.TempDir(), t.TempDir()
	put := func(root, rel, text string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
		old := time.Now().Add(-time.Hour)
		os.Chtimes(p, old, old)
	}
	put(logs, "wren_holloway/Cobalt Quill.txt", "[2026/11/01 10:00]  Cobalt Quill: shall we light the lantern?\n")
	// The other computer's copy (Windows line ends) holds one more line,
	// and a chat this computer never had.
	put(other, "wren_holloway/Cobalt Quill.txt", "[2026/11/01 10:00]  Cobalt Quill: shall we light the lantern?\r\n[2026/11/03 20:00]  Cobalt Quill: a marmalade lighthouse\r\n")
	put(other, "wren_holloway/Juno Brightwell.txt", "[2026/10/05 18:00]  Juno Brightwell: marmalade for everyone\n")
	a, err := app.Open(app.Config{LogRoots: []string{logs}, DataDir: data, StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	wait := func() {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			if st, _ := a.Status(); !st.Running {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("job did not finish")
			}
		}
	}
	a.StartUpdate(true)
	wait()
	s, err := New(a, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	body := func(path string) string {
		b, _ := json.Marshal(map[string]string{"path": path})
		return string(b)
	}

	var pv struct {
		Files, Lines, New, Have, Unreadable int
		About                               bool
		Avatars                             []struct {
			Name  string
			Known bool
		}
	}
	w := s.post("/api/import/preview", body(other), "application/json")
	json.Unmarshal(w.Body.Bytes(), &pv)
	if w.Code != 200 || pv.Files != 2 || pv.Lines != 3 || pv.New != 2 || pv.Have != 1 || pv.About || len(pv.Avatars) != 1 || !pv.Avatars[0].Known {
		t.Fatalf("preview: %d %s", w.Code, w.Body)
	}
	if len(archive.Imports(data)) != 0 {
		t.Fatal("the preview wrote an import")
	}
	for _, bad := range []string{"", "relative", filepath.Join(other, "missing"), filepath.Join(other, "wren_holloway", "Juno Brightwell.txt"), data} {
		if w := s.post("/api/import/preview", body(bad), "application/json"); w.Code != 400 {
			t.Errorf("%q: %d %s", bad, w.Code, w.Body)
		}
		if w := s.post("/api/import/run", body(bad), "application/json"); w.Code != 400 {
			t.Errorf("run %q: %d %s", bad, w.Code, w.Body)
		}
	}

	if w := s.post("/api/import/run", body(other), "application/json"); w.Code != 200 {
		t.Fatalf("run: %d %s", w.Code, w.Body)
	}
	wait()
	var st struct {
		Computers int
		Job       struct {
			Job    string
			OK     bool
			Import struct{ Added, Have int }
		}
	}
	json.Unmarshal(s.do("GET", "/api/status", s.host(), true).Body.Bytes(), &st)
	if st.Job.Job != "import" || !st.Job.OK || st.Job.Import.Added != 2 || st.Job.Import.Have != 1 || st.Computers != 1 {
		t.Errorf("status: %+v", st)
	}
	var count struct{ Total int }
	json.Unmarshal(s.do("GET", "/api/count?q=marmalade", s.host(), true).Body.Bytes(), &count)
	if count.Total != 2 {
		t.Errorf("search finds %d imported lines", count.Total)
	}
	var set struct {
		Computers []struct{ ID string }
		Imports   []struct {
			ID           string
			Lines, Files int
			At           time.Time
		}
	}
	json.Unmarshal(s.do("GET", "/api/settings", s.host(), true).Body.Bytes(), &set)
	if len(set.Computers) != 1 || len(set.Imports) != 1 || set.Imports[0].Lines != 2 || set.Imports[0].Files != 2 || time.Since(set.Imports[0].At) > time.Minute {
		t.Errorf("settings: %+v", set)
	}

	// Twice: nothing more.
	w = s.post("/api/import/preview", body(other), "application/json")
	json.Unmarshal(w.Body.Bytes(), &pv)
	if pv.New != 0 || pv.Have != 3 {
		t.Errorf("preview again: %s", w.Body)
	}
	s.post("/api/import/run", body(other), "application/json")
	wait()
	json.Unmarshal(s.do("GET", "/api/status", s.host(), true).Body.Bytes(), &st)
	if !st.Job.OK || st.Job.Import.Added != 0 || len(archive.Imports(data)) != 1 {
		t.Errorf("again: %+v", st)
	}

	// Delete everything lists the import and would delete it.
	var plan struct {
		Imports   []string
		LeftAlone []string
		Groups    []struct{ What, Path string }
	}
	json.Unmarshal(s.do("GET", "/api/reset?level=everything", s.host(), true).Body.Bytes(), &plan)
	if len(plan.Imports) != 1 || !strings.HasPrefix(plan.Imports[0], "Imported chats, ") || !strings.HasSuffix(plan.Imports[0], ": 2 lines") || len(plan.LeftAlone) != 0 {
		t.Errorf("plan: %+v", plan)
	}
}
