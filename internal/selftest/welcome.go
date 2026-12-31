package selftest

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"keepsake/internal/app"
	"keepsake/internal/server"
	"keepsake/internal/settings"
)

// welcomeSteps checks the first-run Welcome guide (v0.21.1) on made-up
// folders: it shows on an empty state folder only (an existing install
// never sees it; -welcome forces it), nothing is read or written outside
// Keepsake's own folders before Start, the page has its seven steps with
// Back and Skip, the honest words come before the avatar ticks, unticked
// avatars are saved OFF with no Change History entry, and one avatar found
// gets the single confirm.
func (r *run) welcomeSteps() bool {
	root := filepath.Join(r.dir, "welcome")
	base := filepath.Join(root, "base")
	for rel, text := range map[string]string{
		"Firestorm_x64/wren_holloway/Cobalt Quill.txt":  "[2026/11/10 20:00]  Cobalt Quill: a lantern by the quay\n",
		"Firestorm_x64/orla_penhallow/Rowan Ellery.txt": "[2026/11/10 21:00]  Rowan Ellery: a teapot for two\n",
	} {
		p := filepath.Join(base, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
		r.settle(p)
	}
	data, state := filepath.Join(root, "Documents", "Keepsake"), filepath.Join(root, "state")
	w, err := serve(app.Config{DataDir: data, DefaultDataDir: data, StateDir: state, ViewerBases: []string{base}, Welcome: true,
		Locked: map[string]string{}})
	if err != nil {
		return r.check("open a fresh install", false, "%v", err)
	}
	defer w.close()

	// 1. A fresh install shows the guide; nothing is read meanwhile.
	var st struct {
		Welcome, WelcomeFresh bool
		Stats                 struct{ Lines int }
		HiddenAvatars         []string
	}
	w.get("/api/status", &st)
	var wv struct{ Show, Fresh, DataFixed bool }
	w.get("/api/welcome", &wv)
	_, avErr := os.Stat(filepath.Join(state, "avatars.json"))
	saved, _ := settings.Load(state)
	files := 0
	filepath.WalkDir(data, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files++
		}
		return nil
	})
	closeRefused := w.post("/api/welcome", map[string]string{"action": "close"}, nil) == http.StatusBadRequest
	// An existing install never sees it; -welcome forces it (not a first
	// setup, and nothing written).
	exState := filepath.Join(root, "existing")
	(settings.Settings{AutoUpdate: "off"}).Save(exState)
	existing := false
	if e, err := app.Open(app.Config{DataDir: filepath.Join(root, "exdata"), StateDir: exState}); err == nil {
		existing = !e.Welcome().Show
		e.Close()
	}
	forced := false
	if f, err := app.Open(app.Config{DataDir: filepath.Join(root, "fdata"), StateDir: filepath.Join(root, "forced"), ForceWelcome: true}); err == nil {
		fw := f.Welcome()
		_, serr := os.Stat(filepath.Join(root, "forced", settings.FileName))
		forced = fw.Show && !fw.Fresh && errors.Is(serr, os.ErrNotExist)
		f.Close()
	}
	if !r.check("the welcome guide on a fresh install only", st.Welcome && st.WelcomeFresh && wv.Show && wv.Fresh && !wv.DataFixed && st.Stats.Lines == 0 &&
		errors.Is(avErr, os.ErrNotExist) && saved.SetupPending && files == 0 && closeRefused && existing && forced,
		"shown on an empty state folder with nothing read (%d lines, %d archive files), kept until Start; an existing install shows none; -welcome forces it", st.Stats.Lines, files) {
		return false
	}

	// 2. The page: seven steps, a progress line, Back, Skip and Start, stable
	// ids with labels, and the words of step 1.
	page, _ := server.WebFile("index.html")
	wjs, _ := server.WebFile("welcome.js")
	sjs, _ := server.WebFile("settings.js")
	ajs, _ := server.WebFile("app.js")
	steps := 0
	for i := 1; i <= 7; i++ {
		if strings.Contains(page, `id="welcome-step-`+string(rune('0'+i))+`" class="welcome-step" data-step="`+string(rune('0'+i))+`"`) {
			steps++
		}
	}
	// Every button in the guide has an id and an aria-label.
	guide := page[strings.Index(page, `<section id="view-welcome"`):]
	guide = guide[:strings.Index(guide, "</section>")]
	buttons := regexp.MustCompile(`<button [^>]*>`).FindAllString(guide, -1)
	labelled := 0
	for _, b := range buttons {
		if strings.Contains(b, ` id="welcome-`) && strings.Contains(b, ` aria-label="`) {
			labelled++
		}
	}
	parts := 0
	for _, ok := range []bool{
		strings.Contains(page, `<script src="/welcome.js" defer></script>`), strings.Contains(page, `id="welcome-progress"`),
		strings.Contains(wjs, `"Step " + (at + 1) + " of " + USED.length`), strings.Contains(wjs, `$("welcome-back").addEventListener("click", () => go(-1));`),
		strings.Contains(wjs, `$("welcome-skip").addEventListener("click", skipStep);`), strings.Contains(wjs, `"/api/welcome/start"`),
		strings.Contains(page, "Our grimlins are brilliant at finding what you saved. They can't find what was never there."),
		strings.Contains(page, `<div id="welcome-promise" class="welcome-promise">`) && !strings.Contains(page, `id="welcome-never"`),
		strings.Contains(page, `id="run-setup"`) && strings.Contains(sjs, `$("run-setup").addEventListener("click", () => openWelcome(true));`),
		strings.Contains(sjs, "offerSetup();") && strings.Contains(sjs, `"Run setup again?"`),
		strings.Contains(ajs, "window.welcomeWanted = true") && strings.Contains(wjs, "if (window.welcomeWanted) openWelcome(false);"),
		!strings.Contains(wjs, "innerHTML"),
	} {
		if ok {
			parts++
		}
	}
	r.check("the welcome guide's steps and parts", steps == 7 && parts == 12 && labelled == len(buttons) && len(buttons) >= 10,
		"%d of 7 steps, %d of 12 parts, %d of %d buttons with an id and a label", steps, parts, labelled, len(buttons))

	// 3. The honest words come before the avatar ticks: since v0.22.2
	// the ticks are the picker's (step 2), so its warning comes before its
	// rows; the other computers note is in step 2, and step 4 is empty.
	pjs, _ := server.WebFile("picker.js")
	ds := body(pjs, "function drawStep(")
	iw, ia := strings.Index(ds, `avatarWarnBox("vp-warn", "short")`), strings.Index(ds, "pickerRows(st, vp.ticks[id]")
	ip, ic := strings.Index(page, `id="welcome-picker"`), strings.Index(page, `id="welcome-computers"`)
	r.check("the honest words before the avatar ticks", iw >= 0 && iw < ia && ip >= 0 && ip < ic &&
		strings.Contains(page, "<b>Chats from other computers are not read unless you add them.</b>") &&
		strings.Contains(page, `<div id="welcome-step-4" class="welcome-step" data-step="4" hidden></div>`) &&
		strings.Contains(wjs, "const stepUsed = (n) => n !== 4 && (n !== 6 || !!(wz.view && wz.view.askParcels));") && !strings.Contains(page, `id="welcome-avatars"`),
		"the cannot-be-undone words, then the picker's ticks, then the other computers note; the old avatar step not asked")

	// 4. Start: unticked avatars saved OFF, no Change History entry; the
	// ticked one read.
	var vv struct {
		Viewers []struct {
			ID      string
			Avatars []struct{ Name string }
		}
	}
	w.get("/api/viewers?look=1", &vv)
	// Every avatar unticked: refused before anything is saved.
	allOff := w.post("/api/welcome/start", map[string]any{"viewers": []string{"firestorm_x64"}, "off": []string{"orla_penhallow", "wren_holloway"}, "theme": "plum"}, nil)
	kept, _ := settings.Load(state)
	refused := allOff == http.StatusBadRequest && kept.SetupPending && kept.Theme != "plum"
	var res struct{ On, Off, Folders int }
	code := w.post("/api/welcome/start", map[string]any{"viewers": []string{"firestorm_x64"}, "off": []string{"orla_penhallow"}, "theme": "katara"}, &res)
	w.idle()
	var hist struct{ Entries []struct{ Store string } }
	w.get("/api/sorting", &hist)
	avEntries := 0
	for _, e := range hist.Entries {
		if e.Store == "avatars" {
			avEntries++
		}
	}
	st = struct {
		Welcome, WelcomeFresh bool
		Stats                 struct{ Lines int }
		HiddenAvatars         []string
	}{}
	w.get("/api/status", &st)
	r.check("unticked avatars saved off, no Change History", code == http.StatusOK && len(vv.Viewers) == 1 && len(vv.Viewers[0].Avatars) == 2 &&
		refused && res.On == 1 && res.Off == 1 && avEntries == 0 && len(st.HiddenAvatars) == 1 && r.count(w, "lantern") == 1 && r.count(w, "teapot") == 0 && !st.Welcome,
		"every avatar off refused with nothing saved; Start read %d avatar and kept %d off, %d Change History entries; the guide closed", res.On, res.Off, avEntries)

	// 5. One avatar found (v0.22.2): its viewer's row in the picker is
	// ticked with its counts, and its step lists that one avatar, ticked.
	one := filepath.Join(root, "one base")
	p := filepath.Join(one, "Firestorm_x64", "nell_quarry", "Juno Brightwell.txt")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("[2026/11/12 10:00]  Juno Brightwell: marmalade\n"), 0o644)
	oneOK := false
	if o, err := serve(app.Config{DataDir: filepath.Join(root, "odata"), StateDir: filepath.Join(root, "ostate"), ViewerBases: []string{one}, Welcome: true}); err == nil {
		var pv app.PickerView
		o.get("/api/picker?look=1", &pv)
		var ps app.PickStep
		o.post("/api/picker/look", map[string]string{"viewer": "firestorm"}, &ps)
		fsOK := false
		for _, v := range pv.Viewers {
			if v.ID == "firestorm" {
				fsOK = v.Found && v.Avatars == 1 && v.Files == 1
			}
		}
		oneOK = len(pv.Viewers) == 4 && fsOK && len(ps.Rows) == 1 && ps.Rows[0].Label == "nell_quarry" && ps.Rows[0].Ticked
		o.close()
	}
	return r.check("one avatar found: its viewer ticked with its counts", oneOK && strings.Contains(pjs, `"found: " + who + ", " + n(v.files, "chat file", "chat files")`),
		"Firestorm found: 1 avatar, 1 chat file, ticked; its step lists that avatar, ticked")
}
