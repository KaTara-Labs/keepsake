package selftest

import (
	"path/filepath"
	"strings"

	"keepsake/internal/app"
	"keepsake/internal/server"
	"keepsake/internal/settings"
)

// otherSteps checks that Other is the one way to add a folder by hand in
// the viewer picker (v0.99.4): its words, its step that opens Find my chat
// logs myself by itself, and no dead end there.
func (r *run) otherSteps() bool {
	f := lookFiles()
	pjs, _ := server.WebFile("picker.js")

	root := filepath.Join(r.dir, "otherstep")
	w, err := serve(app.Config{DataDir: filepath.Join(root, "archive"), StateDir: filepath.Join(root, "state"), Welcome: true,
		ViewerBases: []string{filepath.Join(root, "no viewers")}, Settings: settings.Settings{AutoUpdate: "off"}})
	if err != nil {
		return r.check("open a fresh install for Other", false, "%v", err)
	}
	defer w.close()
	var pv app.PickerView
	w.get("/api/picker", &pv)
	title := ""
	for _, v := range pv.Viewers {
		if v.ID == app.PickOther && !v.Found {
			title = v.Name
		}
	}
	about := strings.Contains(f.ajs, `otherAbout: "Use this if you have moved where your viewer saves its chat logs.",`) &&
		strings.Contains(body(pjs, "function drawChoose("), "v.id === PICK_OTHER ? HELP_WORDS.otherAbout")
	gone := true
	for _, src := range []string{pjs, f.ajs, f.sjs, f.page} {
		gone = gone && !strings.Contains(src, "somewhere else, let me") && !strings.Contains(src, "vp-elsewhere")
	}
	r.check("Other is the one way to add a folder yourself", title == "Other (another location, or a viewer not listed)" && about && gone,
		"“%s”, with when to use it under it: %v; the old link is gone from every page: %v", title, about, gone)

	// The step: the same window as Settings, opened by itself going
	// forward, and no folder box of its own.
	arrive, step, add := body(pjs, "function arrive("), body(pjs, "function drawOther("), body(pjs, "function addFolder(")
	opens := strings.Contains(arrive, "if (onOther() && !had) addFolder();") && strings.Count(pjs, "arrive();") == 3 &&
		!strings.Contains(body(pjs, "async function back("), "arrive(")
	same := strings.Count(add, "manualOpen(") == 2 && !strings.Contains(step, "vp-path") && !strings.Contains(step, "browse(")
	again := strings.Contains(step, "addedSection(true) || el(\"p\", {}, moreButton(W.otherAdd))") && strings.Contains(body(pjs, "function moreButton("), "addFolder)") &&
		strings.Count(pjs, "addedSection(true)") == 1
	free := strings.Contains(step, `button("vp-next", go, "primary pill", () => next())`) && strings.Contains(step, `button("vp-back", "Back"`) &&
		!strings.Contains(step, "disabled")
	return r.check("Other's step opens the folder window, with no dead end", opens && same && again && free,
		"opened by itself going forward, never by Back or when a folder was added there: %v; the same window as in Settings, no second chooser: %v; Add another folder opens it again, on this step only: %v; Back and Continue always work: %v",
		opens, same, again, free)
}
