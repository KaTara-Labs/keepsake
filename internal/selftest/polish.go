package selftest

import (
	"html"
	"path/filepath"
	"regexp"
	"strings"

	"keepsake/internal/app"
	"keepsake/internal/brand"
	"keepsake/internal/server"
	"keepsake/internal/settings"
)

// welcomePolishSteps checks the Welcome guide fixes made on v0.21.1 before
// it was merged, from a run in the real window: the look picked in step
// 5 stays while the guide is open, and the guide greets with the brand
// folder's name and pictures in the website's style, with nothing branded
// written into the page or its script.
func (r *run) welcomePolishSteps() bool {
	page, _ := server.WebFile("index.html")
	ajs, _ := server.WebFile("app.js")
	sjs, _ := server.WebFile("settings.js")
	tjs, _ := server.WebFile("travel.js")
	wjs, _ := server.WebFile("welcome.js")
	css, _ := server.WebFile("app.css")

	// 1. A look picked in the guide stays. On a fresh install the saved
	// look (what /api/status and /api/settings send) is not the preview,
	// which is the case that went wrong: each status refresh and each
	// Settings load put the saved look back over a just-picked Plum or
	// Rose. Both now go through applySavedLook, which keeps the held
	// preview (with the text size as it is) while the guide is open; the
	// guide holds its look and lets it go at the end, with the saved look
	// back unless Start saved the new one; and nothing else puts a look on
	// the page.
	root := filepath.Join(r.dir, "polish")
	w, err := serve(app.Config{DataDir: filepath.Join(root, "archive"), StateDir: filepath.Join(root, "state"),
		Settings: settings.Settings{AutoUpdate: "off"}, ViewerBases: []string{filepath.Join(root, "no viewers")}, Welcome: true})
	if err != nil {
		return r.check("open the guide's look archive", false, "%v", err)
	}
	var st struct {
		Welcome bool
		Theme   string
	}
	w.get("/api/status", &st)
	w.close()
	saved := st.Theme
	if saved == "" {
		saved = "katara"
	}
	refresh := body(ajs, "async function refreshStatus(")
	parts := body(sjs, "function settingsParts(")
	held := body(sjs, "function applySavedLook(")
	release := body(sjs, "function releaseLook(")
	open := body(wjs, "async function openWelcome(")
	closing := body(wjs, "function closeWelcome(")
	skip := body(wjs, "function skipStep(")
	pathOK := 0
	for _, ok := range []bool{
		strings.Contains(refresh, "applySavedLook(st.theme, st.textSize);") && !strings.Contains(refresh, "applyLook("),
		strings.Contains(parts, "() => applySavedLook(v.theme, v.textSize),") && !strings.Contains(parts, "applyLook("),
		strings.Contains(held, "if (lookHeld) {") && strings.Contains(held, "applyLook(lookHeld.theme, lookNow.text);\n    return;"),
		strings.Contains(release, "applyLook(started ? held.theme : held.saved.theme, lookNow.text);"),
		strings.Contains(open, "holdLook(lookNow.theme);") && strings.Contains(closing, "releaseLook(saved);"),
		strings.Contains(wjs, `b.addEventListener("click", () => { wz.theme = b.dataset.v; holdLook(wz.theme); renderLooks(); });`) &&
			strings.Contains(skip, "holdLook(wz.theme);"),
		// Only settings.js puts a look on the page; the text size keys and
		// the other settings save the saved theme, never the preview.
		!strings.Contains(ajs, "applyLook(") && !strings.Contains(tjs, "applyLook(") && !strings.Contains(wjs, "applyLook("),
		strings.Contains(sjs, "if (set.view) savePrefs(lookSaved().theme, next);") && !strings.Contains(sjs, "textSize: lookNow.text, theme: lookNow.theme"),
	} {
		if ok {
			pathOK++
		}
	}
	lookOK := r.check("a look picked in the guide stays while it is open", st.Welcome && saved != "plum" && saved != "light" && pathOK == 8,
		"a fresh install opens the guide %v with the saved look not Plum or Rose (%v); the way back to the saved look %d of 8 (status refresh and Settings keep the guide's preview, the guide holds it and lets it go, nothing else sets a look)",
		st.Welcome, saved != "plum" && saved != "light", pathOK)

	// 2. The guide is branded only from the brand folder: its picture and
	// mark are the brand's art and logo, its name and company are filled
	// in by the server from brand.json (the served page carries them and
	// no {{word}} is left), and neither the guide's part of the page nor
	// welcome.js names KaTara Labs, except the look of that name in the
	// look picker. Step 1 has one clear button, the title's focus mark is
	// quiet, and the fade is off with reduced motion.
	in := brand.Get()
	guide := ""
	if i := strings.Index(page, `<section id="view-welcome"`); i >= 0 {
		guide = page[i:]
		guide = guide[:strings.Index(guide, "</section>")]
	}
	picker := regexp.MustCompile(`(?s)<div role="group" aria-label="Look" class="segs" id="welcome-looks">.*?</div>`)
	named := strings.Count(picker.ReplaceAllString(guide, ""), "KaTara") +
		strings.Count(strings.ReplaceAll(wjs, `katara: "KaTara Labs"`, ""), "KaTara")
	w2, err := serve(app.Config{DataDir: filepath.Join(root, "archive2"), StateDir: filepath.Join(root, "state2"),
		Settings: settings.Settings{AutoUpdate: "off"}, ViewerBases: []string{filepath.Join(root, "no viewers")}, Welcome: true})
	served := ""
	if err == nil {
		w2.get("/", &served)
		w2.close()
	}
	brandOK := 0
	for _, ok := range []bool{
		strings.Contains(guide, `<img class="welcome-art" src="/brand/art.png" width="240" height="240" alt="{{artAlt}}">`),
		strings.Contains(guide, `<img class="welcome-mark" src="/brand/art.png"`), // the round seal since v0.22.0
		strings.Contains(guide, `>Welcome to {{shortName}}</h1>`) && strings.Contains(guide, `<p class="welcome-by">by {{company}}</p>`),
		strings.Contains(served, `<p class="welcome-by">by `+html.EscapeString(in.Company)+`</p>`) &&
			strings.Contains(served, `alt="`+html.EscapeString(in.ArtAlt)+`"`) && !strings.Contains(served, "{{"),
		named == 0,
		strings.Contains(wjs, `$("welcome-next").textContent = n === 1 ? "Let's begin" : "Next";`) &&
			strings.Contains(guide, `id="welcome-skip" class="link welcome-quiet"`),
		strings.Contains(css, ".welcome .page-title:focus-visible {\n  outline: none;"),
		strings.Contains(css, "@media (prefers-reduced-motion: reduce) {\n  .welcome-fade .welcome-step:not([hidden]),"),
	} {
		if ok {
			brandOK++
		}
	}
	return r.check("the guide greets with the brand folder's name and pictures", err == nil && brandOK == 8,
		"%d of 8 (the brand's art and mark, its name and company filled in by the server, %s naming the company outside the look picker, one clear button on step 1, a quiet focus mark, no fade with reduced motion); official pictures %v",
		brandOK, plural(named, "line"), brand.Official) && lookOK
}
