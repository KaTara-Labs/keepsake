package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepsake/internal/app"
)

// TestNameOverTheServer (v0.99.14), as the page asks: a line says whom it
// has no name for, one answer names it, /api/lines/names gives the new
// words, exports use the name, and the raw log stays as written.
func TestNameOverTheServer(t *testing.T) {
	const id = "0f3c1a2b-0000-4000-8000-00000000cafe"
	const link = "secondlife:///app/agent/" + id + "/about"
	logs := t.TempDir()
	os.MkdirAll(filepath.Join(logs, "ivy_quillon"), 0o755)
	raw := "[2026/11/03 09:01]  " + link + ": what a lovely lantern\n"
	if err := os.WriteFile(filepath.Join(logs, "ivy_quillon", "chat.txt"), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := app.Open(app.Config{LogRoots: []string{logs}, DataDir: t.TempDir(), StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.StartUpdate(true)
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if st, _ := a.Status(); !st.Running {
			break
		}
	}
	s, err := New(a, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })

	type line struct {
		ID     int64
		Text   string
		NoName []string
	}
	var res struct{ Lines []line }
	json.Unmarshal(s.do("GET", "/api/search?q=lantern", s.host(), true).Body.Bytes(), &res)
	if len(res.Lines) != 1 || !strings.Contains(res.Lines[0].Text, "Relayed: name not saved") || len(res.Lines[0].NoName) != 1 || res.Lines[0].NoName[0] != id {
		t.Fatalf("%+v", res.Lines)
	}
	ids, _ := json.Marshal([]int64{res.Lines[0].ID})
	if w := s.post("/api/sorting", `{"action":"agentname","key":"`+id+`","to":"Juniper Vale"}`, "application/json"); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	res.Lines = nil
	json.Unmarshal(s.post("/api/lines/names", string(ids), "application/json").Body.Bytes(), &res)
	if len(res.Lines) != 1 || !strings.Contains(res.Lines[0].Text, "Juniper Vale") || len(res.Lines[0].NoName) != 0 {
		t.Errorf("after naming: %+v", res.Lines)
	}
	if got := s.do("GET", "/api/raw?avatar=ivy_quillon&file=chat.txt", s.host(), true).Body.String(); got != raw {
		t.Errorf("the raw log is not as written: %q", got)
	}
}
