// Package backup copies the archive to a folder the user chooses, and
// checks every copy.
//
// A backup is plain files: the backup folder holds the same notebooks
// folder as the archive, so it can be copied back by hand (see
// RestoreNote) and needs no Keepsake to open. The search index is never
// included: it is large and Keepsake rebuilds it from the archive.
//
// The rules that keep it safe:
//
//   - The archive is only read. Nothing is ever written inside it, inside
//     a chat log folder, or anywhere but the backup folder.
//   - Nothing is ever deleted from the backup folder. Chunks are written
//     once and never replaced; a chunk that differs between the archive
//     and the backup is reported and both are left as they are. Only the
//     small files that are meant to change (manifest.json, checksums.json
//     and, since v0.9.0, merged.json) are replaced with their newer
//     versions.
//   - After a tidy (v0.9.0) the backup gains the merged chunks and keeps
//     the small ones it already had. The merged-originals folder is not
//     copied: its chunks are in the backup already, or their lines are in
//     the merged chunks. A backup restored by hand may so hold a line
//     twice; merged.json says which chunks were merged, and lines are
//     counted once by their fingerprints either way.
//   - Every file is copied to a temporary name, read back and compared
//     with the archive's copy (size and SHA-256), and only then given its
//     real name, so a backup cut short leaves nothing half written under a
//     real name and the next backup simply carries on.
//   - A chunk is only copied if it is intact in the archive: its SHA-256
//     matches the notebook's checksum list, or, for chunks without one, it
//     decodes in full. A damaged chunk never replaces or joins a good
//     backup.
//   - The user's own work is backed up too: sorting.json (v0.11.1) and,
//     since v0.15.0, profiles.json, replaced by newer versions like the
//     other small files, and the pictures folder, whose pictures are
//     copied once like chunks and checked against the SHA-256 their names
//     carry.
//   - Later backups copy only what is new or changed. Chunks never change,
//     so a chunk already in the backup with the same size and time is
//     skipped without being read.
package backup

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/fsretry"
)

// MarkerName marks a folder as a Keepsake backup, so a later backup knows
// it may add to it.
const MarkerName = "keepsake-backup.json"

// RestoreName is the plain-text restore note written into every backup.
const RestoreName = "How to restore.txt"

// tmpPrefix names a copy that is not yet checked. Only files with this
// prefix, made by this package, are ever overwritten in a backup folder.
const tmpPrefix = ".keepsake-copying-"

// RestoreNote says how to put a backup back by hand. The same steps are in
// the Help on the Settings screen and in the README.
const RestoreNote = `How to restore this Keepsake backup by hand

This folder is a plain copy of your Keepsake archive (the "notebooks" folder).
Nothing here needs Keepsake to open, and nothing in it is compressed together.

To put it back:
1. Quit Keepsake on this computer (and on any other computer that shares the archive).
2. Make a new, empty folder for the restored archive, for example "Keepsake restored".
3. Copy the "notebooks" folder from this backup into that new folder.
   Do not copy it over your current archive: keep that one as it is until
   you are happy with the restored copy.
4. Start Keepsake, open Settings, Storage and backup, and choose Change... next
   to "Your archive". Pick the new folder. (Or start Keepsake with -data and
   the new folder's path.)
5. Keepsake builds its search index again from the restored archive.

After Tidy archive, a backup holds both the old small files and the larger
merged ones. Copy them all: Keepsake knows which were merged (merged.json)
and counts every chat line once.

Only the archive is backed up. The search index is not: Keepsake rebuilds it.
`

// Marker is what the marker file holds.
type Marker struct {
	App      string    `json:"app"`
	Format   int       `json:"format"`
	Started  time.Time `json:"lastStarted"`
	Finished time.Time `json:"lastFinished,omitempty"`
	Files    int       `json:"files,omitempty"`
}

// Progress is reported while a backup runs.
type Progress struct {
	Phase      string // "finding" or "copying"
	Files      int    // files looked at so far
	FilesTotal int
	Bytes      int64 // bytes of new files copied and checked so far
	BytesTotal int64 // bytes of the files that need copying
}

// Result is the outcome of a backup.
type Result struct {
	Folder    string    `json:"folder"`
	Files     int       `json:"files"`     // archive files now in the backup and matching the archive
	Copied    int       `json:"copied"`    // copied this time, each one read back and checked
	Unchanged int       `json:"unchanged"` // already in the backup
	Bytes     int64     `json:"bytes"`     // bytes copied this time
	Problems  []string  `json:"problems,omitempty"`
	Stopped   bool      `json:"stopped,omitempty"`
	Seconds   float64   `json:"seconds"`
	At        time.Time `json:"at"`
}

// Complete reports whether every archive file is now safely in the backup.
func (r Result) Complete() bool { return !r.Stopped && len(r.Problems) == 0 }

// Target checks that dst may hold a backup of the archive at dataDir: a
// whole path, kept apart from the archive and from every chat log folder,
// and either an empty folder, an earlier Keepsake backup, or a new folder
// whose parent exists. It returns the cleaned path.
func Target(dst, dataDir string, logRoots []string) (string, error) {
	if strings.TrimSpace(dst) == "" {
		return "", errors.New("choose a folder first")
	}
	if !filepath.IsAbs(dst) {
		return "", errors.New("give the whole path to the folder, starting from the drive or the top folder")
	}
	dst = filepath.Clean(dst)
	if same(dst, dataDir) {
		return "", errors.New("that is your archive folder. A backup must go in a different folder, ideally on another drive")
	}
	if inside(dst, dataDir) {
		return "", errors.New("that folder is inside your archive folder. A backup there would be lost with the archive and copied along with it. Choose a folder outside it, ideally on another drive")
	}
	if inside(dataDir, dst) {
		return "", errors.New("your archive folder is inside that folder. Choose a separate folder for backups, ideally on another drive")
	}
	for _, root := range logRoots {
		if root != "" && (inside(dst, root) || inside(root, dst)) {
			return "", errors.New("that folder is one of your Firestorm chat log folders, or holds one. Keepsake never writes there. Choose another folder")
		}
	}
	info, err := os.Stat(dst)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if p, err := os.Stat(filepath.Dir(dst)); err != nil || !p.IsDir() {
			return "", errors.New("the folder that should hold the backup folder cannot be found. If it is on a USB drive or another disk, check it is plugged in")
		}
		return dst, nil
	case err != nil:
		return "", err
	case !info.IsDir():
		return "", errors.New("that is a file, not a folder")
	}
	if IsBackup(dst) {
		return dst, nil
	}
	entries, err := os.ReadDir(dst)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if !clutter(e.Name()) {
			return "", errors.New("that folder already has other things in it. Choose an empty folder or an earlier Keepsake backup, or type a new folder name to create one")
		}
	}
	return dst, nil
}

// IsBackup reports whether dir holds a Keepsake backup.
func IsBackup(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, MarkerName))
	return err == nil && info.Mode().IsRegular()
}

// clutter is what operating systems put in any folder; an "empty" folder
// may hold these.
func clutter(name string) bool {
	switch strings.ToLower(name) {
	case ".ds_store", "desktop.ini", "thumbs.db", ".localized":
		return true
	}
	return strings.HasPrefix(name, "._")
}

// item is one archive file to back up.
type item struct {
	rel  string // slash-separated, relative to the archive (and the backup)
	size int64
	mod  time.Time
	sum  string // SHA-256 the notebook recorded for it, if any
	meta bool   // manifest.json or checksums.json, which may be replaced
}

// Run backs up the archive at dataDir into dst, which Target accepted. It
// returns an error only when the backup could not go on at all (folder
// gone, full or read-only); problems with single files are in the result.
func Run(ctx context.Context, dataDir, dst string, report func(Progress)) (Result, error) {
	start := time.Now()
	if report == nil {
		report = func(Progress) {}
	}
	res := Result{Folder: dst}
	report(Progress{Phase: "finding"})
	if _, err := os.Stat(dst); errors.Is(err, os.ErrNotExist) {
		if err := fsretry.Do(ctx, "mkdir", dst, func() error { return os.Mkdir(dst, 0o755) }); err != nil {
			return res, plain(err)
		}
	} else if err != nil {
		return res, plain(err)
	}
	marker := readMarker(dst)
	marker.App, marker.Format, marker.Started = "Keepsake", 1, time.Now().UTC()
	if err := writeAtomic(ctx, filepath.Join(dst, MarkerName), marshal(marker)); err != nil {
		return res, plain(err)
	}
	if _, err := os.Stat(filepath.Join(dst, RestoreName)); errors.Is(err, os.ErrNotExist) {
		if err := writeAtomic(ctx, filepath.Join(dst, RestoreName), []byte(restoreText())); err != nil {
			return res, plain(err)
		}
	}

	items, err := list(dataDir)
	if err != nil {
		return res, err
	}
	// Work out what needs copying, so the bar can show the real work.
	var todo []item
	p := Progress{Phase: "finding", FilesTotal: len(items)}
	for _, it := range items {
		if ctx.Err() != nil {
			res.Stopped = true
			return finish(res, start), nil
		}
		state, err := compare(ctx, dataDir, dst, it)
		if err != nil {
			return res, plain(err)
		}
		switch state {
		case stSame:
			res.Unchanged++
			res.Files++
		case stDiffers:
			res.Problems = append(res.Problems, it.rel+": the backup already has a different file with this name. Keepsake kept the backup's copy and changed nothing. Run Check Archive Health to see whether the archive's copy is damaged.")
		default:
			todo = append(todo, it)
			p.BytesTotal += it.size
		}
		p.Files++
		report(p)
	}

	p = Progress{Phase: "copying", FilesTotal: len(todo), BytesTotal: p.BytesTotal}
	report(p)
	for _, it := range todo {
		if ctx.Err() != nil {
			res.Stopped = true
			break
		}
		n, problem, err := copyChecked(ctx, dataDir, dst, it, func(n int64) { p.Bytes += n; report(p) })
		if err != nil {
			if ctx.Err() != nil {
				res.Stopped = true
				break
			}
			return finish(res, start), plain(err)
		}
		if problem != "" {
			res.Problems = append(res.Problems, it.rel+": "+problem)
		} else {
			res.Copied++
			res.Files++
			res.Bytes += n
		}
		p.Files++
		report(p)
	}
	res = finish(res, start)
	if res.Complete() {
		marker.Finished, marker.Files = res.At.UTC(), res.Files
		if err := writeAtomic(ctx, filepath.Join(dst, MarkerName), marshal(marker)); err != nil {
			return res, plain(err)
		}
	}
	return res, nil
}

func finish(r Result, start time.Time) Result {
	r.Seconds = time.Since(start).Seconds()
	r.At = time.Now()
	return r
}

// list finds every archive file: each notebook's chunks, then its manifest,
// tidy record and checksum list (so a backup's checksum list and tidy
// record never name a chunk it does not have yet). Stray files and half-written temporary files are not
// part of the archive and are left out.
func list(dataDir string) ([]item, error) {
	root := filepath.Join(dataDir, archive.NotebooksDir)
	computers, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []item
	for _, c := range computers {
		if !c.IsDir() {
			continue
		}
		sums, _ := archive.LoadChecksums(dataDir, c.Name())
		entries, err := os.ReadDir(filepath.Join(root, c.Name()))
		if err != nil {
			return nil, err
		}
		var chunks, meta []item
		for _, e := range entries {
			name := e.Name()
			isChunk := archive.IsChunk(name)
			isMeta := name == archive.ManifestName || name == archive.ChecksumsName || name == archive.MergedName || archive.IsSortingFile(name) || archive.IsProfilesFile(name) || archive.IsTravelFile(name)
			if !isChunk && !isMeta {
				continue
			}
			info, err := e.Info()
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			it := item{rel: archive.NotebooksDir + "/" + c.Name() + "/" + name, size: info.Size(), mod: info.ModTime(), meta: isMeta}
			if isChunk {
				it.sum = sums.Chunks[name].SHA256
				chunks = append(chunks, it)
			} else {
				meta = append(meta, it)
			}
		}
		// The pictures (v0.15.0; trips' too since v0.19.0) are copied like
		// chunks, before profiles.json and travel.json, so a backup's
		// profiles.json or travel.json never names a picture
		// it does not have yet. Each picture's name is the SHA-256 of its
		// contents, which checks the copy as a checksum list would.
		pics, err := os.ReadDir(filepath.Join(root, c.Name(), archive.PicturesDir))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		for _, e := range pics {
			sum, ok := archive.PictureSum(e.Name())
			if !ok {
				continue
			}
			info, err := e.Info()
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			chunks = append(chunks, item{rel: archive.NotebooksDir + "/" + c.Name() + "/" + archive.PicturesDir + "/" + e.Name(), size: info.Size(), mod: info.ModTime(), sum: sum})
		}
		sort.Slice(chunks, func(i, j int) bool { return chunks[i].rel < chunks[j].rel })
		// The manifest before the checksum list, for the same reason.
		sort.Slice(meta, func(i, j int) bool { return meta[i].rel > meta[j].rel })
		out = append(out, chunks...)
		out = append(out, meta...)
	}
	return out, nil
}

type state int

const (
	stNeeded  state = iota // not in the backup, or an older version of a file that changes
	stSame                 // already in the backup
	stDiffers              // a chunk with this name is in the backup with other contents
)

// compare says whether it needs copying. A chunk with the same size and
// modification time (to the second, as copies keep it) is taken as already
// backed up: chunks never change once written, so this is safe and keeps a
// second backup quick. Otherwise, and always for the two small files that
// do change (whose time may not move within one second), the files are
// compared byte for byte.
func compare(ctx context.Context, dataDir, dst string, it item) (state, error) {
	info, err := os.Stat(filepath.Join(dst, filepath.FromSlash(it.rel)))
	if errors.Is(err, os.ErrNotExist) {
		return stNeeded, nil
	}
	if err != nil {
		return stNeeded, err
	}
	if !it.meta && info.Size() == it.size && info.ModTime().Unix() == it.mod.Unix() {
		return stSame, nil
	}
	a, _, err := hashFile(ctx, filepath.Join(dataDir, filepath.FromSlash(it.rel)), nil)
	if err != nil {
		return stNeeded, err
	}
	b, _, err := hashFile(ctx, filepath.Join(dst, filepath.FromSlash(it.rel)), nil)
	if err != nil {
		return stNeeded, err
	}
	switch {
	case a == b:
		return stSame, nil
	case it.meta:
		return stNeeded, nil // a newer manifest or checksum list
	}
	return stDiffers, nil
}

// copyChecked copies one file into the backup under a temporary name,
// checks it, and only then gives it its real name. It returns the bytes
// copied, or a problem with this file that leaves the rest of the backup
// unaffected. An error means the backup cannot go on.
func copyChecked(ctx context.Context, dataDir, dst string, it item, step func(int64)) (int64, string, error) {
	src := filepath.Join(dataDir, filepath.FromSlash(it.rel))
	final := filepath.Join(dst, filepath.FromSlash(it.rel))
	if err := fsretry.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		return 0, "", err
	}
	tmp := filepath.Join(filepath.Dir(final), tmpPrefix+filepath.Base(final))
	for try := 0; ; try++ {
		var n int64
		var sum string
		var changed bool
		// A sync service may hold the file a moment (v0.99.14): the copy
		// is made again from the start, and its bytes counted again.
		err := fsretry.Do(ctx, "copy", tmp, func() (err error) {
			var done int64
			n, sum, changed, err = copyTo(ctx, src, tmp, func(b int64) { done += b; step(b) })
			if err != nil {
				step(-done)
			}
			return err
		})
		if err != nil {
			os.Remove(tmp)
			if errors.Is(err, os.ErrNotExist) && !exists(tmp) && !exists(src) {
				return 0, "it disappeared from the archive while the backup ran, so it was not copied. Run Check Archive Health.", nil
			}
			return 0, "", err
		}
		if changed {
			os.Remove(tmp)
			if try == 0 && it.meta {
				continue // a manifest can be replaced by a newer one; try once more
			}
			return 0, "it changed while it was being copied, so it was not copied this time. It will be copied by the next backup.", nil
		}
		if it.sum != "" && sum != it.sum {
			os.Remove(tmp)
			return 0, "not backed up: it is damaged in your archive (it no longer matches the checksum Keepsake recorded). Any earlier backup copy is kept. Run Check Archive Health.", nil
		}
		// Read the copy back from the backup folder and compare.
		got, size, err := hashFile(ctx, tmp, nil)
		if err != nil {
			os.Remove(tmp)
			return 0, "", err
		}
		if size != n || got != sum {
			os.Remove(tmp)
			return 0, "the copy in the backup folder did not match the archive when it was read back, so it was not kept. The backup drive may be failing; try again or use another drive.", nil
		}
		if !it.meta && it.sum == "" {
			// No recorded checksum: make sure the chunk itself is intact.
			if err := gunzipCheck(tmp); err != nil {
				os.Remove(tmp)
				return 0, "not backed up: it is damaged in your archive (it cannot be read in full). Any earlier backup copy is kept. Run Check Archive Health.", nil
			}
		}
		os.Chtimes(tmp, it.mod, it.mod)
		if !it.meta && exists(final) {
			// Never replace a chunk (see compare). It cannot normally get
			// here; this guards against one appearing meanwhile.
			os.Remove(tmp)
			return 0, "the backup already has a file with this name. Keepsake kept it and changed nothing.", nil
		}
		if err := fsretry.RenameContext(ctx, tmp, final); err != nil {
			os.Remove(tmp)
			return 0, "", err
		}
		return n, "", nil
	}
}

// copyTo copies src to tmp (replacing only an unfinished copy of ours),
// flushes it to disk and returns its size and SHA-256. changed says the
// source's size or time changed while it was being read.
func copyTo(ctx context.Context, src, tmp string, step func(int64)) (int64, string, bool, error) {
	in, err := os.Open(src)
	if err != nil {
		return 0, "", false, err
	}
	defer in.Close()
	before, err := in.Stat()
	if err != nil {
		return 0, "", false, err
	}
	out, err := createFile(tmp)
	if err != nil {
		return 0, "", false, err
	}
	h := sha256.New()
	n, err := io.Copy(out, io.TeeReader(&counter{ctx: ctx, r: in, step: step}, h))
	if err = errors.Join(err, out.Sync(), out.Close()); err != nil {
		return 0, "", false, err
	}
	after, err := os.Stat(src)
	if err != nil {
		return 0, "", false, err
	}
	changed := after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) || n != before.Size()
	return n, hex.EncodeToString(h.Sum(nil)), changed, nil
}

// file is what a copy is written through.
type file interface {
	io.Writer
	Sync() error
	Close() error
}

// createFile opens a temporary copy for writing. It is a variable so tests
// can make the backup drive fill up.
var createFile = func(path string) (file, error) { return os.Create(path) }

func hashFile(ctx context.Context, path string, step func(int64)) (string, int64, error) {
	var f *os.File
	err := fsretry.Do(ctx, "open", path, func() (err error) { f, err = os.Open(path); return err })
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	if step == nil {
		step = func(int64) {}
	}
	n, err := io.Copy(h, &counter{ctx: ctx, r: f, step: step})
	return hex.EncodeToString(h.Sum(nil)), n, err
}

func gunzipCheck(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	gz, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return err
	}
	if _, err := io.Copy(io.Discard, gz); err != nil {
		return err
	}
	return gz.Close()
}

// counter reports bytes as they are read and stops part way through a
// file when ctx ends, so Stop answers quickly.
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

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func readMarker(dir string) Marker {
	var m Marker
	if b, err := os.ReadFile(filepath.Join(dir, MarkerName)); err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}

func marshal(v any) []byte {
	b, _ := json.MarshalIndent(v, "", "  ")
	return append(b, '\n')
}

// writeAtomic writes a small file of ours in the backup folder through a
// temporary file, so it is never half written.
func writeAtomic(ctx context.Context, path string, data []byte) error {
	tmp := filepath.Join(filepath.Dir(path), tmpPrefix+filepath.Base(path))
	err := fsretry.Do(ctx, "write", tmp, func() error {
		f, err := createFile(tmp)
		if err != nil {
			return err
		}
		_, err = f.Write(data)
		return errors.Join(err, f.Sync(), f.Close())
	})
	if err != nil {
		os.Remove(tmp)
		return err
	}
	if err := fsretry.RenameContext(ctx, tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// restoreText is RestoreNote with the line endings Notepad expects on
// Windows.
func restoreText() string {
	if runtime.GOOS == "windows" {
		return strings.ReplaceAll(RestoreNote, "\n", "\r\n")
	}
	return RestoreNote
}

// plain turns the errors a person can do something about into words.
func plain(err error) error {
	switch {
	case err == nil:
		return nil
	case fsretry.Full(err):
		return errors.New("the backup drive is full. Nothing in your archive was changed, and the files already copied and checked are kept. Free some space or choose another folder, then back up again")
	case fsretry.ReadOnly(err):
		return errors.New("Keepsake cannot write to the backup folder, because its drive is read-only. Nothing in your archive was changed, and the files already copied are kept. Choose another folder")
	case fsretry.Held(err):
		return errors.New("Keepsake tried several times but cannot write to the backup folder: " + fsretry.HeldWords + ". Nothing in your archive was changed, and the files already copied are kept. Back up again in a minute, or choose a folder on this computer that no sync service (Dropbox, OneDrive, iCloud) looks after")
	case errors.Is(err, os.ErrNotExist):
		return errors.New("the backup folder cannot be found. If it is on a USB drive or another disk, check it is plugged in. Nothing in your archive was changed")
	}
	return fmt.Errorf("the backup stopped: %w. Nothing in your archive was changed, and the files already copied and checked are kept", err)
}

// inside and same compare paths as places.Inside does (case is ignored on
// Windows and macOS), repeated small here to keep this package free of
// others.
func inside(path, dir string) bool {
	rel, err := filepath.Rel(fold(dir), fold(path))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func same(a, b string) bool { return fold(a) == fold(b) }

func fold(p string) string {
	p = filepath.Clean(p)
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		p = strings.ToLower(p)
	}
	return p
}
