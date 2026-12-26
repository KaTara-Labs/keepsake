package selftest

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"keepsake/internal/app"
	"keepsake/internal/settings"
)

// stayPutSteps (v0.99.16): opening a result never scrolls the page, the
// results and the lines scroll in boxes of their own, and quoted words are
// whole words in the results, the count and the marks.
func (r *run) stayPutSteps() bool {
	f := lookFiles()
	still := true
	for _, fn := range []string{"async function select(", "async function selectMention(", "async function openLine(", "function renderPane(",
		"async function step(", "async function loadMore(", "function nudge(", "function markResult("} {
		src := body(f.ajs, fn)
		still = still && src != "" && !strings.Contains(src, ".scrollIntoView(") && !strings.Contains(src, "window.scroll")
	}
	pane := body(f.ajs, "function renderPane(")
	r.check("opening a result never moves the page", still &&
		strings.Contains(pane, "Math.min(180, view.clientHeight * 0.45)") && strings.Contains(pane, `at === "above" ? view.scrollHeight - fromEnd : top`),
		"a click, Previous and Next and Load earlier or later scroll only the boxes, never the page")

	list, lines := cssRule(f.css, ".results-scroll"), cssRule(f.css, ".p-scroll")
	own := true
	for _, rule := range []string{list, lines} {
		own = own && strings.Contains(rule, "overflow-y: auto") && strings.Contains(rule, "overscroll-behavior: contain") && strings.Contains(rule, "flex: 1 1 0")
	}
	scroll := between(f.page, `<div id="p-scroll"`, `<div class="pane-foot">`)
	r.check("the results and the lines each scroll in their own box", own &&
		strings.Contains(scroll, `id="earlier"`) && strings.Contains(scroll, `id="p-lines"`) && strings.Contains(scroll, `id="later"`) &&
		strings.Contains(between(f.page, `<div id="results-scroll"`, `<div id="empty"`), `id="mentions"`),
		"side by side and as tall as each other; the pane's head and its buttons stay outside the part that scrolls")

	root := filepath.Join(r.dir, "whole-words")
	logs := filepath.Join(root, "logs")
	p := filepath.Join(logs, "wren_holloway", "Rowan Ellery.txt")
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte("[2026/11/02 10:01]  Rowan Ellery: Light, at last\n"+
		"[2026/11/02 10:02]  Rowan Ellery: by the lighthouse\n"+
		"[2026/11/02 10:03]  Rowan Ellery: (light_house) moonlight\n"+
		"[2026/11/02 10:04]  Rowan Ellery: 古い灯台の下で\n"), 0o644); err != nil {
		return r.check("make the logs for quotes", false, "%v", err)
	}
	r.settle(p)
	before := rcTree(logs)
	data := filepath.Join(root, "archive")
	w, err := serve(app.Config{LogRoots: []string{logs}, DataDir: data, DefaultDataDir: data, StateDir: filepath.Join(root, "state"),
		Locked: map[string]string{}, Settings: settings.Settings{AutoUpdate: "off"}})
	if err != nil {
		return r.check("open the archive for quotes", false, "%v", err)
	}
	defer w.close()
	w.a.StartUpdate(true)
	w.idle()
	find := func(q string) (lines, total int, marks string) {
		var got struct {
			Lines []struct {
				Parts []struct {
					T string
					H bool
				}
			}
		}
		var n struct{ Total int }
		v := "?" + url.Values{"q": {q}}.Encode()
		w.get("/api/search"+v, &got)
		w.get("/api/count"+v, &n)
		for _, l := range got.Lines {
			for _, part := range l.Parts {
				if part.H {
					marks += part.T + " "
				}
			}
		}
		return len(got.Lines), n.Total, marks
	}
	whole, wholeN, marks := find(`"light"`)
	plain, plainN, _ := find(`light`)
	kana, _, _ := find(`"灯台"`)
	name, _, _ := find(`from:"owan" "light"`)
	return r.check("quoted words are whole words", whole == 2 && wholeN == 2 && marks == "light Light " && plain == 3 && plainN == 3 && kana == 1 && name == 2 && rcTree(logs) == before,
		"in quotes %d lines, counted %d; without them %d, counted %d; writing without spaces found %d; part of a name in from: still finds %d; the logs unchanged",
		whole, wholeN, plain, plainN, kana, name)
}
