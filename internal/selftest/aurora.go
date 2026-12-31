package selftest

import (
	"bytes"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/server"
	"keepsake/internal/settings"
	"keepsake/internal/viewers"
)

// The made-up Aurora account of the Aurora steps (v0.21.2). It is not a
// real avatar's key.
const auroraKeyC = "5c6d7e8f-9a0b-4c1d-8e2f-3a4b5c6d4c3d"

// betaWords is the Beta tag's explanation, word for word as T approved it.
const betaWords = "Beta: as far as we can see, Aurora's chat logs line up with Firestorm's format, so Keepsake should read them just like Firestorm's. We haven't been able to test it on a live Aurora install, so tell us if something looks off."

// auroraFiles are made-up files with the shape of Aurora's: an account
// folder named with a key, holding a monthly IM file whose first line is
// a /me action and a dated nearby chat file, UTF-8 with CRLF line ends,
// no seconds, and wrapped lines starting with one or two spaces; beside
// them the viewer's settings and lists, which are never read as chats.
// The expected lines: 3 in the IM file (the action, two messages with
// their wrapped lines) and 2 in nearby chat.
var auroraFiles = map[string]string{
	"Juno Brightwell-2026-12.txt": "[2026/12/03 09:58] Juno Brightwell waves from the pier\r\n" +
		"[2026/12/03 10:00] Juno Brightwell: the sky over the harbour is green tonight, a long line that\r\n" +
		"  the viewer wrapped onto a second line\r\n" +
		"[2026/12/03 10:01] Sable Marchetti: I can see the borealis from here\r\n" +
		" and a third line with one space\r\n",
	"chat-2026-12-03.txt": "[2026/12/03 10:05] Pell Avery: such a glow\r\n" +
		"  over the whole quay\r\n" +
		"[2026/12/03 10:06] Sable Marchetti: borealis again\r\n",
	"settings.xml":              "<llsd><map><key>quarrystone</key></map></llsd>\r\n",
	"settings_per_account.xml":  "<llsd><map><key>quarrystone</key></map></llsd>\r\n",
	"teleport_history.txt":      "<llsd><array><map><key>quarrystone</key></map></array></llsd>\r\n",
	"typed_locations.txt":       "quarrystone\r\n",
	"search_history.txt":        "quarrystone\r\n",
	"conversation.log":          "[2026/12/03 10:00] quarrystone\r\n",
	".hidden-notes.txt":         "[2026/12/03 10:00] Pell Avery: quarrystone\r\n",
	"favourites-quarrystone.db": "quarrystone\r\n",
}

// auroraSteps checks Aurora read like Firestorm and marked Beta, Name this
// account, the Beta tag everywhere Aurora is named, Find my chat logs
// myself, Help's format section and Travel for an Aurora account
// (v0.21.2). Made-up files only, in the self-test's own folder.
func (r *run) auroraSteps() bool {
	root := filepath.Join(r.dir, "aurora")
	base := filepath.Join(root, "base")
	acc := filepath.Join(base, "Aurora", "AuroraViewer", "config", "accounts")
	for name, text := range auroraFiles {
		p := filepath.Join(acc, auroraKeyC, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err == nil {
			os.WriteFile(p, []byte(text), 0o644)
		}
		r.settle(p)
	}
	// A second account with only its settings: nothing to read, not offered.
	os.MkdirAll(filepath.Join(acc, auroraKeyB), 0o755)
	os.WriteFile(filepath.Join(acc, auroraKeyB, "settings.xml"), []byte("<llsd/>\r\n"), 0o644)

	var logMu sync.Mutex
	var logBuf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(io.MultiWriter(prev, lockedWriter{&logMu, &logBuf}))
	defer log.SetOutput(prev)

	data, state := filepath.Join(root, "archive"), filepath.Join(root, "state")
	w, err := serve(app.Config{DataDir: data, StateDir: state, DefaultDataDir: data, ViewerBases: []string{base},
		Settings: settings.Settings{AutoUpdate: "off", LogRootsChosen: true}})
	if err != nil {
		return r.check("open the Aurora archive", false, "%v", err)
	}
	defer w.close()
	before := tree(base)

	// 1. Found, readable, Beta; the account by its key's end only; Add it
	// reads exactly the chat lines, never the settings or lists.
	type avatar struct {
		Name, Ref, KeyEnd string
		Files             int
	}
	var v struct {
		Viewers []struct {
			ID, Kind             string
			Supported, Beta, New bool
			Avatars              []avatar
		}
	}
	var raw string
	w.get("/api/viewers?look=1", &v)
	w.get("/api/viewers", &raw)
	var au struct {
		ID, Kind             string
		Supported, Beta, New bool
		Avatars              []avatar
	}
	for _, x := range v.Viewers {
		if x.Kind == "aurora" {
			au = x
		}
	}
	end := viewers.KeyEnd(auroraKeyC)
	// v0.23.1: "Aurora account N"; the key's ending (v0.23.2: AccountEndLen
	// characters) beside it, never in it.
	label := ""
	if len(au.Avatars) == 1 {
		label = au.Avatars[0].Name
	}
	found := au.Supported && au.Beta && au.New && len(au.Avatars) == 1 && accountLabel.MatchString(label) && !strings.Contains(label, end) && au.Avatars[0].KeyEnd == end &&
		au.Avatars[0].Files == 2 && au.Avatars[0].Ref == viewers.Ref(auroraKeyC) && !strings.Contains(raw, auroraKeyC) && !strings.Contains(raw, auroraKeyB)
	var added struct {
		Added   bool
		Avatars int
	}
	addCode := w.post("/api/viewers", map[string]string{"id": au.ID, "action": "add"}, &added)
	w.idle()
	var st struct {
		Stats struct {
			Lines   int
			Avatars []struct {
				Name  string
				Lines int
			}
		}
		AvatarLabels map[string]string
	}
	w.get("/api/status", &st)
	lines := 0
	for _, a := range st.Stats.Avatars {
		if a.Name == auroraKeyC {
			lines = a.Lines
		}
	}
	var avs struct {
		Avatars []struct {
			Name, Label   string
			Account, Beta bool
			On            bool
		}
	}
	w.get("/api/avatars", &avs)
	rowOK := len(avs.Avatars) == 1 && avs.Avatars[0].Label == label && avs.Avatars[0].Account && avs.Avatars[0].Beta && avs.Avatars[0].On
	unread := r.count(w, "quarrystone")
	r.check("Aurora found, readable and marked Beta", found && addCode == http.StatusOK && added.Added && lines == 5 && st.Stats.Lines == 5 &&
		r.count(w, "borealis") == 2 && r.count(w, "waves") == 1 && unread == 0 && st.AvatarLabels[auroraKeyC] == label && rowOK,
		"1 account (the one with only settings not offered) shown as “Aurora account N”, the whole key never in the viewer list; Add it read %s of 5 (an action, wrapped lines, CRLF), %s from the settings and lists",
		plural(lines, "line"), plural(unread, "line"))

	// 2. Name this account: a label only. It sets and clears, and no file
	// in the viewer's folder or the archive changes.
	archBefore := tree(data)
	var named, cleared struct {
		Label, Own string
		Changed    bool
	}
	setCode := w.post("/api/avatars/label", map[string]string{"ref": viewers.Ref(auroraKeyC), "label": "  Northern   Lights "}, &named)
	var st2 struct{ AvatarLabels map[string]string }
	w.get("/api/status", &st2)
	keyCode := w.post("/api/avatars/label", map[string]string{"ref": viewers.Ref(auroraKeyC), "label": auroraKeyB}, nil)
	otherCode := w.post("/api/avatars/label", map[string]string{"ref": "wren_holloway", "label": "Someone"}, nil)
	clearCode := w.post("/api/avatars/label", map[string]string{"ref": auroraKeyC, "label": ""}, &cleared)
	var st3 struct{ AvatarLabels map[string]string }
	w.get("/api/status", &st3)
	_, labelsErr := os.Stat(filepath.Join(state, "avatar-labels.json"))
	untouched := same(before, tree(base)) && same(chatsOf(archBefore), chatsOf(tree(data)))
	r.check("naming an Aurora account sets and clears a label only", setCode == http.StatusOK && named.Label == "Northern Lights" && named.Changed &&
		st2.AvatarLabels[auroraKeyC] == "Northern Lights" && keyCode == http.StatusBadRequest && otherCode == http.StatusBadRequest &&
		clearCode == http.StatusOK && cleared.Label == label && cleared.Own == "" && st3.AvatarLabels[auroraKeyC] == label && labelsErr == nil && untouched,
		"named and back to its number; a key, or an avatar Keepsake does not know, refused; the viewer's folder and the archive unchanged %v", untouched)

	// 3. The Beta tag and its explanation wherever Aurora is named, in the
	// look's pink, readable in every look, and the old words gone.
	page, _ := server.WebFile("index.html")
	css, _ := server.WebFile("app.css")
	ajs, _ := server.WebFile("app.js")
	sjs, _ := server.WebFile("settings.js")
	wjs, _ := server.WebFile("welcome.js")
	tjs, _ := server.WebFile("travel.js")
	pjs, _ := server.WebFile("picker.js")
	places := map[string]bool{
		// The viewer picker (v0.22.2) replaced the guide's viewer list.
		"the picker's viewer list": strings.Contains(pjs, `betaPill("vp-beta-" + v.id)`),
		"the picker's Aurora step": strings.Contains(pjs, `betaNote("vp-aurora-note")`),
		"the bell":                 strings.Contains(ajs, `betaPill("notice-pill-" + n.id)`) && strings.Contains(ajs, `betaNote("notice-beta-" + n.id)`) && strings.Contains(ajs, `{ id: v.notice, beta: true,`),
		"Settings, Your avatars":   strings.Contains(sjs, `betaPill("av-beta-" + n)`) && strings.Contains(sjs, `betaNote("av-beta-note-" + n)`),
		"Settings, Chats":          strings.Contains(sjs, `betaPill("logs-beta-" + n)`),
		"Help":                     strings.Contains(page, `id="format-aurora-beta"`) && strings.Contains(page, `<p class="beta-note small" id="format-aurora-note">`+betaWords),
		"the words":                strings.Contains(ajs, `explain: "`+betaWords+`"`) && strings.Count(page, `data-tip="`+betaWords+`"`) == 1,
	}
	have := 0
	for _, ok := range places {
		if ok {
			have++
		}
	}
	old := strings.Contains(ajs+wjs+sjs+tjs+page, "can't read Aurora's chats yet")
	pill := strings.Contains(css, ".beta-pill { display: inline-block; padding: 0 7px; border: 1px solid var(--attn); border-radius: 999px; color: var(--attn);")
	worst, looks := 99.0, 0
	for _, sel := range []string{":root {", `:root[data-look="light"] {`, `:root[data-look="katara"] {`} {
		attn, win, panel := cssVar(css, sel, "--attn"), cssVar(css, sel, "--bg2"), cssVar(css, sel, "--panel")
		if panel == "" {
			panel = cssVar(css, ":root {", "--panel")
		}
		if attn == "" || win == "" || isYellow(attn) {
			continue
		}
		c := math.Min(contrast(attn, win), contrast(attn, panel))
		if c >= 4.5 {
			looks++
		}
		worst = math.Min(worst, c)
	}
	r.check("the Beta tag wherever Aurora is named", have == len(places) && !old && pill && looks == 3,
		"%d of %d places with the tag and its explanation; the old “can't read Aurora's chats yet” left %v; the look's pink, no yellow, in %d of 3 looks (lowest %s:1 on the window or a card, 4.5 at least)",
		have, len(places), old, looks, strconv.FormatFloat(math.Floor(worst*100)/100, 'f', 2, 64))

	// 4. Travel for an Aurora account: its teleport list is not read in this
	// build, with no error, no notice about Firestorm, and the page's
	// honest line.
	var tv struct {
		Travel struct {
			Avatars []struct {
				Name           string
				Found, Account bool
			}
			Notice string
		}
	}
	tCode := w.get("/api/travel?avatar="+auroraKeyC, &tv)
	travelOK := tCode == http.StatusOK && tv.Travel.Notice == "" && strings.Contains(tjs, `const TRAVEL_AURORA = "Chat search works for Aurora (Beta); the Travel tab for Aurora is not supported yet.";`) &&
		strings.Contains(tjs, "pick.every((a) => a.account)) return TRAVEL_AURORA;")
	accountRow := false
	for _, a := range tv.Travel.Avatars {
		if a.Name == auroraKeyC && a.Account && !a.Found {
			accountRow = true
		}
	}
	r.check("Travel for an Aurora account says it plainly", travelOK && accountRow,
		"no error and no notice; its teleport list not read; the page says Travel for Aurora is not supported yet")

	// 5. Find my chat logs myself: a good folder, a folder of other files,
	// an empty folder and a lone avatar folder are described truly; nothing
	// is added or written before Add this folder, which then adds what the
	// preview counted.
	mroot := filepath.Join(root, "find myself")
	good := filepath.Join(mroot, "good")
	put := func(p, text string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
		r.settle(p)
	}
	put(filepath.Join(good, "ivy_tamsin", "Rowan Ellery-2026-11.txt"), "[2026/11/02 18:00] Rowan Ellery: a kettle by the lighthouse\r\n[2026/11/03 19:30] Ivy Tamsin: kettle on\r\n")
	put(filepath.Join(good, "ivy_tamsin", "chat.txt"), "[2026/11/04 08:15] Rowan Ellery: morning kettle\r\n")
	put(filepath.Join(good, "ivy_tamsin", "teleport_history.txt"), "<llsd/>\r\n")
	put(filepath.Join(good, "ivy_tamsin", "photo.png"), "not a picture\r\n")
	os.MkdirAll(filepath.Join(good, "no_chats_here"), 0o755)
	put(filepath.Join(mroot, "not chats", "viewer", "settings.xml"), "<llsd/>\r\n")
	put(filepath.Join(mroot, "not chats", "viewer", "history.json"), "{}\r\n")
	os.MkdirAll(filepath.Join(mroot, "empty"), 0o755)
	type preview struct {
		Looks, Lone, Already       bool
		Reason, LoneName           string
		Files, Lines, Stamped, New int
		First, Last                string
		Avatars                    []avatar
		Skipped                    struct{ NotText, Lists, Folders int }
	}
	goodBefore := tree(mroot)
	var gp, np, ep, lp preview
	gCode := w.post("/api/logfolder/preview", map[string]string{"path": good}, &gp)
	w.post("/api/logfolder/preview", map[string]string{"path": filepath.Join(mroot, "not chats")}, &np)
	w.post("/api/logfolder/preview", map[string]string{"path": filepath.Join(mroot, "empty")}, &ep)
	w.post("/api/logfolder/preview", map[string]string{"path": filepath.Join(good, "ivy_tamsin")}, &lp)
	var s0 struct{ Stats struct{ Lines int } }
	w.get("/api/status", &s0)
	var set0 struct{ Logs []struct{ Path string } }
	w.get("/api/settings", &set0)
	nothingYet := s0.Stats.Lines == 5 && len(set0.Logs) == 1 && same(goodBefore, tree(mroot))
	goodOK := gCode == http.StatusOK && gp.Looks && !gp.Lone && len(gp.Avatars) == 1 && gp.Files == 2 && gp.Lines == 3 && gp.Stamped == 3 && gp.New == 3 &&
		gp.First == "2026-11-02" && gp.Last == "2026-11-04" && gp.Skipped.Lists == 1 && gp.Skipped.NotText == 1 && gp.Skipped.Folders == 1
	notOK := !np.Looks && strings.Contains(np.Reason, ".txt") && np.Files == 0
	emptyOK := !ep.Looks && ep.Reason == "the folder is empty."
	loneOK := lp.Looks && lp.Lone && lp.LoneName == "ivy_tamsin" && lp.Files == 2
	var addRes struct{ Avatars int }
	addCode2 := w.post("/api/settings/logs", map[string]string{"action": "add", "path": good}, &addRes)
	w.post("/api/update", map[string]any{}, nil)
	w.idle()
	var s1 struct {
		Stats      struct{ Lines int }
		NewAvatars []struct{ Name string }
	}
	w.get("/api/status", &s1)
	asked := len(s1.NewAvatars) == 1 && s1.NewAvatars[0].Name == "ivy_tamsin" && s1.Stats.Lines == 5
	w.post("/api/avatars/use", map[string]any{"name": "ivy_tamsin", "on": true, "via": "bell"}, nil)
	w.idle()
	var s2 struct{ Stats struct{ Lines int } }
	w.get("/api/status", &s2)
	addedExact := s2.Stats.Lines-5 == gp.New
	r.check("Find my chat logs myself looks first and adds what it counted", goodOK && notOK && emptyOK && loneOK && nothingYet && addCode2 == http.StatusOK && addRes.Avatars == 1 &&
		asked && addedExact && same(goodBefore, tree(mroot)),
		"a good folder: looks like chat logs, %s, %s, dated, 1 list, 1 other file and 1 empty folder skipped (%v); other files: not chat logs, why given (%v); empty: said (%v); a lone avatar folder read as that avatar (%v); nothing added before confirm (%v); after Add and Use it, %s added of %d previewed; the folders unchanged",
		plural(gp.Files, "chat file"), plural(gp.Lines, "line"), goodOK, notOK, emptyOK, loneOK, nothingYet, plural(s2.Stats.Lines-5, "line"), gp.New)

	// 6. Help: what format Keepsake reads, with the example, and links to
	// it from Find my chat logs myself.
	help := ""
	if i := strings.Index(page, `<details id="format-help"`); i >= 0 {
		help = page[i:]
		help = help[:strings.Index(help, "</details>")]
	}
	parts := 0
	for _, s := range []string{"<summary>What format does Keepsake read?</summary>", "Plain text files (.txt), one file per chat.", "<code>[2026/11/14 20:42]</code>",
		"<code>[2026/11/14 20:42:15]</code>", "<code>[2026-11-14 8:42 PM]</code>", "<code>[20:42]</code>", "<code>Name: text</code>", "A line without a time",
		"<code>Name-2026-11.txt</code>", "<code>Name-2026-11-14.txt</code>", "<code>chat.txt</code>", "<code>conversation.log</code>", "<code>teleport_history.txt</code>",
		"<code>typed_locations.txt</code>", "<code>search_history.txt</code>", "hidden files", `<pre class="format-example" id="format-example">`, "What success looks like:",
		"it never changes, moves or deletes them", "Chat search works for Aurora (Beta); the Travel tab for Aurora is not supported yet."} {
		if strings.Contains(help, s) {
			parts++
		}
	}
	links := strings.Contains(page, `id="manual-format-link"`) && strings.Contains(sjs, `id: "manual-format-link-verdict"`) && strings.Contains(sjs, `$("format-help")`) &&
		strings.Contains(page, `id="manual-formats"`) && strings.Contains(body(pjs, "function addFolder("), `manualOpen("welcome"`) && strings.Contains(body(pjs, "function addFolder("), `manualOpen("settings"`)
	r.check("Help says what format Keepsake reads", parts == 20 && links,
		"%d of 20 parts, with a made-up example; linked from Find my chat logs myself in Settings and the guide %v", parts, links)

	// Counts only in the log: no key, no key's end, no label, no name, no path.
	logMu.Lock()
	logged := logBuf.String()
	logMu.Unlock()
	leaks := 0
	for _, s := range []string{auroraKeyC, auroraKeyB, end, "Northern Lights", "ivy_tamsin", base, mroot} {
		if strings.Contains(logged, s) {
			leaks++
		}
	}
	logOK := r.check("Aurora and Find my chat logs myself log counts only", leaks == 0 && strings.Contains(logged, "find logs preview: 1 avatar folders, 2 chat files, 3 lines") &&
		strings.Contains(logged, "avatars: 1 avatars named"), "keys, labels, names and paths checked, %d in the log", leaks)

	// 8. No whole key on screen, even inside a folder path (a chat log
	// folder that is an account's own folder), and the new parts fit a
	// narrow window: the name box shrinks and wraps, the Help example wraps.
	shown := map[string]bool{
		"the helper": strings.Contains(ajs, "function shownPath(p) {") && strings.Contains(body(ajs, "function shownPath(p) {"), `const end = ACCOUNT_END_LEN ? keyEnd(part.slice(-ACCOUNT_END_LEN)) : "";`) &&
			strings.Contains(body(ajs, "function shownPath(p) {"), `return [knownLabel(part) || "Aurora account", end].filter(Boolean).join(" ");`) &&
			strings.Contains(ajs, `return n >= 1 && n <= 12 ? n : 0;`),
		"Chat log folders":     strings.Contains(sjs, `el("span", { class: "path" }, shownPath(f.path)),`),
		"Stop reading box":     strings.Contains(sjs, `[shownPath(path), "Keepsake will stop reading`),
		"the folder picker":    strings.Contains(sjs, `"📁 " + shownPath(name)`),
		"the picker's folder":  strings.Contains(pjs, `id: "vp-step-path" }, shownPath(st.looked))`),
		"Storage and Reset":    strings.Count(sjs, `shownPath(p.path)`) == 2 && strings.Contains(sjs, `shownPath(g.path)`),
		"Travel's folder line": strings.Contains(sjs, `el("span", { class: "path" }, shownPath(f.path)), f.exists`),
	}
	paths := 0
	for _, ok := range shown {
		if ok {
			paths++
		}
	}
	row := cssRule(css, ".acct-name-row {")
	box := cssRule(css, ".acct-name-row .acct-name {")
	ex := cssRule(css, ".format-example {")
	narrow := strings.Contains(row, "flex-wrap: wrap") && strings.Contains(row, "max-width: 100%") && strings.Contains(row, "min-width: 0") &&
		strings.Contains(box, "min-width: 0") && strings.Contains(box, "width: auto") && !strings.Contains(box, " width: 16em") &&
		strings.Contains(ex, "white-space: pre-wrap") && strings.Contains(ex, "overflow-wrap: anywhere")
	fitOK := r.check("no whole key on screen, and the new parts fit a narrow window", paths == len(shown) && narrow,
		"%d of %d places show a folder named with a key by its ending; the name box shrinks and wraps and the Help example wraps %v", paths, len(shown), narrow)
	return logOK && fitOK && r.auroraNearby()
}

// Two more made-up Aurora accounts, for the nearby chat warning: one
// whose nearby chat stopped long before its IMs, one saving both.
const (
	auroraKeyQuiet = "7e1f2a3b-4c5d-4e6f-8a7b-9c0d1e2f8a51"
	auroraKeyFine  = "2b3c4d5e-6f70-4a81-9b2c-3d4e5f60b7c2"
)

// auroraNearby checks the warning that nearby chat may not be saved for an
// Aurora account (v0.21.2): Aurora's chat-YYYY-MM-DD.txt counts as nearby
// chat, so only the account whose nearby chat stopped is flagged; the
// page names it by its label, never its key, in the bell and in
// Settings, and Firestorm's steps are not offered for it.
func (r *run) auroraNearby() bool {
	root := filepath.Join(r.dir, "aurora-nearby")
	base := filepath.Join(root, "base")
	acc := filepath.Join(base, "Aurora", "AuroraViewer", "config", "accounts")
	now := time.Now()
	write := func(key, name, text string, mod time.Time) {
		p := filepath.Join(acc, key, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
		os.Chtimes(p, mod, mod)
	}
	im := "[2026/12/03 10:00] Juno Brightwell: are you saving the quay?\r\n[2026/12/03 10:01] Sable Marchetti: only the IMs\r\n"
	near := "[2026/11/02 10:05] Pell Avery: such a glow\r\n"
	write(auroraKeyQuiet, "Juno Brightwell-2026-12.txt", im, now.Add(-time.Hour))
	write(auroraKeyQuiet, "chat-2026-11-02.txt", near, now.Add(-30*24*time.Hour))
	write(auroraKeyFine, "Juno Brightwell-2026-12.txt", im, now.Add(-time.Hour))
	write(auroraKeyFine, "chat-2026-12-03.txt", near, now.Add(-2*time.Hour))

	data, state := filepath.Join(root, "archive"), filepath.Join(root, "state")
	w, err := serve(app.Config{DataDir: data, StateDir: state, DefaultDataDir: data, ViewerBases: []string{base},
		Settings: settings.Settings{AutoUpdate: "off", LogRootsChosen: true}})
	if err != nil {
		return r.check("open the Aurora nearby archive", false, "%v", err)
	}
	defer w.close()
	var v struct{ Viewers []struct{ ID, Kind string } }
	w.get("/api/viewers?look=1", &v)
	for _, x := range v.Viewers {
		if x.Kind == "aurora" {
			w.post("/api/viewers", map[string]string{"id": x.ID, "action": "add"}, nil)
		}
	}
	w.idle()
	// Both accounts on, so both are read and judged.
	for _, k := range []string{auroraKeyQuiet, auroraKeyFine} {
		w.post("/api/avatars/use", map[string]any{"name": k, "on": true}, nil)
	}
	w.post("/api/update", nil, nil)
	w.idle()
	type status struct {
		Last         struct{ NoNearby []app.NearbyGap }
		AvatarLabels map[string]string
	}
	var st status
	w.get("/api/status", &st)
	flagged := len(st.Last.NoNearby) == 1 && st.Last.NoNearby[0].Avatar == auroraKeyQuiet && st.Last.NoNearby[0].Folder != "" && st.Last.NoNearby[0].Ref != "" && accountLabel.MatchString(st.AvatarLabels[auroraKeyQuiet])
	nameCode := w.post("/api/avatars/label", map[string]string{"ref": viewers.Ref(auroraKeyQuiet), "label": "Quiet Harbour"}, nil)
	var st2 status
	w.get("/api/status", &st2)
	named := nameCode == http.StatusOK && st2.AvatarLabels[auroraKeyQuiet] == "Quiet Harbour"

	// The page: both places build the words with nearbyWords, which names
	// avatars by avLabel and keeps Firestorm's name and steps for Firestorm
	// avatars; the warning is outside the Firestorm help.
	ajs, _ := server.WebFile("app.js")
	sjs, _ := server.WebFile("settings.js")
	page, _ := server.WebFile("index.html")
	fn := cssRule(ajs, "function nearbyWords(gap) {")
	words := strings.Contains(fn, "avLabel(gap.avatar)") && strings.Contains(fn, "hideKeys(gap.folder)") &&
		strings.Contains(fn, `const firestorm = !ACCOUNT_KEY.test(gap.avatar);`) && strings.Contains(fn, `(firestorm ? "Firestorm" : "Your viewer")`) &&
		strings.Contains(ajs, "const words = nearbyWords(g);") && strings.Contains(sjs, "const words = nearbyWords(g), label = avLabel(g.avatar);") &&
		strings.Contains(ajs, `words.firestorm ? { label: NEARBY_WARN.fix, href: "#firestorm", primary: true } : null`) &&
		strings.Contains(sjs, `if (firestorm) $("firestorm-help").open = true;`) &&
		strings.Index(page, `id="nearby-warn"`) < strings.Index(page, `<details id="firestorm-help"`)
	// Don't show again (v1.2.1) is for that avatar, until it is turned back
	// on in Settings.
	warned := func() int {
		var s status
		w.get("/api/status", &s)
		return len(s.Last.NoNearby)
	}
	quiet := func(key string, on bool) int {
		return w.post("/api/avatars/nearby", map[string]any{"name": key, "on": on}, nil)
	}
	other := quiet(auroraKeyFine, false) == http.StatusOK && warned() == 1
	hushed := quiet(auroraKeyQuiet, false) == http.StatusOK && warned() == 0
	w.post("/api/update", nil, nil)
	w.idle()
	kept, _ := settings.Load(state)
	hushed = hushed && warned() == 0 && len(kept.NearbyQuiet) == 2
	again := quiet(auroraKeyQuiet, true) == http.StatusOK && warned() == 1 && quiet("nobody_here", false) != http.StatusOK
	r.check("Don't show again turns the nearby chat warning off for one avatar", other && hushed && again,
		"another avatar's switch leaves it %v; off, also after the next check %v; back on, and an unknown avatar refused %v", other, hushed, again)
	// An update's notes and the log window's title name avatars by label too.
	notes := strings.Contains(ajs, "notes.push(...st.last.problems.map(hideKeys));") && strings.Contains(ajs, "notes.push(...st.last.rewritten.map(hideKeys));") &&
		strings.Contains(ajs, `$("raw-title").textContent = avLabel(src.avatar) + " / " + src.file;`) && strings.Contains(ajs, `.replace(ANY_KEY, (k) => avLabel(k))`)
	return r.check("the nearby chat warning names an Aurora account by its label", flagged && named && words && notes,
		"only the account whose nearby chat stopped is flagged %v (Aurora's chat-YYYY-MM-DD.txt counts as nearby chat); shown by its label, then by its name %v; the bell and Settings use the label and the viewer-neutral words, Firestorm's steps only for Firestorm %v; update notes and tips by label %v",
		flagged, named, words, notes)
}

// accountLabel is an account's default label since v0.23.1: "Aurora
// account 2" (or "Account 2" for a key-named folder found elsewhere),
// never the key or its end.
var accountLabel = regexp.MustCompile(`^(Aurora account|Account) [1-9][0-9]*$`)

// cssRule is the body of the first rule in css that starts with sel.
func cssRule(css, sel string) string {
	i := strings.Index(css, sel)
	if i < 0 {
		return ""
	}
	j := strings.Index(css[i:], "}")
	if j < 0 {
		return ""
	}
	return css[i : i+j]
}
