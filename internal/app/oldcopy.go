package app

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/places"
	"keepsake/internal/progress"
	"keepsake/internal/settings"
)

// The old copy a move of the archive leaves behind (v0.23.6). Moving the
// archive copies it, checks the copy and switches, and leaves the old
// folder exactly where it was (never copy-then-delete). Until v0.23.5 the
// page then said "delete it yourself". Now the move writes a small marker
// file into the old folder and notes the folder and the date in the
// settings; Settings shows each old copy with its size, Show me this
// folder and Clean up…, which uses the Danger zone's typed Delete.
//
// Only a move of the archive leaves an old copy to clean up. Moving the
// search index deletes its own old files (it is only a cache), and moving
// the computer ID leaves one tiny file that names the same computer,
// which is harmless and never offered for deleting.
//
// Clean up is refused, with nothing deleted, when any other job runs, or
// when the old folder:
//   - is the archive in use, or holds it, or is inside it;
//   - is, holds or is inside a backup folder, a chat log folder, a viewer
//     folder, Keepsake's settings, search index or computer ID folder,
//     Firestorm's own folder, or any other folder the settings name;
//     compared by path and (v0.23.7) by the folders themselves, so a link
//     or a Windows junction cannot hide one;
//   - or any of those, or the old copy itself, cannot be looked at
//     (v0.23.7): Keepsake cannot tell whether it is still in use;
//   - has no marker, or another move's marker: Keepsake can't tell it is
//     its own old copy;
//   - holds anything but an archive's own files (notebooks and what is in
//     them, and the system's .DS_Store and the like): no file of the
//     user's, no link or junction;
//   - has a file that changed after the move: another computer that
//     shares the archive may still be using it there.
//
// The page sends only the record's id: the path comes from the settings.
// All of it is checked again inside the job, right before deleting.

// OldCopyMarker is the file a move of the archive writes into the old
// folder once the switch is saved.
const OldCopyMarker = ".keepsake-old-archive"

// oldCopyMark is the marker's contents.
type oldCopyMark struct {
	App     string    `json:"app"` // always "Keepsake"
	ID      string    `json:"id"`  // the settings record's id
	MovedAt time.Time `json:"movedAt"`
	Note    string    `json:"note"`
}

// OldCopyView is one old copy as Settings shows it. Old copies whose
// folder is not there now (deleted, or on a drive not connected) are not
// listed; their record stays, in case the drive comes back.
type OldCopyView struct {
	ID      string    `json:"id"`
	Path    string    `json:"path"`
	MovedAt time.Time `json:"movedAt"`
	Files   int       `json:"files"`
	Bytes   int64     `json:"bytes"`
	Cloud   string    `json:"cloud,omitempty"`  // the sync service it is in: deleting reaches the other computers too
	Others  []string  `json:"others,omitempty"` // other computers' notebooks in it, by name
	Can     bool      `json:"can"`
	Why     string    `json:"why,omitempty"` // why Clean up is not available, in plain words
}

// recordOldCopy notes the archive's old folder after a move: a marker in
// it and a record in the settings. A marker that cannot be written (a
// read-only drive) leaves a record without one; Clean up then refuses
// that folder and says why.
func (a *App) recordOldCopy(from string) {
	b := make([]byte, 8)
	rand.Read(b)
	rec := settings.OldArchive{ID: hex.EncodeToString(b), Path: filepath.Clean(from), MovedAt: time.Now().UTC().Truncate(time.Second)}
	mark, _ := json.MarshalIndent(oldCopyMark{App: "Keepsake", ID: rec.ID, MovedAt: rec.MovedAt,
		Note: "Keepsake's archive was moved from this folder. Settings, Storage and backup lists it, with Clean up."}, "", " ")
	markErr := os.WriteFile(filepath.Join(from, OldCopyMarker), append(mark, '\n'), 0o644)
	err := a.switchTo(func(c *Config) {
		keep := slices.DeleteFunc(slices.Clone(c.Settings.OldArchives), func(o settings.OldArchive) bool {
			return same(o.Path, rec.Path) || same(o.Path, c.DataDir)
		})
		c.Settings.OldArchives = append(keep, rec)
	})
	// Counts only: never a path.
	log.Printf("move: old archive copy noted (marker written %v, saved %v)", markErr == nil, err == nil)
}

// oldCopyPlan is what a clean-up of one old copy would delete.
type oldCopyPlan struct {
	rec    settings.OldArchive
	dir    string   // the folder, links followed
	files  []listed // what goes, the marker last
	count  int      // files, the marker too: what the box and the result count
	bytes  int64    // their size, the marker too
	others []string
}

// errOldCopyGone means the record's folder is not there now.
var errOldCopyGone = refuse("that old copy is not there now")

// OldCopies lists the old copies for Settings, with their sizes (which
// reads their folder listings) and whether Clean up is available.
func (a *App) OldCopies() []OldCopyView {
	cfg := a.Config()
	a.mu.Lock()
	busy := a.running
	a.mu.Unlock()
	out := []OldCopyView{}
	for _, rec := range cfg.Settings.OldArchives {
		if info, err := os.Stat(rec.Path); err != nil || !info.IsDir() {
			continue
		}
		v := OldCopyView{ID: rec.ID, Path: rec.Path, MovedAt: rec.MovedAt}
		v.Cloud, _ = places.Cloud(rec.Path)
		p, err := a.planOldCopy(cfg, rec)
		v.Files, v.Bytes, v.Others = p.count, p.bytes, p.others
		switch {
		case err != nil:
			v.Why = err.Error()
			if v.Files == 0 {
				n, size := countFiles(rec.Path)
				v.Files, v.Bytes = n, size
			}
		case busy:
			v.Why = "Keepsake is busy with another job just now; Clean up is available when it has finished"
		default:
			v.Can = true
		}
		out = append(out, v)
	}
	return out
}

// countFiles counts the plain files under dir and their size, following
// no links.
func countFiles(dir string) (int, int64) {
	n, size := 0, int64(0)
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				n++
				size += info.Size()
			}
		}
		return nil
	})
	return n, size
}

// keptFolders are the folders an old copy must keep clear of, by what
// they are for the refusal.
func (a *App) keptFolders(cfg Config) [][2]string {
	s := cfg.Settings
	out := [][2]string{
		{"your archive", cfg.DataDir},
		{"Keepsake's settings folder", cfg.StateDir},
		{"the search index's folder", cfg.indexDir()},
		{"the computer ID's folder", cfg.identityDir()},
		{"your backup folder", s.BackupDir},
		{"your backup folder", s.LastBackupDir},
		{"Firestorm's own folder", s.FirestormDir},
		{"Firestorm's own folder", cfg.DefaultFirestormDir},
	}
	add := func(what string, list []string) {
		for _, p := range list {
			out = append(out, [2]string{what, p})
		}
	}
	add("a chat log folder", cfg.LogRoots)
	add("a chat log folder", s.LogRoots)
	add("a chat log folder", s.DeepLogRoots)
	add("a chat log folder", s.LogFolders)
	add("a chat log folder", s.LogFoldersOff)
	add("a chat log folder", cfg.DefaultLogRoots)
	// The viewer folders found and answered; not the places they are
	// looked for in (on Linux that includes the home folder itself).
	add("a viewer's folder", s.ViewersSeen)
	return out
}

// clash says what of keptFolders dir is, holds or is inside, or "".
// Paths are compared as given and with every link followed, and (v0.23.7)
// the folders themselves are compared by identity, the old copy and each
// folder holding it against each folder in use and each folder holding
// that (places.Examine), so a link or a Windows junction in either path
// cannot hide one inside the other. It fails closed: a folder in use, or
// the old copy, that cannot be looked at is a refusal, never skipped.
func (a *App) clash(cfg Config, dir string) (string, error) {
	kept := a.keptFolders(cfg)
	forms := func(p string) []string {
		out := []string{filepath.Clean(p)}
		if r, err := filepath.EvalSymlinks(p); err == nil {
			out = append(out, r)
		}
		return out
	}
	mine := forms(dir)
	for _, k := range kept {
		if k[1] == "" {
			continue
		}
		for _, x := range forms(k[1]) {
			for _, d := range mine {
				if places.Inside(d, x) || places.Inside(x, d) {
					return k[0], nil
				}
			}
		}
	}
	old, err := places.Examine(dir)
	if err != nil {
		return "", cannotTell("the old copy", err)
	}
	seen := map[string]bool{}
	for _, k := range kept {
		if k[1] == "" || seen[k[1]] {
			continue
		}
		seen[k[1]] = true
		f, err := places.Examine(k[1])
		if err != nil {
			return "", cannotTell(k[0], err)
		}
		if places.Overlap(old, f) {
			return k[0], nil
		}
	}
	return "", nil
}

// cannotTell is the refusal when a folder cannot be looked at (v0.23.7),
// with the system's own words.
func cannotTell(what string, err error) error {
	words := err.Error()
	var ct *places.CannotTell
	if errors.As(err, &ct) {
		words = ct.Words()
	}
	return refuse("Keepsake cannot tell whether that folder is still in use, so it deletes nothing. It could not look at " + what +
		" (the system said: " + strings.TrimSuffix(words, ".") + ")")
}

// clashRefusal turns what clash found into the refusal Settings shows.
func clashRefusal(what string) error {
	if what == "your archive" {
		return refuse("that folder is your archive now, or holds it, or is inside it, so Keepsake deletes nothing")
	}
	return refuse("that folder is " + what + ", or holds one, or is inside one, so Keepsake deletes nothing")
}

// BeforeOldCopyDelete, when set, runs inside the Delete old copy job
// after the job's own checks and before the last look at the folders in
// use that comes right before the first delete. Only the self-test and
// tests set it (v0.23.7), to show that last look is made.
var BeforeOldCopyDelete func()

// planOldCopy makes every check for one old copy and lists what would go.
func (a *App) planOldCopy(cfg Config, rec settings.OldArchive) (oldCopyPlan, error) {
	p := oldCopyPlan{rec: rec}
	if rec.Path == "" || !filepath.IsAbs(rec.Path) {
		return p, refuse("Keepsake has no whole path for that old copy, so it deletes nothing")
	}
	info, err := os.Lstat(rec.Path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return p, errOldCopyGone
	case err != nil:
		return p, err
	case !plainDir(info):
		return p, refuse("the old copy's folder is a link or a shortcut to somewhere else, so Keepsake deletes nothing")
	}
	if what, err := a.clash(cfg, rec.Path); err != nil {
		return p, err
	} else if what != "" {
		return p, clashRefusal(what)
	}
	if p.dir, err = filepath.EvalSymlinks(rec.Path); err != nil {
		// Windows does not follow a junction here (v0.23.7): say so plainly.
		return p, refuse("Keepsake cannot follow the path to that old copy (a link or junction on the way leads somewhere it cannot follow), so it deletes nothing")
	}
	// The marker: this move's own.
	b, err := os.ReadFile(filepath.Join(p.dir, OldCopyMarker))
	var mark oldCopyMark
	if err != nil || json.Unmarshal(b, &mark) != nil || mark.App != "Keepsake" || mark.ID == "" || mark.ID != rec.ID {
		return p, refuse("Keepsake cannot tell this is its own old copy (its note from the move is missing or is another move's), so it deletes nothing")
	}
	// Only an archive's own files, none changed since the move.
	newer := rec.MovedAt.Add(2 * time.Second) // file times can be rounded
	var marker listed
	err = filepath.WalkDir(p.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == p.dir {
			return nil
		}
		rel, _ := filepath.Rel(p.dir, path)
		rel = filepath.ToSlash(rel)
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if d.IsDir() || info.IsDir() {
			if !plainDir(info) || !archiveFolder(rel) {
				return refusal("the old copy holds something Keepsake did not make (" + rel + "), so it deletes nothing")
			}
			if strings.HasPrefix(rel, archive.NotebooksDir+"/") && strings.Count(rel, "/") == 1 {
				p.others = append(p.others, filepath.Base(rel))
			}
			return nil
		}
		if !plainFile(info) || !archiveFile(rel) {
			return refusal("the old copy holds something Keepsake did not make (" + rel + "), so it deletes nothing")
		}
		if rel == OldCopyMarker {
			marker = listed{rel: rel, size: info.Size()}
			return nil
		}
		if info.ModTime().After(newer) {
			return refusal("a file in the old copy changed after the move, on " + info.ModTime().Local().Format("2 January 2006") +
				". Another computer that shares your archive may still use this folder: change the archive folder on that computer first (Settings, Storage and backup, Your archive, Change…), then Clean up here")
		}
		p.files = append(p.files, listed{rel: rel, size: info.Size()})
		p.bytes += info.Size()
		return nil
	})
	if err != nil {
		return p, err
	}
	p.others = a.otherNames(p.dir, p.others)
	p.files = append(p.files, marker) // the marker goes last, so an unfinished clean-up can be finished
	p.count, p.bytes = len(p.files), p.bytes+marker.size
	return p, nil
}

// otherNames turns the notebook folders in an old copy into the names of
// the other computers (and imports) they belong to, leaving this one out.
func (a *App) otherNames(dir string, books []string) []string {
	names := map[string]string{}
	for _, c := range archive.Computers(dir) {
		names[c.ID] = c.Name
	}
	var out []string
	for _, b := range books {
		if b == a.Computer.ID || archive.IsImport(b) {
			continue
		}
		if n := names[b]; n != "" {
			out = append(out, n)
		} else {
			out = append(out, b)
		}
	}
	return out
}

// archiveFolder says whether a folder (relative, slash-separated) is one
// an archive holds: notebooks, a notebook, its pictures and its
// merged-originals, and an import still being built.
func archiveFolder(rel string) bool {
	parts := strings.Split(rel, "/")
	switch len(parts) {
	case 1:
		return parts[0] == archive.NotebooksDir || strings.HasPrefix(parts[0], archive.StagePrefix)
	case 2:
		return parts[0] == archive.NotebooksDir || strings.HasPrefix(parts[0], archive.StagePrefix)
	case 3:
		return parts[0] == archive.NotebooksDir && (parts[2] == archive.PicturesDir || parts[2] == archive.SetAsideDir) ||
			strings.HasPrefix(parts[0], archive.StagePrefix) && parts[1] == archive.NotebooksDir
	case 4:
		return strings.HasPrefix(parts[0], archive.StagePrefix) && parts[1] == archive.NotebooksDir && (parts[3] == archive.PicturesDir || parts[3] == archive.SetAsideDir)
	}
	return false
}

// archiveFile says whether a file (relative, slash-separated) is one an
// archive holds, or the system's clutter, or the move's marker.
func archiveFile(rel string) bool {
	parts := strings.Split(rel, "/")
	name := parts[len(parts)-1]
	if osClutter(name) {
		return true
	}
	if len(parts) == 1 {
		return name == OldCopyMarker
	}
	// An import still being built has the archive's shape one folder down.
	if strings.HasPrefix(parts[0], archive.StagePrefix) {
		parts = parts[1:]
	}
	if len(parts) < 3 || parts[0] != archive.NotebooksDir {
		return false
	}
	switch len(parts) {
	case 3: // a notebook's own files
		return archive.IsChunk(name) || name == archive.ManifestName || name == archive.ChecksumsName || name == archive.MergedName ||
			archive.IsSortingFile(name) || archive.IsProfilesFile(name) || archive.IsTravelFile(name) || strings.HasPrefix(name, archive.TempPrefix)
	case 4:
		switch parts[2] {
		case archive.PicturesDir:
			_, ok := archive.PictureSum(name)
			return ok || strings.HasPrefix(name, archive.TempPrefix)
		case archive.SetAsideDir:
			return archive.IsChunk(name)
		}
	}
	return false
}

// OldCopyFolder is an old copy's folder by its record's id, for Show me
// this folder; only one Keepsake recorded and that is there now.
func (a *App) OldCopyFolder(id string) (string, bool) {
	rec, ok := findOldCopy(a.Config(), id)
	if !ok {
		return "", false
	}
	info, err := os.Stat(rec.Path)
	return rec.Path, err == nil && info.IsDir()
}

// findOldCopy is the record with id.
func findOldCopy(cfg Config, id string) (settings.OldArchive, bool) {
	for _, o := range cfg.Settings.OldArchives {
		if o.ID == id && id != "" {
			return o, true
		}
	}
	return settings.OldArchive{}, false
}

// StartCleanOldCopy deletes one old copy of the archive, by its record's
// id, as a job, once the typed word is right and every check passes; the
// checks are made again inside the job right before deleting. Its record
// goes from the settings once the folder is gone.
func (a *App) StartCleanOldCopy(id, word string) error {
	if word != ConfirmWord {
		return refuse("type " + ConfirmWord + " (with a capital D) to go ahead. Nothing was deleted")
	}
	cfg := a.Config()
	rec, ok := findOldCopy(cfg, id)
	if !ok {
		return refuse("Keepsake has no record of that old copy, so it deletes nothing")
	}
	if _, err := a.planOldCopy(cfg, rec); err != nil {
		return err
	}
	return a.startCleanup("Only the old copy of your archive is deleted. The archive in use is not touched.", func(t *progress.Tracker) (CleanupResult, error) {
		res := CleanupResult{What: CleanOldCopy, Path: rec.Path}
		t.Step(1, "checking", "Checking the old copy", "", 0)
		cfg := a.Config()
		rec, ok := findOldCopy(cfg, id)
		if !ok {
			return res, refuse("Keepsake has no record of that old copy, so it deletes nothing")
		}
		p, err := a.planOldCopy(cfg, rec)
		if err != nil {
			return res, err
		}
		if BeforeOldCopyDelete != nil {
			BeforeOldCopyDelete()
		}
		// The folders in use once more, by identity, right before the first
		// delete (v0.23.7): with the newest settings, in case one changed
		// or a link appeared while the old copy was being checked.
		if what, err := a.clash(a.Config(), rec.Path); err != nil {
			return res, err
		} else if what != "" {
			return res, clashRefusal(what)
		}
		if err := deleteListed(t, p.dir, p.files, &res); err != nil {
			return res, err
		}
		if !res.Gone {
			return res, refuse("the old copy's files were deleted, but its folder is not empty now, so Keepsake left the folder")
		}
		return res, a.switchTo(func(c *Config) {
			c.Settings.OldArchives = slices.DeleteFunc(slices.Clone(c.Settings.OldArchives), func(o settings.OldArchive) bool { return o.ID == id })
			if len(c.Settings.OldArchives) == 0 {
				c.Settings.OldArchives = nil
			}
		})
	})
}
