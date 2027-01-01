package server

import (
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The three looks' colour blocks in app.css, Plum first (the others fall
// back to Plum's for anything they do not set).
var looks = []struct{ name, from string }{
	{"Plum", ":root {"}, {"Rose", `:root[data-look="light"] {`}, {"KaTara Labs", `:root[data-look="katara"] {`},
}

// lookVars is one look's colours, with Plum's for anything it leaves out.
func lookVars(t *testing.T, css, from string) map[string]string {
	t.Helper()
	vars := look(t, css, from)
	for k, v := range look(t, css, ":root {") {
		if vars[k] == "" {
			vars[k] = v
		}
	}
	return vars
}

// yellowish says whether a colour is yellow, amber, gold or orange: a hue
// from 25° to 70° with real colour in it (not a grey, not near black or
// white). Rose gold (Plum's accent, about 17°) and pinks are outside it.
func yellowish(r, g, b float64) bool {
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
	h *= 60
	if h < 0 {
		h += 360
	}
	return s >= 0.25 && h >= 25 && h <= 70
}

// colourLiterals finds every #rgb, #rrggbb and rgb()/rgba() colour written
// in a file, with comments left in (a colour in a comment is still one).
func colourLiterals(src string) map[string][3]float64 {
	out := map[string][3]float64{}
	for _, m := range regexp.MustCompile(`#([0-9a-fA-F]{6}|[0-9a-fA-F]{3})\b`).FindAllStringSubmatch(src, -1) {
		h := m[1]
		if len(h) == 3 {
			h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
		}
		var c [3]float64
		for i := range c {
			v, _ := strconv.ParseUint(h[2*i:2*i+2], 16, 8)
			c[i] = float64(v) / 255
		}
		out[m[0]] = c
	}
	for _, m := range regexp.MustCompile(`rgba?\(\s*(\d+)[,\s]+(\d+)[,\s]+(\d+)`).FindAllStringSubmatch(src, -1) {
		var c [3]float64
		for i := range c {
			v, _ := strconv.ParseFloat(m[1+i], 64)
			c[i] = v / 255
		}
		out[m[0]] = c
	}
	return out
}

// TestThemeColoursOnly (v0.21.1: "Yellow is not one of our colors"):
// no yellow, amber, gold or orange anywhere in the page, its styles, its
// scripts, its pictures or the export page, in any look; the old --amber
// is gone, and the warnings use each look's own pink.
func TestThemeColoursOnly(t *testing.T) {
	files := []string{"app.css", "index.html", "app.js", "settings.js", "travel.js", "welcome.js", "picker.js", "firestorm-directories.svg", "firestorm-privacy.svg"}
	for _, f := range files {
		src := page(t, f)
		if f == "app.css" { // but for the "Recommended setting" tag (v1.2.7, see TestGoldTagContrast)
			src = regexp.MustCompile(`(?m)^(.*--gold: |\.gold-tag \{).*$`).ReplaceAllString(src, "")
		}
		for lit, c := range colourLiterals(src) {
			if yellowish(c[0], c[1], c[2]) {
				t.Errorf("%s uses %s, a yellow, amber, gold or orange", f, lit)
			}
		}
		for _, word := range regexp.MustCompile(`(?i)\b(yellow|orange|gold|goldenrod|amber)\b\s*[;)]`).FindAllString(src, -1) {
			t.Errorf("%s uses the colour word %q", f, word)
		}
	}
	exp, err := os.ReadFile(filepath.Join("..", "export", "export.go"))
	if err != nil {
		t.Fatal(err)
	}
	for lit, c := range colourLiterals(string(exp)) {
		if yellowish(c[0], c[1], c[2]) {
			t.Errorf("the export page uses %s, a yellow, amber, gold or orange", lit)
		}
	}
	css := page(t, "app.css")
	if strings.Contains(css, "--amber") {
		t.Error("app.css still has --amber")
	}
	html := page(t, "index.html")
	for _, said := range []string{"gold outline", "pink and gold"} {
		if strings.Contains(html, said) {
			t.Errorf("the page still says %q", said)
		}
	}
	for _, l := range looks {
		v := lookVars(t, css, l.from)
		if v["attn"] == "" || v["warn-line"] == "" {
			t.Fatalf("%s has no --attn or --warn-line", l.name)
		}
		// Warnings and the "can't be undone" frame are the look's pink.
		for _, k := range []string{"attn", "warn-line"} {
			c := rgb(t, v[k], [3]float64{})
			if !(c[0] > c[1] && c[2] > c[1]) {
				t.Errorf("%s --%s %s is not a pink", l.name, k, v[k])
			}
		}
	}
}

// TestWarnStandsOut (v0.21.1): the "can't be undone" box keeps a clearly
// stronger frame than an ordinary note (a full 2px frame, a tinted
// surface and a bold lead-in, against a note's thin left bar in the
// look's accent), and the Calendar's anniversary colour is not "Yours".
func TestWarnStandsOut(t *testing.T) {
	css := page(t, "app.css")
	note := between(t, css, ".note {", "}")
	warn := between(t, css, ".keep-warn {", "}")
	if !strings.Contains(note, "border-left: 3px solid var(--rose);") || strings.Contains(note, "border:") {
		t.Errorf("a note is not a thin accent bar: %s", note)
	}
	if !strings.Contains(warn, "border: 2px solid var(--warn-line);") || !strings.Contains(warn, "background: var(--warn-bg);") {
		t.Errorf("the warning has no full 2px frame on its own surface: %s", warn)
	}
	for _, l := range looks {
		v := lookVars(t, css, l.from)
		pg := rgb(t, v["bg"], [3]float64{})
		win := rgb(t, v["bg2"], pg)
		soft := rgb(t, v["soft-bg"], pg)
		box := rgb(t, v["warn-bg"], win)
		// The note's bar and text on its soft panel.
		bar, text := contrast(rgb(t, v["rose"], soft), soft), contrast(rgb(t, v["text"], soft), soft)
		t.Logf("%s: note bar %.2f, note text %.2f, warning box vs window %.2f", l.name, bar, text, contrast(box, win))
		if bar < 3 || text < 4.5 {
			t.Errorf("%s: note bar %.2f:1, text %.2f:1", l.name, bar, text)
		}
		if contrast(box, win) < 1.05 {
			t.Errorf("%s: the warning's surface is the same as the window's", l.name)
		}
		yours, anniv := rgb(t, v["cal-yours"], [3]float64{}), rgb(t, v["cal-anniv"], [3]float64{})
		d := math.Abs(yours[0]-anniv[0]) + math.Abs(yours[1]-anniv[1]) + math.Abs(yours[2]-anniv[2])
		if d < 0.4 {
			t.Errorf("%s: an anniversary (%s) looks like Yours (%s)", l.name, v["cal-anniv"], v["cal-yours"])
		}
	}
}

// onlineWords and whyWords (v0.99.9) are agreed wording: changing them
// means asking first.
const onlineWords = `Keepsake only goes online to check for a new version of the app, and only with your say-so. Press "Check for app update" to check once, or turn on "Auto check on app launch" to give Keepsake permission to check each time it starts. It is off until you turn it on, and you can turn it off again at any time. Your chats are never sent anywhere.`

var whyWords = []string{
	"Why Keepsake is so careful",
	"These are real conversations with real people. They trusted you with their words, often privately, and they can't speak up about where those words go.",
	"That's why Keepsake has no AI search. An online AI would mean sending pieces of your chats to another company. Keepsake searches them right here on your computer instead. It may not guess what you meant, but it doesn't share their words either.",
	"Keeping them safe is partly up to you, too. Keepsake's saved copies are not encrypted, so look after your computer and your backups.",
}

// TestWelcomePromise (v0.21.1): step 1 says plainly what Keepsake does and
// does not do, in two cards with a tick or a cross. Since v0.99.9 the
// first ends with the agreed sentence about going online, the same in
// About and README, and "Why no AI?" folds out under them, the same in
// About and README too. The old "never connects to the internet"
// line is gone everywhere, and every word in the cards reads clearly in
// every look.
func TestWelcomePromise(t *testing.T) {
	html := page(t, "index.html")
	step := between(t, html, `<div id="welcome-step-1"`, `<div id="welcome-step-2"`)
	inOrder(t, step, `id="welcome-headline"`, `class="welcome-lede"`, `id="welcome-promise" class="welcome-promise"`,
		`<p id="welcome-does-h" class="eyebrow welcome-peyebrow">What Keepsake does</p>`, `<ul id="welcome-does" class="welcome-marks">`,
		`<p id="welcome-doesnt-h" class="eyebrow welcome-peyebrow">What Keepsake doesn't do</p>`, `<ul id="welcome-doesnt" class="welcome-marks">`)
	inOrder(t, step, `<ul id="welcome-does"`, `<p id="welcome-online" class="welcome-online">`+onlineWords+`</p>`, `<ul id="welcome-doesnt"`,
		`<details id="welcome-why" class="help-box welcome-why">`, "<summary>Why no AI?</summary>")
	about := between(t, html, `<div id="panel-about"`, `<footer class="foot"`)
	inOrder(t, about, `<p id="app-online">`+onlineWords+`</p>`, `<b>It goes online only for its own updates, and only if you say so.</b> `+onlineWords, `<details id="why-no-ai"`)
	b, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	readme := string(b)
	if !strings.Contains(readme, onlineWords) {
		t.Error("README does not say the same about going online")
	}
	for _, line := range whyWords {
		if !strings.Contains(step, line) || !strings.Contains(between(t, about, `<details id="why-no-ai"`, "</details>"), line) || !strings.Contains(readme, line) {
			t.Errorf("Why no AI? lacks %q in the guide, About or README", line)
		}
	}
	// No section inside the guide: the self-test and the Windows script
	// read the guide up to its first </section>.
	if strings.Contains(step, "<section") {
		t.Error("step 1 has a section inside the guide's own")
	}
	does := between(t, step, `<ul id="welcome-does"`, "</ul>")
	doesnt := between(t, step, `<ul id="welcome-doesnt"`, "</ul>")
	if n, m := strings.Count(does, "<li>"), strings.Count(doesnt, "<li>"); n != 6 || m != 4 {
		t.Errorf("the cards have %d and %d lines, want 6 and 4", n, m)
	}
	for _, f := range []string{"index.html", "app.js", "settings.js", "welcome.js", "travel.js", "picker.js"} {
		low := strings.ToLower(page(t, f))
		for _, old := range []string{"connects to the internet", "connect to the internet"} {
			if strings.Contains(low, old) {
				t.Errorf("%s still says %q", f, old)
			}
		}
	}
	for f, src := range map[string]string{"index.html": html, "README.md": readme} {
		if low := strings.ToLower(src); strings.Contains(low, "does not go online") || strings.Contains(low, "no network calls") {
			t.Errorf("%s still says Keepsake never goes online", f)
		}
	}
	css := page(t, "app.css")
	for _, want := range []string{
		".welcome-promise {\n  display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 270px), 1fr));",
		"background: var(--bg2); }",
		`.welcome-pcard-does .welcome-marks li::before { content: "\2713"; content: "\2713" / ""; color: var(--rose); }`,
		`.welcome-pcard-not .welcome-marks li::before { content: "\2715"; content: "\2715" / ""; color: var(--pink); }`,
	} {
		if !strings.Contains(css, want) {
			t.Errorf("app.css lacks %q", want)
		}
	}
	if strings.Contains(css, "welcome-never") {
		t.Error("the removed never line is still styled")
	}
	lowest := 99.0
	for _, l := range looks {
		v := lookVars(t, css, l.from)
		pg := rgb(t, v["bg"], [3]float64{})
		card := rgb(t, v["bg2"], pg)
		for name, want := range map[string]struct {
			v   string
			min float64
		}{
			"lines": {"text", 4.5}, "label (does)": {"rose", 4.5}, "label (doesn't)": {"pink", 4.5},
			"tick": {"rose", 3}, "cross": {"pink", 3},
		} {
			r := contrast(rgb(t, v[want.v], card), card)
			lowest = math.Min(lowest, r)
			t.Logf("%s %-16s %5.2f:1", l.name, name, r)
			if r < want.min {
				t.Errorf("%s: the cards' %s are %.2f:1, want at least %.1f:1", l.name, name, r, want.min)
			}
		}
	}
	t.Logf("lowest: %.2f:1", lowest)
}

// outgoing is every way Go code here could go online.
var outgoing = regexp.MustCompile(`http\.(Get|Post|Head|PostForm|NewRequest|NewRequestWithContext|DefaultClient|DefaultTransport)\b|http\.(Client|Transport)\{|net\.Dial|tls\.Dial|net\.Resolve|net\.Lookup|LookupHost`)

// TestOnlyAppCheckGoesOnline (v0.99.9, TestDoesNotGoOnline before) keeps
// "Keepsake only goes online to check for a new version of the app" true:
// no Go code that ships (tests and the self-test, which talks only to its
// own local servers, aside) makes an outgoing network call, except
// internal/appcheck, which knows one fixed repository, and the
// single-instance check, which only ever talks to 127.0.0.1. The page's
// own scripts can reach nothing but Keepsake: its Content-Security-Policy
// says so.
func TestOnlyAppCheckGoesOnline(t *testing.T) {
	root := filepath.Join("..", "..")
	online, switched, checks := 0, 0, 0
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel == "internal/selftest" || rel == "dist" || rel == "build" || rel == "testdata" || strings.HasPrefix(d.Name(), ".") && rel != "." {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		src := string(b)
		for _, m := range outgoing.FindAllString(src, -1) {
			if rel == "internal/instance/instance.go" && strings.Contains(src, `"http://127.0.0.1:"`) {
				continue
			}
			if rel == "internal/appcheck/appcheck.go" {
				online++
				continue
			}
			t.Errorf("%s makes an outgoing call (%s): only internal/appcheck may go online", rel, m)
		}
		if strings.HasPrefix(rel, "internal/appcheck/") {
			for _, m := range regexp.MustCompile(`"https?://[^"]*`).FindAllString(src, -1) {
				if m != `"https://api.github.com/repos/` && m != `"https://github.com/` && m != `"http://` {
					t.Errorf("%s knows another address: %s", rel, m)
				}
			}
		}
		// The real checker is made in one place, and the switch is set in
		// one place: by the user's click.
		checks += strings.Count(src, "appcheck.New()")
		if n := strings.Count(src, "AppCheckAuto = ") + strings.Count(src, "AppCheckAuto:"); n > 0 {
			switched += n
			if rel != "internal/app/appcheck.go" {
				t.Errorf("%s sets Auto check on app launch", rel)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if online == 0 || switched != 1 || checks != 1 {
		t.Errorf("%d calls in appcheck, the switch set in %d places, the checker made in %d", online, switched, checks)
	}
	js := page(t, "settings.js")
	if strings.Count(js, "saveAppAuto(") != 2 || !strings.Contains(js, `$("app-auto").addEventListener("change", (e) => saveAppAuto(e.target.checked));`) {
		t.Error("something other than the switch itself turns Auto check on app launch on")
	}
	for _, f := range []string{"app.js", "welcome.js", "picker.js", "travel.js"} {
		if strings.Contains(page(t, f), "/api/appcheck") {
			t.Errorf("%s asks for a check", f)
		}
	}
}
