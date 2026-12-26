package index

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// FileName is the index's file name inside the index folder. SQLite keeps
// two side files next to it while it is open (-wal and -shm).
const FileName = "index.db"

// Path is the index file.
func (ix *Index) Path() string { return ix.path }

// Files lists the index file and its side files, for sizes and clean-up.
func Files(path string) []string { return []string{path, path + "-wal", path + "-shm"} }

// Remove deletes an index that is not open. It is only a cache, so this
// never loses anything: the next Sync builds it again from the notebooks.
func Remove(path string) error { return removeIndex(path) }

// CopyTo writes a complete, consistent copy of the index to path, which must
// not exist. It uses SQLite's VACUUM INTO, which copies from a snapshot, so
// searches keep working meanwhile; nothing may write to the index while it
// runs. Cancelling ctx stops the copy and removes what was written.
func (ix *Index) CopyTo(ctx context.Context, path string) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s already exists", filepath.Base(path))
	}
	ix.checkpoint()
	if _, err := ix.db.ExecContext(ctx, `VACUUM INTO ?`, path); err != nil {
		removeIndex(path)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	return nil
}

// SameAs checks that another index holds the same as this one: it passes
// SQLite's own quick check and has the same schema, chunks, lines and
// "built" state. A move uses it before switching to a copy.
func (ix *Index) SameAs(other *Index) error {
	var ok string
	if err := other.db.QueryRow(`PRAGMA quick_check`).Scan(&ok); err != nil {
		return err
	}
	if ok != "ok" {
		return errors.New("the copied search index failed its check")
	}
	for _, q := range []string{
		`SELECT value FROM meta WHERE key='schema'`,
		`SELECT count(*) FROM chunks`,
		`SELECT count(*) FROM lines`,
		`SELECT count(*) FROM sources`,
		`SELECT coalesce(max(id), 0) FROM lines`,
		`SELECT count(*) FROM linked`,
	} {
		var a, b string
		if err := ix.db.QueryRow(q).Scan(&a); err != nil {
			return err
		}
		if err := other.db.QueryRow(q).Scan(&b); err != nil {
			return err
		}
		if a != b {
			return errors.New("the copied search index does not match the original")
		}
	}
	if ix.Built() != other.Built() {
		return errors.New("the copied search index does not match the original")
	}
	return nil
}
