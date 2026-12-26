package selftest

import "strings"

// oneRowStep (v0.99.11) reads the page's own code: the header makes room
// in steps, each with its style, and only a phone's width gets rows; what
// shrinks to an icon keeps its name and hover text; and the status, words
// or mark, has a fixed size, so nothing moves when a check starts or ends.
// The widths themselves are measured in a browser, by hand.
func (r *run) oneRowStep() {
	f := lookFiles()
	head := between(f.page, `<header class="top">`, "</header>")
	fit := body(f.ajs, "function fitHeader() {")
	steps := []string{"tight", "no-by", "no-name", "mark", "short", "check", "quit", "tighter", "least"}
	styled := 0
	for _, s := range steps {
		if strings.Contains(f.css, `.top[data-fit~="`+s+`"]`) {
			styled++
		}
	}
	order := strings.Contains(f.ajs, `const FIT_STEPS = Object.freeze(["`+strings.Join(steps, `", "`)+`"]);`) &&
		strings.Contains(fit, `top.dataset.fit = "stack"`)
	row := styled == len(steps) && order && !strings.Contains(cssRule(f.css, ".top {"), "wrap") && !strings.Contains(cssRule(f.css, ".update {"), "wrap")
	named := strings.Contains(head, `aria-label="Check for new chats" data-tip="Check for new chats: `) &&
		strings.Contains(head, `aria-label="Quit" data-tip="Quit: `) && strings.Contains(head, `<span class="brand-name">`) &&
		strings.Contains(f.css, `.top[data-fit~="no-name"] .wordmark, .top[data-fit~="mark"] #status-text {`)
	still := strings.Contains(f.css, `.top[data-fit~="mark"] #status { width: 44px; height: 44px; padding: 0; }`) &&
		!strings.Contains(body(f.ajs, "function pillText(short, ok) {"), "fitHeader") && !strings.Contains(body(f.ajs, "function renderStatus() {"), "fitHeader")
	r.check("the header is one row, making room in steps", row && named && still,
		"%d of %d steps styled, in order, rows only when none is enough: %v; icons keep their name and hover text: %v; the status never changes size with its words: %v",
		styled, len(steps), row, named, still)
}
