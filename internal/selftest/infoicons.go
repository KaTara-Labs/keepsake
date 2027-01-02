package selftest

import (
	"regexp"
	"strings"

	"keepsake/internal/server"
)

// tagRe finds an opening tag in the page, with its attributes.
var tagRe = regexp.MustCompile(`<[a-z][^>]*>`)

// optRe finds a menu option in the page's scripts: its words, then what
// follows them.
var optRe = regexp.MustCompile(`\{ text: .*?run: `)

// plainTipRe finds an element the scripts draw with a browser's own pop-up.
var plainTipRe = regexp.MustCompile(`el\("[a-z0-9]+", \{[^}\n]*\btitle: `)

// tipKeyRe finds a hint's name and words in MENU_TIPS.
var tipKeyRe = regexp.MustCompile(`(?m)^  (\w+): "([^"]+)",$`)

// infoSteps checks the hints (v0.99.7): only a choice in a menu that opens
// has a small "i"; everything else shows its hint by itself after a short
// pause, on the pointer or the keyboard, beside what it is about; every
// option of every menu has one; and a menu opened in a window is in that
// window.
func (r *run) infoSteps() bool {
	f := lookFiles()
	pjs, _ := server.WebFile("picker.js")
	tjs, _ := server.WebFile("travel.js")
	wjs, _ := server.WebFile("welcome.js")
	scripts := f.ajs + f.sjs + pjs + tjs + wjs

	// 355. The "i" is drawn by menus only; a hint waits, and one is shown
	// at a time.
	wire, dot, place, soon := body(f.ajs, "function wireTips() {"), body(f.ajs, "function infoDot(name, words) {"), body(f.ajs, "function placeTip() {"), body(f.ajs, "function soonTip(t) {")
	menus := strings.Count(scripts, "infoDot(") == 2 && strings.Contains(body(f.ajs, "function openMenu(items, anchor, at, label) {"), "infoDot(it.text, it.tip)") && !strings.Contains(f.page, "info-i")
	pause := strings.Contains(f.ajs, "const TIP_PAUSE = 600;") && strings.Contains(soon, "tipTimer = setTimeout(() => { tipNext = null; showTip(t); }, TIP_PAUSE);") && strings.Contains(soon, "hideTip();") &&
		strings.Contains(wire, "else if (t.dataset.info) showTip(t); else soonTip(t);")
	reach := strings.Contains(wire, `document.addEventListener("focusin", (e) => { if (e.target.matches(":focus-visible")) reach(tipOf(e.target)); });`) && strings.Contains(body(f.ajs, "function describeTip(t) {"), "t.tabIndex = 0;")
	click := strings.Contains(dot, "e.preventDefault(); e.stopPropagation(); showTip(i);")
	r.check(`only menu choices have an "i"; other hints wait a moment`, menus && pause && reach && click,
		`the "i" is drawn by menus only: %v; anything else shows its hint after 0.6 seconds: %v; the keyboard reaches them all: %v; a click on an "i" presses nothing else: %v`, menus, pause, reach, click)

	// 356. The hint keeps clear of the chat and of the control's
	// neighbours, stays inside the page and in an open window; no second,
	// plain pop-up anywhere, and no hint without words.
	show := body(f.ajs, "function showTip(t) {")
	inside := strings.Contains(show, `(t.closest("dialog[open]") || document.body).append(tip);`) && strings.Contains(place, "l + w <= W - 8 && t + h <= H - 8") &&
		strings.Contains(cssRule(f.css, "\n.tip {"), "position: fixed;")
	clear := strings.Contains(place, "at.closest(TIP_CHAT)") && strings.Contains(place, "at.closest(TIP_NEIGHBOUR)") && strings.Contains(place, "if (n < least)")
	native, tips, empty := 0, 0, 0
	for _, tag := range tagRe.FindAllString(f.page, -1) {
		if strings.Contains(tag, ` title="`) {
			native++
		}
		if strings.Contains(tag, " data-tip=") {
			tips++
			if strings.Contains(tag, ` data-tip=""`) {
				empty++
			}
		}
	}
	natives := len(plainTipRe.FindAllString(scripts, -1)) + strings.Count(scripts, ".title = ") + strings.Count(scripts, `setAttribute("title"`)
	r.check("hints keep clear of the chat and of what is beside them", inside && clear && native == 0 && natives == 0 && tips > 50 && empty == 0,
		`inside the page, and in an open window: %v; the place that covers the least is taken: %v; %d hints in the page, %d without words; plain pop-ups left: %d in the page, %d in its scripts`, inside, clear, tips, empty, native, natives)

	// 357. Every option of every menu has its hint, and every hint named
	// there exists and is a sentence.
	words := map[string]string{}
	bad := 0
	for _, m := range tipKeyRe.FindAllStringSubmatch(between(f.ajs, "const MENU_TIPS = Object.freeze({", "\n});"), -1) {
		words[m[1]] = m[2]
		if !strings.HasSuffix(m[2], ".") {
			bad++
		}
	}
	opts, bare := 0, 0
	for _, o := range optRe.FindAllString(f.ajs, -1) {
		opts++
		if !strings.Contains(o, "tip: ") {
			bare++
		}
	}
	for _, m := range regexp.MustCompile(`MENU_TIPS\.(\w+)`).FindAllStringSubmatch(f.ajs, -1) {
		if words[m[1]] == "" {
			bad++
		}
	}
	for _, k := range []string{"friends", "conferences", "groups", "system", "hidden", "auto"} { // named by the list a chat is in
		if words[k] == "" {
			bad++
		}
	}
	r.check("every choice in every menu has its hint", opts >= 15 && bare == 0 && bad == 0 && len(words) >= 18,
		"%d choices, %d without a hint; %d hints, %d missing or not a sentence", opts, bare, len(words), bad)

	// 358. A menu opened in a window is in that window, not behind it, and
	// the arrow keys reach an option's "i" and come back.
	open, keys := body(f.ajs, "function openMenu(items, anchor, at, label) {"), body(f.ajs, "function menuKeys(e) {")
	within := strings.Contains(open, `(anchor.closest("dialog[open]") || document.body).append(m);`)
	arrows := strings.Contains(keys, `(e.key === "ArrowRight" ? row.lastElementChild : row.firstElementChild).focus();`) && strings.Contains(keys, `querySelectorAll(".rowmenu-opt")`)
	r.check(`a menu opens in front of its window, and the keyboard reaches its "i"s`, within && arrows,
		"in the open window: %v; Right to the hint, Left back, up and down between the choices: %v", within, arrows)

	// 359. Stop's hint says what stopping that job does, never the words
	// of another one.
	stops := between(f.ajs, "const STOP_TIPS = Object.freeze({", "\n});")
	jobs := 0
	for _, j := range []string{"update", "move", "check", "backup", "tidy", "import"} {
		if strings.Contains(stops, "\n  "+j+`: "`) {
			jobs++
		}
	}
	return r.check("Stop's hint fits the job it stops", jobs == 6 && strings.Count(stops, "new chats") == 1 && strings.Contains(f.ajs, "const says = STOP_TIPS[p.job] || STOP_TIPS.update;"),
		"%d of 6 jobs have their own words; only a check for new chats speaks of new chats", jobs)
}
