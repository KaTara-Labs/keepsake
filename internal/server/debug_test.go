package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"keepsake/internal/app"
	"keepsake/internal/debugreport"
	"keepsake/internal/pickfolder"
)

// Make a debug report, start to end, as the page's buttons do it.
func TestDebugReportButtons(t *testing.T) {
	s := newTestServer(t)
	act := func(action string, want int) app.DebugView {
		t.Helper()
		w := s.post("/api/debug", `{"action":"`+action+`"}`, "application/json")
		if w.Code != want {
			t.Fatalf("%s: answered %d: %s", action, w.Code, w.Body)
		}
		var v app.DebugView
		json.Unmarshal(w.Body.Bytes(), &v)
		return v
	}
	var shown []string
	defer SwapShowFile(func(p string) error { shown = append(shown, p); return nil })()

	act("show", http.StatusBadRequest)
	act("anything else", http.StatusBadRequest)
	if v := act("start", 200); !v.Running && v.Text == "" {
		t.Errorf("after the press: %+v", v)
	}
	s.app.WaitDebug(context.Background())
	var v app.DebugView
	json.Unmarshal(s.do("GET", "/api/debug", s.host(), true).Body.Bytes(), &v)
	if v.Running || v.Error != "" || !debugreport.Check(v.Text) || filepath.Dir(v.Path) != s.app.Config().StateDir {
		t.Fatalf("when done: error %q, saved %q", v.Error, v.Path)
	}
	act("show", 200)
	if len(shown) != 1 || shown[0] != v.Path {
		t.Errorf("Show in folder showed %q", shown)
	}

	// Save as…: the folder comes from the system's window, never the page.
	dir := t.TempDir()
	s.pick = func(title, start string) (string, error) { return dir, nil }
	if v = act("save", 200); filepath.Dir(v.Path) != dir {
		t.Errorf("saved as %q", v.Path)
	}
	if b, err := os.ReadFile(v.Path); err != nil || string(b) != v.Text {
		t.Errorf("the copy: %v", err)
	}
	was := v.Path
	s.pick = func(title, start string) (string, error) { return "", pickfolder.ErrCancelled }
	if v = act("save", 200); v.Path != was {
		t.Error("closing the window changed something")
	}
	s.pick = func(title, start string) (string, error) { return s.app.Config().DataDir, nil }
	act("save", http.StatusBadRequest)
}

// The section, its words and its wiring.
func TestDebugReportPage(t *testing.T) {
	html, js := page(t, "index.html"), page(t, "settings.js")
	sec := between(t, html, `id="sec-debug"`, "</section>")
	for _, want := range []string{"Make a debug report</button>", "Cancel</button>", "Show in folder</button>", "Save as…</button>", "Keepsake never sends it"} {
		if !strings.Contains(sec, want) {
			t.Errorf("the section does not hold %q", want)
		}
	}
	if strings.Contains(sec, "checkbox") {
		t.Error("the report has a switch; it is one press for one report")
	}
	if p := between(t, html, `id="privacy"`, "</details>"); !strings.Contains(p, "The debug report holds no chats and is never sent.") {
		t.Error("Your privacy does not name the debug report")
	}
	for _, a := range []string{"start", "cancel", "show", "save"} {
		if !strings.Contains(js, `debugAct("`+a+`")`) {
			t.Errorf("no button for %q", a)
		}
	}
}
