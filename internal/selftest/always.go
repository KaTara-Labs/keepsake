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

// alwaysSteps checks part D of v0.21.1 on a made-up base: Keepsake looks
// again for viewer folders at "Check for new chats" and when asked
// (Settings, Chats, "Look for viewers again"), never on its own between
// those, and never adds anything by itself.
func (r *run) alwaysSteps() bool {
	root := filepath.Join(r.dir, "always")
	base := filepath.Join(root, "base")
	put := func(rel, text string) {
		p := filepath.Join(base, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
		r.settle(p)
	}
	put("Firestorm_x64/wren_holloway/Cobalt Quill.txt", "[2026/11/10 20:00]  Cobalt Quill: a kite over the dunes\n")
	fs := filepath.Join(base, "Firestorm_x64")
	data := filepath.Join(root, "archive")
	w, err := serve(app.Config{LogRoots: []string{fs}, DataDir: data, DefaultDataDir: data, StateDir: filepath.Join(root, "state"), ViewerBases: []string{base},
		Settings: settings.Settings{AutoUpdate: "off", LogRoots: []string{fs}, LogRootsChosen: true, ViewersSeen: []string{fs}}})
	if err != nil {
		return r.check("open the look-again archive", false, "%v", err)
	}
	defer w.close()
	type status struct {
		NewViewers []struct{ ID string }
		NewAvatars []struct{ Name string }
	}
	look := func() status {
		var st status
		w.get("/api/status", &st)
		return st
	}
	w.post("/api/update", nil, nil)
	w.idle()
	first := look()

	// A viewer folder and an avatar folder that appear later: not seen until
	// Check for new chats, then asked about in the bell, never read.
	put("Firestorm/nell_quarry/Juno Brightwell.txt", "[2026/11/12 10:00]  Juno Brightwell: a saffron bun\n")
	put("Firestorm_x64/orla_penhallow/Rowan Ellery.txt", "[2026/11/12 11:00]  Rowan Ellery: a velvet hat\n")
	between := look()
	w.post("/api/update", nil, nil)
	w.idle()
	checked := look()
	r.check("Check for new chats looks for new viewers", len(first.NewViewers) == 0 && len(between.NewViewers) == 0 && len(checked.NewViewers) == 1 &&
		checked.NewViewers[0].ID == "firestorm" && len(checked.NewAvatars) == 1 && checked.NewAvatars[0].Name == "orla_penhallow" &&
		r.count(w, "kite") == 1 && r.count(w, "saffron") == 0 && r.count(w, "velvet") == 0,
		"nothing new before the Check; after it the new viewer folder and the new avatar wait in the bell, nothing read from either")

	// Look for viewers again: finds what appeared since, adds nothing.
	put("SecondLife/ivy_tamsin/Juno Brightwell.txt", "[2026/11/13 09:00]  Juno Brightwell: a lemon tart\n")
	var v struct {
		Looked  bool
		Found   int
		Viewers []struct {
			ID  string
			New bool
		}
	}
	code := w.post("/api/viewers", nil, nil) // no id: refused
	w.get("/api/viewers?look=1", &v)
	fresh := 0
	for _, x := range v.Viewers {
		if x.New {
			fresh++
		}
	}
	page, _ := server.WebFile("index.html")
	sjs, _ := server.WebFile("settings.js")
	// A run with its own chat folders (-logs) and no -viewers never looks.
	logsOnly := false
	if o, err := serve(app.Config{LogRoots: []string{fs}, DataDir: filepath.Join(root, "odata"), StateDir: filepath.Join(root, "ostate"),
		Settings: settings.Settings{AutoUpdate: "off"}}); err == nil {
		var ov struct {
			Looked bool
			Found  int
		}
		o.get("/api/viewers?look=1", &ov)
		logsOnly = !ov.Looked && ov.Found == 0
		o.close()
	}
	return r.check("Look for viewers again", code == http.StatusBadRequest && v.Looked && v.Found == 3 && fresh == 2 && len(look().NewViewers) == 2 &&
		r.count(w, "lemon") == 0 && logsOnly &&
		strings.Contains(page, `id="viewers-look" class="ghost pill small-btn" aria-label="Look for viewers again"`) &&
		strings.Contains(sjs, `$("viewers-look").addEventListener("click", lookForViewersAgain);`),
		"%d viewer folders found, %d new ones offered in the bell, nothing added; a run with its own chat folders doesn't look", v.Found, fresh)
}
