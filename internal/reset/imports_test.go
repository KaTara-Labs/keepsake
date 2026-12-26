package reset

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"keepsake/internal/archive"
)

// Delete everything removes this computer's imports (v0.20.0) and lists
// them; an import made on another computer stays.
func TestEverythingRemovesOwnImports(t *testing.T) {
	data := t.TempDir()
	books := filepath.Join(data, archive.NotebooksDir)
	me := "willow-desk-12345678"
	os.MkdirAll(filepath.Join(books, me), 0o755)
	os.WriteFile(filepath.Join(books, me, archive.ChunkFile(1)), []byte("x"), 0o644)
	at := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	mk := func(id, by string) string {
		stage := t.TempDir()
		os.MkdirAll(filepath.Join(stage, archive.NotebooksDir, id), 0o755)
		os.WriteFile(filepath.Join(stage, archive.NotebooksDir, id, archive.ChunkFile(1)), []byte("chunk"), 0o644)
		os.WriteFile(filepath.Join(stage, archive.NotebooksDir, id, archive.ChecksumsName), []byte("{}"), 0o644)
		if err := archive.SaveImportManifest(stage, id, "Imported chats", "0.20.0", archive.ImportInfo{At: at, Lines: 7, Files: 2, By: by}); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(stage, archive.NotebooksDir, id), filepath.Join(books, id)); err != nil {
			t.Fatal(err)
		}
		return filepath.Join(books, id)
	}
	mine := mk("import-20261206-120000-0a0b0c0d", me)
	theirs := mk("import-20261206-120000-0e0f1011", "fern-laptop-87654321")
	p, err := Make(Everything, Where{DataDir: data, Computer: me})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Imports) != 1 || len(p.LeftAlone) != 1 || p.LeftAlone[0] != filepath.Base(theirs) {
		t.Fatalf("plan: %+v", p)
	}
	if _, err := Run(context.Background(), p, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mine); !errors.Is(err, fs.ErrNotExist) {
		t.Error("own import kept")
	}
	if _, err := os.Stat(filepath.Join(theirs, archive.ChunkFile(1))); err != nil {
		t.Error("another computer's import was touched")
	}
}
