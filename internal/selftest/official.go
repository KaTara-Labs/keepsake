package selftest

import (
	"os"
	"path/filepath"
	"strings"

	"keepsake/internal/app"
	"keepsake/internal/index"
	"keepsake/internal/parser"
	"keepsake/internal/server"
)

// officialSteps checks v0.22.5: the official Second Life viewer's folder
// in its real shape (an avatar folder with group, nearby and IM logs in
// 12-hour AM/PM times with CRLF, beside the viewer's own files and
// folders) is found and counted, only its chat .txt files are read, the
// junk is ignored, the folder is never changed, the IM log
// "marlow_finch.txt" joins Firestorm's "Marlow Finch.txt" as one friend,
// and the official viewer is no longer marked Beta anywhere while Aurora
// still is. Made-up names and files only, in the self-test's own folder.
func (r *run) officialSteps() bool {
	root := filepath.Join(r.dir, "official")
	base := filepath.Join(root, "base")
	sl := filepath.Join(base, "SecondLife")
	av := filepath.Join(sl, "fenna_rowe")
	write := func(p, text string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
		r.settle(p)
	}
	// The chats, in the shape the official viewer writes them.
	write(filepath.Join(av, "Harbour Lanterns (group).txt"),
		"[2026/12/14 2:18 PM]  Tamsin Quarry: quokkaoffgroup at the pier\r\n[2026/12/14 11:05 PM]  Fenna Rowe: late again\r\n")
	write(filepath.Join(av, "chat.txt"),
		"[2026/12/14 9:02 AM]  Orrin Vell: quokkaoffnearby morning\r\n and quokkaoffcont on a second line\r\n")
	write(filepath.Join(av, "marlow_finch.txt"),
		"[2026/12/14 12:30 PM]  Marlow Finch: quokkaoffim \U0001F308 hello\r\n[2026/12/14 12:31 PM]  Fenna Rowe: bad byte \xff kept\r\n")
	// The viewer's own files beside them, never read.
	junk := "[2026/12/14 1:00 PM]  Junk Maker: quokkaoffjunk\r\n"
	for _, rel := range []string{
		"fenna_rowe/chat_service_0a1b2c3d-1111-4222-8333-944445555666.csv",
		"fenna_rowe/chat_service_index.csv",
		"fenna_rowe/open_notifications_util_made_up.html",
		"fenna_rowe/presets/camera/Front View.txt",
		"fenna_rowe/conversation.log",
		"fenna_rowe/teleport_history.txt",
		"logs/SecondLife.log",
		"logs/SecondLife.txt",
		"user_settings/settings.xml",
		"user_settings/notes.txt",
	} {
		write(filepath.Join(sl, filepath.FromSlash(rel)), junk)
	}
	// Firestorm's log of the same friend, by legacy name.
	write(filepath.Join(base, "Firestorm_x64", "fenna_rowe", "Marlow Finch.txt"), "[2026/12/13 20:00]  Marlow Finch: quokkaofffs\n")

	data, state := filepath.Join(root, "archive"), filepath.Join(root, "state")
	w, err := serve(app.Config{DataDir: data, DefaultDataDir: data, StateDir: state, ViewerBases: []string{base}, Locked: map[string]string{}})
	if err != nil {
		return r.check("open an install for the official viewer", false, "%v", err)
	}
	defer w.close()
	before := tree(base)

	// 1. Found and counted: one avatar, three chat files (the .csv,
	// .html, presets, conversation.log and teleport_history.txt are not
	// counted), and logs and user_settings are not avatars.
	var pv app.PickerView
	w.get("/api/picker?look=1", &pv)
	var row app.PickViewer
	var aurora app.PickViewer
	for _, v := range pv.Viewers {
		switch v.ID {
		case "secondlife":
			row = v
		case "aurora":
			aurora = v
		}
	}
	var step app.PickStep
	w.post("/api/picker/look", map[string]string{"viewer": "secondlife"}, &step)
	var fsStep app.PickStep
	w.post("/api/picker/look", map[string]string{"viewer": "firestorm"}, &fsStep)
	r.check("the official viewer's folder found and counted", row.Found && row.Avatars == 1 && row.Files == 3 &&
		step.Found && !step.Deep && len(step.Rows) == 1 && step.Rows[0].Files == 3,
		"%s, %s; logs and user_settings not avatars", plural(row.Avatars, "avatar"), plural(row.Files, "chat file"))

	// 2. Only the chat .txt files are read: the group, nearby (with its
	// continuation line) and IM; the junk never.
	refs := func(s app.PickStep) []string {
		out := []string{}
		for _, x := range s.Rows {
			out = append(out, x.Ref)
		}
		return out
	}
	w.post("/api/picker/add", map[string]any{"viewer": "secondlife", "ticked": refs(step)}, nil)
	w.post("/api/picker/add", map[string]any{"viewer": "firestorm", "ticked": refs(fsStep)}, nil)
	w.idle()
	w.post("/api/update", nil, nil) // the second add's read can start while the first is finishing
	w.idle()
	read := map[string]int{}
	for _, word := range []string{"quokkaoffgroup", "quokkaoffnearby", "quokkaoffcont", "quokkaoffim", "quokkaofffs", "quokkaoffjunk"} {
		read[word] = r.count(w, word)
	}
	readOK := read["quokkaoffgroup"] == 1 && read["quokkaoffnearby"] == 1 && read["quokkaoffcont"] == 1 && read["quokkaoffim"] == 1 &&
		read["quokkaofffs"] == 1 && read["quokkaoffjunk"] == 0 && same(before, tree(base))
	r.check("only the official viewer's chat .txt files read", readOK,
		"group %d, nearby %d (its second line %d), IM %d, Firestorm %d; junk %d; the viewer's folders unchanged %v",
		read["quokkaoffgroup"], read["quokkaoffnearby"], read["quokkaoffcont"], read["quokkaoffim"], read["quokkaofffs"], read["quokkaoffjunk"], same(before, tree(base)))

	// 3. The real shape parses: 12-hour times (2:18 PM is 14:18, 11:05 PM
	// is 23:05, 9:02 AM is 09:02), two spaces after the time, CRLF, a
	// continuation line starting with a space, an emoji and a bad byte.
	shapeOK, entries := true, 0
	want := map[string][]string{
		"Harbour Lanterns (group).txt": {"14:18", "23:05"},
		"chat.txt":                     {"09:02"},
		"marlow_finch.txt":             {"12:30", "12:31"},
	}
	for name, times := range want {
		b, _ := os.ReadFile(filepath.Join(av, name))
		es := parser.Parse(b, parser.ClassifyFile(name, nil), nil)
		if len(es) != len(times) {
			shapeOK = false
			continue
		}
		for i, e := range es {
			entries++
			if e.Time != times[i] || e.Date != "2026-12-14" || e.Speaker == "" || string(b) == "" {
				shapeOK = false
			}
		}
		if name == "chat.txt" && es[0].Lines != 2 {
			shapeOK = false
		}
	}
	r.check("12-hour AM/PM times, CRLF and continuation lines read", shapeOK,
		"%d entries with a date, a 24-hour time and a speaker", entries)

	// 4. marlow_finch.txt is the same friend as Firestorm's Marlow Finch.txt:
	// one row, named "Marlow Finch", both log names listed under it.
	var people struct{ People []index.Person }
	w.get("/api/people?list=friends", &people)
	joined, ugly := false, false
	for _, p := range people.People {
		if p.Name == "Marlow Finch" && len(p.Names) == 2 {
			joined = true
		}
		if strings.Contains(p.Name, "_") {
			ugly = true
		}
	}
	r.check("the official viewer's IM name joins Firestorm's", joined && !ugly,
		"marlow_finch.txt and Marlow Finch.txt one friend, shown as Marlow Finch %v; no underscore name in Friends %v", joined, !ugly)

	// 5. No Beta or unverified for the official viewer anywhere; Aurora
	// still Beta.
	page, _ := server.WebFile("index.html")
	pjs, _ := server.WebFile("picker.js")
	var raw string
	w.get("/api/viewers", &raw)
	var praw string
	w.get("/api/picker", &praw)
	noBeta := !row.Beta && !strings.Contains(raw, "unverified") && !strings.Contains(pjs, "SL_BETA") && !strings.Contains(pjs, "slPill") &&
		!strings.Contains(page, "Second Life Viewer (Beta)") && strings.Contains(page, "the Second Life Viewer, Firestorm, Aurora (Beta)") &&
		!strings.Contains(strings.ToLower(page+pjs), "haven't seen them on a real install")
	auroraBeta := aurora.Beta && strings.Contains(pjs, `const pill = v.id === "aurora" ? betaPill("vp-beta-" + v.id) : null;`) &&
		strings.Contains(page, `id="format-aurora-beta"`)
	return r.check("the official viewer not Beta, Aurora still Beta", noBeta && auroraBeta,
		"Second Life Viewer: no Beta tag or unverified mark %v; Aurora: Beta %v", noBeta, auroraBeta)
}
