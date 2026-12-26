package selftest

import (
	"path/filepath"
	"strings"

	"keepsake/internal/app"
	"keepsake/internal/appcheck"
	"keepsake/internal/settings"
)

// feedbackSteps checks v0.99.10: Visit website and Feedback in About each hand
// one fixed address to the browser and nothing else, and the buttons under
// the chat list are gone while the ⋯ menu above the tabs keeps both.
// Nothing here goes online or opens a browser.
func (r *run) feedbackSteps() {
	root := filepath.Join(r.dir, "links")
	w, err := serve(app.Config{DataDir: filepath.Join(root, "archive"), StateDir: filepath.Join(root, "state"),
		Settings: settings.Settings{AutoUpdate: "off"}, ViewerBases: []string{filepath.Join(root, "no viewers")}})
	if err != nil {
		r.check("open an install for the v0.99.10 steps", false, "%v", err)
		return
	}
	defer w.close()
	var opened []string
	w.srv.OnOpenPage = func(u string) error { opened = append(opened, u); return nil }
	site := w.post("/api/open", map[string]any{"page": "website"}, nil)
	feedback := w.post("/api/open", map[string]any{"page": "feedback"}, nil)
	other := w.post("/api/open", map[string]any{"page": "https://example.com/"}, nil)
	files := lookFiles()
	r.check("Visit website and Feedback open their fixed pages, and nothing else can be opened",
		site == 200 && feedback == 200 && other == 400 &&
			strings.Join(opened, " ") == "https://katara-labs.github.io/keepsake/ https://github.com/"+appcheck.Repo()+"/issues/new/choose" &&
			strings.Contains(files.page, `id="about-website"`) && strings.Contains(files.page, `id="about-feedback"`),
		"statuses %d, %d and %d, %d opened", site, feedback, other, len(opened))
	menu := body(files.ajs, "function openTabsMenu(anchor) {")
	r.check("no buttons under the chat list; the ⋯ menu keeps Change History and hidden rows",
		!strings.Contains(files.page, `id="open-inbox"`) && !strings.Contains(files.page, `id="show-hidden"`) &&
			strings.Contains(menu, "run: openInbox") && strings.Contains(menu, `showPanel("hidden")`),
		"the row is gone and the menu is whole")
}
