package selftest

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/parcel"
	"keepsake/internal/reset"
	"keepsake/internal/server"
	"keepsake/internal/settings"
)

// parcelSteps checks the parcel drop (v1.2.0) between two made-up computers,
// each with an archive, a settings folder and chat logs of its own, through
// the local server as the page does it: off until a folder is picked, a new
// computer asked about first, everything there after a yes, the drop-off and
// its splash when Keepsake closes, and Delete everything.
func (r *run) parcelSteps() {
	root := filepath.Join(r.dir, "parcels")
	box := filepath.Join(root, "drop-off")
	os.MkdirAll(box, 0o755)
	open := func(name, chat, text string) (*web, app.Config) {
		dir := filepath.Join(root, name)
		logs := filepath.Join(dir, "logs")
		os.MkdirAll(filepath.Join(logs, "ivo_lark"), 0o755)
		p := filepath.Join(logs, "ivo_lark", chat+".txt")
		os.WriteFile(p, []byte("[2026/05/01 10:00]  "+chat+": "+text+"\n"), 0o644)
		r.settle(p)
		cfg := app.Config{LogRoots: []string{logs}, DataDir: filepath.Join(dir, "archive"), StateDir: filepath.Join(dir, "state"),
			DefaultDataDir: filepath.Join(dir, "archive"), DefaultLogRoots: []string{logs}, Settings: settings.Settings{AutoUpdate: "off"}}
		w, err := serve(cfg)
		if err != nil {
			r.check("open a computer for the parcel drop", false, "%v", err)
			return nil, cfg
		}
		w.a.StartUpdate(true)
		w.idle()
		return w, cfg
	}
	one, cfg1 := open("first", "Mira Quell", "velvetlamp by the door")
	if one == nil {
		return
	}
	defer one.close()
	two, cfg2 := open("second", "Orrin Vale", "copperkite over the bay")
	if two == nil {
		return
	}
	defer two.close()
	logs1, logs2 := tree(cfg1.LogRoots[0]), tree(cfg2.LogRoots[0])

	var st app.Status
	one.get("/api/status", &st)
	off := st.Parcels == nil && one.post("/api/parcels/sync", map[string]any{}, nil) != http.StatusOK
	empty, _ := os.ReadDir(box)
	inside := one.post("/api/parcels/folder", map[string]any{"path": cfg1.DataDir, "allowCloud": true}, nil)
	r.check("the parcel drop is off until a folder is picked, never inside the archive", off && len(empty) == 0 && inside != http.StatusOK,
		"off at first: %v; the archive as drop-off folder refused: %v", off, inside != http.StatusOK)

	// The question whether to set it up (v1.2.1): once, by the box for
	// someone who had Keepsake, or by the guide's step 6, where Set it up
	// opens the folder setup under the question (v1.2.2).
	var g app.WelcomeView
	one.get("/api/welcome", &g)
	asks := st.AskParcels && g.AskParcels
	saved := one.post("/api/parcels/asked", map[string]any{}, nil) == http.StatusOK
	st = app.Status{}
	one.get("/api/status", &st)
	kept, _ := settings.Load(cfg1.StateDir)
	ajs, _ := server.WebFile("app.js")
	wjs, _ := server.WebFile("welcome.js")
	offer, ask := body(ajs, "function offerParcels() {"), body(ajs, "function openParcelAsk() {")
	boxOK := strings.Contains(offer, "if (parcelAskShown || ") && strings.Contains(offer, "if (quietNow()) openParcelAsk();") &&
		strings.Index(ask, "parcelAskShown = true;") > 0 && strings.Index(ask, "parcelAskShown = true;") < strings.Index(ask, "d.onclose") &&
		strings.Contains(ajs, `place: "#settings/storage/parcels"`) && !strings.Contains(wjs, "PARCEL_ASK") && strings.Contains(wjs, `location.hash = "#search";`)
	r.check("the parcel drop is asked about once", asks && saved && !st.AskParcels && kept.ParcelAsked && boxOK,
		"asked at first %v; answered, saved and not asked again %v; the box waits for a quiet moment and Set it up opens its settings, the guide ends on the chats %v", asks, saved && !st.AskParcels && kept.ParcelAsked, boxOK)

	pick := func(w *web) bool {
		var got struct{ Saved, Started bool }
		code := w.post("/api/parcels/folder", map[string]any{"path": box}, &got)
		w.idle()
		return code == http.StatusOK && got.Saved && got.Started
	}
	picked := pick(one) && pick(two)
	var s2 app.Status
	two.get("/api/status", &s2)
	asked := s2.Parcels != nil && len(s2.Parcels.Computers) == 1 && s2.Parcels.Computers[0].Status == parcel.Ask
	before := r.count(two, "velvetlamp")
	var ans struct{ OK, Started bool }
	if asked {
		two.post("/api/parcels/answer", map[string]any{"id": s2.Parcels.Computers[0].ID, "yes": true}, &ans)
		two.idle()
	}
	two.get("/api/status", &s2)
	came := s2.Parcels != nil && s2.Parcels.Arrived != nil && s2.Parcels.Arrived.Lines == 1 && s2.Parcels.Arrived.Chats == 1
	after := r.count(two, "velvetlamp")
	r.check("a new computer's parcel is picked up only after a yes", picked && asked && before == 0 && after == 1 && came,
		"asked first: %v; %s before, %s after the yes; the counts say so: %v", asked, plural(before, "line"), plural(after, "line"), came)

	// Something new, then Quit: the splash's steps, and the parcel there.
	one.post("/api/sorting", map[string]any{"action": "move", "key": "mira quell", "to": "hidden"}, nil)
	closed := make(chan struct{})
	one.srv.OnClose = func() bool { return one.a.BeginClose(func() { close(closed) }, nil) }
	one.srv.OnQuit = func() {}
	var quit struct{ OK, Parcel bool }
	one.post("/api/quit", map[string]any{}, &quit)
	ended := false
	select {
	case <-closed:
		ended = true
	case <-time.After(time.Minute):
	}
	var cl app.ClosingState
	one.get("/api/closing?n=0", &cl)
	two.post("/api/parcels/sync", map[string]any{}, nil)
	two.idle()
	two.get("/api/status", &s2)
	yours := s2.Parcels != nil && s2.Parcels.Arrived != nil && s2.Parcels.Arrived.Yours
	r.check("closing drops off what is new, and the other computer has it", quit.Parcel && ended && cl.Phase == "landed" && yours,
		"held for the parcel: %v; landed: %v; the sorting arrived on the other computer: %v", quit.Parcel, cl.Phase == "landed", yours)

	boxed := tree(box)
	job := two.a.StartReset(reset.Everything, "Delete")
	two.idle()
	left := len(tree(cfg2.DataDir))
	pick(two)
	back := r.count(two, "velvetlamp")
	r.check("Delete everything leaves the parcels, and nothing comes back by itself", job == nil && left == 0 && back == 0 && len(boxed) > 0 && holds(tree(box), boxed),
		"%s left in the archive; %s back after picking the folder again; the parcels as they were", plural(left, "file"), plural(back, "line"))
	r.check("the parcel drop only read the chat logs", same(logs1, tree(cfg1.LogRoots[0])) && same(logs2, tree(cfg2.LogRoots[0])), "both computers' logs as they were")

	r.parcelGuideStep(root, cfg1.LogRoots[0])

	page := r.served("parcels")
	sjs, _ := server.WebFile("settings.js")
	words := strings.Contains(ajs, `dropping: "Creating your parcel drop… please wait for it to land",`) && strings.Contains(ajs, `skip: "Skip for now",`) &&
		strings.Contains(ajs, "may still be uploading after this closes")
	warned := strings.Contains(between(page, `id="sec-parcels"`, "\n    </section>"), "In a cloud folder, your chats are in that cloud.") && strings.Contains(sjs, "PARCEL_CLOUD.says(service)") &&
		strings.Contains(sjs, "await parcelCloudOK(r.cloud)") && strings.Contains(wjs, "await parcelCloudOK(r.cloud)") && strings.Contains(wjs, `$("parcels-cloud").cloneNode(true)`)
	r.check("the closing splash and the cloud warning have their words", words && warned && strings.Contains(page, `<dialog id="closing" role="alertdialog"`),
		"the splash, its small print and Skip for now: %v; the warning before a folder is picked, and again for a cloud folder: %v", words, warned)
}

// parcelGuideStep checks the folder setup in the first-run guide (v1.2.2),
// then that Reset settings, with the archive in its default place, does not
// bring the question back at the next start, which reads the settings file.
func (r *run) parcelGuideStep(root, logs string) {
	dir, box := filepath.Join(root, "third"), filepath.Join(root, "third drop-off")
	os.MkdirAll(box, 0o755)
	cfg := app.Config{LogRoots: []string{logs}, DefaultLogRoots: []string{logs}, DataDir: filepath.Join(dir, "archive"), DefaultDataDir: filepath.Join(dir, "archive"),
		StateDir: filepath.Join(dir, "state"), Settings: settings.Settings{AutoUpdate: "off"}, Welcome: true, Locked: map[string]string{"logs": "-logs"}}
	w, err := serve(cfg)
	if err != nil {
		r.check("open a fresh install for the parcel drop", false, "%v", err)
		return
	}
	var chk app.FolderCheck
	looked := w.post("/api/welcome", map[string]string{"action": "parcels", "path": box}, &chk) == http.StatusOK && chk.Path == box
	refused := w.post("/api/welcome", map[string]string{"action": "parcels", "path": cfg.DataDir}, nil) != http.StatusOK
	nothing := len(tree(box)) == 0
	code := w.post("/api/welcome/start", map[string]any{"picks": []any{}, "parcelAsked": true, "parcelDir": box, "parcelCloudOK": true}, nil)
	w.idle()
	var st app.Status
	w.get("/api/status", &st)
	dropped := code == http.StatusOK && st.Parcels != nil && st.Parcels.Folder == box && st.Parcels.LastDrop != nil && len(tree(box)) > 0
	r.check("the guide sets the drop-off folder up", looked && refused && nothing && dropped && !st.AskParcels,
		"the folder looked at %v, the archive refused %v, nothing made before Start %v; the first parcel dropped off after it %v", looked, refused, nothing, dropped)

	done := w.a.StartReset(reset.Settings, "Delete") == nil
	w.idle()
	w.close()
	kept, err := settings.Load(cfg.StateDir)
	cfg.Settings, cfg.Welcome = kept, false
	again, oerr := app.Open(cfg)
	if oerr != nil {
		r.check("open Keepsake after Reset settings", false, "%v", oerr)
		return
	}
	defer again.Close()
	st, _ = again.Status()
	r.check("Reset settings does not bring the parcel drop's question back", done && err == nil && kept.ParcelAsked && kept.ParcelDir == "" && !st.AskParcels,
		"started again from the settings on disk: asked before %v, the folder forgotten %v, asked again %v", kept.ParcelAsked, kept.ParcelDir == "", st.AskParcels)
}

// holds says whether every file of want is in got, the same.
func holds(got, want map[string]string) bool {
	for k, v := range want {
		if got[k] != v {
			return false
		}
	}
	return true
}
