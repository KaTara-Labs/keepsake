package update

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"keepsake/internal/archive"
	"keepsake/internal/logwalk"
	"keepsake/internal/textnorm"
)

// A made-up Aurora account key: not a real avatar's.
const deepKey = "1a2b3c4d-5e6f-4a7b-8c9d-0e1f2a3b9f8e"

// deepFiles writes made-up files into dir, by path inside it.
func deepFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for rel, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// runDeep runs an update over roots, reading those in deep deep.
func runDeep(t *testing.T, data string, roots []string, deep map[string]bool) (Result, *memIndex) {
	t.Helper()
	nb, err := archive.OpenNotebook(data, "studio-0001")
	if err != nil {
		t.Fatal(err)
	}
	ms, err := archive.LoadManifests(data, "studio-0001", "studio-0001")
	if err != nil {
		t.Fatal(err)
	}
	res, err := RunWith(context.Background(), roots, nb, ms, loadMem(t, data), nil, Options{Deep: func(r string) bool { return deep[r] }})
	if err != nil {
		t.Fatal(err)
	}
	return res, loadMem(t, data)
}

// Aurora keeps an account's chats in accounts\<key>\chat_logs\<grid>\
// (v0.22.1). Read deep, every grid's files are read, two grids' files of
// the same name stay apart (keyed by their path inside the account
// folder), a file directly in the account folder keeps its old name and
// key, junk is skipped, a folder at depth 4 is not read, and a second
// read adds nothing. Nothing is written into the folders.
func TestDeepAurora(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Aurora", "AuroraViewer", "config", "accounts")
	acc := filepath.Join(root, deepKey)
	deepFiles(t, acc, map[string]string{
		"Old Friend.txt": "[2026/11/01 10:00] Old Friend: deep-flat hello\n",
		"chat_logs/secondlife/Juno Brightwell-2026-12.txt": "[2026/12/03 10:00] Juno Brightwell: deep-sl-im lantern\n",
		"chat_logs/secondlife/chat-2026-12-03.txt":         "[2026/12/03 10:05] Pell Avery: deep-sl-nearby harbour\n",
		"chat_logs/osgrid/Juno Brightwell-2026-12.txt":     "[2026/12/04 11:00] Juno Brightwell: deep-os-im teapot\n",
		"chat_logs/osgrid/teleport_history.txt":            "<llsd></llsd>\n",
		"chat_logs/osgrid/conversation.log":                "[2026/12/04 11:00] deep-junk\n",
		"chat_logs/osgrid/.hidden.txt":                     "[2026/12/04 11:00] Pell Avery: deep-junk hidden\n",
		"chat_logs/.hidden/Pell Avery.txt":                 "[2026/12/04 11:00] Pell Avery: deep-junk hidden folder\n",
		"chat_logs/secondlife/notes.xml":                   "<llsd/>\n",
		"a/b/c/Third Level.txt":                            "[2026/12/05 12:00] Third Level: deep-depth-three\n",
		"a/b/c/d/Too Deep.txt":                             "[2026/12/05 12:00] Too Deep: deep-junk depth four\n",
	})
	// A second account holding only its settings: not an avatar.
	deepFiles(t, filepath.Join(root, "9f8e7d6c-5b4a-4392-8170-6f5e4d3c2b1a"), map[string]string{"settings.xml": "<llsd/>\n"})
	before := folderState(t, root)

	avs, err := FindAvatarsIn(root, true)
	if err != nil || len(avs) != 1 || avs[0].Name != deepKey || !avs[0].Deep {
		t.Fatalf("avatars: %+v %v", avs, err)
	}
	if flat, _ := FindAvatars(root); len(flat) != 1 {
		t.Fatalf("flat still finds the account by its flat file: %+v", flat)
	}
	if n, _ := Tally(avs[0]); n != 5 {
		t.Fatalf("want 5 chat files counted, got %d", n)
	}

	data := t.TempDir()
	res, idx := runDeep(t, data, []string{root}, map[string]bool{root: true})
	if res.Files != 5 || res.LinesAdded != 5 || len(res.Problems) != 0 {
		t.Fatalf("result: %+v", res)
	}
	files := map[string]string{}
	for _, r := range idx.lines {
		files[r.Text] = r.File
		if len(r.Text) > 9 && r.Text[:9] == "deep-junk" {
			t.Errorf("junk read: %+v", r)
		}
	}
	want := map[string]string{
		"deep-flat hello":        "Old Friend.txt",
		"deep-sl-im lantern":     "chat_logs/secondlife/Juno Brightwell-2026-12.txt",
		"deep-sl-nearby harbour": "chat_logs/secondlife/chat-2026-12-03.txt",
		"deep-os-im teapot":      "chat_logs/osgrid/Juno Brightwell-2026-12.txt",
		"deep-depth-three":       "a/b/c/Third Level.txt",
	}
	for text, file := range want {
		if files[text] != file {
			t.Errorf("%s: file %q, want %q", text, files[text], file)
		}
	}
	// Keys: the flat file's exactly as before; nested ones by path.
	ms, _ := archive.LoadManifests(data, "studio-0001", "studio-0001")
	for _, k := range []string{
		archive.SourceKey(textnorm.Key(deepKey), textnorm.Key("Old Friend.txt")),
		archive.SourceKey(textnorm.Key(deepKey), "chat_logs/secondlife/juno brightwell-2026-12.txt"),
		archive.SourceKey(textnorm.Key(deepKey), "chat_logs/osgrid/juno brightwell-2026-12.txt"),
	} {
		if _, ok := ms.Own.Files[k]; !ok {
			t.Errorf("manifest has no key %q", k)
		}
	}
	// Nearby chat in a subfolder counts as nearby chat.
	if len(res.Activity) != 1 || res.Activity[0].Nearby != 1 || res.Activity[0].IMs != 4 {
		t.Errorf("activity: %+v", res.Activity)
	}
	// A second read adds nothing.
	if res2, _ := runDeep(t, data, []string{root}, map[string]bool{root: true}); res2.LinesAdded != 0 || res2.Changed != 0 {
		t.Errorf("second read: %+v", res2)
	}
	if after := folderState(t, root); after != before {
		t.Error("the chat folder changed")
	}
}

// The account folder itself, picked as the folder (Find my chat logs
// myself): one avatar, named with the key, even when its chats are only in
// chat_logs.
func TestDeepAccountFolderPicked(t *testing.T) {
	acc := filepath.Join(t.TempDir(), deepKey)
	deepFiles(t, acc, map[string]string{"chat_logs/secondlife/Juno Brightwell.txt": "[2026/12/03 10:00] Juno Brightwell: hi\n"})
	avs, err := FindAvatarsIn(acc, true)
	if err != nil || len(avs) != 1 || avs[0].Name != deepKey || avs[0].Dir != acc {
		t.Fatalf("avatars: %+v %v", avs, err)
	}
	other := filepath.Join(t.TempDir(), "my_account")
	deepFiles(t, other, map[string]string{"chat_logs/grid/Juno Brightwell.txt": "[2026/12/03 10:00] Juno Brightwell: hi\n"})
	if avs, _ := FindAvatarsIn(other, true); len(avs) != 1 || avs[0].Name != "my_account" {
		t.Fatalf("a folder holding chat_logs is one avatar: %+v", avs)
	}
	if avs, _ := FindAvatars(acc); len(avs) != 0 {
		t.Fatalf("flat finds nothing in it: %+v", avs)
	}
}

// Firestorm's folders stay flat: a subfolder full of .txt files inside an
// avatar folder is never read, and nothing about the flat files changes.
func TestFlatIgnoresSubfolders(t *testing.T) {
	logs := filepath.Join(t.TempDir(), "Firestorm_x64")
	av := filepath.Join(logs, "ivy_marchetti")
	deepFiles(t, av, map[string]string{
		"Rowan Ellery.txt":          "[2026/11/21 09:20]  Rowan Ellery: flat-hello\n",
		"old/Rowan Ellery.txt":      "[2026/11/21 09:20]  Rowan Ellery: flat-junk old\n",
		"old/more/Cobalt Quill.txt": "[2026/11/21 09:20]  Cobalt Quill: flat-junk more\n",
	})
	deepFiles(t, filepath.Join(logs, "only_nested"), map[string]string{"sub/Cobalt Quill.txt": "[2026/11/21 09:20]  Cobalt Quill: flat-junk nested\n"})
	res, idx := runDeep(t, t.TempDir(), []string{logs}, nil)
	if res.Files != 1 || res.LinesAdded != 1 {
		t.Fatalf("flat read: %+v", res)
	}
	for _, r := range idx.lines {
		if r.Text != "flat-hello" || r.File != "Rowan Ellery.txt" {
			t.Errorf("read: %+v", r)
		}
	}
}

// Links and junctions are never followed; a scan with too many folders
// reads none of the folder and says so.
func TestDeepLinksAndCap(t *testing.T) {
	acc := filepath.Join(t.TempDir(), deepKey)
	outside := filepath.Join(t.TempDir(), "outside")
	deepFiles(t, acc, map[string]string{"chat_logs/secondlife/Juno Brightwell.txt": "[2026/12/03 10:00] Juno Brightwell: inside\n"})
	deepFiles(t, outside, map[string]string{"Pell Avery.txt": "[2026/12/03 10:00] Pell Avery: outside\n"})
	if err := os.Symlink(outside, filepath.Join(acc, "chat_logs", "linked")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("no symlinks here:", err)
		}
		t.Fatal(err)
	}
	os.Symlink(filepath.Join(outside, "Pell Avery.txt"), filepath.Join(acc, "chat_logs", "secondlife", "Linked File.txt"))
	avs, _ := FindAvatarsIn(acc, true)
	if n, _ := Tally(avs[0]); n != 1 {
		t.Fatalf("links followed: %d files", n)
	}

	big := filepath.Join(t.TempDir(), "big")
	for i := 0; i <= logwalk.MaxFolders; i++ {
		os.MkdirAll(filepath.Join(big, "someone", fmt.Sprintf("f%03d", i)), 0o755)
	}
	deepFiles(t, filepath.Join(big, "someone"), map[string]string{"f999/x/Pell Avery.txt": "[2026/12/03 10:00] Pell Avery: hi\n"})
	if _, err := FindAvatarsIn(big, true); !logwalk.TooMany(err) {
		t.Fatalf("want too many folders, got %v", err)
	}
	res, _ := runDeep(t, t.TempDir(), []string{big}, map[string]bool{big: true})
	if res.Files != 0 || len(res.Problems) != 1 || !strings.Contains(res.Problems[0], "more than 500 folders") {
		t.Fatalf("result: %+v", res)
	}
}

// folderState is every path, size and time in a folder.
func folderState(t *testing.T, dir string) string {
	t.Helper()
	out := ""
	filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err == nil {
			out += fmt.Sprintf("%s %d %d %v\n", p, info.Size(), info.ModTime().UnixNano(), info.Mode())
		}
		return nil
	})
	return out
}
