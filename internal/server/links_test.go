package server

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"keepsake/internal/app"
	"keepsake/internal/appcheck"
)

const linksWords = "These open in your browser. Feedback is posted on GitHub, needs a free GitHub account, and is public. Never paste chat lines, names or pictures of your chats."

// TestOpenLinks (v0.99.10): Visit website and Feedback open their one
// fixed page each, nothing the page sends changes that, and without a
// browser the address is given.
func TestOpenLinks(t *testing.T) {
	dir := t.TempDir()
	a, err := app.Open(app.Config{DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state")})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	s, err := New(a, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	open := func(body string) (int, string) {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/open", strings.NewReader(body))
		r.Host = s.host()
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(&http.Cookie{Name: cookieName, Value: s.token})
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	for which, address := range map[string]string{
		"website":  "https://katara-labs.github.io/keepsake/",
		"feedback": "https://github.com/" + appcheck.Repo() + "/issues/new/choose",
	} {
		var opened []string
		s.OnOpenPage = func(p string) error { opened = append(opened, p); return nil }
		if code, said := open(`{"page":"` + which + `"}`); code != 200 || len(opened) != 1 || opened[0] != address {
			t.Errorf("%s: %d %s, opened %q", which, code, said, opened)
		}
		s.OnOpenPage = func(string) error { return errors.New("no browser") }
		if code, said := open(`{"page":"` + which + `"}`); code != 400 || !strings.Contains(said, "Keepsake could not open your browser. The page is at "+address) {
			t.Errorf("%s with no browser: %d %s", which, code, said)
		}
	}
	s.OnOpenPage = func(p string) error { t.Errorf("opened %q", p); return nil }
	for _, bad := range []string{`{}`, `{"page":"https://example.com/"}`} {
		if code, _ := open(bad); code != 400 {
			t.Errorf("%s: %d", bad, code)
		}
	}

	about := between(t, page(t, "index.html"), `<details class="sec" id="sec-about">`, "</details>")
	inOrder(t, about, `id="about-website"`, ">Visit website</button>", `id="about-feedback"`, ">Feedback</button>", linksWords)
}

// TestFeedbackForms: the two GitHub forms, each starting with the public
// warning, and no way round them.
func TestFeedbackForms(t *testing.T) {
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("..", "..", ".github", "ISSUE_TEMPLATE", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	const warning = "**This is public.** Anyone can read what you post here. Never paste chat lines, names or pictures of your chats."
	inOrder(t, read("problem.yml"), "name: Report a problem\n", `labels: ["bug"]`, "body:\n  - type: markdown\n", warning,
		"label: Keepsake version", "label: Windows version", "label: What did you do?", "label: What happened?")
	inOrder(t, read("idea.yml"), "name: Suggest an idea\n", `labels: ["enhancement"]`, "body:\n  - type: markdown\n", warning,
		"label: What would you like?", "label: Why would it help?")
	if !strings.Contains(read("config.yml"), "blank_issues_enabled: false\n") {
		t.Error("blank issues are on")
	}
}

// TestNoRowUnderTheList (v0.99.10): the Change History and Hidden buttons
// under the chat list are gone, the ⋯ menu above the tabs has both, and
// only a sorting warning ever shows there.
func TestNoRowUnderTheList(t *testing.T) {
	html, js, css := page(t, "index.html"), page(t, "app.js"), page(t, "app.css")
	for _, gone := range []string{"open-inbox", "show-hidden", "people-foot"} {
		if strings.Contains(html, gone) || strings.Contains(js, gone) || strings.Contains(css, gone) {
			t.Errorf("%s is still there", gone)
		}
	}
	inOrder(t, html, `id="history-btn"`, `id="tabs-menu"`, `<p id="sorting-warn" class="note small sorting-warn" hidden></p>`, `id="tr-history"`)
	menu := between(t, js, "function openTabsMenu(anchor) {", "\n}")
	inOrder(t, menu, `"Change History…"`, "run: openInbox", `"Show hidden rows ("`, `showPanel("hidden")`)
	if !strings.Contains(js, `$("sorting-warn").hidden = !$("sorting-warn").textContent || $("people-box").hidden;`) {
		t.Error("the sorting warning does not follow the list")
	}
}
