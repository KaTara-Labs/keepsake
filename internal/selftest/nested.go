package selftest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"keepsake/internal/app"
	"keepsake/internal/archive"
	"keepsake/internal/logwalk"
	"keepsake/internal/server"
	"keepsake/internal/settings"
	"keepsake/internal/textnorm"
)

// The made-up Aurora accounts of the nested steps (v0.22.1). Not real
// avatars' keys.
const (
	nestedKey   = "3d4e5f60-7182-4a93-8b4c-5d6e7f80c9d1"
	nestedKeyMF = "6f708192-a3b4-4c5d-9e6f-708192a3e2f4"
)

// nestedFiles are a made-up Aurora account in the layout Aurora's own
// README gives: chat logs in chat_logs\<grid>\, here two grids with a file
// of the same name in both, plus one older flat file directly in the
// account folder. Beside them the junk a reader must skip, a folder at
// depth 4 that is too deep, and (made below) a link out of the folder.
// Each chat line has its own word, so each is counted by search.
var nestedFiles = map[string]string{
	"Old Friend.txt": "[2026/11/01 10:00] Old Friend: a flat quokkaflat line\r\n",
	"chat_logs/secondlife/Juno Brightwell-2026-12.txt": "[2026/12/03 10:00] Juno Brightwell: the quokkagrid lights over the pier\r\n" +
		"  wrapped onto a second line\r\n",
	"chat_logs/secondlife/chat-2026-12-03.txt":       "[2026/12/03 10:05] Pell Avery: quokkanear such a glow\r\n",
	"chat_logs/osgrid/Juno Brightwell-2026-12.txt":   "[2026/12/04 11:00] Juno Brightwell: the quokkaother grid is quiet\r\n",
	"chat_logs/osgrid/teleport_history.txt":          "<llsd><array>quokkajunk</array></llsd>\r\n",
	"chat_logs/osgrid/conversation.log":              "[2026/12/04 11:00] quokkajunk\r\n",
	"chat_logs/osgrid/.hidden-notes.txt":             "[2026/12/04 11:00] Pell Avery: quokkajunk hidden\r\n",
	"chat_logs/.cache/Pell Avery.txt":                "[2026/12/04 11:00] Pell Avery: quokkajunk hidden folder\r\n",
	"chat_logs/secondlife/settings.xml":              "<llsd>quokkajunk</llsd>\r\n",
	"chat_logs/secondlife/old/Pell Avery.txt":        "[2026/12/04 12:00] Pell Avery: quokkadepth three is read\r\n",
	"chat_logs/secondlife/old/deeper/Pell Avery.txt": "[2026/12/04 12:00] Pell Avery: quokkatoodeep depth four is not\r\n",
}

// nestedSteps checks v0.22.1: Aurora's chat_logs\<grid>\ folders are read
// (both layouts in one account count as one account), keyed so two grids'
// same-named files stay apart, with the reader's rules in every
// subfolder, never a link, never deeper than 3 folders, never part of a
// folder with too many folders; Firestorm's folders stay flat; and Find my
// chat logs myself sees chats that are only in subfolders. Made-up files
// only, in the self-test's own folder; nothing is written into them.
func (r *run) nestedSteps() bool {
	root := filepath.Join(r.dir, "nested")
	base := filepath.Join(root, "base")
	acc := filepath.Join(base, "Aurora", "AuroraViewer", "config", "accounts")
	for rel, text := range nestedFiles {
		p := filepath.Join(acc, nestedKey, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
		r.settle(p)
	}
	// A link out of the account folder, to a made-up chat beside it. On a
	// computer that does not allow links (Windows without the right) the
	// check says so and still checks the rest.
	outside := filepath.Join(root, "outside")
	os.MkdirAll(outside, 0o755)
	op := filepath.Join(outside, "Pell Avery.txt")
	os.WriteFile(op, []byte("[2026/12/04 11:00] Pell Avery: quokkalink outside\r\n"), 0o644)
	r.settle(op)
	linked := os.Symlink(outside, filepath.Join(acc, nestedKey, "chat_logs", "linked")) == nil

	var logMu sync.Mutex
	var logBuf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(io.MultiWriter(prev, lockedWriter{&logMu, &logBuf}))
	defer log.SetOutput(prev)

	data, state := filepath.Join(root, "archive"), filepath.Join(root, "state")
	w, err := serve(app.Config{DataDir: data, StateDir: state, DefaultDataDir: data, ViewerBases: []string{base},
		Settings: settings.Settings{AutoUpdate: "off", LogRootsChosen: true}})
	if err != nil {
		return r.check("open the nested Aurora archive", false, "%v", err)
	}
	defer w.close()
	before := tree(base)

	// 1. Offered, every file counted, the whole key never on the page.
	var v struct {
		Viewers []struct {
			ID, Kind  string
			Supported bool
			Files     int
			Avatars   []struct {
				Name  string
				Files int
			}
		}
	}
	var raw string
	w.get("/api/viewers?look=1", &v)
	w.get("/api/viewers", &raw)
	id, files, accounts := "", 0, 0
	for _, x := range v.Viewers {
		if x.Kind == "aurora" && x.Supported {
			id, files, accounts = x.ID, x.Files, len(x.Avatars)
		}
	}
	const want = 5 // the flat file, two in secondlife, one in osgrid, one at depth 3
	offered := id != "" && accounts == 1 && files == want && !strings.Contains(raw, nestedKey)
	r.check("Aurora's chat_logs subfolders: the account is offered, every chat file counted", offered,
		"1 account (flat and nested files counted as one) with %s of %d; the whole key not on the page %v", plural(files, "chat file"), want, !strings.Contains(raw, nestedKey))

	// 2. Read: every grid's lines, nothing from junk, a hidden folder, a
	// link or depth 4; the same file name in two grids kept apart.
	w.post("/api/viewers", map[string]string{"id": id, "action": "add"}, nil)
	w.idle()
	read := map[string]int{}
	for _, word := range []string{"quokkaflat", "quokkagrid", "quokkanear", "quokkaother", "quokkadepth", "quokkajunk", "quokkalink", "quokkatoodeep"} {
		read[word] = r.count(w, word)
	}
	fileOf := func(word string) string {
		var p struct {
			Lines []struct{ File, Avatar string }
		}
		w.get("/api/search?q="+url.QueryEscape(word), &p)
		if len(p.Lines) != 1 {
			return ""
		}
		return p.Lines[0].File
	}
	slFile, osFile, flatFile := fileOf("quokkagrid"), fileOf("quokkaother"), fileOf("quokkaflat")
	allRead := read["quokkaflat"] == 1 && read["quokkagrid"] == 1 && read["quokkanear"] == 1 && read["quokkaother"] == 1 && read["quokkadepth"] == 1
	skipped := read["quokkajunk"] == 0 && read["quokkalink"] == 0 && read["quokkatoodeep"] == 0
	apart := slFile == "chat_logs/secondlife/Juno Brightwell-2026-12.txt" && osFile == "chat_logs/osgrid/Juno Brightwell-2026-12.txt"
	r.check("nested chat logs read, junk, links and depth 4 skipped", allRead && skipped && apart,
		"every grid's lines and the depth-3 folder read %v; lists, hidden files and folders, depth 4 and a link (%s) not read %v; the two grids' files of the same name kept apart %v",
		allRead, map[bool]string{true: "made", false: "links not allowed on this computer"}[linked], skipped, apart)

	// 3. Keys: the flat file keeps exactly the key it always had; a nested
	// file is keyed by its path inside the account folder.
	var m archive.Manifest
	if b, err := os.ReadFile(filepath.Join(data, archive.NotebooksDir, w.a.Computer.ID, "manifest.json")); err == nil {
		json.Unmarshal(b, &m)
	}
	k := textnorm.Key(nestedKey)
	keys := 0
	for _, key := range []string{archive.SourceKey(k, textnorm.Key("Old Friend.txt")), k + "/chat_logs/secondlife/juno brightwell-2026-12.txt",
		k + "/chat_logs/osgrid/juno brightwell-2026-12.txt", k + "/chat_logs/secondlife/chat-2026-12-03.txt", k + "/chat_logs/secondlife/old/pell avery.txt"} {
		if _, ok := m.Files[key]; ok {
			keys++
		}
	}
	_, there := w.a.Locate(nestedKey, slFile)
	r.check("nested files keyed by their path, the flat file's key unchanged", keys == 5 && len(m.Files) == want && flatFile == "Old Friend.txt" && there,
		"%d of 5 keys as expected, %s in the manifest; Show in folder finds a nested file %v", keys, plural(len(m.Files), "file"), there)

	// 4. A second read adds nothing, and nothing was written into the
	// chat folders.
	var s1, s2 struct{ Stats struct{ Lines int } }
	w.get("/api/status", &s1)
	w.post("/api/update", map[string]any{}, nil)
	w.idle()
	w.get("/api/status", &s2)
	untouched := same(before, tree(base))
	r.check("reading the nested folders twice adds nothing and writes nothing there", s1.Stats.Lines == s2.Stats.Lines && s1.Stats.Lines == want && untouched,
		"%s before and after; the viewer's folder unchanged %v", plural(s2.Stats.Lines, "line"), untouched)

	// 5. Firestorm stays flat: a subfolder full of .txt files in an avatar
	// folder is never read, and a folder with chats only in subfolders is
	// not an avatar.
	fs := filepath.Join(root, "firestorm")
	for rel, text := range map[string]string{
		"ivy_tamsin/Rowan Ellery.txt":            "[2026/11/21 09:20]  Rowan Ellery: quokkafs flat\r\n",
		"ivy_tamsin/old/Rowan Ellery.txt":        "[2026/11/21 09:20]  Rowan Ellery: quokkafsjunk old\r\n",
		"ivy_tamsin/old/more/Cobalt Quill.txt":   "[2026/11/21 09:20]  Cobalt Quill: quokkafsjunk more\r\n",
		"only_nested/chat_logs/Cobalt Quill.txt": "[2026/11/21 09:20]  Cobalt Quill: quokkafsjunk nested\r\n",
	} {
		p := filepath.Join(fs, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
		r.settle(p)
	}
	fdata := filepath.Join(root, "fs-archive")
	fw, err := serve(app.Config{LogRoots: []string{fs}, DataDir: fdata, StateDir: filepath.Join(root, "fs-state"), DefaultDataDir: fdata,
		Settings: settings.Settings{AutoUpdate: "off", LogRoots: []string{fs}, LogRootsChosen: true}})
	if err != nil {
		return r.check("open the Firestorm archive", false, "%v", err)
	}
	fw.post("/api/update", map[string]any{}, nil)
	fw.idle()
	var fst struct {
		Stats struct {
			Lines   int
			Avatars []struct{ Name string }
		}
	}
	fw.get("/api/status", &fst)
	fsFlat := fst.Stats.Lines == 1 && r.count(fw, "quokkafs") == 1 && r.count(fw, "quokkafsjunk") == 0 && len(fst.Stats.Avatars) == 1
	fw.close()
	r.check("Firestorm folders stay flat", fsFlat,
		"%s read, from the avatar folder itself; its subfolders' .txt files and a folder with chats only in subfolders not read", plural(fst.Stats.Lines, "line"))

	// 6. Find my chat logs myself: an account folder whose chats are only
	// in subfolders looks like chat logs, with true counts, and is added to
	// be read with its subfolders; a folder with too many folders inside
	// is refused in plain words, never read part-way.
	mf := filepath.Join(root, "find myself", nestedKeyMF)
	for rel, text := range map[string]string{
		"chat_logs/secondlife/Rowan Ellery-2026-11.txt": "[2026/11/02 18:00] Rowan Ellery: a quokkamf by the lighthouse\r\n[2026/11/03 19:30] Ivy Tamsin: quokkamf kettle on\r\n",
		"chat_logs/secondlife/chat-2026-11-04.txt":      "[2026/11/04 08:15] Rowan Ellery: quokkamf morning\r\n",
		"chat_logs/secondlife/teleport_history.txt":     "<llsd/>\r\n",
	} {
		p := filepath.Join(mf, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
		r.settle(p)
	}
	big := filepath.Join(root, "too many folders")
	for i := 0; i <= logwalk.MaxFolders; i++ {
		os.MkdirAll(filepath.Join(big, "someone", fmt.Sprintf("f%03d", i)), 0o755)
	}
	type preview struct {
		Looks, Lone       bool
		LoneName          string
		Files, Lines, New int
		Avatars           []struct {
			Name  string
			Files int
		}
		Skipped struct{ Lists int }
	}
	mfBefore := tree(filepath.Dir(mf))
	var one, parent preview
	oneCode := w.post("/api/logfolder/preview", map[string]string{"path": mf}, &one)
	w.post("/api/logfolder/preview", map[string]string{"path": filepath.Dir(mf)}, &parent)
	var bigErr struct{ Error string }
	bigCode := w.post("/api/logfolder/preview", map[string]string{"path": big}, &bigErr)
	// v0.23.1: "Aurora account N" (or "Account N"), never the key.
	oneOK := oneCode == http.StatusOK && one.Looks && one.Lone && accountLabel.MatchString(one.LoneName) && one.Files == 2 && one.Lines == 3 && one.New == 3 && one.Skipped.Lists == 1
	parentOK := parent.Looks && !parent.Lone && len(parent.Avatars) == 1 && parent.Avatars[0].Files == 2 && parent.Files == 2
	bigOK := bigCode == http.StatusBadRequest && strings.Contains(bigErr.Error, "more than 500 folders")
	var added struct{ Avatars int }
	addCode := w.post("/api/settings/logs", map[string]any{"action": "add", "path": mf, "deep": true}, &added)
	w.post("/api/avatars/use", map[string]any{"name": nestedKeyMF, "on": true, "via": "bell"}, nil)
	w.post("/api/update", map[string]any{}, nil)
	w.idle()
	mfRead := r.count(w, "quokkamf")
	sjs, _ := server.WebFile("settings.js")
	// Since v0.22.2 the window adds through the picker, as Other: read
	// with its subfolders.
	deepAdd := strings.Contains(sjs, `postJSON("/api/picker/add", { viewer: "other", path, ticked: ticks.ticked, unticked: ticks.unticked })`)
	r.check("Find my chat logs myself sees chats only in subfolders", oneOK && parentOK && bigOK && addCode == http.StatusOK && added.Avatars == 1 && mfRead == 3 && deepAdd && same(mfBefore, tree(filepath.Dir(mf))),
		"an account folder: looks like chat logs, read as that account, %s, %s, 1 list skipped (%v); the folder above it: 1 avatar folder (%v); %d+ folders: refused in plain words (%v); added with its subfolders, %s read; nothing written there",
		plural(one.Files, "chat file"), plural(one.Lines, "line"), oneOK, parentOK, logwalk.MaxFolders, bigOK, plural(mfRead, "line"))

	// Counts only in the log.
	logMu.Lock()
	logged := logBuf.String()
	logMu.Unlock()
	leaks := 0
	for _, s := range []string{nestedKey, nestedKeyMF, "chat_logs", "secondlife", "osgrid", base, root} {
		if strings.Contains(logged, s) {
			leaks++
		}
	}
	return r.check("the nested steps log counts only", leaks == 0, "keys, folder names and paths checked, %d in the log", leaks)
}
