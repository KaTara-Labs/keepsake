package app

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"keepsake/internal/index"
	"keepsake/internal/settings"
)

// The read-problem table (v0.23.6): Windows' messages and those of macOS
// and Linux, each sorted to its plain reason; anything else keeps the
// system's own words. Never "corrupt" or "damaged".
func TestProblemKinds(t *testing.T) {
	cases := []struct{ system, kind string }{
		// Windows.
		{"Access is denied.", ProblemDenied},
		{"The process cannot access the file because it is being used by another process.", ProblemInUse},
		{"The process cannot access the file because another process has locked a portion of the file.", ProblemInUse},
		{"The system cannot find the file specified.", ProblemGone},
		{"The system cannot find the path specified.", ProblemGone},
		{"The device is not ready.", ProblemGone},
		{"The network path was not found.", ProblemGone},
		{"The cloud file provider is not running.", ProblemSyncing},
		{"The cloud operation was not completed before the time-out period expired.", ProblemSyncing},
		{"Access to the cloud file is denied.", ProblemSyncing}, // the sync service's, not a permission
		// macOS and Linux.
		{"permission denied", ProblemDenied},
		{"operation not permitted", ProblemDenied},
		{"no such file or directory", ProblemGone},
		{"resource busy", ProblemInUse},
		{"text file busy", ProblemInUse},
		{"resource deadlock avoided", ProblemSyncing}, // an iCloud file not downloaded yet
		// Anything else.
		{"gzip: invalid header", ProblemOther},
		{"", ProblemOther},
	}
	for _, c := range cases {
		if got := problemKind(c.system); got != c.kind {
			t.Errorf("%q: got %s, want %s", c.system, got, c.kind)
		}
		for _, goos := range []string{"windows", "darwin", "linux"} {
			for _, many := range []bool{false, true} {
				r := problemReason(problemKind(c.system), c.system, goos, many)
				low := strings.ToLower(r)
				if strings.Contains(low, "corrupt") || strings.Contains(low, "damaged") || !strings.Contains(r, "Keepsake tries again at") {
					t.Errorf("%q on %s: %q", c.system, goos, r)
				}
			}
		}
	}
	if r := problemReason(ProblemDenied, "Access is denied.", "windows", false); r != "Windows won't let Keepsake open it; Keepsake tries again at each check" {
		t.Errorf("denied: %q", r)
	}
	if r := problemReason(ProblemInUse, "", "windows", false); r != "another program is using it right now; Keepsake tries again at the next check" {
		t.Errorf("in use: %q", r)
	}
	if r := problemReason(ProblemGone, "", "darwin", false); r != "it isn't there any more (moved, renamed, or its drive isn't connected); Keepsake tries again at each check" {
		t.Errorf("gone: %q", r)
	}
	if r := problemReason(ProblemSyncing, "", "linux", true); r != "your sync service hasn't finished downloading them yet; Keepsake tries again at each check" {
		t.Errorf("syncing, several: %q", r)
	}
	if r := problemReason(ProblemOther, "gzip: invalid header", "windows", false); r != "gzip: invalid header; Keepsake tries again at each check" {
		t.Errorf("other: %q", r)
	}
}

// The problem lines split into where and the system's words, a Windows
// drive's colon included, and the first folders are folders.
func TestReadProblemsSplit(t *testing.T) {
	ps := readProblems([]string{
		`C:\Users\Wren\Firestorm\wren_holloway: open C:\Users\Wren\Firestorm\wren_holloway: Access is denied.`,
		`wren_holloway/Cobalt Quill.txt: open /logs/wren_holloway/Cobalt Quill.txt: no such file or directory`,
		`no colon at all`,
	}, 1, "")
	want := []ReadProblem{
		{What: "folder", Where: `C:\Users\Wren\Firestorm\wren_holloway`, Kind: ProblemDenied, System: "Access is denied."},
		{What: "file", Where: "wren_holloway/Cobalt Quill.txt", Kind: ProblemGone, System: "no such file or directory"},
		{What: "file", Where: "", Kind: ProblemOther, System: "no colon at all"},
	}
	for i, w := range want {
		g := ps[i]
		if g.What != w.What || g.Where != w.Where || g.Kind != w.Kind || g.System != w.System || g.Reason == "" {
			t.Errorf("%d: got %+v, want %+v", i, g, w)
		}
	}
}

// The status line's words: folder and file said right, one reason when
// they share one, and no "file(s)".
func TestUnreadLine(t *testing.T) {
	folder := ReadProblem{What: "folder", Kind: ProblemDenied, System: "Access is denied."}
	file := ReadProblem{What: "file", Kind: ProblemDenied, System: "Access is denied."}
	inuse := ReadProblem{What: "file", Kind: ProblemInUse}
	cases := []struct {
		ps   []ReadProblem
		want string
	}{
		{nil, ""},
		{[]ReadProblem{folder}, "1 folder could not be read: Windows won't let Keepsake open it; Keepsake tries again at each check"},
		{[]ReadProblem{file, file}, "2 files could not be read: Windows won't let Keepsake open them; Keepsake tries again at each check"},
		{[]ReadProblem{folder, file}, "1 file and 1 folder could not be read: Windows won't let Keepsake open them; Keepsake tries again at each check"},
		{[]ReadProblem{inuse}, "1 file could not be read: another program is using it right now; Keepsake tries again at the next check"},
		{[]ReadProblem{file, inuse, inuse}, "3 files could not be read, for different reasons; Keepsake tries again at each check"},
	}
	for _, c := range cases {
		if got := unreadLine(c.ps, "windows"); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
		if strings.Contains(unreadLine(c.ps, "windows"), "(s)") {
			t.Errorf("file(s) in %q", unreadLine(c.ps, "windows"))
		}
	}
}

// A chat log folder Keepsake can't open (chmod 000, as the Windows
// test's helper denied reading one) is said to be a folder, with its reason, by
// a real check for new chats; the other folder is read.
func TestLockedFolderIsAFolder(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs Unix permissions and a user that they apply to")
	}
	dir := t.TempDir()
	logs, locked := filepath.Join(dir, "logs"), filepath.Join(dir, "locked logs")
	avatarLogs(t, logs, map[string]string{"wren_holloway": "lantern"})
	avatarLogs(t, locked, map[string]string{"orla_penhallow": "teapot"})
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	a, err := Open(Config{LogRoots: []string{logs, locked}, DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state"),
		Settings: settings.Settings{AutoUpdate: "off"}})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.StartUpdate(true)
	st := wait(t, a)
	if st.Last == nil || len(st.Last.Unread) != 1 {
		t.Fatalf("unread: %+v", st.Last)
	}
	p := st.Last.Unread[0]
	if p.What != "folder" || p.Kind != ProblemDenied || p.Where != locked {
		t.Fatalf("problem: %+v", p)
	}
	if want := "1 folder could not be read: " + systemName(runtime.GOOS) + " won't let Keepsake open it; Keepsake tries again at each check"; st.Last.UnreadLine != want {
		t.Fatalf("line: %q", st.Last.UnreadLine)
	}
	if st.Stats.Lines == 0 {
		t.Fatal("the other folder was not read")
	}
}

// Not being able to save to the archive folder (v0.23.9) has its own
// words: a file's problem whose path is inside the archive folder, on
// either system, never "could not be read"; the system's last full stop
// is dropped, and other read problems follow it.
func TestNoSaveWords(t *testing.T) {
	cases := []struct {
		line, archive, goos string
		in                  bool
	}{
		{`wren_holloway/Cobalt Quill.txt: open C:\Users\Wren\Keepsake\notebooks\pc\.writing-1.tmp: Access is denied.`, `C:\Users\Wren\Keepsake`, "windows", true},
		{`wren_holloway/Cobalt Quill.txt: open c:/users/wren/keepsake/notebooks/pc/.writing-1.tmp: Access is denied.`, `C:\Users\Wren\Keepsake\`, "windows", true},
		{`wren_holloway/Cobalt Quill.txt: open /data/Keepsake/notebooks/mac/.writing-1.tmp: read-only file system`, "/data/Keepsake", "darwin", true},
		{`wren_holloway/Cobalt Quill.txt: open /data/Keepsake/notebooks/mac/.writing-1.tmp: read-only file system`, "/data/Keep", "darwin", false},
		{`wren_holloway/Cobalt Quill.txt: open /logs/wren_holloway/Cobalt Quill.txt: permission denied`, "/data/Keepsake", "darwin", false},
		{`wren_holloway/Cobalt Quill.txt: open /data/Keepsake/notebooks/mac/.writing-1.tmp: permission denied`, "", "darwin", false},
	}
	for _, c := range cases {
		if got := inArchive(c.line, c.archive, c.goos); got != c.in {
			t.Errorf("inArchive(%q, %q) = %v", c.line, c.archive, got)
		}
	}
	if w := NoSaveWords("Access is denied."); w != "Keepsake could not save to its archive folder: Access is denied. Another program, such as a sync service, may be holding the file; Keepsake tries again at the next check" {
		t.Errorf("words: %q", w)
	}
	save := ReadProblem{What: "archive", Kind: ProblemNoSave, System: "There is not enough space on the disk."}
	file := ReadProblem{What: "file", Kind: ProblemDenied, System: "Access is denied."}
	if got := unreadLine([]ReadProblem{save, save}, "windows"); got != "Keepsake could not save to its archive folder: There is not enough space on the disk; it tries again at the next check" {
		t.Errorf("save line: %q", got)
	}
	if got := unreadLine([]ReadProblem{save, file}, "windows"); got != "Keepsake could not save to its archive folder: There is not enough space on the disk; it tries again at the next check. Also 1 file could not be read: Windows won't let Keepsake open it; Keepsake tries again at each check" {
		t.Errorf("mixed line: %q", got)
	}
	if noSave(nil, "/data") != "" || noSave(os.ErrNotExist, "/data") != "" {
		t.Error("an error outside the archive folder is not a save problem")
	}
}

// A read-only archive folder (made with chmod on the Mac, as a full or
// read-only archive drive would be on Windows): Check for new chats reads
// the chat log but says Keepsake could not save to its archive folder,
// never that the chat log could not be read; an automatic check, which
// writes at the end, fails with the same words; once the folder can be
// written again, the next check saves the lines and the words go.
func TestReadOnlyArchive(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs Unix permissions and a user that they apply to")
	}
	dir := t.TempDir()
	logs, data := filepath.Join(dir, "logs"), filepath.Join(dir, "data")
	avatarLogs(t, logs, map[string]string{"wren_holloway": "lantern"})
	a, err := Open(Config{LogRoots: []string{logs}, DataDir: data, StateDir: filepath.Join(dir, "state"), Settings: settings.Settings{AutoUpdate: "off"}})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.StartUpdate(true)
	if st := wait(t, a); st.Last == nil || st.Last.Error != "" || len(st.Last.Problems) != 0 {
		t.Fatalf("first check: %+v", st.Last)
	}
	more := func(word string) {
		f, err := os.OpenFile(filepath.Join(logs, "wren_holloway", "Cobalt Quill.txt"), os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		f.WriteString("[2026/11/10 20:05]  Cobalt Quill: a " + word + "\n")
		f.Close()
		old := time.Now().Add(-time.Minute) // not being written any more
		os.Chtimes(f.Name(), old, old)
	}
	more("kettle")
	nb := filepath.Join(data, "notebooks", a.Computer.ID)
	if err := os.Chmod(nb, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(nb, 0o755) })
	a.StartUpdate(true)
	st := wait(t, a)
	if st.Last == nil || len(st.Last.Unread) != 1 {
		t.Fatalf("manual check: %+v", st.Last)
	}
	p := st.Last.Unread[0]
	want := "Keepsake could not save to its archive folder: permission denied. Another program, such as a sync service, may be holding the file; Keepsake tries again at the next check"
	if p.What != "archive" || p.Kind != ProblemNoSave || p.Where != "wren_holloway/Cobalt Quill.txt" || p.Reason != want || st.Last.UnreadLine != want {
		t.Fatalf("manual check's problem: %+v, line %q", p, st.Last.UnreadLine)
	}
	if strings.Contains(st.Last.UnreadLine, "could not be read") {
		t.Fatalf("said as a read problem: %q", st.Last.UnreadLine)
	}

	// An automatic check holds the lines in memory and writes them at the
	// end: with nothing to wait for, that write fails the check outright.
	keep := liveSave
	liveSave = 0
	defer func() { liveSave = keep }()
	sum := a.update(context.Background(), a.Config(), a.ix, a.nb, true, true, parcelWork{})
	if sum.Error == "" || sum.NoSave != want {
		t.Fatalf("automatic check: error %q, words %q", sum.Error, sum.NoSave)
	}

	os.Chmod(nb, 0o755)
	a.StartUpdate(true)
	st = wait(t, a)
	if st.Last == nil || st.Last.Error != "" || len(st.Last.Problems) != 0 || st.Last.UnreadLine != "" {
		t.Fatalf("after the folder opens again: %+v", st.Last)
	}
	if n, _ := a.Index().Count(context.Background(), "kettle", index.Filters{}); n.Total != 1 {
		t.Fatalf("the held line was not saved: %d", n.Total)
	}
}
