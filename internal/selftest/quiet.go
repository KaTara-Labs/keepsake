package selftest

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/settings"
)

// quietSteps checks v0.99.5: an ordinary check for new chats is told only
// in the status pill, a folder just added and the first copy still in the
// big panel, and every chat's header has the same buttons in the same row.
func (r *run) quietSteps() bool {
	f := lookFiles()

	// Real checks, asked for as the page asks for them. A check can be over
	// before the first look at it, so each is tried a few times; none may
	// ever be seen as the wrong sort.
	root := filepath.Join(r.dir, "quiet")
	logs := filepath.Join(root, "logs")
	who := filepath.Join(logs, "wren_holloway")
	if err := os.MkdirAll(who, 0o755); err != nil {
		return r.check("logs for quiet checking", false, "%v", err)
	}
	line := []byte(strings.Repeat("[2026/11/20 10:00]  Cobalt Quill: the lantern is lit\n", 40000))
	if err := os.WriteFile(filepath.Join(who, "Cobalt Quill.txt"), line, 0o644); err != nil {
		return r.check("logs for quiet checking", false, "%v", err)
	}
	w, err := serve(app.Config{DataDir: filepath.Join(root, "archive"), StateDir: filepath.Join(root, "state"),
		LogRoots: []string{logs}, Settings: settings.Settings{AutoUpdate: "off"}})
	if err != nil {
		return r.check("open an archive for quiet checking", false, "%v", err)
	}
	defer w.close()
	// seen says whether a running job was seen, and whether it was quiet.
	seen := func(path string) (saw, quiet, loud bool) {
		w.post(path, nil, nil)
		for {
			st, err := w.a.Status()
			if err != nil || !st.Running {
				return
			}
			saw = true
			quiet, loud = quiet || st.Quiet, loud || !st.Quiet
			time.Sleep(200 * time.Microsecond)
		}
	}
	many := func(path string) (saw, quiet, loud bool) {
		for i := 0; i < 20 && !saw; i++ {
			s, q, l := seen(path)
			saw, quiet, loud = saw || s, quiet || q, loud || l
		}
		return
	}
	firstSaw, firstQuiet, _ := seen("/api/update")
	saw, _, loud := many("/api/update")
	addSaw, addQuiet, _ := many("/api/update?added=1")
	r.check("an ordinary check is quiet; the first copy and a folder just added are not", firstSaw && !firstQuiet && saw && !loud && addSaw && !addQuiet,
		"the first copy in full: %v; Check for new chats in the pill only: %v; reading a folder just added in full: %v",
		firstSaw && !firstQuiet, saw && !loud, addSaw && !addQuiet)

	// The page: the big panel only for what is not quiet; the pill a
	// button of a fixed width with a spinner; its details float.
	rf, rs, cp := body(f.ajs, "async function refreshStatus("), body(f.ajs, "function renderStatus("), body(f.ajs, "function renderCheckPanel(")
	big := strings.Contains(rf, "if (st.running && !st.quiet && ") && strings.Count(f.ajs, "updateProgress.show(") == 1 && strings.Contains(f.ajs, "async function startUpdate() {")
	pill := cssRule(f.css, "#status {")
	still := strings.Contains(pill, "width: 204px;") && strings.Contains(rs, `$("status-spin").hidden = !st.running;`) &&
		strings.Contains(f.page, `<span id="status-spin" class="spinner" aria-hidden="true" hidden></span>`) &&
		strings.Contains(f.css, "@media (prefers-reduced-motion: reduce) { .spinner {")
	panel := between(f.page, `<div id="check-panel"`, `<div id="check-idle">`)
	details := strings.Contains(panel, `class="bell-panel check-panel" role="dialog"`) && strings.Contains(panel, `class="job-stop ghost pill small-btn"`) &&
		strings.Contains(panel, `class="job-step`) && strings.Contains(panel, `class="job-detail`) && strings.Contains(cp, "checkProgress.show(st.progress, false)") &&
		strings.Contains(cssRule(f.css, ".bell-panel {"), "position: fixed;") && strings.Contains(f.ajs, `progressView($("check-job"), stopUpdate)`)
	r.check("a check never moves the page; the pill has its details", big && still && details,
		"the big panel only for the first copy and jobs the user started: %v; the pill's spinner, in a width that never changes: %v; step, files, time left and Stop floating over the page: %v", big, still, details)

	// Every chat's header: the name first, then the five buttons in one
	// row, in this order, round and never on two lines.
	head := between(f.page, `<div class="conv-head">`, `<div id="conv-lines"`)
	acts := strings.Index(head, `<div class="conv-acts">`)
	order, at := acts > 0 && strings.Index(head, `id="conv-name"`) < acts && strings.Index(head, `id="conv-meta"`) < acts, acts
	for _, id := range []string{"conv-menu", "conv-profile", "conv-aka", "conv-jump", "conv-export"} {
		i := strings.Index(head, `id="`+id+`"`)
		order = order && i > at
		at = i
	}
	rule := cssRule(f.css, ".conv-acts .pill {")
	shape := strings.Contains(rule, "border-radius: 999px;") && strings.Contains(rule, "white-space: nowrap;") && strings.Contains(rule, "flex: none; height: 38px;") &&
		strings.Contains(cssRule(f.css, "\n.pill {"), "white-space: nowrap;") && strings.Contains(f.css, "@container convhead (max-width: 600px) {") && !strings.Contains(f.css, "#conv-profile") && !strings.Contains(f.css, "#conv-menu")
	return r.check("every chat's header is the same: name on top, its buttons in one row", order && shape,
		"Menu, Show profile, Also called, Jump to date and Export together under the name, in that order: %v; one round shape and size, words never on two lines: %v", order, shape)
}
