package app

import (
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"keepsake/internal/progress"
)

// Clean up (v0.23.6, a design rule from the Windows release candidate:
// the app never tells a user to delete anything by hand). What Keepsake
// leaves behind on purpose and no longer needs gets a Clean up… button
// with a confirm that says exactly what goes:
//
//   - the small files Tidy archive set aside in merged-originals
//     (setaside.go), with a plain confirm;
//   - the old copy of the archive a move left where it was (oldcopy.go),
//     with the Danger zone's typed Delete.
//
// Both run as a job, so nothing else (a check for new chats, a tidy, a
// backup, a check, a move, an import) runs meanwhile, and both check
// everything again at the moment of deleting. The page never sends a
// path: the app works out which folder from its own records. Deleting is
// for good, not to the Recycle Bin or the Trash. keepsake.log gets counts
// only.

// What a clean-up cleans, as CleanupResult.What.
const (
	CleanSetAside = "setaside"
	CleanOldCopy  = "oldcopy"
)

// CleanupResult is what a clean-up did.
type CleanupResult struct {
	What    string `json:"what"`
	Path    string `json:"path"`    // the folder cleaned up
	Deleted int    `json:"deleted"` // files deleted
	Bytes   int64  `json:"bytes"`   // their size
	Gone    bool   `json:"gone"`    // the folder itself is gone too
}

// refusal is a reason a clean-up will not run, in plain words for the
// page. Nothing has been deleted when one is returned.
type refusal string

func (r refusal) Error() string { return string(r) }

func refuse(why string) error { return refusal(why) }

// isRefusal reports whether err is a plain refusal (rather than an error
// from the system).
func isRefusal(err error) bool {
	var r refusal
	return errors.As(err, &r)
}

// osClutter are files the operating system puts in any folder it shows:
// "Show me this folder" alone makes Finder write .DS_Store. They are not
// Keepsake's, but they are no reason to refuse a clean-up either, and go
// with the folder.
func osClutter(name string) bool {
	l := strings.ToLower(name)
	switch l {
	case ".ds_store", "desktop.ini", "thumbs.db", ".localized":
		return true
	}
	return strings.HasPrefix(name, "._") || name == "Icon\r"
}

// plainFile and plainDir accept only an ordinary file or folder: never a
// symbolic link, a Windows junction or other reparse point (Go reports
// those as irregular), a device or a pipe.
func plainFile(info os.FileInfo) bool { return info.Mode().Type() == 0 }
func plainDir(info os.FileInfo) bool  { return info.Mode().Type() == os.ModeDir }

// listed is one file a clean-up will delete: its path relative to the
// folder, and its size.
type listed struct {
	rel  string
	size int64
}

// startCleanup claims the job slot for a clean-up and runs it in the
// background: run checks everything again, deletes, and returns what it
// did. A clean-up cannot be stopped halfway (see App.Stop), like Delete
// all data, so its folder is never left half checked.
func (a *App) startCleanup(note string, run func(t *progress.Tracker) (CleanupResult, error)) error {
	a.mu.Lock()
	_, t, err := a.startJob("cleanup", 2, note)
	a.mu.Unlock()
	if err != nil {
		return err
	}
	go func() {
		res, err := run(t)
		out := JobResult{Job: "cleanup", OK: err == nil, Cleanup: &res}
		if err != nil {
			out.Error = err.Error()
		}
		// Counts only: never a path or a file name.
		log.Printf("clean up %s: %d files deleted (%d KB), folder removed %v%s", res.What, res.Deleted, res.Bytes>>10, res.Gone,
			map[bool]string{true: ", refused", false: map[bool]string{true: ", did not finish", false: ""}[err != nil]}[isRefusal(err)])
		a.mu.Lock()
		a.tidyAt = time.Time{} // the tidy reminder works itself out again
		a.mu.Unlock()
		a.endJob(out)
	}()
	return nil
}

// deleteListed deletes the listed files of dir, then the folders left
// empty (deepest first), then dir itself if it is empty by then. It
// stops at the first file it cannot delete. Each file is looked at again
// right before it goes, and anything that is no longer an ordinary file is
// left alone.
func deleteListed(t *progress.Tracker, dir string, files []listed, res *CleanupResult) error {
	var total int64
	for _, f := range files {
		total += f.size
	}
	t.Step(2, "deleting", "Deleting", "files", int64(len(files)))
	var done int64
	for i, f := range files {
		p := filepath.Join(dir, filepath.FromSlash(f.rel))
		info, err := os.Lstat(p)
		if errors.Is(err, os.ErrNotExist) {
			continue // gone already
		}
		if err != nil {
			return err
		}
		if !plainFile(info) {
			return refuse("something in the folder changed while it was being cleaned up, so Keepsake stopped. Nothing else was deleted")
		}
		if err := os.Remove(p); err != nil {
			return err
		}
		res.Deleted++
		res.Bytes += f.size
		done += f.size
		share := 1.0
		if total > 0 {
			share = float64(done) / float64(total)
		}
		t.Set(int64(i+1), share)
	}
	// Then the folders left, deepest first. os.Remove only ever removes
	// an empty folder, and links are not followed: anything that came in
	// meanwhile stays, and so does its folder.
	var dirs []string
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && p != dir {
			dirs = append(dirs, p)
		}
		return nil
	})
	sortDeepestFirst(dirs)
	for _, d := range dirs {
		os.Remove(d)
	}
	if err := os.Remove(dir); err == nil {
		res.Gone = true
	}
	return nil
}

// sortDeepestFirst orders relative folder paths so a folder comes before
// the one holding it.
func sortDeepestFirst(dirs []string) {
	depth := func(p string) int { return strings.Count(filepath.ToSlash(p), "/") }
	sort.Slice(dirs, func(i, j int) bool {
		if depth(dirs[i]) != depth(dirs[j]) {
			return depth(dirs[i]) > depth(dirs[j])
		}
		return dirs[i] > dirs[j]
	})
}
