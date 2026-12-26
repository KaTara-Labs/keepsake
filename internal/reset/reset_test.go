package reset

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// world is a made-up computer: an archive shared with another computer,
// with Keepsake's own files and plenty of things that are not Keepsake's,
// a settings folder, chat logs and a backup. Every name is invented.
type world struct {
	root, data, state, logs, backup string
	w                               Where
}

const me = "maple-desk-1a2b3c4d"

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newWorld(t *testing.T) world {
	t.Helper()
	root := t.TempDir()
	wd := world{root: root, data: filepath.Join(root, "archive"), state: filepath.Join(root, "state"),
		logs: filepath.Join(root, "logs"), backup: filepath.Join(root, "usb", "Keepsake backup")}
	nb := filepath.Join(wd.data, "notebooks", me)
	for _, f := range []string{"chunk-000001.jsonl.gz", "chunk-000002.jsonl.gz", "chunk-000009.jsonl.gz",
		"manifest.json", "checksums.json", "merged.json", ".writing-123.tmp"} {
		write(t, filepath.Join(nb, f), "keepsake "+f)
	}
	write(t, filepath.Join(nb, "merged-originals", "chunk-000003.jsonl.gz"), "set aside 3")
	write(t, filepath.Join(nb, "merged-originals", "chunk-000004.jsonl.gz"), "set aside 4")
	// Not Keepsake's: they stay, wherever they are.
	write(t, filepath.Join(nb, "my notes.txt"), "the user's own file")
	write(t, filepath.Join(nb, "chunk-000005.jsonl.gz.bak"), "not a chunk name")
	write(t, filepath.Join(nb, "photos", "harbour.png"), "a picture")
	write(t, filepath.Join(nb, "merged-originals", "keep me.txt"), "the user's own file")
	write(t, filepath.Join(wd.data, "notebooks", "willow-laptop-99887766", "chunk-000001.jsonl.gz"), "other computer")
	write(t, filepath.Join(wd.data, "notebooks", "willow-laptop-99887766", "manifest.json"), "other computer")
	write(t, filepath.Join(wd.data, "backup", "notebooks", me, "chunk-000001.jsonl.gz"), "an old hand-made backup inside the archive folder")
	write(t, filepath.Join(wd.data, "read me.txt"), "the user's own file")

	for _, f := range []string{"settings.json", "computer.json", "size-history.json", "new-chats.json", "keepsake.log", "index.db", "index.db-wal", "index.db-shm", "WebView2/cache.bin"} {
		write(t, filepath.Join(wd.state, f), "state "+f)
	}
	write(t, filepath.Join(wd.logs, "wren_holloway", "chat.txt"), "[2026/11/20 10:00]  Cobalt Quill: hello")
	write(t, filepath.Join(wd.backup, "notebooks", me, "chunk-000001.jsonl.gz"), "backup copy")

	wd.w = Where{
		DataDir: wd.data, Computer: me,
		IndexFiles:   []string{filepath.Join(wd.state, "index.db-wal"), filepath.Join(wd.state, "index.db-shm"), filepath.Join(wd.state, "index.db")},
		SettingsFile: filepath.Join(wd.state, "settings.json"),
		IdentityFile: filepath.Join(wd.state, "computer.json"),
		HistoryFile:  filepath.Join(wd.state, "size-history.json"),
		NewChatsFile: filepath.Join(wd.state, "new-chats.json"),
		Protected:    []Protected{{wd.logs, "a chat log folder"}, {wd.backup, "your backup folder"}},
	}
	return wd
}

// hashes fingerprints every file under root, by path relative to it.
func hashes(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		if d.Type().IsRegular() {
			b, _ := os.ReadFile(p)
			h := sha256.Sum256(b)
			rel, _ := filepath.Rel(root, p)
			out[filepath.ToSlash(rel)] = hex.EncodeToString(h[:])
		}
		return nil
	})
	return out
}

func rel(t *testing.T, root string, paths []string) []string {
	var out []string
	for _, p := range paths {
		r, err := filepath.Rel(root, p)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, filepath.ToSlash(r))
	}
	slices.Sort(out)
	return out
}

// Each level deletes exactly the files it lists and nothing else: other
// computers' notebooks, the chat logs, the backup, the user's own files,
// Keepsake's log and the window's cache all survive byte for byte.
func TestEachLevelDeletesExactlyItsFiles(t *testing.T) {
	nb := "archive/notebooks/" + me + "/"
	cases := []struct {
		level string
		want  []string
	}{
		{Settings, []string{"state/settings.json"}},
		{Index, []string{"state/index.db", "state/index.db-shm", "state/index.db-wal"}},
		{Everything, []string{
			nb + ".writing-123.tmp", nb + "checksums.json", nb + "chunk-000001.jsonl.gz", nb + "chunk-000002.jsonl.gz", nb + "chunk-000009.jsonl.gz",
			nb + "manifest.json", nb + "merged-originals/chunk-000003.jsonl.gz", nb + "merged-originals/chunk-000004.jsonl.gz", nb + "merged.json",
			"state/computer.json", "state/index.db", "state/index.db-shm", "state/index.db-wal", "state/new-chats.json", "state/settings.json", "state/size-history.json"}},
	}
	for _, c := range cases {
		t.Run(c.level, func(t *testing.T) {
			wd := newWorld(t)
			before := hashes(t, wd.root)
			p, err := Make(c.level, wd.w)
			if err != nil || p.Refused != "" {
				t.Fatalf("Make: %v %q", err, p.Refused)
			}
			if got := rel(t, wd.root, p.Paths()); !slices.Equal(got, c.want) {
				t.Fatalf("plan lists\n%v\nwant\n%v", got, c.want)
			}
			total, files := int64(0), 0
			for _, g := range p.Groups {
				total += g.Bytes
				files += g.Files
			}
			if files != p.Files || total != p.Bytes || p.Files != len(c.want) {
				t.Errorf("groups add up to %d files %d bytes, plan says %d and %d", files, total, p.Files, p.Bytes)
			}
			r, err := Run(context.Background(), p, nil)
			if err != nil || r.Deleted != len(c.want) || r.Left != 0 {
				t.Fatalf("Run: %+v %v", r, err)
			}
			after := hashes(t, wd.root)
			for path, h := range before {
				deleted := slices.Contains(c.want, path)
				switch got, ok := after[path]; {
				case deleted && ok:
					t.Errorf("%s should be gone", path)
				case !deleted && (!ok || got != h):
					t.Errorf("%s was changed or deleted", path)
				}
			}
			if len(after) != len(before)-len(c.want) {
				t.Errorf("%d files after, want %d", len(after), len(before)-len(c.want))
			}
		})
	}
}

// After Delete everything, Keepsake's own folders go only if they are
// then truly empty; the archive folder itself always stays.
func TestFoldersGoOnlyWhenTrulyEmpty(t *testing.T) {
	wd := newWorld(t)
	nb := filepath.Join(wd.data, "notebooks", me)
	p, _ := Make(Everything, wd.w)
	if p.Kept != 4 || !slices.Equal(p.LeftAlone, []string{"willow-laptop-99887766"}) {
		t.Errorf("kept %d, left alone %v", p.Kept, p.LeftAlone)
	}
	if _, err := Run(context.Background(), p, nil); err != nil {
		t.Fatal(err)
	}
	// The user's files keep both folders.
	for _, d := range []string{nb, filepath.Join(nb, "merged-originals")} {
		if _, err := os.Stat(d); err != nil {
			t.Errorf("%s holds the user's files and must stay: %v", d, err)
		}
	}

	// Without them, and with no other computer, the notebook folders go
	// but the archive folder stays.
	wd = newWorld(t)
	nb = filepath.Join(wd.data, "notebooks", me)
	for _, f := range []string{"my notes.txt", "chunk-000005.jsonl.gz.bak", "photos/harbour.png", "photos", "merged-originals/keep me.txt"} {
		os.Remove(filepath.Join(nb, f))
	}
	os.RemoveAll(filepath.Join(wd.data, "notebooks", "willow-laptop-99887766"))
	p, _ = Make(Everything, wd.w)
	r, err := Run(context.Background(), p, nil)
	if err != nil || r.Folders != 3 {
		t.Fatalf("Run: %+v %v", r, err)
	}
	if _, err := os.Stat(filepath.Join(wd.data, "notebooks")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the emptied notebooks folder should be gone: %v", err)
	}
	if _, err := os.Stat(filepath.Join(wd.data, "read me.txt")); err != nil {
		t.Errorf("the archive folder and the user's file in it must stay: %v", err)
	}
}

// A plan that would reach into a chat log folder or a backup folder is
// refused, and Run then deletes nothing.
func TestRefusesProtectedFolders(t *testing.T) {
	cases := []struct {
		name  string
		setup func(wd *world)
		level string
		want  string
	}{
		{"backup folder inside the notebook", func(wd *world) {
			wd.w.Protected[1].Path = filepath.Join(wd.data, "notebooks", me, "photos")
		}, Everything, "backup folder"},
		{"chat logs inside the notebooks folder", func(wd *world) {
			wd.w.Protected[0].Path = filepath.Join(wd.data, "notebooks")
		}, Everything, "chat log folder"},
		{"settings folder inside the chat logs", func(wd *world) {
			wd.w.Protected[0].Path = wd.state
		}, Settings, "chat log folder"},
		{"index inside the backup", func(wd *world) {
			wd.w.Protected[1].Path = wd.root
		}, Index, "backup folder"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			wd := newWorld(t)
			c.setup(&wd)
			before := hashes(t, wd.root)
			p, err := Make(c.level, wd.w)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(p.Refused, c.want) || !strings.Contains(p.Refused, "nothing was deleted") {
				t.Fatalf("refusal %q, want one naming %q", p.Refused, c.want)
			}
			if _, err := Run(context.Background(), p, nil); err == nil {
				t.Error("a refused plan ran")
			}
			if after := hashes(t, wd.root); !equal(before, after) {
				t.Error("files changed after a refusal")
			}
		})
	}
}

func equal(a, b map[string]string) bool {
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

// An error in the middle stops the delete at that file, says which, and
// leaves the rest exactly as it was; a fresh plan afterwards finishes it.
func TestErrorStopsCleanly(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder that refuses deletes (not as root, not on Windows)")
	}
	wd := newWorld(t)
	nb := filepath.Join(wd.data, "notebooks", me)
	before := hashes(t, wd.root)
	p, _ := Make(Everything, wd.w)
	os.Chmod(nb, 0o555) // its files cannot be deleted now
	t.Cleanup(func() { os.Chmod(nb, 0o755) })
	r, err := Run(context.Background(), p, nil)
	if err == nil || r.Failed == "" || !strings.Contains(err.Error(), r.Failed) || r.Left == 0 {
		t.Fatalf("Run: %+v %v", r, err)
	}
	if filepath.Dir(r.Failed) != nb || r.Deleted != 2 {
		t.Errorf("stopped at %s after %d deletes; want the first file in the notebook after the 2 set-aside chunks", r.Failed, r.Deleted)
	}
	after := hashes(t, wd.root)
	if len(after) != len(before)-2 {
		t.Errorf("%d files deleted, want only the 2 before the error", len(before)-len(after))
	}
	for _, f := range []string{"state/settings.json", "state/computer.json", "state/index.db"} {
		if after[f] != before[f] {
			t.Errorf("%s must be untouched after the error", f)
		}
	}

	os.Chmod(nb, 0o755)
	p, _ = Make(Everything, wd.w)
	if r, err := Run(context.Background(), p, nil); err != nil || r.Deleted != 14 {
		t.Fatalf("second try: %+v %v", r, err)
	}
}

// A listed file that turned into something else since the plan was made
// is not deleted; one already gone is simply counted.
func TestChangedSincePlan(t *testing.T) {
	wd := newWorld(t)
	p, _ := Make(Index, wd.w)
	os.Remove(wd.w.IndexFiles[0])
	os.Remove(wd.w.IndexFiles[1])
	os.Mkdir(wd.w.IndexFiles[1], 0o755)
	r, err := Run(context.Background(), p, nil)
	if err == nil || r.Gone != 1 || r.Failed != wd.w.IndexFiles[1] {
		t.Fatalf("Run: %+v %v", r, err)
	}
	if _, err := os.Stat(wd.w.IndexFiles[2]); err != nil {
		t.Error("index.db comes after the stop and must still be there")
	}
}

// A damaged computer ID cannot point the delete at another folder.
func TestUnsafeComputerID(t *testing.T) {
	wd := newWorld(t)
	for _, id := range []string{"", ".", "..", "../willow-laptop-99887766", `a\b`, "a/b"} {
		wd.w.Computer = id
		if _, err := Make(Everything, wd.w); err == nil {
			t.Errorf("computer %q was accepted", id)
		}
	}
	if _, err := Make("all", wd.w); err == nil {
		t.Error("an unknown level was accepted")
	}
}

// Closing Keepsake mid-delete stops between files.
func TestCancelStopsBetweenFiles(t *testing.T) {
	wd := newWorld(t)
	p, _ := Make(Everything, wd.w)
	ctx, cancel := context.WithCancel(context.Background())
	r, err := Run(ctx, p, func(pr Progress) {
		if pr.Done == 3 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) || r.Deleted != 3 || r.Left != p.Files-3 {
		t.Fatalf("Run: %+v %v", r, err)
	}
}
