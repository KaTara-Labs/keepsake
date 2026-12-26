package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestShowMeThisFolder checks v0.22.4's Show me this folder: a chat log
// folder by its ref opens, anything else is a plain 400, and a folder
// not there any more answers gone without opening anything.
func TestShowMeThisFolder(t *testing.T) {
	var opened []string
	defer SwapOpenFolder(func(p string) error { opened = append(opened, p); return nil })()
	s := newTestServer(t)
	w := s.do("GET", "/api/settings", s.host(), true)
	var v struct {
		Logs []struct {
			Ref    string
			Exists bool
		}
	}
	json.Unmarshal(w.Body.Bytes(), &v)
	if len(v.Logs) != 1 || v.Logs[0].Ref == "" || !v.Logs[0].Exists {
		t.Fatalf("logs: %+v", v.Logs)
	}
	if w := s.post("/api/reveal-folder", `{"key":"chat","ref":"`+v.Logs[0].Ref+`"}`, "application/json"); w.Code != 200 || len(opened) != 1 {
		t.Errorf("known folder: %d %s, opened %d", w.Code, w.Body, len(opened))
	}
	logs, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "logs"))
	for _, body := range []string{`{"key":"chat","ref":"dir-00000000"}`, `{"key":"chat","ref":""}`, `{"key":"chat","ref":` + jsonString(logs) + `}`, `{"key":"chat","path":` + jsonString(logs) + `}`} {
		if w := s.post("/api/reveal-folder", body, "application/json"); w.Code != 400 {
			t.Errorf("%s: want 400, got %d", body, w.Code)
		}
	}
	// A folder looked at, then moved away.
	dir := filepath.Join(t.TempDir(), "moved")
	os.MkdirAll(filepath.Join(dir, "tess_marlow"), 0o755)
	os.WriteFile(filepath.Join(dir, "tess_marlow", "Ada Finch.txt"), []byte("[2026/12/10 20:00]  Ada Finch: hello\n"), 0o644)
	w = s.post("/api/picker/look", `{"viewer":"other","path":`+jsonString(dir)+`}`, "application/json")
	var st struct{ PathRef string }
	json.Unmarshal(w.Body.Bytes(), &st)
	if st.PathRef == "" {
		t.Fatalf("look: %d %s", w.Code, w.Body)
	}
	os.RemoveAll(dir)
	w = s.post("/api/reveal-folder", `{"key":"chat","ref":"`+st.PathRef+`"}`, "application/json")
	var g struct{ OK, Gone bool }
	json.Unmarshal(w.Body.Bytes(), &g)
	if w.Code != 200 || !g.Gone || g.OK || len(opened) != 1 {
		t.Errorf("gone folder: %d %s, opened %d", w.Code, w.Body, len(opened))
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Error("the gone folder was made again")
	}
}
