package selftest

import (
	"math"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"keepsake/internal/app"
	"keepsake/internal/server"
	"keepsake/internal/settings"
)

// onlineWords is the agreed sentence about going online (v0.99.9).
const onlineWords = `Keepsake only goes online to check for a new version of the app, and only with your say-so. Press "Check for app update" to check once, or turn on "Auto check on app launch" to give Keepsake permission to check each time it starts. It is off until you turn it on, and you can turn it off again at any time. Your chats are never sent anywhere.`

// welcomeCopyColourSteps checks the last Welcome changes made on v0.21.1
// before it was merged, from the eyes-on run: step 1 says plainly what
// Keepsake does and does not do, in two cards (the first ending with the
// line about going online only for the update check, v0.99.9), and the page uses
// only its looks' own colours: no yellow, amber, gold or orange anywhere,
// with the "can't be undone" box still standing out more than a note.
func (r *run) welcomeCopyColourSteps() bool {
	page, _ := server.WebFile("index.html")
	css, _ := server.WebFile("app.css")
	scripts := ""
	for _, f := range []string{"app.js", "settings.js", "travel.js", "welcome.js"} {
		b, _ := server.WebFile(f)
		scripts += b
	}

	// 1. The two cards, as the guide serves them: the lede, then "What
	// Keepsake does" (6 lines) and "What Keepsake doesn't do" (4 lines),
	// then "Why no AI?" (v0.99.9). The sentence about going online only for
	// the update check is in the first card, in App updates and in About ›
	// Your privacy, word for word; the old "never connects to the
	// internet" and "does not go online" are gone.
	root := filepath.Join(r.dir, "promise")
	w, err := serve(app.Config{DataDir: filepath.Join(root, "archive"), StateDir: filepath.Join(root, "state"),
		Settings: settings.Settings{AutoUpdate: "off"}, ViewerBases: []string{filepath.Join(root, "no viewers")}, Welcome: true})
	served := ""
	if err == nil {
		w.get("/", &served)
		w.close()
	}
	step := ""
	if i := strings.Index(served, `<div id="welcome-step-1"`); i >= 0 {
		step = served[i:]
		if j := strings.Index(step, `<div id="welcome-step-2"`); j >= 0 {
			step = step[:j]
		}
	}
	at := func(s string) int { return strings.Index(step, s) }
	ordered := at(`class="welcome-lede"`) >= 0 &&
		at(`class="welcome-lede"`) < at(`<p id="welcome-does-h" class="eyebrow welcome-peyebrow">What Keepsake does</p>`) &&
		at(`<p id="welcome-does-h"`) < at(`<p id="welcome-doesnt-h" class="eyebrow welcome-peyebrow">What Keepsake doesn't do</p>`) &&
		at(`<p id="welcome-doesnt-h"`) < at(`<ul id="welcome-doesnt" class="welcome-marks">`) &&
		strings.Contains(step, `<p id="welcome-online" class="welcome-online">`+onlineWords+"</p>") &&
		at(`<p id="welcome-doesnt-h"`) < at("<summary>Why no AI?</summary>")
	lines := func(id string) int {
		i := strings.Index(step, `<ul id="`+id+`"`)
		if i < 0 {
			return 0
		}
		return strings.Count(step[i:i+strings.Index(step[i:], "</ul>")], "<li>")
	}
	does, doesnt := lines("welcome-does"), lines("welcome-doesnt")
	old := strings.Contains(strings.ToLower(page+scripts), "connects to the internet")
	about := strings.Count(page, onlineWords) == 3 && !strings.Contains(page, "does not go online") &&
		strings.Count(page, "Why Keepsake is so careful") == 2 && strings.Contains(page, `<details id="why-no-ai" class="help-box card-box">`)
	copyOK := r.check("step 1 says what Keepsake does and does not do", err == nil && ordered && does == 6 && doesnt == 4 && !old && about,
		"cards in order after the lede, with the line about going online and Why no AI? %v; %s it does, %s it doesn't; the old internet line left %v; About says the same %v",
		ordered, plural(does, "line"), plural(doesnt, "line"), old, about)

	// 2. Only the looks' own colours. No colour written in the page, its
	// styles or its scripts is a yellow, amber, gold or orange, and the
	// old amber colour is gone. In each look: warnings use its pink, the
	// "can't be undone" box has a 2px pink frame (3:1 or more on the
	// window, a panel and the box) and light-on-tint ink (4.5:1 or more),
	// a note is a thin bar in the look's accent, an anniversary is not
	// the colour of Yours, and the cards' words are 4.5:1 or more.
	yellow := 0
	lit := regexp.MustCompile(`#([0-9a-fA-F]{6}|[0-9a-fA-F]{3})\b`)
	// The one exception (v1.2.7) is the small "Recommended setting" tag.
	noTag := regexp.MustCompile(`(?m)^.*--gold: .*$`).ReplaceAllString(css, "")
	for _, src := range []string{noTag, page, scripts} {
		for _, m := range lit.FindAllStringSubmatch(src, -1) {
			if isYellow(m[0]) {
				yellow++
			}
		}
	}
	frame := strings.Contains(css, ".keep-warn { margin: 10px 0; padding: 10px 14px; border: 2px solid var(--warn-line);") &&
		strings.Contains(css, ".keep-warn strong { color: var(--warn-ink); font-weight: 700; }") &&
		strings.Contains(css, ".note { padding: 8px 12px; border-left: 3px solid var(--rose);")
	worst, looks := 99.0, 0
	for _, sel := range []string{":root {", `:root[data-look="light"] {`, `:root[data-look="katara"] {`} {
		v := func(name string) string { return cssVar(css, sel, name) }
		attn, line, bg, ink := v("--attn"), v("--warn-line"), v("--warn-bg"), v("--warn-ink")
		win, panel, text, rose, pink := v("--bg2"), v("--panel"), v("--text"), v("--rose"), v("--pink")
		yours, anniv := v("--cal-yours"), v("--cal-anniv")
		if attn == "" || line == "" || bg == "" || ink == "" || win == "" || panel == "" || text == "" || rose == "" || pink == "" || yours == "" || anniv == "" {
			continue
		}
		pinkish := func(c string) bool { r, g, b := rgbOf(c); return r > g && b > g }
		edge := math.Min(contrast(line, win), math.Min(contrast(line, panel), contrast(line, bg)))
		inkR := contrast(ink, bg)
		cards := math.Min(contrast(text, win), math.Min(contrast(rose, win), contrast(pink, win)))
		if !pinkish(attn) || !pinkish(line) || edge < 3 || inkR < 4.5 || cards < 4.5 || contrast(attn, win) < 4.5 || yours == anniv {
			continue
		}
		looks++
		worst = math.Min(worst, math.Min(inkR, math.Min(cards, contrast(attn, win))))
	}
	return r.check("only the looks' own colours, and the warning still stands out", yellow == 0 && !strings.Contains(css, "--amber") && frame && looks == 3,
		"%s of yellow, amber, gold or orange; the warning's 2px frame, bold lead-in and a note's accent bar %v; %d of 3 looks pink warnings, an anniversary not Yours, all readable (lowest %s:1, 4.5 at least)",
		plural(yellow, "colour"), frame, looks, strconv.FormatFloat(math.Floor(worst*100)/100, 'f', 2, 64)) && copyOK
}

// rgbOf is a #rgb or #rrggbb colour's red, green and blue, 0 to 1.
func rgbOf(hex string) (r, g, b float64) {
	h := strings.TrimPrefix(hex, "#")
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	var c [3]float64
	for i := range c {
		v, _ := strconv.ParseUint(h[2*i:2*i+2], 16, 8)
		c[i] = float64(v) / 255
	}
	return c[0], c[1], c[2]
}

// isYellow says whether a colour is yellow, amber, gold or orange: a hue
// from 25° to 70° with real colour in it. Plum's rose gold (about 17°)
// and every pink are outside it.
func isYellow(hex string) bool {
	r, g, b := rgbOf(hex)
	mx, mn := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	l := (mx + mn) / 2
	if mx-mn < 0.08 || l < 0.12 || l > 0.97 {
		return false
	}
	s := (mx - mn) / (1 - math.Abs(2*l-1))
	var h float64
	switch mx {
	case r:
		h = math.Mod((g-b)/(mx-mn), 6)
	case g:
		h = (b-r)/(mx-mn) + 2
	default:
		h = (r-g)/(mx-mn) + 4
	}
	if h *= 60; h < 0 {
		h += 360
	}
	return s >= 0.25 && h >= 25 && h <= 70
}
