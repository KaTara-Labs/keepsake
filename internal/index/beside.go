package index

import (
	"context"
	"errors"
	"os"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/fsretry"
)

// Building a new index beside the one in use (v1.2.10), so the old one works
// until the new one is complete, and stays when anything goes wrong.
//
// While that is under way there is a mark beside the index. A mark that is
// still there when Keepsake starts says that it was cut short.
//
//	index.db             the index in use
//	index.db.new         the one being built
//	index.db.old         the one it replaces, for a moment
//	index.db.rebuilding  the mark: "building", and "ready" for the switch
//	index.db.sample      what the time was measured with

func besidePath(path string) string { return path + ".new" }
func oldPath(path string) string    { return path + ".old" }
func markPath(path string) string   { return path + ".rebuilding" }
func samplePath(path string) string { return path + ".sample" }

const (
	markBuilding = "building"
	markReady    = "ready"
)

// SideFiles lists what building a new index beside the one at path may leave
// there, for clean-up.
func SideFiles(path string) []string {
	var out []string
	for _, p := range []string{besidePath(path), oldPath(path), samplePath(path)} {
		out = append(out, Files(p)...)
	}
	return append(out, markPath(path))
}

// Recover puts the files in order after a rebuild that was cut short, before
// the index is opened. The index in use is never touched; if Keepsake was
// stopped in the middle of the switch, the switch is finished or undone.
// interrupted says that a new index was being built and is not there.
func Recover(path string) (interrupted bool, err error) {
	mark, _ := os.ReadFile(markPath(path))
	if !there(path) {
		switch {
		case string(mark) == markReady && there(besidePath(path)):
			// The old index was out of the way already.
			err = errors.Join(removeSides(path), fsretry.Rename(besidePath(path), path))
			if err == nil {
				mark = nil
			}
		case there(oldPath(path)):
			err = fsretry.Rename(oldPath(path), path)
		}
		if err != nil {
			return false, err
		}
	}
	if there(path) {
		err = errors.Join(removeIndex(besidePath(path)), removeIndex(oldPath(path)))
	}
	err = errors.Join(err, removeIndex(samplePath(path)))
	if mark == nil {
		err = errors.Join(err, Unmark(path))
	}
	return mark != nil, err
}

func there(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Unmark takes the mark away: the user has been told.
func Unmark(path string) error {
	if err := os.Remove(markPath(path)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func setMark(path, to string) error {
	f, err := os.Create(markPath(path))
	if err != nil {
		return err
	}
	_, err = f.WriteString(to)
	return errors.Join(err, f.Sync(), f.Close())
}

// OpenBeside starts an empty index beside the one at path, which Sync then
// fills.
func OpenBeside(path string) (*Index, error) {
	if err := removeIndex(besidePath(path)); err != nil {
		return nil, err
	}
	if err := setMark(path, markBuilding); err != nil {
		return nil, err
	}
	ix, err := Open(besidePath(path))
	if err == nil {
		ix.beside = true
	}
	return ix, err
}

// Abandon removes what a rebuild beside path has made. With closing the mark
// stays, so the next start says that it was cut short.
func Abandon(path string, closing bool) error {
	err := removeIndex(besidePath(path))
	if !closing {
		err = errors.Join(err, Unmark(path))
	}
	return err
}

// Switch puts the index built beside path in its place. Both must be closed.
// If it fails, the old one is where it was. The old one is kept until
// RemoveOld.
func Switch(path string) error {
	// A closed index has nothing left in its side files. If one has, another
	// program holds it open, and a side file must never meet another index.
	for _, p := range []string{path, besidePath(path)} {
		if fi, err := os.Stat(p + "-wal"); err == nil && fi.Size() > 0 {
			return errors.New("the search index is being used by another program")
		}
	}
	if err := errors.Join(removeSides(path), removeSides(besidePath(path)), removeIndex(oldPath(path))); err != nil {
		return err
	}
	if err := setMark(path, markReady); err != nil {
		return err
	}
	had := there(path)
	if had {
		if err := fsretry.Rename(path, oldPath(path)); err != nil {
			return errors.Join(err, setMark(path, markBuilding))
		}
	}
	if err := fsretry.Rename(besidePath(path), path); err != nil {
		if had {
			err = errors.Join(err, fsretry.Rename(oldPath(path), path))
		}
		return errors.Join(err, setMark(path, markBuilding))
	}
	return Unmark(path)
}

// RemoveOld deletes the index that Switch replaced.
func RemoveOld(path string) error { return removeIndex(oldPath(path)) }

// SwitchBack undoes a Switch whose index will not open.
func SwitchBack(path string) error {
	if !there(oldPath(path)) {
		return errors.New("the old search index is gone")
	}
	if err := removeIndex(path); err != nil {
		return err
	}
	return fsretry.Rename(oldPath(path), path)
}

func removeSides(path string) error {
	var errs []error
	for _, p := range Files(path)[1:] {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Gaps compares the archive's chunk files with an index made from them:
// gone are files the index read that are not in the archive any more (and
// were not merged by a tidy), unread are files it has not read.
func (ix *Index) Gaps(dataDir string) (gone, unread []string, err error) {
	chunks, err := archive.ListChunks(dataDir)
	if err != nil {
		return nil, nil, err
	}
	paths, err := ix.ChunkPaths()
	if err != nil {
		return nil, nil, err
	}
	on, read := map[string]bool{}, map[string]bool{}
	for _, c := range chunks {
		on[c.Path] = true
	}
	for _, m := range archive.Retirements(dataDir) {
		if on[m.Into] {
			on[m.From] = true
		}
	}
	for _, p := range paths {
		read[p] = true
		if !on[p] {
			gone = append(gone, p)
		}
	}
	for _, c := range chunks {
		if !read[c.Path] {
			unread = append(unread, c.Path)
		}
	}
	return gone, unread, nil
}

// Entries counts the archived lines the index knows: those that can be
// found, and those a longer version replaced (see versions.settle).
func (ix *Index) Entries() (n int64, err error) {
	err = ix.db.QueryRow(`SELECT (SELECT COUNT(*) FROM lines) + (SELECT COUNT(*) FROM superseded)`).Scan(&n)
	return n, err
}

// Check makes sure a new index is whole, with SQLite's own quick check.
func (ix *Index) Check(ctx context.Context) error {
	var ok string
	if err := ix.db.QueryRowContext(ctx, `PRAGMA quick_check`).Scan(&ok); err != nil {
		return err
	}
	if ok != "ok" {
		return errors.New("the new search index failed its check")
	}
	return nil
}

// Sample is a timed piece of a rebuild.
type Sample struct {
	Bytes, Total int64 // compressed size of what was indexed, and of the whole archive
	Files        int   // chunk files in the whole archive
	Lines        int   // lines indexed
	Took         time.Duration
}

// sampleFor is how long TimeSample works, at least; it ends with the chunk
// it is on.
const sampleFor = time.Second

// TimeSample indexes a small part of the archive into a throwaway index
// beside the one at path and says how long that took.
func TimeSample(ctx context.Context, dataDir, path string) (s Sample, err error) {
	chunks, err := archive.ListChunks(dataDir)
	if err != nil {
		return s, err
	}
	for _, c := range chunks {
		s.Total += c.Size
	}
	s.Files = len(chunks)
	if s.Total == 0 {
		return s, nil
	}
	p := samplePath(path)
	if err := removeIndex(p); err != nil {
		return s, err
	}
	ix, err := Open(p)
	if err != nil {
		return s, err
	}
	defer func() { err = errors.Join(err, ix.db.Close(), removeIndex(p)) }()
	if ix.names, err = loadLookups(ix.db); err != nil {
		return s, err
	}
	w := &stopwatch{took: &SyncTook{}, last: time.Now()}
	// From all over the archive, so a few odd files do not decide.
	step := max(len(chunks)/7, 1)
	for from := range step {
		for i := from; i < len(chunks); i += step {
			if ctx.Err() != nil || s.Took >= sampleFor {
				return s, ctx.Err()
			}
			began := time.Now()
			n, err := ix.applyChunk(dataDir, chunks[i], func(int, int, int) {}, w)
			if err != nil {
				continue // the rebuild itself will say so
			}
			s.Took += time.Since(began)
			s.Bytes += chunks[i].Size
			s.Lines += n
		}
	}
	return s, nil
}

// SizeOf is how much room the files of the index at path take.
func SizeOf(path string) (n int64) {
	for _, p := range Files(path) {
		if fi, err := os.Stat(p); err == nil {
			n += fi.Size()
		}
	}
	return n
}
