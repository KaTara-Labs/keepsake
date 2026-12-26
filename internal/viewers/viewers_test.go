package viewers

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Every key here is made up.
const (
	keyA = "0a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"
	keyB = "11112222-3333-4444-5555-66667777abcd"
)

func put(t *testing.T, path string, when time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !when.IsZero() {
		os.Chtimes(path, when, when)
	}
}

func find(vs []Viewer, id string) *Viewer {
	for i := range vs {
		if vs[i].ID == id {
			return &vs[i]
		}
	}
	return nil
}

// Every known shape: Firestorm (64 and 32 bit) with avatars, Firestorm's
// own folders left out, Aurora's key folders (read like Firestorm's since
// v0.21.2, marked Beta, never the whole key; an account with no chat
// files is not offered), the official viewer (no longer marked, v0.22.5), counts
// and newest dates.
func TestDetectKnownShapes(t *testing.T) {
	base := t.TempDir()
	old := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	newer := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	fs := filepath.Join(base, "Firestorm_x64")
	put(t, filepath.Join(fs, "wren_holloway", "Cobalt Quill.txt"), old)
	put(t, filepath.Join(fs, "wren_holloway", "chat.txt"), newer)
	put(t, filepath.Join(fs, "wren_holloway", "teleport_history.txt"), newer.Add(time.Hour)) // not a chat
	put(t, filepath.Join(fs, "orla_penhallow", "Rowan Ellery.txt"), old)
	put(t, filepath.Join(fs, "logs", "Firestorm.txt"), newer)       // Firestorm's own
	put(t, filepath.Join(fs, "user_settings", "settings.xml"), old) // Firestorm's own
	put(t, filepath.Join(fs, "empty_avatar", "notes.xml"), old)     // no chats yet
	put(t, filepath.Join(base, "Firestorm", "nell_quarry", "Juno Brightwell.txt"), old)
	acc := filepath.Join(base, "Aurora", "AuroraViewer", "config", "accounts")
	put(t, filepath.Join(acc, keyA, "settings.xml"), old)
	put(t, filepath.Join(acc, keyB, "Juno Brightwell.txt"), newer)
	put(t, filepath.Join(acc, "not-a-key", "x.txt"), old)
	put(t, filepath.Join(base, "SecondLife", "ivy_tamsin", "Cobalt Quill.txt"), old)
	put(t, filepath.Join(base, "SomeOtherViewer", "ivy", "a.txt"), old) // unknown: never looked at

	vs := Detect([]string{base})
	if len(vs) != 4 {
		t.Fatalf("found %d viewer folders, want 4: %+v", len(vs), vs)
	}
	f := find(vs, "firestorm_x64")
	if f == nil || f.Name != "Firestorm" || !f.Supported || f.Beta || len(f.Avatars) != 2 || f.Files != 3 || !f.Newest.Equal(newer) {
		t.Fatalf("Firestorm_x64: %+v", f)
	}
	if f.Avatars[0].Name != "orla_penhallow" || f.Avatars[1].Name != "wren_holloway" || f.Avatars[1].Files != 2 || !f.Avatars[1].Newest.Equal(newer) {
		t.Fatalf("Firestorm_x64 avatars: %+v", f.Avatars)
	}
	if f32 := find(vs, "firestorm"); f32 == nil || len(f32.Avatars) != 1 || f32.Avatars[0].Name != "nell_quarry" {
		t.Fatalf("Firestorm (32 bit): %+v", f32)
	}
	a := find(vs, "aurora")
	if a == nil || a.Kind != KindAurora || !a.Supported || !a.Beta || len(a.Avatars) != 1 || a.Files != 1 ||
		a.Avatars[0].Folder != keyB || a.Avatars[0].Ref != Ref(keyB) || strings.Contains(a.Avatars[0].Ref, keyB[:8]) {
		t.Fatalf("Aurora: %+v", a)
	}
	for _, av := range a.Avatars {
		if len(av.End) != AccountEndLen || av.Name != "Aurora account" || strings.Contains(av.Name, av.End) || strings.Contains(av.Name, keyA[:8]) || strings.Contains(av.Name, keyB[:8]) {
			t.Fatalf("Aurora account shows more than the key's end: %+v", av)
		}
	}
	sl := find(vs, "secondlife")
	if sl == nil || sl.Name != "Second Life" || sl.Beta || !sl.Supported || len(sl.Avatars) != 1 {
		t.Fatalf("Second Life: %+v", sl)
	}
	if folders, avatars, files := Counts(vs); folders != 4 || avatars != 5 || files != 6 {
		t.Fatalf("counts %d %d %d", folders, avatars, files)
	}
}

// The official viewer with files the reader does not take is shown, but
// not supported yet.
func TestSecondLifeNotSupported(t *testing.T) {
	base := t.TempDir()
	put(t, filepath.Join(base, "SecondLife", "ivy_tamsin", "settings.xml"), time.Time{})
	vs := Detect([]string{base})
	if len(vs) != 1 || vs[0].Supported || len(vs[0].Avatars) != 0 {
		t.Fatalf("%+v", vs)
	}
}

func TestDetectEmptyAndMissing(t *testing.T) {
	if vs := Detect([]string{t.TempDir()}); len(vs) != 0 {
		t.Fatalf("empty base: %+v", vs)
	}
	if vs := Detect([]string{filepath.Join(t.TempDir(), "not there"), ""}); len(vs) != 0 {
		t.Fatalf("missing base: %+v", vs)
	}
	if vs := Detect(nil); len(vs) != 0 {
		t.Fatalf("no base: %+v", vs)
	}
}

// A viewer folder that cannot be listed is reported, not fatal; an avatar
// folder that cannot be listed is skipped and counted.
func TestDetectUnreadable(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("folder permissions work differently here")
	}
	base := t.TempDir()
	put(t, filepath.Join(base, "Firestorm_x64", "wren_holloway", "Cobalt Quill.txt"), time.Time{})
	put(t, filepath.Join(base, "Firestorm_x64", "orla_penhallow", "Rowan Ellery.txt"), time.Time{})
	put(t, filepath.Join(base, "SecondLife", "ivy_tamsin", "Cobalt Quill.txt"), time.Time{})
	locked := filepath.Join(base, "Firestorm_x64", "orla_penhallow")
	os.Chmod(locked, 0)
	os.Chmod(filepath.Join(base, "SecondLife"), 0)
	t.Cleanup(func() { os.Chmod(locked, 0o755); os.Chmod(filepath.Join(base, "SecondLife"), 0o755) })
	vs := Detect([]string{base})
	f, sl := find(vs, "firestorm_x64"), find(vs, "secondlife")
	if f == nil || len(f.Avatars) != 1 || f.Skipped != 1 || sl == nil || !sl.Unreadable || sl.Supported {
		t.Fatalf("%+v", vs)
	}
}

// Links are never followed: a viewer folder that is a link, a link in the
// path to it, and a linked avatar folder or chat file inside it.
func TestDetectNoLinks(t *testing.T) {
	outside := t.TempDir()
	put(t, filepath.Join(outside, "wren_holloway", "Cobalt Quill.txt"), time.Time{})
	put(t, filepath.Join(outside, "loose.txt"), time.Time{})
	base := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(base, "Firestorm_x64")); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	put(t, filepath.Join(base, "Firestorm", "nell_quarry", "Juno Brightwell.txt"), time.Time{})
	os.Symlink(filepath.Join(outside, "wren_holloway"), filepath.Join(base, "Firestorm", "wren_holloway"))
	os.Symlink(filepath.Join(outside, "loose.txt"), filepath.Join(base, "Firestorm", "nell_quarry", "Linked.txt"))
	os.MkdirAll(filepath.Join(base, "Aurora", "AuroraViewer", "config"), 0o755)
	os.Symlink(outside, filepath.Join(base, "Aurora", "AuroraViewer", "config", "accounts"))
	vs := Detect([]string{base})
	if len(vs) != 1 || vs[0].ID != "firestorm" || len(vs[0].Avatars) != 1 || vs[0].Files != 1 {
		t.Fatalf("a link was followed: %+v", vs)
	}
}

// The same folder reached from two bases is listed once; a second
// Firestorm under another base gets its own id.
func TestDetectTwoBases(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	put(t, filepath.Join(a, "Firestorm_x64", "wren_holloway", "Cobalt Quill.txt"), time.Time{})
	put(t, filepath.Join(b, "Firestorm_x64", "orla_penhallow", "Rowan Ellery.txt"), time.Time{})
	vs := Detect([]string{a, b, a})
	if len(vs) != 2 || vs[0].ID != "firestorm_x64" || vs[1].ID != "firestorm_x64-2" {
		t.Fatalf("%+v", vs)
	}
}

func TestBases(t *testing.T) {
	if got := Bases("windows", `C:\Users\x`, `C:\Users\x\AppData\Roaming`); len(got) != 1 || got[0] != `C:\Users\x\AppData\Roaming` {
		t.Fatal(got)
	}
	if got := Bases("windows", `C:\Users\x`, ""); len(got) != 0 {
		t.Fatal(got)
	}
	if got := Bases("darwin", "/Users/x", ""); len(got) != 1 || got[0] != filepath.Join("/Users/x", "Library", "Application Support") {
		t.Fatal(got)
	}
	if got := Bases("linux", "/home/x", ""); len(got) != 3 {
		t.Fatal(got)
	}
}

// An account's label, end of key and ref never hold the whole key; other
// names are left as they are.
func TestAccountNames(t *testing.T) {
	if !IsAccount(keyA) || IsAccount("wren_holloway") || IsAccount("not-a-key") {
		t.Fatal("IsAccount")
	}
	if KeyEnd(keyA) != keyA[len(keyA)-AccountEndLen:] || AccountEndLen < 4 || AccountEndLen > 12 || KeyEnd("wren_holloway") != "" {
		t.Fatal("KeyEnd")
	}
	// v0.23.1: a number, never the key's end, in the label.
	for _, c := range []struct {
		n      int
		aurora bool
		want   string
	}{{2, true, "Aurora account 2"}, {12, false, "Account 12"}, {0, true, "Aurora account"}, {0, false, "Account"}} {
		if got := AccountLabel(c.n, c.aurora); got != c.want {
			t.Fatalf("label %q, want %q", got, c.want)
		}
	}
	r := Ref(keyA)
	if !strings.HasPrefix(r, "acct-") || len(r) != 13 || strings.Contains(r, keyA[:8]) || Ref(strings.ToUpper(keyA)) != r || Ref("wren_holloway") != "wren_holloway" {
		t.Fatalf("ref %q", r)
	}
	av := NewAvatar(keyA, true)
	if av.Folder != keyA || av.Name != AccountLabel(0, true) || av.End != KeyEnd(keyA) || av.Ref != r {
		t.Fatalf("%+v", av)
	}
}
