package importer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/textnorm"
	"keepsake/internal/update"
)

func init() { update.Grace = 0 }

// fakeKnown is an archive as a set of fingerprints and avatars.
type fakeKnown struct {
	fps     map[string]bool
	avatars map[string]bool
}

func (k *fakeKnown) HasLine(fp string) (bool, error)  { return k.fps[fp], nil }
func (k *fakeKnown) HasAvatar(a string) (bool, error) { return k.avatars[textnorm.Key(a)], nil }

// learn adds what a folder holds to the archive, as an update would.
func (k *fakeKnown) learn(t *testing.T, root string) {
	t.Helper()
	files, err := Find(root, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := walk(context.Background(), files, k, func(r archive.Record) error {
		k.fps[r.FP], k.avatars[textnorm.Key(r.Avatar)] = true, true
		return nil
	}, nil); err != nil {
		t.Fatal(err)
	}
}

// learnArchive adds every line of the archive's notebooks.
func (k *fakeKnown) learnArchive(t *testing.T, dataDir string) {
	t.Helper()
	chunks, err := archive.ListChunks(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range chunks {
		archive.ReadChunk(dataDir, c, func(r archive.Record) error {
			if r.T == archive.TypeLine {
				k.fps[r.FP], k.avatars[textnorm.Key(r.Avatar)] = true, true
			}
			return nil
		})
	}
}

func newKnown() *fakeKnown { return &fakeKnown{fps: map[string]bool{}, avatars: map[string]bool{}} }

func write(t *testing.T, path, text string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	os.Chtimes(path, old, old)
}

var cobalt = []string{
	"[2026/11/01 10:00]  Cobalt Quill: shall we light the lantern?",
	"[2026/11/01 10:01]  Wren Holloway: the teapot is on",
	"[2026/11/01 10:01]  Wren Holloway: the teapot is on", // twice in the same minute: two real lines
}

// makeFolders makes "this computer's" logs and a folder from "another
// computer": a Windows-style copy (CRLF, a byte-order mark) of the same
// log with two more lines, a new chat, a chat in decomposed accents, a
// Firestorm list with a chat-like name, and an avatar the archive does
// not know.
func makeFolders(t *testing.T) (current, other string) {
	dir := t.TempDir()
	current, other = filepath.Join(dir, "current"), filepath.Join(dir, "other")
	write(t, filepath.Join(current, "wren_holloway", "Cobalt Quill.txt"), strings.Join(cobalt, "\n")+"\n")
	write(t, filepath.Join(current, "wren_holloway", "Zoë Ashgrove.txt"), "[2026/11/02 09:00]  Zoë Ashgrove: hello\n")

	more := append(append([]string{}, cobalt...), "[2026/11/03 20:00]  Cobalt Quill: back again", "[2026/11/03 20:02]  Wren Holloway: welcome back")
	write(t, filepath.Join(other, "wren_holloway", "Cobalt Quill.txt"), "\ufeff"+strings.Join(more, "\r\n")+"\r\n")
	write(t, filepath.Join(other, "wren_holloway", "Juno Brightwell.txt"), "[2026/10/05 18:00]  Juno Brightwell: new friend\n[2026/10/05 18:01]  Wren Holloway: hi Juno\n")
	write(t, filepath.Join(other, "wren_holloway", "Zoe\u0308 Ashgrove.txt"), "[2026/11/02 09:00]  Zo\u00eb Ashgrove: hello\n")
	write(t, filepath.Join(other, "wren_holloway", "Group List.txt"), "<?xml version=\"1.0\"?>\n<llsd><array></array></llsd>\n")
	// A time-only log: its date comes from the file name.
	write(t, filepath.Join(other, "nell_quarry", "Bram Oakes-2026-09-01.txt"), "[14:00]  Bram Oakes: an old chat\n")
	return current, other
}

// tree is every file's bytes and time under root.
func tree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		b, _ := os.ReadFile(p)
		info, _ := d.Info()
		h := sha256.Sum256(b)
		out[p] = hex.EncodeToString(h[:]) + " " + info.ModTime().String() + " " + info.Mode().String()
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

func TestPreviewCounts(t *testing.T) {
	current, other := makeFolders(t)
	k := newKnown()
	k.learn(t, current)
	before := tree(t, other)
	c, err := Preview(context.Background(), other, false, k, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 5 + 2 + 1 + 1 lines in 4 chat files; the 3 Cobalt lines of the
	// Windows copy and Zoë's (decomposed accents) are already there.
	if c.Files != 4 || c.Lines != 9 || c.New != 5 || c.Have != 4 || c.Twice != 0 || c.NotChat != 1 || c.Unreadable != 0 {
		t.Errorf("counts: %+v", c)
	}
	// Bram's line has only a time: its date is from the file name, so the
	// counts are "about".
	if c.Guessed != 1 || !c.About() {
		t.Errorf("guessed %d", c.Guessed)
	}
	if len(c.Avatars) != 2 || c.Avatars[0].Name != "nell_quarry" || c.Avatars[0].Known || c.Avatars[0].New != 1 ||
		c.Avatars[1].Name != "wren_holloway" || !c.Avatars[1].Known || c.Avatars[1].New != 4 {
		t.Errorf("avatars: %+v", c.Avatars)
	}
	if !same(before, tree(t, other)) {
		t.Error("the preview changed the folder")
	}
	// One avatar's folder picked on its own.
	c, err = Preview(context.Background(), filepath.Join(other, "wren_holloway"), false, k, nil)
	if err != nil || c.Files != 3 || c.New != 4 || len(c.Avatars) != 1 {
		t.Errorf("one avatar: %v %+v", err, c)
	}
}

// TestWindowsAndMacCopiesAreTheSameLines: the same chats saved on
// Windows (CRLF, a byte-order mark, a name with a precomposed accent) and
// on a Mac (LF, the accent decomposed as macOS file names often are) are
// the same lines: importing either into an archive that holds the other
// adds nothing, in both directions.
func TestWindowsAndMacCopiesAreTheSameLines(t *testing.T) {
	dir := t.TempDir()
	win, mac := filepath.Join(dir, "win"), filepath.Join(dir, "mac")
	lines := []string{
		"[2026/11/01 10:00]  Zo\u00eb Ashgrove: shall we light the lantern?",
		"[2026/11/01 10:01]  Wren Holloway: the teapot is on, caf\u00e9 style",
		"[2026/11/01 10:01]  Wren Holloway: the teapot is on, caf\u00e9 style",
	}
	write(t, filepath.Join(win, "wren_holloway", "Zo\u00eb Ashgrove.txt"), "\ufeff"+strings.Join(lines, "\r\n")+"\r\n")
	write(t, filepath.Join(mac, "wren_holloway", "Zoe\u0308 Ashgrove.txt"), strings.Join(lines, "\n")+"\n")
	for _, c := range []struct{ from, into string }{{win, mac}, {mac, win}} {
		k := newKnown()
		k.learn(t, c.into)
		got, err := Preview(context.Background(), c.from, false, k, nil)
		if err != nil || got.Files != 1 || got.Lines != 3 || got.New != 0 || got.Have != 3 || got.About() {
			t.Errorf("%s into %s: %v %+v", filepath.Base(c.from), filepath.Base(c.into), err, got)
		}
	}
}

func TestUnreadable(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs file permissions that stop reading")
	}
	_, other := makeFolders(t)
	p := filepath.Join(other, "wren_holloway", "Rowan Ellery.txt")
	write(t, p, "[2026/11/04 08:00]  Rowan Ellery: locked away\n")
	os.Chmod(p, 0)
	defer os.Chmod(p, 0o644)
	c, err := Preview(context.Background(), other, false, newKnown(), nil)
	if err != nil || c.Unreadable != 1 || c.Files != 4 {
		t.Errorf("%v %+v", err, c)
	}
}

func TestLinesTwiceInTheFolder(t *testing.T) {
	_, other := makeFolders(t)
	// A sync copy of Juno's chat beside it: the same lines.
	write(t, filepath.Join(other, "wren_holloway", "Juno Brightwell (Laptop's conflicted copy 2026-10-06).txt"),
		"[2026/10/05 18:00]  Juno Brightwell: new friend\n[2026/10/05 18:01]  Wren Holloway: hi Juno\n")
	c, err := Preview(context.Background(), other, false, newKnown(), nil)
	if err != nil || c.Twice != 2 || c.New != 9 {
		t.Errorf("%v %+v", err, c)
	}
}

func TestRunImportsOnceAndOnlyWhatIsMissing(t *testing.T) {
	current, other := makeFolders(t)
	data := t.TempDir()
	k := newKnown()
	k.learn(t, current)
	before := tree(t, other)
	now := time.Date(2026, 12, 6, 15, 4, 5, 0, time.UTC)
	res, err := Run(context.Background(), other, data, "willow-desk-12345678", "0.20.0", k, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Added != 5 || res.ID == "" || !archive.IsImport(res.ID) || res.Stopped {
		t.Fatalf("result: %+v", res)
	}
	ims := archive.Imports(data)
	if len(ims) != 1 || ims[0].ID != res.ID || ims[0].Lines != 5 || ims[0].Files != 4 || ims[0].By != "willow-desk-12345678" || !ims[0].At.Equal(now) || ims[0].Chunks != 1 {
		t.Errorf("imports: %+v", ims)
	}
	if len(archive.Computers(data)) != 0 || archive.Count(data) != 0 {
		t.Error("an import counted as a computer")
	}
	// The import's lines are new lines in full, nothing else.
	chunks, _ := archive.ListChunks(data)
	lines := 0
	for _, c := range chunks {
		archive.ReadChunk(data, c, func(r archive.Record) error {
			if r.T != archive.TypeLine || r.Raw == "" {
				t.Errorf("record %+v", r)
			}
			lines++
			return nil
		})
	}
	if lines != 5 {
		t.Errorf("%d lines in the archive", lines)
	}
	// No staging folder left.
	if entries, _ := os.ReadDir(data); len(entries) != 1 || entries[0].Name() != archive.NotebooksDir {
		t.Errorf("archive folder: %v", entries)
	}
	if !same(before, tree(t, other)) {
		t.Error("the import changed the folder")
	}

	// The archive now knows them: a second import adds nothing and makes
	// no notebook.
	k.learnArchive(t, data)
	again, err := Run(context.Background(), other, data, "willow-desk-12345678", "0.20.0", k, now.Add(time.Minute), nil)
	if err != nil || again.Added != 0 || again.ID != "" || again.New != 0 || again.Have != 9 {
		t.Errorf("again: %v %+v", err, again)
	}
	if len(archive.Imports(data)) != 1 {
		t.Error("a second import added a notebook")
	}
	// The current logs overlap fully: nothing.
	if c, _ := Preview(context.Background(), current, false, k, nil); c.New != 0 {
		t.Errorf("current logs: %+v", c)
	}
}

func TestRunStoppedLeavesNothing(t *testing.T) {
	_, other := makeFolders(t)
	data := t.TempDir()
	ctx, stop := context.WithCancel(context.Background())
	files := 0
	res, err := Run(ctx, other, data, "willow-desk-12345678", "0.20.0", newKnown(), time.Now(), func(p Progress) {
		files++
		if files == 2 {
			stop()
		}
	})
	if err != nil || !res.Stopped || res.Added != 0 || res.ID != "" {
		t.Fatalf("%v %+v", err, res)
	}
	if entries, _ := os.ReadDir(data); len(entries) != 0 {
		t.Errorf("left behind: %v", entries)
	}
	// Running it again goes through.
	res, err = Run(context.Background(), other, data, "willow-desk-12345678", "0.20.0", newKnown(), time.Now(), nil)
	if err != nil || res.Added != 9 {
		t.Errorf("again: %v %+v", err, res)
	}
}

func TestRunCleansOnlyItsOwnLeftovers(t *testing.T) {
	_, other := makeFolders(t)
	data := t.TempDir()
	// A crash mid-import left a staging folder with a chunk; another
	// computer is importing right now.
	mine := archive.StageDir(data, "willow-desk-12345678", "import-20261201-100000-0a0b0c0d")
	theirs := archive.StageDir(data, "fern-laptop-87654321", "import-20261201-100000-0a0b0c0d")
	for _, d := range []string{mine, theirs} {
		write(t, filepath.Join(d, archive.NotebooksDir, "import-20261201-100000-0a0b0c0d", archive.ChunkFile(1)), "half")
	}
	res, err := Run(context.Background(), other, data, "willow-desk-12345678", "0.20.0", newKnown(), time.Now(), nil)
	if err != nil || res.Cleaned != 1 || res.Added != 9 {
		t.Fatalf("%v %+v", err, res)
	}
	if _, err := os.Stat(mine); !errors.Is(err, fs.ErrNotExist) {
		t.Error("own leftover kept")
	}
	if _, err := os.Stat(theirs); err != nil {
		t.Error("another computer's staging folder was touched")
	}
	// The leftover's chunk never reached the archive.
	if len(archive.Imports(data)) != 1 {
		t.Errorf("imports: %+v", archive.Imports(data))
	}
}

func TestCheckPath(t *testing.T) {
	dir := t.TempDir()
	data := filepath.Join(dir, "archive")
	os.MkdirAll(filepath.Join(data, "notebooks"), 0o755)
	file := filepath.Join(dir, "a.txt")
	os.WriteFile(file, nil, 0o644)
	for _, c := range []struct {
		path string
		ok   bool
	}{
		{"", false}, {"relative/logs", false}, {filepath.Join(dir, "missing"), false}, {file, false},
		{data, false}, {filepath.Join(data, "notebooks"), false}, {dir + string(filepath.Separator), true},
	} {
		got, err := CheckPath(c.path, data)
		if (err == nil) != c.ok {
			t.Errorf("%q: %q %v", c.path, got, err)
		}
	}
	if _, err := Find(filepath.Join(data, "notebooks"), false); !errors.Is(err, ErrNoChats) {
		t.Errorf("no chats: %v", err)
	}
	// Only files named like chat logs that are not chat: nothing to import.
	write(t, filepath.Join(dir, "lists", "wren_holloway", "Group List.txt"), "<llsd><array></array></llsd>\n")
	if _, err := Preview(context.Background(), filepath.Join(dir, "lists"), false, newKnown(), nil); !errors.Is(err, ErrNoChats) {
		t.Errorf("lists only: %v", err)
	}
}
