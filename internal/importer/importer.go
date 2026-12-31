// Package importer is Import chats (v0.20.0): it copies chat lines from a
// folder of chat logs that is not one of the chat log folders Keepsake
// reads (logs from another computer, an old backup, a USB stick) into the
// archive, once, when the user asks.
//
// The folder is only ever read, with the same rules as the normal reader
// (update.FindAvatars, update.ListLogs, update.ReadLog): a viewer's log
// folder with avatar folders in it, or one avatar's folder. Nothing in it
// is written, moved, renamed or locked.
//
// What a duplicate is: a line is the same line when its archive
// fingerprint is the same (archive.Fingerprint): the avatar, the chat (the
// name with any sync-copy or computer-name tail taken off by
// parser.ClassifyFile), the chat type, the date and time stamp as written,
// the speaker, the text and its number among identical lines in the same
// minute. The file's name, the line's place in it, the line endings (CRLF
// or LF) and a byte-order mark are not part of it, so a Windows copy and a
// Mac copy of one log are the same lines. A line is already in the archive
// when the search index knows its fingerprint (index.HasLine, the check
// every update makes); a line that is twice in the folder itself is
// counted once.
//
// How sure the counts are: the preview runs the very check the import
// makes, so its counts are exact for lines whose date is written in the
// line. A line with only a time takes its date from the file name or an
// earlier line; a copy whose name or start differs can give it another
// date and so another fingerprint. Those lines are counted in Guessed,
// and the page then says "about".
//
// An import is a notebook of its own (see archive/imports.go), built in a
// staging folder and moved into the archive in one rename, so a crash or
// Stop leaves no half import; running it again starts afresh and adds
// only what is still missing.
package importer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/logwalk"
	"keepsake/internal/parser"
	"keepsake/internal/places"
	"keepsake/internal/textnorm"
	"keepsake/internal/update"
)

// Known answers what the archive already holds. The search index
// implements it.
type Known interface {
	HasLine(fp string) (bool, error)
	HasAvatar(avatar string) (bool, error)
}

// Avatar is one avatar folder found in the folder.
type Avatar struct {
	Name  string `json:"name"`  // the folder's name: imported lines are filed under it
	Known bool   `json:"known"` // the archive already has chats of this avatar
	Files int    `json:"files"`
	Lines int    `json:"lines"`
	New   int    `json:"new"`
	// Guessed is how many of New have a date worked out, not written.
	Guessed int `json:"guessed"`
	// Off is set (by the app, v0.21.0) when the user turned this avatar
	// off in Settings, Avatars: its lines are still copied, and stay
	// hidden like the rest of its chats.
	Off bool `json:"off,omitempty"`
}

// Counts is what a preview (or an import) found.
type Counts struct {
	Files      int `json:"files"`      // chat files read
	Lines      int `json:"lines"`      // chat lines in them
	New        int `json:"new"`        // lines not in the archive yet
	Have       int `json:"have"`       // lines already in the archive
	Twice      int `json:"twice"`      // lines that are in the folder more than once (counted once)
	Unreadable int `json:"unreadable"` // files that could not be read
	NotChat    int `json:"notChat"`    // files named like chat logs that are Firestorm's own lists
	Guessed    int `json:"guessed"`    // new lines whose date was worked out, not written: "about"
	// Stamped counts the lines that start with a time in square brackets
	// (v0.21.2): a folder whose lines have none is not chat logs. First
	// and Last are the first and last day any line is dated ("" when no
	// line has a whole date).
	Stamped int      `json:"stamped"`
	First   string   `json:"first,omitempty"`
	Last    string   `json:"last,omitempty"`
	Avatars []Avatar `json:"avatars"`
}

// About reports whether the counts are not exact (see the package doc).
func (c Counts) About() bool { return c.Guessed > 0 }

// Progress is reported after each file.
type Progress struct {
	Files, FilesTotal int
	Bytes, BytesTotal int64
}

// Result is what an import did.
type Result struct {
	Counts
	ID      string    `json:"id,omitempty"` // the import's notebook; "" when nothing was added
	Added   int       `json:"added"`        // lines added to the archive
	At      time.Time `json:"at"`
	Seconds float64   `json:"seconds"`
	Stopped bool      `json:"stopped,omitempty"` // Stop was pressed: nothing was added
	Cleaned int       `json:"cleaned,omitempty"` // leftovers of an earlier, cut-short import removed
}

// Errors the page shows as they are.
var (
	ErrNotFolder = errors.New("that is not a folder. Choose the folder that holds the chat logs")
	ErrNoChats   = errors.New("no chat logs were found in that folder. Choose a viewer's chat log folder (with a folder for each avatar) or one avatar's folder")
	ErrArchive   = errors.New("that folder is inside Keepsake's own archive. Choose a folder of chat logs")
)

// CheckPath tidies a typed or picked path and checks it the way other
// folder settings are checked: it must exist and be a folder. It must not
// be inside the archive.
func CheckPath(path, dataDir string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", errors.New("type or browse to a folder first")
	}
	if !filepath.IsAbs(path) {
		example := `C:\Users\you\Documents\Old logs`
		if runtime.GOOS == "darwin" {
			example = "/Volumes/USB stick/Old logs"
		}
		return "", errors.New("give the folder's full path, for example " + example)
	}
	path = filepath.Clean(path)
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", errors.New("that folder does not exist")
		}
		return "", err
	}
	if !info.IsDir() {
		return "", ErrNotFolder
	}
	if dataDir != "" && places.Inside(path, dataDir) {
		return "", ErrArchive
	}
	return path, nil
}

// Find lists the chat log files in the folder, avatar by avatar, reading
// folder listings only. deep reads the avatar folders' subfolders too
// (v0.22.1, update.FindAvatarsIn): Find my chat logs myself's preview
// does, Import chats doesn't.
func Find(root string, deep bool) ([]update.LogFile, error) {
	avatars, err := update.FindAvatarsIn(root, deep)
	if err != nil {
		return nil, err
	}
	var out []update.LogFile
	for _, av := range avatars {
		files, err := update.ListLogs(av)
		if logwalk.TooMany(err) {
			return nil, err // never part of a folder
		}
		if err != nil {
			continue // counted as nothing; the preview says how many files it read
		}
		out = append(out, files...)
	}
	if len(out) == 0 {
		return nil, ErrNoChats
	}
	return out, nil
}

// walk reads every file and sorts each line into new, already there or
// twice in the folder. add, when set, gets each new line's record.
func walk(ctx context.Context, files []update.LogFile, known Known, add func(archive.Record) error, progress func(Progress)) (Counts, error) {
	var c Counts
	var total int64
	for _, f := range files {
		total += f.Size
	}
	if progress == nil {
		progress = func(Progress) {}
	}
	seen := map[string]bool{} // new lines' fingerprints, for lines twice in the folder
	byAv := map[string]*Avatar{}
	var order []string
	var done int64
	for i, f := range files {
		if err := ctx.Err(); err != nil {
			return c, err
		}
		k := textnorm.Key(f.Avatar.Name)
		av := byAv[k]
		if av == nil {
			av = &Avatar{Name: f.Avatar.Name}
			var err error
			if av.Known, err = known.HasAvatar(f.Avatar.Name); err != nil {
				return c, err
			}
			byAv[k] = av
			order = append(order, k)
		}
		info, entries, chat, err := update.ReadLog(f)
		done += f.Size
		switch {
		case err != nil:
			c.Unreadable++
		case !chat:
			c.NotChat++
		default:
			c.Files++
			av.Files++
			for _, e := range entries {
				rec := archive.LineRecord(f.Avatar.Name, f.Rel, info, e)
				c.Lines++
				av.Lines++
				if e.Stamp != "" {
					c.Stamped++
				}
				if len(e.Date) == len("2006-01-02") {
					if c.First == "" || e.Date < c.First {
						c.First = e.Date
					}
					if e.Date > c.Last {
						c.Last = e.Date
					}
				}
				if seen[rec.FP] {
					c.Twice++
					continue
				}
				have, err := known.HasLine(rec.FP)
				if err != nil {
					return c, err
				}
				if have {
					c.Have++
					continue
				}
				seen[rec.FP] = true
				c.New++
				av.New++
				if e.DateSource != parser.DateWritten {
					c.Guessed++
					av.Guessed++
				}
				if add != nil {
					if err := add(rec); err != nil {
						return c, err
					}
				}
			}
		}
		progress(Progress{Files: i + 1, FilesTotal: len(files), Bytes: done, BytesTotal: total})
	}
	for _, k := range order {
		c.Avatars = append(c.Avatars, *byAv[k])
	}
	sort.SliceStable(c.Avatars, func(i, j int) bool { return strings.ToLower(c.Avatars[i].Name) < strings.ToLower(c.Avatars[j].Name) })
	return c, nil
}

// Preview reads the folder and counts, writing nothing anywhere; deep as
// in Find.
func Preview(ctx context.Context, root string, deep bool, known Known, progress func(Progress)) (Counts, error) {
	files, err := Find(root, deep)
	if err != nil {
		return Counts{}, err
	}
	if progress != nil {
		// How many there are is known now, before the first (perhaps very
		// big) file is read (v0.99.3).
		progress(Progress{FilesTotal: len(files)})
	}
	c, err := walk(ctx, files, known, nil, progress)
	if err == nil && c.Files == 0 && c.Unreadable == 0 {
		return c, ErrNoChats
	}
	return c, err
}

// Run imports the folder's new lines into a notebook of their own in the
// archive (dataDir), made by computer. Nothing is added when there is
// nothing new or when ctx is cancelled; an error or a stop leaves no
// trace of the import in the archive.
func Run(ctx context.Context, root, dataDir, computer, app string, known Known, now time.Time, progress func(Progress)) (Result, error) {
	start := time.Now()
	res := Result{At: now.UTC()}
	files, err := Find(root, false)
	if err != nil {
		return res, err
	}
	if res.Cleaned, err = archive.CleanStages(dataDir, computer); err != nil {
		return res, err
	}
	id, err := archive.NewImportID(now)
	if err != nil {
		return res, err
	}
	stage := archive.StageDir(dataDir, computer, id)
	drop := func() { os.RemoveAll(stage) }
	nb, err := archive.OpenNotebook(stage, id)
	if err != nil {
		drop()
		return res, err
	}
	w, err := nb.NewWriter()
	if err != nil {
		drop()
		return res, err
	}
	res.Counts, err = walk(ctx, files, known, w.Add, progress)
	res.Seconds = time.Since(start).Seconds()
	if err != nil {
		w.Abort()
		drop()
		if ctx.Err() != nil {
			res.Stopped = true
			return res, nil
		}
		return res, err
	}
	if err := w.Close(); err != nil {
		drop()
		return res, err
	}
	if res.New == 0 {
		drop()
		return res, nil
	}
	info := archive.ImportInfo{At: res.At, Lines: res.New, Files: res.Files, By: computer}
	if err := archive.SaveImportManifest(stage, id, "Imported chats, "+now.Format("2 January 2006"), app, info); err != nil {
		drop()
		return res, err
	}
	// The last moment Stop counts: after this the import is in the archive.
	if ctx.Err() != nil {
		drop()
		res.Stopped = true
		return res, nil
	}
	if err := archive.PlaceImport(dataDir, computer, id); err != nil {
		drop()
		return res, err
	}
	res.ID, res.Added = id, res.New
	res.Seconds = time.Since(start).Seconds()
	return res, nil
}
