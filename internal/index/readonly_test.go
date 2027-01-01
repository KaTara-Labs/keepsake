package index

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A look never makes, rebuilds or changes an index.
func TestOpenReadOnly(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "odd #1 100% name")
	path := filepath.Join(dir, FileName)
	if _, err := OpenReadOnly(path, false); !errors.Is(err, ErrNoIndex) {
		t.Errorf("no index: %v", err)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("looking made a folder")
	}
	os.MkdirAll(dir, 0o755)
	plain := filepath.Join(t.TempDir(), FileName)
	ix, err := Open(plain)
	if err != nil {
		t.Fatal(err)
	}
	live, err := OpenReadOnly(plain, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := live.db.Exec(`INSERT INTO meta VALUES('x','y')`); err == nil {
		t.Error("a look could write")
	}
	live.CloseReadOnly()
	ix.Close()

	b, err := os.ReadFile(plain)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(path, b, 0o644)
	ro, err := OpenReadOnly(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if s, err := ro.Stats(); err != nil || s.Lines != 0 {
		t.Errorf("stats: %+v, %v", s, err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Errorf("%d files beside the index", len(left)-1)
	}
	ro.CloseReadOnly()

	os.WriteFile(path+"-wal", []byte("left over"), 0o644)
	if _, err := OpenReadOnly(path, false); !errors.Is(err, ErrUnsavedIndex) {
		t.Errorf("not closed properly: %v", err)
	}
	os.Remove(path + "-wal")

	ix, err = Open(plain)
	if err != nil {
		t.Fatal(err)
	}
	ix.db.Exec(`UPDATE meta SET value='1' WHERE key='schema'`)
	ix.Close()
	if _, err := OpenReadOnly(plain, false); !errors.Is(err, ErrOtherIndex) {
		t.Errorf("another version's index: %v", err)
	}
}
