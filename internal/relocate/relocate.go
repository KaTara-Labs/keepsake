// Package relocate moves one of Keepsake's folders to a new place without
// ever risking what is in it.
//
// A move is three steps, and only the last one changes anything the app
// uses:
//
//  1. Copy every file to the new place.
//  2. Check the copy: read every copied file back and compare its SHA-256
//     with the original's.
//  3. Switch: the caller saves the new place in the settings.
//
// The old folder is never deleted here, so if anything goes wrong the app
// simply carries on with the old one. Cancelling, or any error, removes
// only what this package wrote at the new place. A marker file at the new
// place says a copy is unfinished, so a copy cut short by a crash can be
// cleared and tried again.
package relocate

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"keepsake/internal/fsretry"
)

// Marker is written first at the new place and removed once the copy is
// checked. Its presence means the folder holds an unfinished copy.
const Marker = ".keepsake-copy-unfinished"

// ErrCancelled is returned when ctx is cancelled during a move.
var ErrCancelled = errors.New("the move was cancelled; nothing was changed")

// Progress is reported while copying and checking.
type Progress struct {
	Phase      string // "copying" or "checking"
	Files      int    // files done in this phase
	FilesTotal int
	Bytes      int64 // bytes done in this phase
	BytesTotal int64
}

// Target checks that dst can receive a copy of src: it must be a full path,
// a different place from src and not inside it (nor src inside it), and
// either missing (its parent must exist) or an empty folder, or a folder
// left with only an unfinished copy of ours. avoid lists other Keepsake
// folders dst must keep clear of, by name for the message.
//
// It returns the cleaned path.
func Target(src, dst string, avoid map[string]string) (string, error) {
	if strings.TrimSpace(dst) == "" {
		return "", errors.New("choose a folder first")
	}
	if !filepath.IsAbs(dst) {
		return "", errors.New("give the whole path to the folder, starting from the drive or the top folder")
	}
	dst = filepath.Clean(dst)
	if same(src, dst) {
		return "", errors.New("that is the folder already in use")
	}
	if inside(dst, src) {
		return "", errors.New("the new folder cannot be inside the current one")
	}
	if inside(src, dst) {
		return "", errors.New("the new folder cannot contain the current one")
	}
	for name, dir := range avoid {
		if dir == "" {
			continue
		}
		if inside(dst, dir) || inside(dir, dst) {
			return "", fmt.Errorf("keep it apart from the %s; one cannot be inside the other", name)
		}
	}
	info, err := os.Stat(dst)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if p, err := os.Stat(filepath.Dir(dst)); err != nil || !p.IsDir() {
			return "", errors.New("the folder that should hold the new folder does not exist")
		}
		return dst, nil
	case err != nil:
		return "", err
	case !info.IsDir():
		return "", errors.New("that is a file, not a folder")
	}
	entries, err := os.ReadDir(dst)
	if err != nil {
		return "", err
	}
	if len(entries) > 0 && !hasMarker(dst) {
		return "", errors.New("that folder is not empty. Choose an empty folder, or type a new folder name to create")
	}
	return dst, nil
}

func hasMarker(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, Marker))
	return err == nil
}

// inside and same compare paths; see places.Inside for the rules. They are
// repeated here, small, to keep this package free of others.
func inside(path, dir string) bool {
	rel, err := filepath.Rel(fold(dir), fold(path))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func same(a, b string) bool { return fold(a) == fold(b) }

// Copy copies the files that keep(rel) accepts from src into dst, then
// checks every copy against its original. On any error or cancel it removes
// what it wrote and returns the error; dst is then as before (a folder it
// created is removed again). On success the marker is still in dst: call
// Finish once the switch is saved.
func Copy(ctx context.Context, src, dst string, keep func(rel string) bool, report func(Progress)) (err error) {
	if report == nil {
		report = func(Progress) {}
	}
	created := false
	if _, statErr := os.Stat(dst); errors.Is(statErr, os.ErrNotExist) {
		if err := os.Mkdir(dst, 0o755); err != nil {
			return err
		}
		created = true
	} else if hasMarker(dst) {
		// Left by an earlier copy that never finished: clear it and start
		// again. Only our own unfinished copy is ever cleared.
		if err := clearUnfinished(dst); err != nil {
			return err
		}
	}
	var wrote []string // files written, for cleaning up
	defer func() {
		if err == nil {
			return
		}
		for i := len(wrote) - 1; i >= 0; i-- {
			os.Remove(wrote[i])
		}
		removeEmptyDirs(dst)
		os.Remove(filepath.Join(dst, Marker))
		if created {
			os.Remove(dst)
		}
		if ctx.Err() != nil {
			err = ErrCancelled
		}
	}()
	if err := os.WriteFile(filepath.Join(dst, Marker), []byte("Keepsake is copying into this folder. If you see this file, the copy did not finish and can be removed.\n"), 0o644); err != nil {
		return err
	}

	files, total, err := listFiles(src, keep)
	if err != nil {
		return err
	}
	p := Progress{Phase: "copying", FilesTotal: len(files), BytesTotal: total}
	report(p)
	sums := make([][]byte, len(files))
	for i, f := range files {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		out := filepath.Join(dst, f.rel)
		if err := fsretry.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		wrote = append(wrote, out)
		sum, err := copyFile(ctx, filepath.Join(src, f.rel), out, func(n int64) { p.Bytes += n; report(p) })
		if err != nil {
			return err
		}
		sums[i] = sum
		p.Files++
		report(p)
	}

	p = Progress{Phase: "checking", FilesTotal: len(files), BytesTotal: total}
	report(p)
	for i, f := range files {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		got, size, err := hashFile(ctx, filepath.Join(dst, f.rel), func(n int64) { p.Bytes += n; report(p) })
		if err != nil {
			return err
		}
		if size != f.size || string(got) != string(sums[i]) {
			return fmt.Errorf("the copy of %s does not match the original, so nothing was changed", filepath.ToSlash(f.rel))
		}
		p.Files++
		report(p)
	}
	// Anything new in the source (nothing should write while a move runs)
	// would be missing from the copy, so check the list is still the same.
	again, _, err := listFiles(src, keep)
	if err != nil {
		return err
	}
	if len(again) != len(files) {
		return errors.New("files changed in the folder while it was being copied, so nothing was changed. Try again")
	}
	return nil
}

// Finish marks a checked copy as complete by removing the marker. Call it
// after the new place is saved in the settings.
func Finish(dst string) error {
	err := os.Remove(filepath.Join(dst, Marker))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Abandon removes a checked copy whose switch could not be saved. It only
// acts on a folder that still holds our marker.
func Abandon(dst string) error {
	if !hasMarker(dst) {
		return nil
	}
	return clearUnfinished(dst)
}

type file struct {
	rel  string
	size int64
}

// listFiles lists the regular files under src that keep accepts, in a
// stable order. Half-written temporary files (".writing-*") are left out:
// they are never part of the archive.
func listFiles(src string, keep func(string) bool) ([]file, int64, error) {
	var out []file
	var total int64
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if strings.HasPrefix(d.Name(), ".writing-") || d.Name() == Marker || (keep != nil && !keep(rel)) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		out = append(out, file{rel, info.Size()})
		total += info.Size()
		return nil
	})
	return out, total, err
}

// copyFile copies one file, flushes it to disk, keeps its modification
// time, and returns the SHA-256 of what it read.
func copyFile(ctx context.Context, from, to string, step func(int64)) ([]byte, error) {
	in, err := os.Open(from)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return nil, err
	}
	var out *os.File
	err = fsretry.Do(ctx, "create", to, func() (err error) {
		out, err = os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		return err
	})
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	_, err = io.Copy(out, io.TeeReader(&counter{ctx: ctx, r: in, step: step}, h))
	if err = errors.Join(err, out.Sync(), out.Close()); err != nil {
		return nil, err
	}
	os.Chtimes(to, info.ModTime(), info.ModTime())
	return h.Sum(nil), nil
}

func hashFile(ctx context.Context, path string, step func(int64)) ([]byte, int64, error) {
	// A program that looks at every new file may still have the copy open.
	var f *os.File
	err := fsretry.Do(ctx, "open", path, func() (err error) { f, err = os.Open(path); return err })
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, &counter{ctx: ctx, r: f, step: step})
	return h.Sum(nil), n, err
}

// counter reports bytes as they are read and stops a long file part way
// when ctx is cancelled, so Cancel answers quickly even on a big index.
type counter struct {
	ctx  context.Context
	r    io.Reader
	step func(int64)
}

func (c *counter) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := c.r.Read(p)
	c.step(int64(n))
	return n, err
}

// clearUnfinished empties a folder holding an unfinished copy of ours.
func clearUnfinished(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Name() == Marker {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// removeEmptyDirs removes folders under dir left empty by a cleanup,
// deepest first. Folders with anything in them are kept.
func removeEmptyDirs(dir string) {
	var dirs []string
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && path != dir {
			dirs = append(dirs, path)
		}
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- {
		os.Remove(dirs[i])
	}
}

// fold makes paths comparable. Case is ignored on Windows and macOS, whose
// usual file systems ignore it too.
func fold(p string) string {
	p = filepath.Clean(p)
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		p = strings.ToLower(p)
	}
	return p
}

// TargetFiles checks that dst can receive the named files from src, for
// folders whose files move one by one rather than as a whole (the search
// index and the computer's identity, which may share a folder with other
// things). dst must be a full path to a different folder, kept clear of the
// folders in avoid, either existing or with an existing parent, and must
// not already hold any of the names.
func TargetFiles(src, dst string, names []string, avoid map[string]string) (string, error) {
	if strings.TrimSpace(dst) == "" {
		return "", errors.New("choose a folder first")
	}
	if !filepath.IsAbs(dst) {
		return "", errors.New("give the whole path to the folder, starting from the drive or the top folder")
	}
	dst = filepath.Clean(dst)
	if same(src, dst) {
		return "", errors.New("that is the folder already in use")
	}
	for name, dir := range avoid {
		if dir != "" && (inside(dst, dir) || inside(dir, dst)) {
			return "", fmt.Errorf("keep it apart from the %s; one cannot be inside the other", name)
		}
	}
	info, err := os.Stat(dst)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if p, err := os.Stat(filepath.Dir(dst)); err != nil || !p.IsDir() {
			return "", errors.New("the folder that should hold the new folder does not exist")
		}
		return dst, nil
	case err != nil:
		return "", err
	case !info.IsDir():
		return "", errors.New("that is a file, not a folder")
	}
	for _, n := range names {
		if _, err := os.Stat(filepath.Join(dst, n)); err == nil {
			return "", fmt.Errorf("that folder already has a %s in it. Choose another folder", n)
		}
	}
	return dst, nil
}
