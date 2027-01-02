package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"keepsake/internal/archive"
	"keepsake/internal/debugreport"
	"keepsake/internal/index"
	"keepsake/internal/profiles"
	"keepsake/internal/settings"
	"keepsake/internal/sorting"
	"keepsake/internal/textnorm"
	"keepsake/internal/version"
)

// Made-up names and words that stand out, so any of them in a report is
// noticed. Nothing in the report's own words is like them.
const (
	dbgKey    = "c0ffee99-1d2e-4bad-9a8b-7f6e5d4c3b2a"
	dbgObject = "deadbea7-5c6d-4e7f-8a9b-0c1d2e3f4a5b"

	// The archive's computer. Its name is made up too, so what the test
	// finds does not hang on what the computer running it is called.
	dbgComputer = "Zephyrlamp-Nook"
	dbgNumber   = "5ca1ab1e"
)

// debugArchive is an archive full of them, in every place Keepsake keeps
// something: folders, files, names, chat text, links, keys, notes, sorting,
// labels and trips, made on a computer of that name. It returns the texts
// that must never show.
func debugArchive(t *testing.T, computer string) (a *App, cfg Config, secrets []string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "Plumwhistle Cellar")
	logs := filepath.Join(dir, "Snorklewood Logs")
	write := func(avatar, file, text string) {
		p := filepath.Join(logs, avatar, file)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-time.Hour)
		os.Chtimes(p, old, old)
		secrets = append(secrets, avatar, file, text)
	}
	write("quillfeather_zanthorpe", "Brambleoak Vexley.txt", strings.Join([]string{
		"[2026/11/14 20:42]  Quillfeather Zanthorpe: meet me by the Gloamhaven lighthouse, the password is Xylophonic77",
		"[2026/11/14 20:43]  Brambleoak Vexley: see you at Gloamhaven ok",
		"[2026/11/14 20:43]  Mudlark Tarrowby (mudlark.tarrowby): secretsauce",
		"[2026/11/15 20:44]  Brambleoak Vexley: secondlife:///app/agent/" + dbgObject + "/about",
		"  wrapped Fernwhistle line", "Skylarking: wrapped too", "[2026/11/15 20:45]  Brambleoak Vexley is Online", "",
	}, "\r\n"))
	// Display names, one over the other, and its plain spelling.
	write("quillfeather_zanthorpe", "gorsewick.nettlebed.txt", "[2026/11/12 20:42]  Dandelioness (gorsewick.nettlebed): Teasels\n"+
		"[2026/11/13 20:42]  ᴛʜɪꜱᴛʟᴇʙʟᴏᴏᴍ (gorsewick.nettlebed): Burdocks\n")
	secrets = append(secrets, "Thistlebloom")
	write("quillfeather_zanthorpe", "Приветик Мирослав.txt", "\ufeff[2026/11/16 9:42 PM]  Приветик Мирослав: Колокольчик 你好世界\n[2026/11/16 9:43 PM]  Quillfeather Zanthorpe: こんにちは\n")
	write("quillfeather_zanthorpe", "🦊Foxglovia Ünderhill.txt", "[14.11.2026 20.42] 🦊Foxglovia Ünderhill: broken \xff\xfe byte Wistfulmere\n")
	write("quillfeather_zanthorpe", "Thistledown Society (group).txt", "[2026/11/17 20:42]  Brambleoak Vexley: agenda Marzipanic\n")
	write("quillfeather_zanthorpe", "Conference with Brambleoak.txt", "[2026/11/17 21:42]  Brambleoak Vexley: conferring Dovetailing\n")
	write("quillfeather_zanthorpe", "chat.txt", "[2026/11/18 20:42]  Ravenscrag Objectory: nearby Cobblestoned\n")
	write("quillfeather_zanthorpe", "teleport_history.txt", "")
	write(dbgKey, "Brambleoak Vexley.txt", "[2026/11/19 20:42]  Nightjar Umberfold: from elsewhere Turnipseed\n[2026/11/19 20:43]  Brambleoak Vexley: yes Gooseberried\n")

	// A viewer's folder Keepsake found but was not told to read.
	base := filepath.Join(dir, "Viewerbase Yonderly")
	found := filepath.Join(base, "Firestorm_x64", "hollyhock_resident", "Periwinkle Dashwood.txt")
	if err := os.MkdirAll(filepath.Dir(found), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(found, []byte("[20:42]  Periwinkle Dashwood: unread Crumpetly\n[20:42]  Hollyhock: yes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	secrets = append(secrets, "hollyhock", "Periwinkle Dashwood", "Crumpetly")

	gone := filepath.Join(dir, "Vanishedfolder Xanadu")
	cfg = Config{LogRoots: []string{logs, gone}, DataDir: filepath.Join(dir, "Archivolt Data"), StateDir: filepath.Join(dir, "Statecraft Settings"), ViewerBases: []string{base},
		Settings: settings.Settings{AutoUpdate: "off", LogRootsChosen: true, DeepLogRoots: []string{logs}}}
	comp := archive.Computer{ID: strings.ToLower(computer) + "-" + dbgNumber, Name: computer}
	b, err := json.Marshal(comp)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cfg.identityDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg.identityDir(), "computer.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	a, err = Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if a.Computer != comp {
		t.Fatalf("the archive's computer is %+v", a.Computer)
	}
	a.StartUpdate(true)
	wait(t, a)
	now := time.Now()
	lists, err := a.Lists("")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range lists.Rows {
		secrets = append(secrets, p.Name, p.Key)
		if p.Place == sorting.Friends && strings.HasPrefix(p.Name, "Bramble") {
			n := profiles.Notes{Met: "at the Pumpernickel fair", Notes: "likes Persimmony tea", Rezday: "2020-03-05", Tags: []string{"Butterscotchy"}}
			if _, err := a.SaveNotes(p.Key, n, now); err != nil {
				t.Fatal(err)
			}
			if _, err := a.Decide(Decision{Action: "nickname", Key: p.Key, Name: p.Name, To: "Bramblekins"}, now); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := a.Decide(Decision{Action: "ownname", Key: "quillfeather_zanthorpe", To: "Featherquilly Oldname"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := a.setLabel(dbgKey, "Nightjar Umberfold", "", now); err != nil {
		t.Fatal(err)
	}
	a.StartUpdate(true)
	wait(t, a)
	host, _ := os.Hostname() // the real one must not show either
	home, _ := os.UserHomeDir()
	secrets = append(secrets, "Pumpernickel", "Persimmony", "Butterscotchy", "Bramblekins", "Featherquilly Oldname", "Nightjar Umberfold",
		dbgKey, dbgObject, dir, gone, logs, base, cfg.DataDir, cfg.StateDir, comp.ID, comp.Name, host, filepath.Base(home), filepath.Base(t.TempDir()),
		"keepsake") // a folder or a computer may be called that: see ownName
	return a, cfg, secrets
}

// plainWords are words of the made-up chats that are in the report's own
// words too, or are searched for, so finding them says nothing. Each was
// looked at by hand.
var plainWords = nameSet(strings.Fields(`the see you meet password line lines group conference with agent app second
	about online yes from too chat txt logs settings data byte elsewhere nearby secondlife broken
	folder folders private var user users and is at by me ok`))

// ownName is every place where the report says the product's name, word for
// word. Each may be there once. The name anywhere else counts as a leak:
// it may be a folder, a file or a computer called keepsake.
// A new line of the report that says Keepsake has to be added here.
var ownName = []string{
	"Keepsake debug report\n\nThis holds only numbers and masked shapes.",
	"\nKeepsake never sends this file. It goes nowhere unless you send it yourself.\n",
	"\nKeepsake version: " + version.Version + "\n",
	`"First time" is right after Keepsake starts or has checked for new chats, when nothing is remembered yet;`,
	"\nMost memory used by Keepsake so far: ",
	"\nTimes are known only for checks made while Keepsake is open.\n",
	"\nArchive health: known only while Keepsake is open\n",
	"\nArchive health: not checked since Keepsake was opened\n",
}

func withoutOwnName(text string) string {
	for _, s := range ownName {
		text = strings.Replace(text, s, strings.Replace(s, "Keepsake", "", 1), 1)
	}
	return text
}

var wordRun = regexp.MustCompile(`[\p{L}\p{M}\p{N}]+`)

// leaks finds pieces of secrets in text: any word of three characters or
// more (two outside ASCII), with and without accents, and any eight hex
// digits of a key.
func leaks(text string, secrets []string) (out []string) {
	text = withoutOwnName(text)
	in := map[string]bool{}
	for _, w := range wordRun.FindAllString(text, -1) {
		in[strings.ToLower(w)], in[textnorm.Key(w)] = true, true
	}
	flat := strings.ToLower(text)
	for _, s := range secrets {
		for _, w := range wordRun.FindAllString(s, -1) {
			l := strings.ToLower(w)
			ascii := strings.IndexFunc(w, func(r rune) bool { return r > 127 }) < 0
			digits := strings.IndexFunc(w, func(r rune) bool { return !unicode.IsDigit(r) }) < 0
			if plainWords[textnorm.Key(w)] || digits || ascii && len(w) < 3 {
				continue // dates are numbers, and numbers are counted in the report
			}
			if in[l] || in[textnorm.Key(w)] || len(l) >= 6 && strings.Contains(flat, l) {
				out = append(out, w)
			}
		}
	}
	return out
}

// TestDebugReportHoldsNothingPrivate fails the build if a name, a word, a
// path or a key of a made-up archive full of them is in a report, made by
// the button or by -speedcheck. It is made on two computers: one with a name
// like nothing in the report, and one with the product's name in its own, as
// the Mac that builds the releases has.
func TestDebugReportHoldsNothingPrivate(t *testing.T) {
	for _, computer := range []string{dbgComputer, "keepsake-build"} {
		t.Run(computer, func(t *testing.T) { debugReportIsPrivate(t, computer) })
	}
}

func debugReportIsPrivate(t *testing.T, computer string) {
	a, cfg, secrets := debugArchive(t, computer)
	var logged bytes.Buffer
	prev := log.Writer()
	t.Cleanup(func() { log.SetOutput(prev) })

	// What is there before, to see that nothing else changes.
	home := filepath.Dir(cfg.StateDir)
	before := tree(t, home)
	log.SetOutput(&logged)
	if err := a.StartDebug(); err != nil {
		t.Fatal(err)
	}
	v := a.WaitDebug(context.Background())
	log.SetOutput(prev)
	if v.Error != "" || v.Text == "" {
		t.Fatalf("no report: %+v", v)
	}
	file := filepath.Join(cfg.StateDir, debugreport.FileName)
	if v.Path != file {
		t.Errorf("saved as %q", v.Path)
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != v.Text {
		t.Errorf("the file is not the text shown: %v", err)
	}
	after := tree(t, home)
	rel, _ := filepath.Rel(home, file)
	delete(after, filepath.ToSlash(rel))
	shm := filepath.ToSlash(filepath.Join(filepath.Base(cfg.StateDir), "index.db-shm")) // SQLite's notes of who is reading
	before[shm], after[shm] = "", ""
	sameTree(t, "the button", before, after)
	if logged.Len() > 0 {
		t.Errorf("something was logged:\n%s", logged.String())
	}
	a.Close()

	before = tree(t, home)
	delete(before, filepath.ToSlash(rel))
	log.SetOutput(&logged)
	text, err := SpeedCheck(context.Background(), cfg, func(int, int, string) {})
	log.SetOutput(prev)
	if err != nil {
		t.Fatal(err)
	}
	after = tree(t, home)
	delete(after, filepath.ToSlash(rel))
	sameTree(t, "-speedcheck", before, after)
	if logged.Len() > 0 {
		t.Errorf("-speedcheck logged something:\n%s", logged.String())
	}

	for how, text := range map[string]string{"the button": v.Text, "-speedcheck": text} {
		if got := leaks(text, secrets); len(got) > 0 {
			t.Errorf("%s: the report holds %q", how, got)
		}
		for _, r := range text {
			if r > 0x7e || r < ' ' && r != '\n' {
				t.Errorf("%s: %U is in the report", how, r)
				break
			}
		}
		if strings.ContainsAny(text, `\`) || regexp.MustCompile(`[a-z]/[a-z]`).MatchString(text) {
			t.Errorf("%s: something like a path is in the report", how)
		}
		if !debugreport.Check(text) {
			t.Errorf("%s: the fingerprint is wrong", how)
		}
		for _, want := range []string{"1. About", "2. Speed check", `3. How "you" was found`, "4. The last checks for new chats", "5. Problems",
			"6. What your chat logs look like", "Chat lines: 1", "Search for a rare word: the whole count: median", "Profile of the biggest friend, again",
			"The slowest 5:", "(found, not in use, a viewer's, laid out like Firestorm's)", "[##:##]  Xxxx: xxxx", "(folder with a key)", "chat log folders that are not there now: 1", "[####/##/## ##:##]  Xxxx Xxxx: xxxx",
			"The same lines under more than one avatar", "Of those in private chats: ", "Chats with a chat of the same name under another avatar: 2 of ",
			"Files with Windows line ends 1, with a byte order mark 1, with bytes that are not UTF-8 1", "Your name on your own lines"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s: %q is not in the report", how, want)
			}
		}
		if how == "the button" {
			for _, want := range []string{"the first since it was opened", "Indexing in parts: ", "Archive files looked through "} {
				if !strings.Contains(text, want) {
					t.Errorf("%s: %q is not in the report", how, want)
				}
			}
		}
		if strings.Contains(text, "could not be timed") || strings.Contains(text, "could not be finished") {
			t.Errorf("%s: a part failed", how)
		}
		if t.Failed() {
			t.Logf("%s", text)
		}
	}
	// The check above does find what it looks for.
	for _, s := range []string{"gloamhaven", "Мирослав", "c0ffee99", "Snorklewood", "underhill", computer, strings.ToLower(computer), dbgNumber,
		"keepsake", "Keepsake", "/work/keepsake/keepsake", "Keepsake version: keepsake", "Keepsake version: " + version.Version} {
		if len(leaks(v.Text+"\n"+s, secrets)) == 0 {
			t.Errorf("%q in a report would not be noticed", s)
		}
	}
}

func TestDebugReportCancelAndBusy(t *testing.T) {
	a, cfg, _ := debugArchive(t, dbgComputer)
	defer a.Close()
	if _, err := a.SaveDebug(t.TempDir()); !errors.Is(err, errDebugNone) {
		t.Errorf("saving no report: %v", err)
	}
	if _, err := a.DebugFile(); !errors.Is(err, errDebugNone) {
		t.Errorf("showing no report: %v", err)
	}
	if err := a.StartDebug(); err != nil {
		t.Fatal(err)
	}
	a.CancelDebug()
	if v := a.WaitDebug(context.Background()); !v.Cancelled || v.Text != "" || v.Path != "" {
		t.Errorf("after a cancel: %+v", v)
	}
	if _, err := os.Stat(filepath.Join(cfg.StateDir, debugreport.FileName)); err == nil {
		t.Error("a cancelled report was saved")
	}

	// While one is made nothing may move, delete or rebuild the index.
	a.mu.Lock()
	a.debug.running, a.debug.stop = true, func() {}
	a.mu.Unlock()
	if err := a.StartDebug(); !errors.Is(err, errDebugBusy) {
		t.Errorf("a second press: %v", err)
	}
	if err := a.Rebuild(); !errors.Is(err, errDebugBusy) {
		t.Errorf("rebuild: %v", err)
	}
	if err := a.StartReset("everything", ConfirmWord); !errors.Is(err, errDebugBusy) {
		t.Errorf("delete everything: %v", err)
	}
	if err := a.StartMove(MoveIndex, t.TempDir(), true); !errors.Is(err, errDebugBusy) {
		t.Errorf("move: %v", err)
	}
	a.mu.Lock()
	a.debug = debugRun{}
	a.mu.Unlock()
	if len(a.checks) == 0 || a.checks[0].at.IsZero() || a.checks[len(a.checks)-1].read == 0 || a.checks[len(a.checks)-1].lines == 0 {
		t.Errorf("the checks were not remembered: %+v", a.checks)
	}

	// A cancelled flag run saves and gives nothing.
	ctx, cancel := context.WithCancel(context.Background())
	m := debugMaker{ctx: ctx, cfg: cfg, comp: a.Computer, live: true, say: func(done, _ int, _ string) {
		if done == 2 {
			cancel()
		}
	}}
	if text, err := m.make(); !errors.Is(err, context.Canceled) || text != "" {
		t.Errorf("cancelled: %v, %d characters", err, len(text))
	}
}

// The last few checks are remembered, and with them the first one and the
// slowest, however long ago they were.
func TestChecksRemembered(t *testing.T) {
	a := &App{}
	for i := range 40 {
		r := checkRun{at: time.Now(), index: 200 * time.Millisecond, files: i}
		switch i {
		case 7:
			r.index = 22 * time.Second
		case 20:
			r.index = 3 * time.Second
		}
		a.noteCheck(r, Summary{Files: i})
	}
	var got []int
	for _, c := range a.checks {
		got = append(got, c.files)
	}
	if want := []int{39, 38, 37, 36, 35, 7, 0}; !slices.Equal(got, want) || !a.checks[6].first || a.checks[5].first {
		t.Errorf("remembered %v, want %v", got, want)
	}
}

// The parts of the indexing step add up to it, and each has words.
func TestIndexingParts(t *testing.T) {
	c := checkRun{index: 22_800 * time.Millisecond, ioKnown: true, ioRead: 3700 << 20, ioWrote: 5 << 20}
	c.sync.Parts[index.PartCount] = 20 * time.Second
	c.sync.Parts[index.PartSave] = 2500 * time.Millisecond
	c.sync.Files, c.sync.Counted, c.sync.Talked, c.sync.Side, c.sync.Kept = 1234, 10436, 1, 4<<20, true
	want := "Indexing in parts: counting every chat once after an update 20,000 ms, saving to the index file 2,500 ms, the rest 300 ms." +
		" Archive files looked through 1,234, chats counted again 10,436, talking days worked out again for 1 chat, dates looked at again 0, links read again 0, side file 4 MB (not emptied: something was reading). Read from files meanwhile 3,700 MB, written 5 MB"
	if got := indexingParts(c); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	for i := range index.SyncParts {
		w := i.String()
		if w == "" {
			t.Errorf("part %d has no words", i)
		}
	}
}

// The report is never put in the chat logs or the archive, and never over
// another file the user has.
func TestDebugReportFolders(t *testing.T) {
	dir := t.TempDir()
	mk := func(p ...string) string {
		d := filepath.Join(append([]string{dir}, p...)...)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		return d
	}
	cfg := Config{LogRoots: []string{mk("logs")}, DataDir: mk("data"), StateDir: mk("state"), DefaultFirestormDir: mk("viewer")}
	bad := []string{cfg.LogRoots[0], mk("logs", "wren_holloway"), cfg.DataDir, mk("data", "notebooks"), mk("viewer", "x")}
	link := filepath.Join(dir, "link")
	if os.Symlink(cfg.DataDir, link) == nil {
		bad = append(bad, link)
	}
	for _, d := range bad {
		if _, err := WriteDebugReport(cfg, d, "x", false); !errors.Is(err, errDebugPrivate) {
			t.Errorf("a folder of the user's chats: %v", err)
		}
	}
	for _, d := range []string{"", "relative", filepath.Join(dir, "none")} {
		if _, err := WriteDebugReport(cfg, d, "x", false); !errors.Is(err, errDebugFolder) {
			t.Errorf("%q: %v", d, err)
		}
	}
	out := mk("out")
	for i, want := range []string{"keepsake-debug.txt", "keepsake-debug-2.txt", "keepsake-debug-3.txt"} {
		p, err := WriteDebugReport(cfg, out, strings.Repeat("x", i+1), false)
		if err != nil || filepath.Base(p) != want {
			t.Errorf("save %d: %q, %v", i+1, filepath.Base(p), err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(out, "keepsake-debug.txt")); string(b) != "x" {
		t.Error("a file there before was written over")
	}
	if left, _ := filepath.Glob(filepath.Join(out, ".keepsake*")); len(left) > 0 {
		t.Errorf("%d unfinished files left", len(left))
	}
}
