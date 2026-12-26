package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"keepsake/internal/app"
)

// TestEverywhereWithoutWords (v0.99.13): with a friend picked and nothing
// typed, Everywhere finds the chat with them and what they said in a group,
// a conference and nearby chat; Our chat finds the chat only; and a chat
// type left on is why a picked name could find nothing.
func TestEverywhereWithoutWords(t *testing.T) {
	logs := t.TempDir()
	for name, text := range map[string]string{
		"Cobalt Quill.txt":        "[2026/11/02 18:00]  Cobalt Quill: hello there\n[2026/11/02 18:01]  Wren Holloway: hi!\n",
		"Tea Garden (group).txt":  "[2026/11/02 19:00]  Cobalt Quill: the kettle is on\n[2026/11/02 19:01]  Juniper Vale: lovely\n",
		"Conference 4f1c9a2e.txt": "[2026/11/02 20:00]  Cobalt Quill: glad to join\n[2026/11/02 20:01]  Juniper Vale: welcome\n",
		"chat.txt":                "[2026/11/02 21:00]  Cobalt Quill: what a view\n[2026/11/02 21:01]  Juniper Vale: it is\n",
	} {
		dir := filepath.Join(logs, "wren_holloway")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a, err := app.Open(app.Config{LogRoots: []string{logs}, DataDir: t.TempDir(), StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.StartUpdate(true)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if st, _ := a.Status(); !st.Running {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("update did not finish")
		}
	}
	s, err := New(a, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	get := func(path string, q url.Values, into any) {
		t.Helper()
		w := s.do("GET", path+"?"+q.Encode(), s.host(), true)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		if err := json.Unmarshal(w.Body.Bytes(), into); err != nil {
			t.Fatal(err)
		}
	}
	var list struct {
		People []struct {
			Name    string
			Members []struct{ Type, Key string }
		}
	}
	get("/api/people", url.Values{"list": {"friends"}}, &list)
	if len(list.People) != 1 || list.People[0].Name != "Cobalt Quill" {
		t.Fatalf("friends: %+v", list.People)
	}
	found := func(extra url.Values) map[string]int {
		q := url.Values{}
		for _, m := range list.People[0].Members {
			q.Add("with", m.Type+":"+m.Key)
		}
		for k, v := range extra {
			q[k] = v
		}
		var res struct {
			Lines []struct{ ChatType string }
		}
		get("/api/search", q, &res)
		n := map[string]int{}
		for _, l := range res.Lines {
			n[l.ChatType]++
		}
		return n
	}
	every := found(url.Values{"everywhere": {"1"}})
	if every["im"] != 2 || every["group"] != 1 || every["conference"] != 1 || every["nearby"] != 1 {
		t.Errorf("Everywhere found %v", every)
	}
	if our := found(nil); len(our) != 1 || our["im"] != 2 {
		t.Errorf("Our chat found %v", our)
	}
	if left := found(url.Values{"type": {"nearby"}}); len(left) != 0 {
		t.Errorf("Our chat with Nearby chat left on found %v", left)
	}
}
