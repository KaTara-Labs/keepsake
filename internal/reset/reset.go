// Package reset works out and carries out Delete all data (v0.10.0): the
// three levels of Settings, Storage and backup, Danger zone.
//
// It deletes only files Keepsake itself made, each found by its known name
// in a folder Keepsake owns: never a folder because of where it is, and
// never anything else that happens to sit beside them. A folder is removed
// only when Keepsake made it (by its known name) and it is then truly empty.
// The original chat logs, the backup folder and other computers' notebooks
// are never touched: a plan that would reach into one is refused.
//
// Deleting is permanent (not the Recycle Bin), on purpose: a "recoverable"
// delete of a personal archive would break the promise that delete means
// gone. The confirmation box says so and offers a backup first.
package reset

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"keepsake/internal/archive"
	"keepsake/internal/places"
	"keepsake/internal/profiles"
	"keepsake/internal/sorting"
	"keepsake/internal/travel"
)

// The three levels, by the names the page uses.
const (
	Settings   = "settings"   // the settings file only
	Index      = "index"      // the search index only
	Everything = "everything" // this computer's archive and sorting decisions, the index, the settings and the computer ID
)

// Levels lists them, for checking what the page sent.
var Levels = []string{Settings, Index, Everything}

// Where says where this computer's Keepsake files are. Every path is
// absolute.
type Where struct {
	DataDir  string // the archive folder holding notebooks/
	Computer string // this computer's ID, which names its notebook folder

	IndexFiles   []string // the search index's files (index.db and SQLite's two companions)
	SettingsFile string   // settings.json
	IdentityFile string   // computer.json
	HistoryFile  string   // the archive size history kept beside the settings
	// AvatarsFile is this computer's list of avatars turned on and off
	// (v0.21.0, avatars.json beside the settings). Reset settings keeps
	// it, as a hand decision; Delete everything removes it.
	AvatarsFile string
	// LabelsFile is this computer's names for accounts named with a key
	// (v0.21.2, avatar-labels.json beside the settings). Kept and removed
	// with AvatarsFile.
	LabelsFile string
	// NewChatsFile is the list of the last checks that found new chats
	// (v0.99.9, new-chats.json beside the settings), kept and removed with
	// HistoryFile.
	NewChatsFile string
	// DebugFile is the last debug report made (v1.2.4, keepsake-debug.txt
	// beside the settings), which Delete everything removes.
	DebugFile string
	// ParcelFile is this computer's record of its parcel drops (v1.2.0,
	// parcel-drop.json beside the settings), and PickedUp the notebook
	// folders it made for other computers' parcels: copies, which Delete
	// everything removes with the rest. Reset settings keeps both. Nothing
	// in the drop-off folder is ever deleted.
	ParcelFile string
	PickedUp   []string

	// Protected are folders that must never be touched: the chat log
	// folders and the backup folders. A plan that would delete a file
	// inside one, or remove a folder holding one, is refused.
	Protected []Protected
}

// Protected is a folder that must survive, with what it is in plain words.
type Protected struct {
	Path string
	What string // "a chat log folder", "your backup folder"
}

// Group is one line of the list in the confirmation box: what it is, where,
// how many files and how big.
type Group struct {
	What  string `json:"what"`
	Path  string `json:"path"` // a folder, or the file itself when it is one file
	Files int    `json:"files"`
	Bytes int64  `json:"bytes"`
}

// Plan is exactly what a level would delete, worked out from Keepsake's own
// file names. It is shown in full before anything happens, and Run deletes
// only what it lists.
type Plan struct {
	Level   string  `json:"level"`
	Groups  []Group `json:"groups"`
	Files   int     `json:"files"`
	Bytes   int64   `json:"bytes"`
	Refused string  `json:"refused,omitempty"` // why this level cannot run as things are; nothing is deleted

	// LeftAlone are other computers' notebook folders in the same archive:
	// listed so the user sees they stay, never deleted.
	LeftAlone []string `json:"leftAlone,omitempty"`
	// Kept counts files in this computer's notebook folder that Keepsake
	// did not make. They stay, and so does the folder.
	Kept int `json:"kept,omitempty"`
	// Decisions counts the user's sorting decisions that Delete everything
	// removes (sorting.json, v0.11.1). Reset settings and Delete search
	// index leave them alone.
	Decisions int `json:"decisions"`
	// Profiles and Pictures count the user's friend notes and pictures
	// (profiles.json and the pictures folder, v0.15.0), which Delete
	// everything removes too; the other levels leave them alone.
	Profiles int `json:"profiles"`
	Pictures int `json:"pictures"`
	// Trips and TripChanges count travel.json (v0.19.0): trips kept and
	// the user's changes to them.
	Trips       int `json:"trips"`
	TripChanges int `json:"tripChanges"`
	// Imports are this computer's imports (Import chats, v0.20.0), which
	// Delete everything removes with the rest of its archive: one line
	// each, with its date and lines. Imports made on another computer
	// sharing the archive stay, and are in LeftAlone.
	Imports []string `json:"imports,omitempty"`
	// PickedUp counts the notebooks picked up from other computers' parcels
	// (v1.2.0) that Delete everything removes.
	PickedUp int `json:"pickedUp,omitempty"`

	files   []string // what Run deletes, in order
	folders []string // what Run removes afterwards if then truly empty, deepest first
}

// Paths returns the files the plan deletes, in order, for tests.
func (p Plan) Paths() []string { return append([]string(nil), p.files...) }

// Make works out what level would delete now. It only reads folder
// listings and file sizes.
func Make(level string, w Where) (Plan, error) {
	p := Plan{Level: level}
	switch level {
	case Settings:
		p.addFiles("Settings file", w.SettingsFile)
	case Index:
		p.addFiles("Search index", w.IndexFiles...)
	case Everything:
		if err := p.addNotebook(w); err != nil {
			return Plan{}, err
		}
		if err := p.addImports(w); err != nil {
			return Plan{}, err
		}
		if err := p.addPickedUp(w); err != nil {
			return Plan{}, err
		}
		p.addFiles("Search index", w.IndexFiles...)
		p.addFiles("Archive size history", w.HistoryFile)
		p.addFiles("List of new chats found", w.NewChatsFile)
		p.addFiles("Debug report", w.DebugFile)
		p.addFiles("Avatars turned on and off", w.AvatarsFile, w.LabelsFile)
		p.addFiles("Record of your parcel drops", w.ParcelFile)
		p.addFiles("Computer ID", w.IdentityFile)
		// The settings file goes last: if anything stops the delete before
		// the end, Keepsake still knows where everything is, and pressing
		// Delete everything again finishes the job.
		p.addFiles("Settings file", w.SettingsFile)
		p.LeftAlone = others(w)
	default:
		return Plan{}, errors.New("unknown level")
	}
	p.Refused = p.check(w.Protected)
	return p, nil
}

// addFiles adds loose files that exist as one group. A missing one is
// simply not there to delete.
func (p *Plan) addFiles(what string, paths ...string) {
	g := Group{What: what}
	var dirs []string
	for _, path := range paths {
		if path == "" {
			continue
		}
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		p.files = append(p.files, path)
		g.Files++
		g.Bytes += info.Size()
		dirs = append(dirs, filepath.Dir(path))
		g.Path = path
	}
	if g.Files == 0 {
		return
	}
	if g.Files > 1 {
		g.Path = dirs[0] // index.db and its companions share one folder
	}
	p.Groups = append(p.Groups, g)
	p.Files += g.Files
	p.Bytes += g.Bytes
}

// addNotebook adds this computer's notebook folder: its chunks, its three
// lists, Tidy archive's set-aside chunks and any temporary file a cut-short
// write left. Each is recognised by the name Keepsake gives it.
func (p *Plan) addNotebook(w Where) error {
	if w.DataDir == "" || w.Computer == "" || !safeName(w.Computer) {
		return errors.New("this computer's notebook folder is not known")
	}
	books := filepath.Join(w.DataDir, archive.NotebooksDir)
	dir := filepath.Join(books, w.Computer)
	aside := filepath.Join(dir, archive.SetAsideDir)

	main := Group{What: "This computer's archive (its chat lines and lists)", Path: dir}
	// The user's own sorting decisions get a line of their own, with how
	// many there are, so it is plain what Delete everything takes with it.
	p.Decisions = sorting.Count(w.DataDir, w.Computer)
	sorted := Group{What: fmt.Sprintf("Your sorting decisions (Change History): %d", p.Decisions), Path: filepath.Join(dir, archive.SortingName)}
	p.Profiles, p.Pictures = profiles.Count(w.DataDir, w.Computer)
	pics := filepath.Join(dir, archive.PicturesDir)
	mine := Group{What: fmt.Sprintf("Your friends' pictures and notes, and trip pictures (profiles.json and the %s folder): %d saved, %d pictures", archive.PicturesDir, p.Profiles, p.Pictures), Path: filepath.Join(dir, archive.ProfilesName)}
	p.Trips, p.TripChanges = travel.Count(w.DataDir, w.Computer)
	trips := Group{What: fmt.Sprintf("Your trips (%s): %d kept, %d changes of your own (pictures are in the %s folder)", archive.TravelName, p.Trips, p.TripChanges, archive.PicturesDir), Path: filepath.Join(dir, archive.TravelName)}
	set := Group{What: "Small files set aside by Tidy archive (" + archive.SetAsideDir + ")", Path: aside}
	var lists []string
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	// Set-aside chunks first, so their folder empties before its parent.
	for _, e := range entries {
		if e.IsDir() && e.Name() == archive.SetAsideDir {
			n, err := p.addAside(aside, &set)
			if err != nil {
				return err
			}
			p.Kept += n
		}
		// The pictures first too, for the same reason.
		if e.IsDir() && e.Name() == archive.PicturesDir {
			n, err := p.addPictures(pics, &mine)
			if err != nil {
				return err
			}
			p.Kept += n
		}
	}
	for _, e := range entries {
		name := e.Name()
		switch {
		case e.IsDir() && (name == archive.SetAsideDir || name == archive.PicturesDir):
			// done above
		case !e.Type().IsRegular():
			p.Kept++ // another folder or a link: not Keepsake's
		case name == archive.ManifestName || name == archive.ChecksumsName || name == archive.MergedName:
			lists = append(lists, name)
		case archive.IsSortingFile(name):
			p.addOne(filepath.Join(dir, name), &sorted)
		case archive.IsProfilesFile(name):
			p.addOne(filepath.Join(dir, name), &mine)
		case archive.IsTravelFile(name):
			p.addOne(filepath.Join(dir, name), &trips)
		case archive.IsChunk(name) || isTemp(name) || name == archive.NamesName:
			p.addOne(filepath.Join(dir, name), &main)
		default:
			p.Kept++
		}
	}
	// The lists go after the chunks they describe, and the manifest last:
	// a delete cut short then still leaves lists that name what is left.
	sort.Slice(lists, func(i, j int) bool { return listOrder(lists[i]) < listOrder(lists[j]) })
	for _, name := range lists {
		p.addOne(filepath.Join(dir, name), &main)
	}
	if set.Files > 0 {
		p.Groups = append(p.Groups, set)
	}
	if sorted.Files > 0 {
		p.Groups = append(p.Groups, sorted)
	}
	if mine.Files > 0 {
		mine.Path = dir
		p.Groups = append(p.Groups, mine)
	}
	if trips.Files > 0 {
		p.Groups = append(p.Groups, trips)
	}
	if main.Files > 0 {
		p.Groups = append(p.Groups, main)
	}
	p.Files += set.Files + main.Files + sorted.Files + mine.Files + trips.Files
	p.Bytes += set.Bytes + main.Bytes + sorted.Bytes + mine.Bytes + trips.Bytes
	p.folders = append(p.folders, aside, pics, dir, books)
	return nil
}

// addAside adds the chunks in Tidy archive's merged-originals folder and
// returns how many other things it holds, which stay.
func (p *Plan) addAside(aside string, g *Group) (int, error) {
	entries, err := os.ReadDir(aside)
	if err != nil {
		return 0, err
	}
	kept := 0
	for _, e := range entries {
		if e.Type().IsRegular() && (archive.IsChunk(e.Name()) || isTemp(e.Name())) {
			p.addOne(filepath.Join(aside, e.Name()), g)
		} else {
			kept++
		}
	}
	return kept, nil
}

// addPictures adds the friend pictures (v0.15.0) and any temporary file a
// cut-short save left in their folder, and returns how many other things
// it holds, which stay.
func (p *Plan) addPictures(dir string, g *Group) (int, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	kept := 0
	for _, e := range entries {
		_, pic := archive.PictureSum(e.Name())
		if e.Type().IsRegular() && (pic || isTemp(e.Name())) {
			p.addOne(filepath.Join(dir, e.Name()), g)
		} else {
			kept++
		}
	}
	return kept, nil
}

func (p *Plan) addOne(path string, g *Group) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	p.files = append(p.files, path)
	g.Files++
	g.Bytes += info.Size()
}

// listOrder puts merged.json first and manifest.json last.
func listOrder(name string) int {
	switch name {
	case archive.MergedName:
		return 0
	case archive.ChecksumsName:
		return 1
	}
	return 2
}

// isTemp reports whether name is a temporary file Keepsake writes before
// renaming it into place (see archive.TempPrefix).
func isTemp(name string) bool {
	return strings.HasPrefix(name, archive.TempPrefix) && strings.HasSuffix(name, ".tmp")
}

// safeName reports whether a computer ID can only name one folder: no
// separators, no "..", nothing empty. IDs are made that way (see
// archive.LoadComputer); this guards against a damaged computer.json.
func safeName(id string) bool {
	return id != "." && id != ".." && !strings.ContainsAny(id, `/\:`) && filepath.Base(id) == id
}

// others lists the other computers' notebook folders, which stay, and
// imports made on another computer.
func others(w Where) []string {
	entries, err := os.ReadDir(filepath.Join(w.DataDir, archive.NotebooksDir))
	if err != nil {
		return nil
	}
	mine := map[string]bool{}
	for _, im := range ownImports(w) {
		mine[im.ID] = true
	}
	for _, id := range w.PickedUp {
		mine[id] = true
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && e.Name() != w.Computer && !mine[e.Name()] {
			out = append(out, e.Name())
		}
	}
	return out
}

// ownImports are the imports this computer made (v0.20.0). An import
// whose manifest cannot be read is not known to be this computer's, so
// it stays.
func ownImports(w Where) []archive.Import {
	var out []archive.Import
	for _, im := range archive.Imports(w.DataDir) {
		if im.By != "" && im.By == w.Computer && safeName(im.ID) {
			out = append(out, im)
		}
	}
	return out
}

// addImports adds this computer's imports (v0.20.0): each import's chunks
// and temporary files, then its two lists, the manifest last. Anything
// else in an import's folder stays, and so does the folder then.
func (p *Plan) addImports(w Where) error {
	books := filepath.Join(w.DataDir, archive.NotebooksDir)
	var dirs []string
	for _, im := range ownImports(w) {
		dir := filepath.Join(books, im.ID)
		label := fmt.Sprintf("Imported chats, %s: %d lines", im.At.Local().Format("2 January 2006"), im.Lines)
		g := Group{What: label, Path: dir}
		entries, err := os.ReadDir(dir)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return err
		}
		var lists []string
		for _, e := range entries {
			name := e.Name()
			switch {
			case !e.Type().IsRegular():
				p.Kept++
			case name == archive.ManifestName || name == archive.ChecksumsName:
				lists = append(lists, name)
			case archive.IsChunk(name) || isTemp(name):
				p.addOne(filepath.Join(dir, name), &g)
			default:
				p.Kept++
			}
		}
		sort.Slice(lists, func(i, j int) bool { return listOrder(lists[i]) < listOrder(lists[j]) })
		for _, name := range lists {
			p.addOne(filepath.Join(dir, name), &g)
		}
		if g.Files == 0 {
			continue
		}
		p.Groups = append(p.Groups, g)
		p.Files += g.Files
		p.Bytes += g.Bytes
		p.Imports = append(p.Imports, label)
		dirs = append(dirs, dir)
	}
	p.addFolders(books, dirs)
	return nil
}

// addPickedUp adds the copies of other computers' notebooks this computer
// picked up from their parcels (v1.2.0): what a parcel holds, by name.
// Anything else in such a folder stays, and so does the folder then.
func (p *Plan) addPickedUp(w Where) error {
	books := filepath.Join(w.DataDir, archive.NotebooksDir)
	g := Group{What: "Copies of your other computers' chats and notes (from the parcel drop)", Path: books}
	var dirs []string
	for _, id := range w.PickedUp {
		dir := filepath.Join(books, id)
		entries, err := os.ReadDir(dir)
		if !safeName(id) || id == w.Computer || errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		pics := filepath.Join(dir, archive.PicturesDir)
		var last []string
		for _, e := range entries {
			name := e.Name()
			switch {
			case e.IsDir() && name == archive.PicturesDir:
				n, err := p.addPictures(pics, &g)
				if err != nil {
					return err
				}
				p.Kept += n
			case !e.Type().IsRegular():
				p.Kept++
			case archive.IsList(name):
				last = append(last, name)
			case archive.IsChunk(name) || isTemp(name):
				p.addOne(filepath.Join(dir, name), &g)
			default:
				p.Kept++
			}
		}
		sort.Slice(last, func(i, j int) bool { return listOrder(last[i]) < listOrder(last[j]) })
		for _, name := range last {
			p.addOne(filepath.Join(dir, name), &g)
		}
		p.PickedUp++
		dirs = append(dirs, pics, dir)
	}
	if g.Files > 0 {
		p.Groups = append(p.Groups, g)
		p.Files += g.Files
		p.Bytes += g.Bytes
	}
	p.addFolders(books, dirs)
	return nil
}

// addFolders adds notebook folders to remove once empty. They go before the
// notebooks folder, which is last.
func (p *Plan) addFolders(books string, dirs []string) {
	if n := len(p.folders); n > 0 && p.folders[n-1] == books {
		p.folders = append(append(p.folders[:n-1:n-1], dirs...), books)
	} else {
		p.folders = append(p.folders, dirs...)
	}
}

// check refuses a plan that would delete a file inside a protected folder,
// or remove a folder that holds one.
func (p Plan) check(protected []Protected) string {
	for _, pr := range protected {
		if pr.Path == "" {
			continue
		}
		for _, f := range p.files {
			if places.Inside(f, pr.Path) {
				return fmt.Sprintf("%s is inside %s (%s). Keepsake never deletes anything there, so nothing was deleted. Move that folder, or Keepsake's file, somewhere else first", f, pr.What, pr.Path)
			}
		}
		for _, d := range p.folders {
			if places.Inside(pr.Path, d) {
				return fmt.Sprintf("%s (%s) is inside %s, which this would empty. Keepsake never deletes anything there, so nothing was deleted. Move that folder somewhere else first", pr.What, pr.Path, d)
			}
		}
	}
	return p.checkSame(protected)
}

// checkSame is check by the folders themselves (v0.23.7): a symbolic link
// or a Windows junction in a path can make a protected folder the same
// as, or a folder inside, one this plan deletes from, without the paths
// looking alike. A folder that cannot be looked at is left to the check
// by path above, as before: only a folder known to be the same refuses,
// so a backup drive that is not connected never stops Delete all data.
func (p Plan) checkSame(protected []Protected) string {
	examined := map[string]*places.Folder{}
	look := func(path string) *places.Folder {
		if f, ok := examined[path]; ok {
			return f
		}
		var out *places.Folder
		if f, err := places.Examine(path); err == nil && f.There() {
			out = &f
		}
		examined[path] = out
		return out
	}
	for _, pr := range protected {
		if pr.Path == "" {
			continue
		}
		prot := look(pr.Path)
		if prot == nil {
			continue
		}
		for _, f := range p.files {
			if d := look(filepath.Dir(f)); d != nil && prot.Holds(*d) {
				return fmt.Sprintf("%s is inside %s (%s), reached through a link or junction. Keepsake never deletes anything there, so nothing was deleted. Move that folder, or Keepsake's file, somewhere else first", f, pr.What, pr.Path)
			}
		}
		for _, d := range p.folders {
			if df := look(d); df != nil && df.Holds(*prot) {
				return fmt.Sprintf("%s (%s) is inside %s, which this would empty, reached through a link or junction. Keepsake never deletes anything there, so nothing was deleted. Move that folder somewhere else first", pr.What, pr.Path, d)
			}
		}
	}
	return ""
}

// Result is what Run did.
type Result struct {
	Deleted int    `json:"deleted"`          // files deleted
	Bytes   int64  `json:"bytes"`            // their size
	Gone    int    `json:"gone,omitempty"`   // listed files already gone when their turn came: nothing to do
	Left    int    `json:"left,omitempty"`   // listed files not deleted because an error stopped the delete
	Folders int    `json:"folders"`          // emptied folders removed
	Failed  string `json:"failed,omitempty"` // the file that could not be deleted
}

// Progress is reported after each file.
type Progress struct{ Done, Total int }

// Run deletes exactly the files the plan lists, in order, then removes the
// plan's folders that are then truly empty. On the first file that cannot
// be deleted it stops, says which, and leaves the rest as they are; running
// a fresh plan again later finishes the job. A refused plan deletes
// nothing.
//
// ctx is checked between files: Keepsake closing stops a delete the same
// way, with the rest left for next time.
func Run(ctx context.Context, p Plan, progress func(Progress)) (Result, error) {
	var r Result
	if p.Refused != "" {
		return r, errors.New(p.Refused)
	}
	for i, path := range p.files {
		if err := ctx.Err(); err != nil {
			r.Left = len(p.files) - i
			return r, err
		}
		info, err := os.Lstat(path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			r.Gone++
		case err == nil && !info.Mode().IsRegular():
			// Something else took the file's place since the plan was made:
			// not Keepsake's, so not deleted.
			r.Failed, r.Left = path, len(p.files)-i
			return r, fmt.Errorf("%s is no longer a plain file, so it was left alone and the delete stopped there", path)
		case err != nil:
			r.Failed, r.Left = path, len(p.files)-i
			return r, fmt.Errorf("could not look at %s, so the delete stopped there: %w", path, err)
		default:
			if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				r.Failed, r.Left = path, len(p.files)-i
				return r, fmt.Errorf("could not delete %s, so the delete stopped there and the rest was left as it is: %w", path, err)
			}
			r.Deleted++
			r.Bytes += info.Size()
		}
		if progress != nil {
			progress(Progress{Done: i + 1, Total: len(p.files)})
		}
	}
	for _, d := range p.folders {
		if removeIfEmpty(d) {
			r.Folders++
		}
	}
	return r, nil
}

// removeIfEmpty removes dir only if it holds nothing at all.
func removeIfEmpty(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) > 0 {
		return false
	}
	return os.Remove(dir) == nil
}
