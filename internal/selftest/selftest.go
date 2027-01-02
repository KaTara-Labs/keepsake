// Package selftest is Keepsake's headless self-test (the -selftest
// option): one command that runs the risky features end to end on made-up
// chat logs in a throwaway folder, with no window, no message boxes and
// no real data, and prints a pass or fail line for each step.
//
// It exists so a tester can check a build on Windows from a .bat file
// without anyone watching the screen. The Go tests cover the same ground
// in more detail; this runs the real program on the real file system of
// the computer it is on.
//
// The report gives counts and pass or fail only. The chat lines are
// invented here, and even so none is printed.
package selftest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/archive"
	"keepsake/internal/index"
	"keepsake/internal/reset"
	"keepsake/internal/server"
	"keepsake/internal/settings"
	"keepsake/internal/version"
)

// The files the self-test writes into its folder, besides its throwaway
// logs, archive, settings and backup.
const (
	ReportName = "selftest-report.txt"
	LogName    = "selftest-keepsake.log"
)

// words are searched before and after each step; every one occurs in the
// made-up logs.
var words = []string{"lantern", "harbour", "teapot", "lantern AND harbour", "from:Cobalt", "/t[e3]apot/"}

// Run runs the self-test in dir, which must be empty or not exist yet, and
// writes the report to out and to dir/ReportName. It reports whether every
// step passed.
func Run(dir string, out io.Writer) (bool, error) {
	if !filepath.IsAbs(dir) {
		return false, errors.New("give the whole path to an empty folder for the self-test")
	}
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return false, errors.New("the self-test folder must be empty, so the test can never touch anything else")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	f, err := os.Create(filepath.Join(dir, ReportName))
	if err != nil {
		return false, err
	}
	closed := false
	defer func() {
		if !closed {
			f.Close()
		}
	}()
	// Keepsake's own log lines (counts only) go to a file of their own
	// beside the report, not to the screen.
	if lf, err := os.Create(filepath.Join(dir, LogName)); err == nil {
		defer lf.Close()
		prev := log.Writer()
		log.SetOutput(lf)
		defer log.SetOutput(prev)
	}
	// The report goes to the file first, and to the screen only as well as
	// it can: started with no console (Windows), writing to the screen
	// fails, and the file must still get every line (v0.13.3).
	r := &run{dir: dir, w: reportWriter{file: f, screen: out}}
	r.say("%s %s self-test, %s", version.Name, version.Version, time.Now().Format("2006-01-02 15:04:05"))
	r.say("Made-up chat logs only, in a throwaway folder. Counts only: no chat text, no names, no paths.")
	ok := r.all()
	r.say("")
	if ok {
		r.say("RESULT: PASS (%d of %d steps)", r.passed, r.steps)
	} else {
		r.say("RESULT: FAIL (%d of %d steps passed)", r.passed, r.steps)
	}
	// Flush and close the report before the program exits, so nothing is
	// left unwritten however Keepsake was started.
	closed = true
	if err := errors.Join(r.err, f.Sync(), f.Close()); err != nil {
		return false, fmt.Errorf("could not write the self-test report: %w", err)
	}
	return ok, nil
}

// reportWriter writes the report to its file, and to the screen when
// there is one. Before v0.13.3 the two were joined with io.MultiWriter,
// screen first; that stops at the first writer that fails, so with no
// console every line was lost before it reached the file, and the file
// stayed empty. A screen that fails is now simply skipped.
type reportWriter struct {
	file   io.Writer
	screen io.Writer
}

func (w reportWriter) Write(p []byte) (int, error) {
	n, err := w.file.Write(p)
	if w.screen != nil {
		_, _ = w.screen.Write(p)
	}
	return n, err
}

type run struct {
	dir           string
	w             io.Writer
	err           error // the first failure to write the report file
	steps, passed int
	a             *app.App
	logs, backup  string
	clock         time.Time // the made-up logs' file times, always well in the past
}

func (r *run) say(format string, args ...any) {
	if _, err := fmt.Fprintf(r.w, format+"\n", args...); err != nil && r.err == nil {
		r.err = err
	}
}

// check records one step. A failed step stops the run when stop is set,
// because the ones after it would only fail for the same reason.
func (r *run) check(name string, ok bool, detail string, args ...any) bool {
	r.steps++
	word := "FAIL"
	if ok {
		word = "PASS"
		r.passed++
	}
	r.say("%s  %2d %s: %s", word, r.steps, name, fmt.Sprintf(detail, args...))
	return ok
}

func (r *run) all() bool {
	r.logs = filepath.Join(r.dir, "logs")
	r.backup = filepath.Join(r.dir, "backup")
	r.clock = time.Now().Add(-time.Hour)
	if err := r.makeLogs(); err != nil {
		return r.check("make made-up logs", false, "%v", err)
	}
	a, err := app.Open(app.Config{
		LogRoots: []string{r.logs}, DataDir: filepath.Join(r.dir, "archive"), StateDir: filepath.Join(r.dir, "state"),
		DefaultDataDir: filepath.Join(r.dir, "archive"), DefaultLogRoots: []string{r.logs},
		Settings: settings.Settings{AutoUpdate: "off"},
	})
	if err != nil {
		return r.check("open", false, "%v", err)
	}
	r.a = a
	defer a.Close()

	// 1. First update.
	a.StartUpdate(true)
	r.waitIdle()
	first := r.counts()
	if !r.check("first update", first[0] > 0 && r.allFound(first), "%s", countWords(first)) {
		return false
	}
	golden := r.results()

	// The Friends and Groups view, through the local web server.
	if !r.friendsAndGroups() {
		return false
	}

	// Sorting the tabs (v0.11.1), through the local web server too.
	if !r.sortingSteps() {
		return false
	}
	// "Same chat?" suggestions (v0.11.2), on an archive of their own.
	if !r.sameSteps() {
		return false
	}
	// "Names in this row", Split off and rare copy tails (v0.11.3), on an
	// archive of their own too.
	if !r.splitSteps() {
		return false
	}
	// First names and nicknames in Everywhere (v0.11.4).
	if !r.nameSteps() {
		return false
	}
	// The Rules page and "Why is this here?" (v0.13.0), on an archive of
	// their own.
	if !r.rulesSteps() {
		return false
	}
	// Show profile (v0.14.0), on an archive of its own.
	if !r.profileSteps() {
		return false
	}
	sortingFile := filepath.Join(r.dir, "archive", archive.NotebooksDir, a.Computer.ID, archive.SortingName)
	sortingBefore := fileHash(sortingFile)
	// A friend's picture and notes (v0.15.0) in the main archive, so the
	// health check, backups and resets below cover them.
	notebook := filepath.Join(r.dir, "archive", archive.NotebooksDir, a.Computer.ID)
	mineBefore, _ := r.addMine()

	// 2. Check archive health.
	if !r.healthy("check archive health") {
		return false
	}

	// 3 and 4. Backup, then a second one that copies nothing new.
	os.MkdirAll(r.backup, 0o755)
	if _, err := a.SetBackupFolder(r.backup, true); err != nil {
		return r.check("choose backup folder", false, "%v", err)
	}
	if res := r.job(func() error { return a.StartBackup(false) }); !r.check("first backup", res.OK && res.Backup != nil && res.Backup.Copied > 0, "%s", backupWords(res)) {
		return false
	}
	if res := r.job(func() error { return a.StartBackup(false) }); !r.check("second backup copies nothing new", res.OK && res.Backup != nil && res.Backup.Copied == 0, "%s", backupWords(res)) {
		return false
	}
	r.check("backup holds the pictures and notes", len(mineBefore) == 3 && same(mineBefore, mineFiles(filepath.Join(r.backup, archive.NotebooksDir, a.Computer.ID))),
		"profiles.json, its copy and the picture compared byte for byte")
	// A missing picture is only a note in the health check.
	if pics, _ := os.ReadDir(filepath.Join(notebook, archive.PicturesDir)); len(pics) == 1 {
		p := filepath.Join(notebook, archive.PicturesDir, pics[0].Name())
		b, _ := os.ReadFile(p)
		os.Remove(p)
		res := r.job(a.StartCheck)
		c := res.Check
		r.check("a missing picture is only a note", c != nil && res.OK && c.Damaged == 0 && c.Missing == 0 && len(c.Notes) == 1 && strings.Contains(c.Notes[0].What, "missing; the rest is fine"),
			"no damage reported, one plain note")
		os.WriteFile(p, b, 0o644)
	}

	// 5. Live chat leaves many small chunks; make them look old enough to
	// tidy, back up, and tidy.
	for i := 0; i < 25; i++ {
		if err := r.addLine(fmt.Sprintf("a lantern by the harbour, note %d", i)); err != nil {
			return r.check("add live lines", false, "%v", err)
		}
		a.StartUpdate(true)
		r.waitIdle()
	}
	small := r.ageChunks(10 * 24 * time.Hour)
	golden = r.results()
	before := r.counts()
	r.check("live lines saved", before[0] == first[0]+25, "%s, %s", plural(small, "small archive file"), countWords(before))
	if res := r.job(func() error { return a.StartBackup(false) }); !r.check("backup before tidy", res.OK, "%s", backupWords(res)) {
		return false
	}
	res := r.job(func() error { return a.StartTidy(app.TidyAsk{}) })
	if !r.check("tidy archive", res.OK && res.Tidy != nil && res.Tidy.Merged > 0, "%s", tidyWords(res)) {
		return false
	}
	r.check("same search results after tidy", r.results() == golden, "%s", countWords(r.counts()))
	r.healthy("check archive health after tidy")

	// 6. Delete search index: rebuilt from the archive, same results.
	archiveBefore := tree(filepath.Join(r.dir, "archive"))
	res = r.job(func() error { return a.StartReset(reset.Index, app.ConfirmWord) })
	r.waitIdle() // the rebuild that follows
	r.check("delete search index", res.OK && res.Reset != nil && res.Reset.Deleted > 0, "%s", resetWords(res))
	r.check("same search results after the index was rebuilt", r.results() == golden, "%s", countWords(r.counts()))
	r.check("archive unchanged by deleting the index", same(archiveBefore, tree(filepath.Join(r.dir, "archive"))), "%s compared byte for byte", plural(len(archiveBefore), "file"))

	// 7. A wrong word deletes nothing.
	err = a.StartReset(reset.Everything, "delete")
	r.check("wrong word refused", err != nil && same(archiveBefore, tree(filepath.Join(r.dir, "archive"))), "nothing deleted")

	// 8. Reset settings: the backup folder is forgotten, the archive stays.
	res = r.job(func() error { return a.StartReset(reset.Settings, app.ConfirmWord) })
	cfg := a.Config()
	r.check("reset settings", res.OK && cfg.Settings.BackupDir == "" && same(archiveBefore, tree(filepath.Join(r.dir, "archive"))), "%s; archive unchanged", resetWords(res))
	r.check("sorting decisions kept by Reset settings and Delete search index", sortingBefore != "" && fileHash(sortingFile) == sortingBefore, "sorting.json compared byte for byte")
	r.check("nicknames kept by Reset settings and Delete search index", r.nicknames() == "Coby", "the nickname is still there")
	r.check("pictures and notes kept by Reset settings and Delete search index", len(mineBefore) == 3 && same(mineBefore, mineFiles(notebook)), "profiles.json and the picture compared byte for byte")

	// 9. Delete everything: chat logs, backup, another computer's notebook
	// and a file of the user's own stay byte for byte.
	other := filepath.Join(r.dir, "archive", archive.NotebooksDir, "willow-laptop-99887766")
	os.MkdirAll(other, 0o755)
	os.WriteFile(filepath.Join(other, archive.ManifestName), []byte(`{"computer":"willow-laptop-99887766","name":"Willow laptop","files":{}}`), 0o644)
	own := filepath.Join(r.dir, "archive", "my notes.txt")
	os.WriteFile(own, []byte("a file of the user's own"), 0o644)
	keep := []struct {
		what, dir string
		before    map[string]string
	}{{"chat logs", r.logs, tree(r.logs)}, {"backup folder", r.backup, tree(r.backup)}, {"other computer's notebook", other, tree(other)}}
	oldID := a.Computer.ID
	res = r.job(func() error { return a.StartReset(reset.Everything, app.ConfirmWord) })
	r.check("delete everything", res.OK && res.Reset != nil && res.Reset.Deleted > 0, "%s", resetWords(res))
	for _, k := range keep {
		r.check(k.what+" untouched", same(k.before, tree(k.dir)), "%s compared byte for byte", plural(len(k.before), "file"))
	}
	_, ownErr := os.Stat(own)
	_, nbErr := os.Stat(filepath.Join(r.dir, "archive", archive.NotebooksDir, oldID))
	r.check("only Keepsake's own files deleted", ownErr == nil && errors.Is(nbErr, fs.ErrNotExist), "the user's file stays, the old notebook folder is gone")
	_, sortErr := os.Stat(sortingFile)
	r.check("delete everything removes the sorting decisions", errors.Is(sortErr, fs.ErrNotExist), "sorting.json and its copy are gone with the archive")
	_, profErr := os.Stat(filepath.Join(notebook, archive.ProfilesName))
	_, picErr := os.Stat(filepath.Join(notebook, archive.PicturesDir))
	r.check("delete everything removes the pictures and notes", errors.Is(profErr, fs.ErrNotExist) && errors.Is(picErr, fs.ErrNotExist), "profiles.json, its copy and the pictures folder are gone with the archive")
	st, _ := a.Status()
	r.check("back to first-run state", st.Fresh && st.AutoPaused && a.Computer.ID != oldID && r.counts()[0] == 0, "new computer ID, empty index, nothing read until Check for new chats")

	// 10. Check for new chats builds a correct archive again from the logs.
	a.StartUpdate(true)
	r.waitIdle()
	r.check("check for new chats rebuilds the archive", r.results() == golden, "%s", countWords(r.counts()))
	r.check("delete everything removes the nicknames", r.nicknames() == "", "no nickname left")
	r.healthy("check archive health after starting again")

	// 11. Export (v0.17.0), on an archive of its own; last, so the steps
	// before keep their numbers.
	r.exportSteps()

	// 12. Tidy up (v0.18.0): the bell, the page's settings, the Export
	// button, the HTML export's looks and save names; last again.
	r.tidyUpSteps()

	// 13. Travel (v0.19.0): the teleport list, origins, notes, pictures
	// and export, on an archive of its own; last again.
	r.travelSteps()

	// 14. Import chats (v0.20.0): preview, import, twice, the folder only
	// read, leftovers, the log; last again.
	r.importSteps()

	// 15. Every Browse… button is wired (v0.20.1): a static check of the
	// page and settings.js as they ship; last again.
	r.browseWired()

	// 16. Settings, Avatars (v0.21.0): which avatars are read, the bell
	// for a new avatar folder, Change History, import and -logs; last
	// again.
	r.avatarSteps()

	// 17. The "your avatar" wording (v0.21.1): every string in one
	// place, none of the old ones left; last again.
	r.wordingSteps()

	// 18. Viewer detection (v0.21.1) on a made-up base folder, the new
	// viewer bell and the vanished folder bell; last again.
	r.viewerSteps()

	// 19. The first-run Welcome guide (v0.21.1) on made-up folders; last
	// again.
	r.welcomeSteps()

	// 20. Looking again for viewers (v0.21.1 part D).
	r.alwaysSteps()

	// 21. The fixes rolled into v0.21.1 (part E).
	r.fixSteps()

	// 22. The fixes made on v0.21.1 before merging: Imported chats in
	// Settings, the Start button in every look, the empty-search line.
	r.mergeFixSteps()

	// 23. The Welcome guide's look and polish (v0.21.1, from a run in
	// the real window): a look picked in the guide stays while it is open,
	// and the guide is branded only from the brand folder.
	r.welcomePolishSteps()

	// 24. Welcome step 1's two cards and only the looks' own colours
	// (v0.21.1, from the eyes-on run): what Keepsake does and does not
	// do, with a sentence that matches the code, and no yellow anywhere.
	r.welcomeCopyColourSteps()

	// 25. Aurora read like Firestorm, marked Beta, with Name this account;
	// Find my chat logs myself; Help's format section; Travel for an
	// Aurora account (v0.21.2).
	r.auroraSteps()

	// 26. The app-wide look (v0.22.0): the seal in the header, the
	// website's atmosphere with flat lists, the watermark in empty panels,
	// the footer, the grimlins' waiting lines and the small fixes.
	r.lookSteps()

	// 27. Aurora's chat_logs\<grid> subfolders (v0.22.1): read deep, keyed
	// by their path, Firestorm still flat, Find my chat logs myself too.
	r.nestedSteps()

	// 28. The viewer picker (v0.22.2): four rows, one step per viewer,
	// Aurora's folders, Do this later, the guards, the bell for a new
	// folder, Settings' ticks and an existing install's folders.
	r.pickerSteps()

	// 29. Show me this folder (v0.22.4): a link by every chat log folder
	// listed, only a folder Keepsake knows, kind words when it was moved.
	r.showFolderSteps()

	// 30. The official Second Life viewer (v0.22.5): its real folder shape
	// read, the junk beside the chats ignored, its IM names joined with
	// Firestorm's, and no longer marked Beta (Aurora still is).
	r.officialSteps()

	// 31. Hand-hold the viewer picker (v0.22.6): the first screen's line,
	// every step's three parts, the stuck-proof panel, chats one folder
	// down offered, Do this later's words, the same panel in Settings.
	r.handholdSteps()
	// 32. Dates and times from anywhere (v0.23.0): other date and time
	// styles read by themselves, a folder nothing settles asks once, the
	// answer sticks and changes no archive key.
	r.datesSteps()
	// 33. Name your Aurora accounts and the always-available date setting
	// (v0.23.1): names in the picker, on the Your avatar row and in
	// Settings, "Aurora account N" kept, Change History; Dates in your
	// chats always shown, Automatic, Day first and Month first.
	r.accountNameSteps()
	r.dateSettingSteps()
	// 34. Grouped accounts, rename every avatar and the Change History
	// button (v0.23.2): one heading and one box per account, "ending in"
	// from one constant, names for any avatar with Back to the original
	// name, chat text and exports unchanged, the button's tally.
	r.renameSteps()
	// 35. A calmer top row and Settings sections that fold (v0.23.3): no
	// pencil after a chip, one Rename button on Settings' rows, every
	// section folding with its line and badge, Open all and Close all,
	// jumps that open their section, the open ones kept; last again.
	r.sectionSteps()
	// 36. Two keyboard-focus fixes (v0.23.4): each Help link ends on its
	// Help box's summary, and after a rename in Settings the keyboard is
	// back on that avatar's Rename button though the list re-sorted.
	r.focusSteps()
	// 37. The v0.23.6 release-candidate fixes: Clean up for Tidy
	// archive's set-aside files and for the old copy a move of the archive
	// leaves (never a delete left to the user), read problems you can't
	// miss, and Settings drawing only its newest answer.
	r.rcSteps()
	r.nearbyTierSteps()
	// 38. v0.24.1's small polish from the real-world checks: the Checking
	// for new chats line stands out, the user's own lines in the accent,
	// Change History names who was not with you, and the pill's two rare
	// messages stay readable. Since v0.24.2 also: Change History after an
	// Undo, the search hint, and no internal names in the page's files.
	r.polishSteps()
	// 39. A new user's first hour (v0.99.3): the box about the Downloads
	// folder, folders read without looking frozen, Find my chat logs
	// myself and Added chats, every avatar's folder, and the first copy.
	r.firstHourSteps()
	// 40. Other is the one way to add a folder by hand (v0.99.4).
	r.otherSteps()
	// 41. Quiet checking and one header for every chat (v0.99.5).
	r.quietSteps()
	// 42. The small "i" (v0.99.6): the only thing that shows a hint.
	r.infoSteps()
	// 43. The update check, finding a name, New chats found (v0.99.9).
	r.updateAndNameSteps()
	// Make a debug report (v1.2.4).
	r.debugReportSteps()
	// 44. Visit website and Feedback, and no buttons under the list (v0.99.10).
	r.feedbackSteps()
	// 45. The header on one row (v0.99.11).
	r.oneRowStep()
	// 46. Everywhere at once, a name opens its whole chat, Clear all and the
	// missing hints (v0.99.13).
	r.startOverSteps()
	// 47. Names in place of links, a backup into a busy folder, and the
	// warning about cloud folders (v0.99.14).
	r.namesCloudSteps()
	// 48. Nearby chat in a tab of its own (v0.99.15).
	r.nearbyTabSteps()
	// 49. The page stays put, and quoted words are whole words (v0.99.16).
	r.stayPutSteps()
	// 50. The parcel drop between two computers (v1.2.0).
	r.parcelSteps()
	// 51. Which lines are the user's own (v1.2.3).
	r.ownLineSteps()
	// 52. Display names, and the menu on a name (v1.2.9).
	r.knownNameSteps()
	// 53. A search index made by another version (v1.2.10).
	r.reindexSteps()
	return r.passed == r.steps
}

// makeLogs writes made-up Firestorm logs for two invented avatars.
func (r *run) makeLogs() error {
	chats := map[string][]string{
		"wren_holloway/Cobalt Quill.txt": {"Cobalt Quill: shall we light the lantern?", "Wren Holloway: the teapot is on", "Cobalt Quill: meet me at the harbour"},
		"wren_holloway/chat.txt": {"Maple Fairweather: lovely harbour tonight", "Wren Holloway: a lantern AND a teapot, perfect",
			// First names and nicknames (v0.11.4): "Cobalt" twice as a
			// whole word (once as a common word, the noise the switch is
			// for), a nickname, and a longer word that must not count.
			"Juno Brightwell: Cobalt brought scones", "Juno Brightwell: the cobalt glaze is lovely",
			"Juno Brightwell: ask Coby about the kettle", "Juno Brightwell: Cobaltine is not a name"},
		"orla_penhallow/Rowan Ellery.txt": {"Rowan Ellery: the old lantern by the harbour", "Orla Penhallow: t3apot jokes again"},
		// For the Friends and Groups view: a friend both avatars IM'd, a
		// group where that friend speaks, and nearby chat that names them.
		"orla_penhallow/Cobalt Quill.txt":      {"Cobalt Quill: good morning", "Orla Penhallow: morning to you"},
		"wren_holloway/Tea Garden (group).txt": {"Cobalt Quill: the kettle is on", "Juno Brightwell: lovely"},
		"orla_penhallow/chat.txt":              {"Juno Brightwell: has anyone seen Cobalt Quill today"},
		// For sorting (v0.11.1): a copy of the group whose name kept an
		// extra "(group)", a conference in the "hash" shape, and a system
		// notice whose name is only symbols.
		"wren_holloway/Tea Garden (group) (group)-2026-01.txt":                             {"Juno Brightwell: a copied group line"},
		"wren_holloway/Bram Oakes Conference hash02ada434-79f3-4c11-9e2a-0000000000aa.txt": {"Bram Oakes: quick shopping chat", "Juno Brightwell: on my way"},
		"wren_holloway/(___)_(___).txt":                                                    {"(___)_(___): a sorting notice"},
	}
	for rel, lines := range chats {
		p := filepath.Join(r.logs, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		var b strings.Builder
		for i, l := range lines {
			fmt.Fprintf(&b, "[2026/11/%02d 20:%02d]  %s\n", 10+i, i, l)
		}
		if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
			return err
		}
		if err := r.settle(p); err != nil {
			return err
		}
	}
	return nil
}

// addLine adds a line to a chat, as Firestorm does during live chat.
func (r *run) addLine(text string) error {
	p := filepath.Join(r.logs, "wren_holloway", "Cobalt Quill.txt")
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(f, "[2026/11/20 21:00]  Cobalt Quill: %s\n", text)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return r.settle(p)
}

// settle gives a log file a time in the past, so Keepsake does not wait
// for it as for a chat Firestorm is still writing (see update.Grace).
// Each file gets a later time than the last, so every change is seen.
func (r *run) settle(p string) error {
	r.clock = r.clock.Add(time.Second)
	return os.Chtimes(p, r.clock, r.clock)
}

// ageChunks makes this computer's chunks look old, as they would be a week
// after live chat, and returns how many there are.
func (r *run) ageChunks(age time.Duration) int {
	dir := filepath.Join(r.a.Config().DataDir, archive.NotebooksDir, r.a.Computer.ID)
	entries, _ := os.ReadDir(dir)
	old := time.Now().Add(-age)
	n := 0
	for _, e := range entries {
		if archive.IsChunk(e.Name()) {
			os.Chtimes(filepath.Join(dir, e.Name()), old, old)
			n++
		}
	}
	return n
}

// waitIdle waits until no job runs.
func (r *run) waitIdle() {
	deadline := time.Now().Add(5 * time.Minute)
	for time.Now().Before(deadline) {
		if st, err := r.a.Status(); err == nil && !st.Running {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// job starts a job and returns how it ended.
func (r *run) job(start func() error) app.JobResult {
	if err := start(); err != nil {
		return app.JobResult{Error: err.Error()}
	}
	r.waitIdle()
	st, err := r.a.Status()
	if err != nil || st.Job == nil {
		return app.JobResult{Error: "no result"}
	}
	return *st.Job
}

func (r *run) healthy(name string) bool {
	res := r.job(r.a.StartCheck)
	c := res.Check
	if c == nil {
		return r.check(name, false, "%s", res.Error)
	}
	return r.check(name, res.OK && c.Damaged == 0 && c.Missing == 0, "%s, %d intact, %d damaged, %d missing", plural(c.Files, "file"), c.Intact, c.Damaged, c.Missing)
}

// counts counts each search word's hits; the first is the busiest word.
func (r *run) counts() []int {
	out := make([]int, len(words))
	for i, w := range words {
		c, err := r.a.Index().Count(context.Background(), w, index.Filters{})
		if err == nil {
			out[i] = c.Total
		}
	}
	return out
}

func (r *run) allFound(c []int) bool {
	for _, n := range c {
		if n == 0 {
			return false
		}
	}
	return true
}

// results fingerprints what the searches find, line by line, so before
// and after can be compared without printing any of it.
func (r *run) results() string {
	h := sha256.New()
	for _, w := range words {
		res, _, err := r.a.Index().Search(context.Background(), w, index.Filters{}, 0, 1000)
		if err != nil {
			fmt.Fprintf(h, "error %s\n", w)
			continue
		}
		for _, l := range res.Lines {
			fmt.Fprintf(h, "%s|%s|%s\n", l.Chat, l.Stamp, l.Text)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func countWords(c []int) string {
	parts := make([]string, len(c))
	for i, n := range c {
		parts[i] = fmt.Sprint(n)
	}
	return "search hits " + strings.Join(parts, "/")
}

func backupWords(res app.JobResult) string {
	if res.Backup == nil {
		return "did not run: " + res.Error
	}
	return fmt.Sprintf("%s in the backup, %d copied and checked", plural(res.Backup.Files, "file"), res.Backup.Copied)
}

func tidyWords(res app.JobResult) string {
	if res.Tidy == nil {
		return "did not run: " + res.Error
	}
	return fmt.Sprintf("%s merged into %d%s", plural(res.Tidy.Merged, "small file"), res.Tidy.Into, map[bool]string{true: ", error: " + res.Error, false: ""}[res.Error != ""])
}

func resetWords(res app.JobResult) string {
	if res.Reset == nil {
		return "did not run: " + res.Error
	}
	s := fmt.Sprintf("%s deleted (%d KB)", plural(res.Reset.Deleted, "file"), res.Reset.Bytes>>10)
	if res.Error != "" {
		s += ", error: " + res.Error
	}
	return s
}

// tree fingerprints every file under root, by path relative to it.
func tree(root string) map[string]string {
	out := map[string]string{}
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		h := sha256.Sum256(b)
		rel, _ := filepath.Rel(root, p)
		out[rel] = hex.EncodeToString(h[:])
		return nil
	})
	return out
}

func same(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// fileHash is a file's SHA-256, or "" if it cannot be read.
func fileHash(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return archive.SumBytes(b)
}

// browseWired checks that every Browse… button in the page has a click
// binding in settings.js that opens the folder window. v0.20.0's Import
// chats dialog had one that nothing bound, so it did nothing.
func (r *run) browseWired() bool {
	page, err1 := server.WebFile("index.html")
	js, err2 := server.WebFile("settings.js")
	if err1 != nil || err2 != nil {
		return r.check("every Browse button is wired", false, "the page files could not be read")
	}
	n, unwired := server.BrowseWiring(page, js)
	return r.check("every Browse button is wired", n > 0 && len(unwired) == 0,
		"%d of %d Browse buttons have a click binding (no HTML parsed)", n-len(unwired), n)
}
