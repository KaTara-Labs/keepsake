package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/health"
	"keepsake/internal/progress"
)

// The small files Tidy archive set aside (v0.23.6). A tidy merges a
// week's small chunks into one, checks it, and moves the small ones,
// unchanged, into merged-originals in this computer's notebook folder.
// Keepsake no longer reads them: the merged chunks hold the same lines.
// Settings shows how many there are, how big, when they were tidied and
// where, with Show me this folder and Clean up…, which deletes them after
// a plain confirm (the lower-risk one of the two clean-ups).
//
// Clean up is refused, with a plain reason and nothing deleted, when:
//
//	(a) any other job runs (the clean-up is a job of its own);
//	(b) merged.json is missing or damaged, or any merge in it was not
//	    checked (an earlier tidy did not finish);
//	(c) any merged chunk merged.json lists is missing, or fails its
//	    checksums.json entry when read in full, right before deleting,
//	    with the health check's own reader;
//	(d) the folder, with every link in its path followed, is not exactly
//	    <archive>/notebooks/<this computer>/merged-originals, or (v0.23.7)
//	    notebooks or this computer's folder is a link or junction, or the
//	    path cannot be followed (said in plain words);
//	(e) it holds anything but plain files Keepsake set aside (and the
//	    system's own .DS_Store and the like): no link, junction or folder
//	    in it, and no file a tidy did not retire.
//
// Other computers' notebooks are never looked at. Only this package's
// own reading of merged.json and checksums.json is used: the archive and
// the tidy are unchanged.

// SetAsideView is what Settings shows about merged-originals. Files is 0
// when there is nothing set aside (no folder, or an empty one): the page
// then hides the block.
type SetAsideView struct {
	Path   string     `json:"path"`             // the folder, as this computer sees it
	Files  int        `json:"files"`            // small files set aside
	Bytes  int64      `json:"bytes"`            // their size
	Tidied *time.Time `json:"tidied,omitempty"` // the last tidy that merged something
	Can    bool       `json:"can"`              // Clean up may be pressed now
	Why    string     `json:"why,omitempty"`    // why not, in plain words
}

// setAsidePlan is what a clean-up of merged-originals would delete.
type setAsidePlan struct {
	dir    string   // the folder, links followed
	files  []listed // what goes
	chunks int      // of those, the small chunk files
	bytes  int64    // their size
	merged *archive.Merged
	sums   *archive.Checksums
}

// errNothingAside means there is no merged-originals folder, or nothing
// in it.
var errNothingAside = refuse("there are no small files set aside by Tidy archive on this computer")

// SetAside works out the block for Settings. It reads the folder listing
// and two small lists; the merged chunks are read in full only by Clean
// up itself.
func (a *App) SetAside() SetAsideView {
	cfg := a.Config()
	v := SetAsideView{Path: filepath.Join(cfg.DataDir, archive.NotebooksDir, a.Computer.ID, archive.SetAsideDir)}
	if m, err := archive.LoadMerged(cfg.DataDir, a.Computer.ID); err == nil && !m.LastTidy.IsZero() {
		t := m.LastTidy
		v.Tidied = &t
	}
	// The count and size, whatever the checks say, so the block shows
	// what is there even while Clean up is unavailable.
	entries, _ := os.ReadDir(v.Path)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && plainFile(info) && archive.IsChunk(e.Name()) {
			v.Files++
			v.Bytes += info.Size()
		}
	}
	if v.Files == 0 {
		return v
	}
	a.mu.Lock()
	busy := a.running
	a.mu.Unlock()
	if _, err := a.planSetAside(cfg); err != nil {
		v.Why = err.Error()
	} else if busy {
		v.Why = "Keepsake is busy with another job just now; Clean up is available when it has finished"
	} else {
		v.Can = true
	}
	return v
}

// planSetAside makes every check but reading the merged chunks in full.
func (a *App) planSetAside(cfg Config) (setAsidePlan, error) {
	var p setAsidePlan
	me := a.Computer.ID
	want := filepath.Join(cfg.DataDir, archive.NotebooksDir, me, archive.SetAsideDir)
	info, err := os.Lstat(want)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return p, errNothingAside
	case err != nil:
		return p, err
	case !plainDir(info):
		return p, refuse("merged-originals is not an ordinary folder (it is a link or a shortcut to somewhere else), so Keepsake deletes nothing")
	}
	// (d) Exactly this computer's merged-originals, with every link in the
	// path followed on both sides. Since v0.23.7 the two folders between
	// the archive and merged-originals must be ordinary folders too (no
	// link or junction there), and a path Keepsake cannot follow (Windows
	// does not follow a junction here) gets a plain reason, not only
	// Windows' "The system cannot find the path specified."
	for _, d := range []string{filepath.Join(cfg.DataDir, archive.NotebooksDir), filepath.Join(cfg.DataDir, archive.NotebooksDir, me)} {
		if info, err := os.Lstat(d); err != nil || !plainDir(info) {
			return p, refuse("a folder between your archive and merged-originals is a link or a shortcut to somewhere else, so Keepsake deletes nothing")
		}
	}
	got, err1 := filepath.EvalSymlinks(want)
	base, err2 := filepath.EvalSymlinks(cfg.DataDir)
	if err := errors.Join(err1, err2); err != nil {
		return p, refuse("Keepsake cannot follow the path to your archive (a link or junction on the way leads somewhere it cannot follow), so it cannot be sure which merged-originals this is and deletes nothing")
	}
	if !same(got, filepath.Join(base, archive.NotebooksDir, me, archive.SetAsideDir)) {
		return p, refuse("the merged-originals folder is not where Keepsake keeps it (a link in its path leads somewhere else), so Keepsake deletes nothing")
	}
	p.dir = got

	// (b) The record of what was merged: there, readable, every merge
	// checked.
	if _, err := os.Lstat(filepath.Join(cfg.DataDir, archive.NotebooksDir, me, archive.MergedName)); errors.Is(err, os.ErrNotExist) {
		return p, refuse("Keepsake's note of what Tidy archive merged (merged.json) is missing, so it can't be sure the merged files hold these lines. Keep them for now")
	}
	if p.merged, err = archive.LoadMerged(cfg.DataDir, me); err != nil {
		return p, refuse("Keepsake's note of what Tidy archive merged (merged.json) is damaged, so it can't be sure the merged files hold these lines. Keep them for now; Check archive health says more")
	}
	for _, mg := range p.merged.Merges {
		if !mg.Done() {
			return p, refuse("an earlier tidy did not finish. Press Tidy archive… first: it finishes it, and then Clean up is available")
		}
	}
	// (c), the quick part: every merged chunk is there, at the size its
	// checksum says. Clean up reads each one in full again.
	if p.sums, err = archive.LoadChecksums(cfg.DataDir, me); err != nil {
		return p, refuse("Keepsake's list of checksums for this computer's files is damaged, so it can't check the merged files. Keep the small ones for now; the next check for new chats writes the list again")
	}
	for into, mg := range p.merged.Merges {
		s, ok := p.sums.Chunks[into]
		if !ok || s.Size != mg.Size || s.SHA256 != mg.SHA256 {
			return p, refuse("a merged file has no matching checksum, so Keepsake can't check it. Keep the small files for now, and run Check archive health")
		}
		info, err := os.Lstat(filepath.Join(cfg.DataDir, archive.NotebooksDir, me, into))
		if err != nil || !plainFile(info) || info.Size() != s.Size {
			return p, refuse("a merged file is missing or has changed, and the small files still hold its lines. Keep them for now, and run Check archive health")
		}
	}
	// (e) Only files a finished tidy retired, and the system's clutter.
	entries, err := os.ReadDir(p.dir)
	if err != nil {
		return p, err
	}
	for _, e := range entries {
		info, err := os.Lstat(filepath.Join(p.dir, e.Name()))
		if err != nil {
			return p, err
		}
		if !plainFile(info) {
			return p, refuse("merged-originals holds something that is not an ordinary file (" + e.Name() + "), so Keepsake deletes nothing")
		}
		name := e.Name()
		if _, retired := p.merged.RetiredBy(name); archive.IsChunk(name) && retired {
			p.chunks++
			p.bytes += info.Size()
		} else if !osClutter(name) {
			return p, refuse("merged-originals holds a file Tidy archive did not put there (" + name + "), so Keepsake deletes nothing")
		}
		p.files = append(p.files, listed{rel: name, size: info.Size()})
	}
	if p.chunks == 0 {
		return p, errNothingAside
	}
	return p, nil
}

// StartCleanSetAside deletes the small files Tidy archive set aside, as
// a job, after the checks above; they are made again inside the job, with
// every merged chunk read in full, right before anything is deleted.
func (a *App) StartCleanSetAside() error {
	cfg := a.Config()
	if _, err := a.planSetAside(cfg); err != nil {
		return err
	}
	return a.startCleanup("Only the small files Tidy archive set aside are deleted. Your chats are not changed.", func(t *progress.Tracker) (CleanupResult, error) {
		res := CleanupResult{What: CleanSetAside}
		cfg := a.Config()
		p, err := a.planSetAside(cfg)
		res.Path = p.dir
		if err != nil {
			return res, err
		}
		// (c) Every merged chunk read in full against its checksum, as
		// Check archive health reads it.
		t.Step(1, "checking", "Checking the merged files", "files", int64(len(p.merged.Merges)))
		n := 0
		for into := range p.merged.Merges {
			rel := archive.NotebooksDir + "/" + a.Computer.ID + "/" + into
			if why := health.CheckChunk(cfg.DataDir, rel, p.sums.Chunks[into]); why != "" {
				return res, refuse(fmt.Sprintf("a merged file did not pass its check (%s), and the small files still hold its lines. Nothing was deleted; run Check archive health", why))
			}
			n++
			t.Set(int64(n), float64(n)/float64(max(len(p.merged.Merges), 1)))
		}
		// (d) and (e) once more, right before deleting.
		again, err := a.planSetAside(cfg)
		if err != nil {
			return res, err
		}
		if !same(again.dir, p.dir) || len(again.files) != len(p.files) {
			return res, refuse("merged-originals changed while it was being checked, so Keepsake deleted nothing. Try again")
		}
		return res, deleteListed(t, again.dir, again.files, &res)
	})
}
