package places

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// Plain folders: the same folder, one inside the other, side by side,
// and folders that are not there (v0.23.7).
func TestExamine(t *testing.T) {
	root := t.TempDir()
	a, b, c := filepath.Join(root, "a"), filepath.Join(root, "a", "b"), filepath.Join(root, "c")
	os.MkdirAll(b, 0o755)
	os.MkdirAll(c, 0o755)
	ex := func(p string) Folder {
		t.Helper()
		f, err := Examine(p)
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		return f
	}
	fa, fb, fc := ex(a), ex(b), ex(c)
	if !fa.Holds(fa) || !fa.Holds(fb) || fb.Holds(fa) || Overlap(fa, fc) || !Overlap(fb, fa) {
		t.Fatal("plain folders compared wrong")
	}
	if !ex(filepath.Join(a, ".", "b", "..", "b")).Holds(fb) {
		t.Fatal("a different spelling of the same folder")
	}
	// Not there: holds nothing, but is inside the folder above it.
	gone := ex(filepath.Join(b, "not yet", "deeper"))
	if gone.There() || gone.Holds(fb) || !fa.Holds(gone) || !fb.Holds(gone) || fc.Holds(gone) {
		t.Fatal("a folder that is not there")
	}
	// A file where a folder is looked for is "not there" too.
	os.WriteFile(filepath.Join(c, "f"), []byte("x"), 0o644)
	if f := ex(filepath.Join(c, "f", "under")); f.There() || !fc.Holds(f) {
		t.Fatal("a path through a file")
	}
}

// linkShapes are the shapes of the Windows test's OC9 cases at this level:
// each pair of paths names the same folder, or one inside the other, only
// through a link (a symbolic link on macOS and Linux, a junction on
// Windows), and must be seen to overlap.
func linkShapes(t *testing.T, link func(t *testing.T, target, at string)) {
	root := t.TempDir()
	old, side := filepath.Join(root, "old"), filepath.Join(root, "side")
	os.MkdirAll(filepath.Join(old, "sub"), 0o755)
	os.MkdirAll(side, 0o755)
	to := filepath.Join(side, "to-old")
	link(t, old, to)
	up := filepath.Join(side, "to-root")
	link(t, root, up)
	into := filepath.Join(side, "to-sub")
	link(t, filepath.Join(old, "sub"), into)
	fo, err := Examine(old)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, path string }{
		{"a link to it", to},
		{"a path through a link above it", filepath.Join(up, "old")},
		{"a link to a folder inside it", into},
		{"a folder inside a link to it", filepath.Join(to, "sub")},
		{"a folder not there yet inside a link to it", filepath.Join(to, "backups")},
	} {
		f, err := Examine(c.path)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !Overlap(fo, f) || !fo.Holds(f) {
			t.Errorf("%s: not seen as the old folder or inside it", c.name)
		}
	}
	if f, _ := Examine(to); !f.Holds(fo) {
		t.Error("a link to the folder is the folder")
	}
	if f, _ := Examine(side); Overlap(fo, f) {
		t.Error("the folder beside it, which only holds links, is not it")
	}
}

// failClosed: a folder that is there but cannot be looked at is an
// error, never "not there".
func failClosed(t *testing.T, p string) {
	_, err := Examine(p)
	var ct *CannotTell
	if !errors.As(err, &ct) || errors.Is(err, fs.ErrNotExist) || ct.Words() == "" {
		t.Fatalf("an unreadable folder: %v", err)
	}
}
