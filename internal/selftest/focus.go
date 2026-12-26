package selftest

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"keepsake/internal/app"
	"keepsake/internal/server"
	"keepsake/internal/settings"
)

// focusSteps checks v0.23.4's two keyboard-focus fixes. (284) More about
// avatars, the Export window's About saving part of a chat and the bell's
// date styles help each end with the keyboard on their Help box's summary,
// after the window or bell panel has closed (which would otherwise leave
// it on the page itself). (285) After a Settings rename, and after Back to
// the original name, the keyboard is back on THAT avatar's Rename button,
// found by the avatar's own name: the list re-sorts by shown name, so the
// row number in the button's id may now belong to another avatar. Made-up
// files only, in the self-test's own folder.
func (r *run) focusSteps() bool {
	root := filepath.Join(r.dir, "focus")
	logs := filepath.Join(root, "logs")
	for _, f := range []struct{ p, text string }{
		{filepath.Join(logs, "orla_penhallow", "Rowan Ellery.txt"), "[2026/12/10 11:00]  Rowan Ellery: the harbour lantern\n"},
		{filepath.Join(logs, "wren_holloway", "Cobalt Quill.txt"), "[2026/12/10 10:00]  Cobalt Quill: the teapot is on\n"},
	} {
		os.MkdirAll(filepath.Dir(f.p), 0o755)
		os.WriteFile(f.p, []byte(f.text), 0o644)
		r.settle(f.p)
	}
	data, state := filepath.Join(root, "archive"), filepath.Join(root, "state")
	cfg := app.Config{LogRoots: []string{logs}, DataDir: data, DefaultDataDir: data, StateDir: state, Locked: map[string]string{},
		ViewerBases: []string{filepath.Join(root, "no viewers")},
		Settings:    settings.Settings{AutoUpdate: "off", LogRoots: []string{logs}, LogRootsChosen: true}}
	w, err := serve(cfg)
	if err != nil {
		return r.check("open an install for the focus fixes", false, "%v", err)
	}
	defer w.close()
	w.post("/api/update", map[string]any{}, nil)
	w.idle()
	page, _ := server.WebFile("index.html")
	ajs, _ := server.WebFile("app.js")
	sjs, _ := server.WebFile("settings.js")
	osf := body(sjs, "function openSectionFor(target, how) {")

	// 284. Each Help link ends on its Help box's summary. The three boxes
	// are folding Help boxes with a summary; each link asks the helper for
	// focus once Settings is on screen: a moment after its window or the
	// bell panel closed (which hands focus back, or drops it on the page),
	// and, from Search, after the address change has shown Settings.
	boxes := 0
	for _, id := range []string{"avatars-help", "export-help", "format-help"} {
		if strings.Contains(page, `<details id="`+id+`" class="help-box card-box">`) && strings.Contains(between(page, `<details id="`+id+`"`, "</details>"), "<summary") {
			boxes++
		}
	}
	fmtHelp := body(sjs, "function showFormatHelp(id) {")
	shown := body(sjs, "function whenSettingsShown(go) {")
	exportLink := between(ajs, `$("export-help-link").addEventListener("click", () => {`, "});")
	bellDates := strings.Contains(ajs, `run: () => { closeBell(false); if (window.showFormatHelp) showFormatHelp("format-dates"); } }`)
	helpFocus := boxes == 3 && bellDates &&
		strings.Contains(sjs, `whenSettingsShown(() => openSectionFor("avatars-help", { focus: true }));`) &&
		strings.Index(exportLink, `$("export").close();`) >= 0 && strings.Index(exportLink, `$("export").close();`) < strings.Index(exportLink, `whenSettingsShown(() => openSectionFor("export-help", { focus: true }));`) &&
		strings.Contains(fmtHelp, `const box = t && t.closest("details.help-box");`) && strings.Contains(fmtHelp, "whenSettingsShown(() => {") &&
		strings.Contains(shown, `if (!$("view-settings").hidden) { setTimeout(go, 0); return; }`) &&
		strings.Contains(shown, `window.addEventListener("hashchange", () => setTimeout(go, 0), { once: true });`) &&
		strings.Contains(fmtHelp, `openSectionFor(t, { focus: box ? box.querySelector(":scope > summary") : true });`) &&
		strings.Contains(page, `<li id="format-dates">`) && strings.Contains(between(page, `<details id="format-help"`, "</details>"), `<li id="format-dates">`) &&
		strings.Contains(osf, `const f = how.focus === true ? (t.matches("details") ? t.querySelector(":scope > summary") : t) : how.focus;`) &&
		strings.Contains(osf, "scrollToSection(t);")
	r.check("each Help link ends with focus on its Help box's summary", helpFocus,
		"%d of 3 Help boxes (avatars-help, export-help, format-help) with a summary; More about avatars, About saving part of a chat (after the Export window closes) and the bell's date styles help (after the bell closes, a line inside format-help) put the keyboard on the box's summary once Settings is on screen (a link from Search waits for the address change), the box scrolled clear of the sticky header", boxes)

	// 285. After a rename, focus goes back to that avatar's Rename button
	// even though the list re-sorted. A real rename here moves an avatar
	// from the first row to the second, and Back to the original name
	// moves it back, so its row number does not follow it; the page finds
	// the button by the avatar's own name, which never changes.
	row := func() int {
		var avs app.AvatarsView
		w.get("/api/avatars", &avs)
		for i, a := range avs.Avatars {
			if a.Name == "orla_penhallow" {
				return i
			}
		}
		return -1
	}
	first := row()
	var named, back app.LabelChange
	code1 := w.post("/api/avatars/label", map[string]string{"ref": "orla_penhallow", "label": "Zinnia Harbour", "via": ""}, &named)
	moved := row()
	code2 := w.post("/api/avatars/label", map[string]string{"ref": "orla_penhallow", "label": "", "via": ""}, &back)
	returned := row()
	ral := body(sjs, "function renderAvatarList(v) {")
	rh := body(sjs, "async function renamedHere(r, name) {")
	sameAvatar := code1 == http.StatusOK && code2 == http.StatusOK && named.Label == "Zinnia Harbour" &&
		first == 0 && moved == 1 && returned == 0 &&
		strings.Contains(ral, `const renameId = "av-rename-" + n;`) && strings.Contains(ral, `id: renameId, "data-avatar": a.name,`) &&
		strings.Contains(ral, `"aria-label": NAME_WORDS.renameLabel(label),`) &&
		strings.Contains(ral, `done: (r) => renamedHere(r, a.name) })`) &&
		strings.Contains(rh, "const again = avatarRenameButton(name);") && !strings.Contains(rh, "$(renameId)") &&
		strings.Contains(rh, `if (again && (document.activeElement === document.body || !document.contains(document.activeElement))) again.focus();`) &&
		strings.Contains(body(sjs, "function avatarRenameButton(name) {"), `.find((b) => b.dataset.avatar === name) || null;`)
	return r.check("after a Settings rename, focus is on THAT avatar's Rename button", sameAvatar,
		"renamed, the avatar moved from row %d to row %d, and back to row %d with Back to the original name; the button is found by the avatar's own name (data-avatar), not the row number in av-rename-<n> (ids kept); focus moved only when the redraw lost it, and not at all if the row is gone",
		first+1, moved+1, returned+1)
}
