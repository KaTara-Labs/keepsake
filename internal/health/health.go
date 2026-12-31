// Package health checks the archive for damage without changing anything.
//
// The archive already knows a fair amount about itself, and the check uses
// all of it:
//
//   - Every chunk is gzip, whose CRC-32 and length trailer catch flipped
//     bytes and cut-off files when the chunk is read in full.
//   - Every record must decode, and must be a line or a source record with
//     a fingerprint.
//   - Since v0.8.0 each notebook keeps checksums.json: the exact size,
//     SHA-256 and record count of every chunk it wrote. A chunk listed
//     there but gone is missing; one whose size or SHA-256 differs is
//     damaged. Chunks from before v0.8.0 are added to the list once, by
//     the update, after they have been read back without error.
//   - Chunks are numbered 1, 2, 3 ... with no gaps, because a number is
//     only used once a chunk is safely in place, so a gap is a missing
//     chunk.
//   - The search index lists every chunk it has read; one listed there but
//     gone from disk was there once.
//   - Since v0.9.0 a tidy merges small chunks into larger ones and notes
//     in merged.json what went where. A chunk it retired is not missing:
//     its lines are in the merged chunk, and the chunk itself was moved,
//     unchanged, into the merged-originals folder, which Clean up in
//     Settings may remove (v0.23.6). A merged chunk is checked like any
//     other; a missing merged-originals folder is normal.
//
// Since v0.15.0 it also reads profiles.json (the user's friend pictures
// and notes) like sorting.json, and checks each picture it names; a
// missing or unreadable picture is a plain note, never an error.
//
// The check only ever reads. It never fixes, moves or deletes anything,
// not even a stray file it finds.
package health

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/profiles"
	"keepsake/internal/travel"
)

// What a problem is, as Problem.Kind.
const (
	Damaged  = "damaged"  // the file is there but cannot be trusted
	Missing  = "missing"  // the archive should have the file but it is gone
	Stray    = "stray"    // a file that is not part of the archive
	Leftover = "leftover" // a temporary file from a write that was cut short
	// Note is a friend's picture that is missing or cannot be read
	// (v0.15.0): worth saying, never a problem with the archive's chats.
	Note = "note"
)

// Problem is one file that is not as it should be.
type Problem struct {
	Path string `json:"path"` // slash-separated, relative to the archive folder
	Kind string `json:"kind"`
	What string `json:"what"` // what it means, in plain words
}

// Report is the outcome of a check.
type Report struct {
	Files    int       `json:"files"`  // archive files checked (chunks, manifests and checksum lists)
	Intact   int       `json:"intact"` // of those, how many are fine
	Damaged  int       `json:"damaged"`
	Missing  int       `json:"missing"`
	Basic    int       `json:"basic"`              // intact chunks checked only by their own gzip checksum (no checksums.json entry yet)
	SetAside int       `json:"setAside,omitempty"` // chunks a tidy merged into larger ones; not checked, since their lines are in the merged chunks
	Problems []Problem `json:"problems,omitempty"` // damaged and missing files
	Others   []Problem `json:"others,omitempty"`   // stray and leftover files: not part of the archive, harmless
	Notes    []Problem `json:"notes,omitempty"`    // friend pictures that are missing or unreadable; the rest is fine
	Pictures int       `json:"pictures,omitempty"` // friend pictures checked and fine
	// TripPictures are trip pictures (v0.19.0) checked and fine.
	TripPictures int       `json:"tripPictures,omitempty"`
	Stopped      bool      `json:"stopped,omitempty"`
	Seconds      float64   `json:"seconds"`
	At           time.Time `json:"at"`
}

// Progress is reported while checking: files and bytes done and to do.
type Progress struct {
	Files, FilesTotal int
	Bytes, BytesTotal int64
}

// ignored are files operating systems put in any folder they show. They
// are neither archive files nor worth a mention.
var ignored = map[string]bool{".ds_store": true, "desktop.ini": true, "thumbs.db": true, ".localized": true}

func isIgnored(name string) bool {
	l := strings.ToLower(name)
	return ignored[l] || strings.HasPrefix(name, "._") || name == "Icon\r"
}

// file is one archive file the check looks at.
type file struct {
	rel      string // relative path, slash-separated
	computer string
	name     string
	size     int64
	present  bool
	sum      *archive.ChunkSum // from checksums.json, if listed there
	indexed  bool              // the search index has read it
	gap      bool              // only known because its number is missing
	aside    bool              // a merged chunk whose sources are all still in the set-aside folder
}

// Check reads every file in the archive at dataDir. thisComputer names
// this computer's notebook, so the advice can tell this computer's files
// from those another computer syncs in. indexed lists the chunks the search
// index has read (index.ChunkPaths); nil is fine.
func Check(ctx context.Context, dataDir, thisComputer string, indexed []string, report func(Progress)) (Report, error) {
	start := time.Now()
	if report == nil {
		report = func(Progress) {}
	}
	var r Report
	files, err := inventory(dataDir, indexed, &r)
	if err != nil {
		return r, err
	}
	var p Progress
	for _, f := range files {
		if f.present {
			p.FilesTotal++
			p.BytesTotal += f.size
		}
	}
	report(p)
	for _, f := range files {
		if ctx.Err() != nil {
			r.Stopped = true
			break
		}
		r.Files++
		if !f.present {
			r.add(Problem{Path: f.rel, Kind: Missing, What: missingWhat(f, thisComputer)})
			continue
		}
		problem, basic := checkFile(dataDir, f)
		p.Files++
		p.Bytes += f.size
		report(p)
		if problem != "" {
			r.add(Problem{Path: f.rel, Kind: Damaged, What: damagedWhat(f, thisComputer, problem)})
			continue
		}
		r.Intact++
		if basic {
			r.Basic++
		}
	}
	if !r.Stopped {
		r.pictures(dataDir)
	}
	r.Seconds = time.Since(start).Seconds()
	r.At = time.Now()
	return r, nil
}

// pictures checks each friend picture (v0.15.0) that a notebook's
// profiles.json names: it is in the pictures folder, matches the SHA-256
// in its name and decodes. One that is not is a plain note, never a
// problem with the archive: the chats and the notes are fine without it.
// Other files in the pictures folder are stray or leftover, as anywhere.
func (r *Report) pictures(dataDir string) {
	root := filepath.Join(dataDir, archive.NotebooksDir)
	books, _ := os.ReadDir(root)
	for _, b := range books {
		if !b.IsDir() {
			continue
		}
		dir := filepath.Join(root, b.Name(), archive.PicturesDir)
		rel := archive.NotebooksDir + "/" + b.Name() + "/" + archive.PicturesDir + "/"
		files, _ := os.ReadDir(dir)
		for _, f := range files {
			name := f.Name()
			switch _, ok := archive.PictureSum(name); {
			case ok && f.Type().IsRegular():
			case strings.HasPrefix(name, archive.TempPrefix):
				r.add(Problem{Path: rel + name, Kind: Leftover, What: "A temporary file from a save that was cut short. It is not part of your archive."})
			case !isIgnored(name):
				r.add(Problem{Path: rel + name, Kind: Stray, What: strayWhat})
			}
		}
		entries, _, err := profiles.ReadFile(filepath.Join(root, b.Name(), archive.ProfilesName))
		if err != nil {
			entries, _, err = profiles.ReadFile(filepath.Join(root, b.Name(), archive.ProfilesName+archive.SortingBakSuffix))
		}
		if err == nil { // else no notes yet, or a damaged file, reported above
			for _, name := range profiles.Pictures(entries) {
				switch profiles.CheckFile(filepath.Join(dir, name)) {
				case nil:
					r.Pictures++
				case profiles.ErrPictureMissing:
					r.add(Problem{Path: rel + name, Kind: Note, What: "A friend's picture is missing; the rest is fine. Your chats and notes are not affected. To get it back, copy it from a backup, or choose the picture again on the profile page."})
				default:
					r.add(Problem{Path: rel + name, Kind: Note, What: "A friend's picture cannot be read; the rest is fine. Your chats and notes are not affected. Keepsake has not changed it. Copy it from a backup, or choose the picture again on the profile page."})
				}
			}
		}
		// Trip pictures (v0.19.0), named by travel.json, the same way.
		tf, _, err := travel.ReadFile(filepath.Join(root, b.Name(), archive.TravelName))
		if err != nil {
			tf, _, err = travel.ReadFile(filepath.Join(root, b.Name(), archive.TravelName+archive.SortingBakSuffix))
		}
		if err != nil {
			continue
		}
		for _, name := range travel.Pictures(tf.Entries) {
			switch profiles.CheckFile(filepath.Join(dir, name)) {
			case nil:
				r.TripPictures++
			case profiles.ErrPictureMissing:
				r.add(Problem{Path: rel + name, Kind: Note, What: "A trip picture is missing; the rest is fine. Your chats, trips and notes are not affected. To get it back, copy it from a backup, or choose the picture again in Travel."})
			default:
				r.add(Problem{Path: rel + name, Kind: Note, What: "A trip picture cannot be read; the rest is fine. Your chats, trips and notes are not affected. Keepsake has not changed it. Copy it from a backup, or choose the picture again in Travel."})
			}
		}
	}
}

func (r *Report) add(p Problem) {
	switch p.Kind {
	case Damaged:
		r.Damaged++
	case Missing:
		r.Missing++
	case Note:
		r.Notes = append(r.Notes, p)
		return
	default:
		r.Others = append(r.Others, p)
		return
	}
	r.Problems = append(r.Problems, p)
}

// inventory lists every file the archive should hold or does hold. Stray
// and leftover files go straight into the report.
func inventory(dataDir string, indexed []string, r *Report) ([]file, error) {
	root := filepath.Join(dataDir, archive.NotebooksDir)
	entries, err := os.ReadDir(root)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	// Files beside the notebooks folder are not the archive's.
	if top, err := os.ReadDir(dataDir); err == nil {
		for _, e := range top {
			// An import still being built (v0.20.0) is Keepsake's own and
			// goes into the notebooks folder in one rename when complete.
			if e.Name() != archive.NotebooksDir && !isIgnored(e.Name()) && !strings.HasPrefix(e.Name(), archive.StagePrefix) {
				r.add(Problem{Path: e.Name(), Kind: Stray, What: strayWhat})
			}
		}
	}
	byComputer := map[string][]string{}
	for _, p := range indexed {
		parts := strings.Split(p, "/")
		if len(parts) == 3 && parts[0] == archive.NotebooksDir && archive.IsChunk(parts[2]) {
			byComputer[parts[1]] = append(byComputer[parts[1]], parts[2])
		}
	}
	computers := map[string]bool{}
	for _, e := range entries {
		switch {
		case e.IsDir():
			computers[e.Name()] = true
		case !isIgnored(e.Name()):
			r.add(Problem{Path: archive.NotebooksDir + "/" + e.Name(), Kind: Stray, What: strayWhat})
		}
	}
	for c := range byComputer {
		computers[c] = true
	}
	names := make([]string, 0, len(computers))
	for c := range computers {
		names = append(names, c)
	}
	sort.Strings(names)
	var out []file
	for _, c := range names {
		fs, err := notebook(dataDir, c, byComputer[c], r)
		if err != nil {
			return nil, err
		}
		out = append(out, fs...)
	}
	return out, nil
}

// notebook lists one computer's notebook folder.
func notebook(dataDir, computer string, indexed []string, r *Report) ([]file, error) {
	dir := filepath.Join(dataDir, archive.NotebooksDir, computer)
	rel := func(name string) string { return archive.NotebooksDir + "/" + computer + "/" + name }
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	chunks := map[string]*file{}
	var meta []file
	for _, e := range entries {
		name := e.Name()
		info, err := e.Info()
		if err != nil {
			continue // vanished while listing
		}
		switch {
		case e.IsDir() && name == archive.SetAsideDir:
			// A tidy's originals, kept until the user cleans them up in
			// Settings (v0.23.6); a notebook without them is just as fine.
		case e.IsDir() && name == archive.PicturesDir:
			// The user's friend pictures (v0.15.0), checked below.
		case e.IsDir():
			r.add(Problem{Path: rel(name), Kind: Stray, What: "A folder Keepsake does not use. It is not part of your archive, and the check left it alone."})
		case archive.IsChunk(name):
			chunks[name] = &file{rel: rel(name), computer: computer, name: name, size: info.Size(), present: true}
		case archive.IsList(name):
			meta = append(meta, file{rel: rel(name), computer: computer, name: name, size: info.Size(), present: true})
		case strings.HasPrefix(name, archive.TempPrefix):
			r.add(Problem{Path: rel(name), Kind: Leftover, What: "A temporary file from a save that was cut short, for example when the computer turned off. Your chats are not in it twice and nothing is lost; it is not part of your archive."})
		case !isIgnored(name):
			r.add(Problem{Path: rel(name), Kind: Stray, What: strayWhat})
		}
	}
	// What else the archive knows should be here.
	sums, sumsErr := archive.LoadChecksums(dataDir, computer)
	merged, _ := archive.LoadMerged(dataDir, computer) // a damaged record is reported as a damaged file
	aside := map[string]bool{}
	if files, err := os.ReadDir(filepath.Join(dir, archive.SetAsideDir)); err == nil {
		for _, f := range files {
			aside[f.Name()] = true
		}
	}
	// retired is true for a chunk a finished tidy merged into another:
	// not expected in the folder any more, whatever else recorded it. A
	// chunk in merged-originals counts too, so a damaged merged.json does
	// not make every chunk a tidy moved look missing: only a finished
	// tidy ever puts a chunk there.
	retired := func(name string) bool {
		_, ok := merged.RetiredBy(name)
		return ok || aside[name]
	}
	counted := map[string]bool{}
	for name := range merged.Retired {
		counted[name] = true
	}
	for name := range aside {
		if archive.IsChunk(name) {
			counted[name] = true
		}
	}
	for name := range counted {
		if retired(name) && chunks[name] == nil {
			r.SetAside++
		}
	}
	expect := func(name string) *file {
		f := chunks[name]
		if f == nil {
			f = &file{rel: rel(name), computer: computer, name: name}
			chunks[name] = f
		}
		return f
	}
	if sumsErr == nil {
		for name, s := range sums.Chunks {
			if archive.IsChunk(name) && !(retired(name) && chunks[name] == nil) {
				s := s
				expect(name).sum = &s
			}
		}
	}
	for _, name := range indexed {
		if retired(name) && chunks[name] == nil {
			continue
		}
		expect(name).indexed = true
	}
	top := 0
	for name := range chunks {
		if n, ok := archive.ChunkNumber(name); ok && n > top {
			top = n
		}
	}
	for n := 1; n < top; n++ {
		name := archive.ChunkFile(n)
		_, tidied := merged.Retired[name]
		tidied = tidied || aside[name]
		_, target := merged.Merges[name]
		if _, ok := chunks[name]; !ok && !tidied && !target {
			expect(name).gap = true
		}
	}
	// A merged chunk that is gone still has its lines in the originals, if
	// they have not been deleted yet: say so.
	for name, mg := range merged.Merges {
		f := chunks[name]
		if f == nil || f.present || !mg.Done() {
			continue
		}
		all := len(mg.Sources) > 0
		for _, src := range mg.Sources {
			if _, err := os.Stat(filepath.Join(dir, archive.SetAsideDir, src)); err != nil {
				all = false
			}
		}
		f.aside = all
	}
	out := make([]file, 0, len(chunks)+len(meta))
	for _, f := range chunks {
		out = append(out, *f)
	}
	out = append(out, meta...)
	sort.Slice(out, func(i, j int) bool { return out[i].rel < out[j].rel })
	return out, nil
}

// CheckChunk reads one chunk in full exactly as the check does, against
// its entry in checksums.json, and returns why it is damaged ("" when it
// is intact): its size, its SHA-256, that it decompresses, that every
// record decodes, and its record count. rel is slash-separated, relative
// to the archive folder. Clean up (v0.23.6) checks every merged chunk
// with it right before it removes the small files they stand in for.
func CheckChunk(dataDir, rel string, sum archive.ChunkSum) string {
	if _, err := os.Lstat(filepath.Join(dataDir, filepath.FromSlash(rel))); err != nil {
		return "missing"
	}
	problem, _ := checkFile(dataDir, file{rel: rel, name: path.Base(rel), present: true, sum: &sum})
	return problem
}

// checkFile reads one present file in full. It returns why the file is
// damaged ("" if it is not), and whether a chunk could only be checked by
// its own gzip checksum.
func checkFile(dataDir string, f file) (problem string, basic bool) {
	b, err := os.ReadFile(filepath.Join(dataDir, filepath.FromSlash(f.rel)))
	if err != nil {
		return "cannot be opened", false
	}
	switch f.name {
	case archive.ManifestName:
		var m archive.Manifest
		if json.Unmarshal(b, &m) != nil {
			return "manifest", false
		}
		return "", false
	case archive.ChecksumsName:
		var c archive.Checksums
		if json.Unmarshal(b, &c) != nil {
			return "checksums", false
		}
		return "", false
	case archive.MergedName:
		var m archive.Merged
		if json.Unmarshal(b, &m) != nil {
			return "merged", false
		}
		return "", false
	case archive.SortingName, archive.SortingName + archive.SortingBakSuffix:
		var v struct{ Version int }
		if json.Unmarshal(b, &v) != nil || v.Version < 1 {
			return "sorting", false
		}
		return "", false
	case archive.SortingName + archive.SortingDamagedSuffix, archive.ProfilesName + archive.SortingDamagedSuffix, archive.TravelName + archive.SortingDamagedSuffix:
		return "", false // kept on purpose as it was found
	case archive.ProfilesName, archive.ProfilesName + archive.SortingBakSuffix:
		var v struct{ Version int }
		if json.Unmarshal(b, &v) != nil || v.Version < 1 {
			return "profiles", false
		}
		return "", false
	case archive.TravelName, archive.TravelName + archive.SortingBakSuffix:
		var v struct{ Version int }
		if json.Unmarshal(b, &v) != nil || v.Version < 1 {
			return "travel", false
		}
		return "", false
	case archive.NamesName:
		var v struct{ Version int }
		if json.Unmarshal(b, &v) != nil || v.Version < 1 {
			return "names", false
		}
		return "", false
	}
	if f.sum != nil {
		if int64(len(b)) != f.sum.Size {
			return "size", false
		}
		if archive.SumBytes(b) != f.sum.SHA256 {
			return "checksum", false
		}
	}
	recs, err := archive.DecodeChunk(b)
	if err != nil {
		return "unreadable", false
	}
	for _, rec := range recs {
		if (rec.T != archive.TypeLine && rec.T != archive.TypeSource) || rec.FP == "" {
			return "records", false
		}
	}
	if f.sum != nil && f.sum.Records != len(recs) {
		return "records", false
	}
	return "", f.sum == nil
}

const strayWhat = "A file Keepsake did not make. It is not part of your archive, and the check left it alone. If you did not put it there, a sync service or another program may have."

const restoreAdvice = " If you have a Keepsake backup, copy this file back from it (Help: “How to restore by hand” under Storage and backup). Your original Firestorm chat logs, if you still have them, hold the same chats."

func elsewhere(f file, this string) bool { return f.computer != this }

func missingWhat(f file, this string) string {
	why := "This part of your archive is gone"
	switch {
	case f.sum != nil:
		why += ": Keepsake recorded it when it was saved."
	case f.indexed:
		why += ": the search index read it earlier."
	case f.gap:
		why += ": the files on either side of it are there."
	default:
		why += "."
	}
	if f.aside {
		why += " It was made by Tidy archive from smaller files, and those are all still in the merged-originals folder next to it, so Keepsake still finds those chats. Keep that folder for now: Clean up (Settings, Storage and backup, Tidy archive) stays unavailable until this is put right."
	}
	if elsewhere(f, this) {
		why += " It belongs to another computer's notebook; if that computer's files are still syncing, wait and check again."
	}
	return why + restoreAdvice
}

func damagedWhat(f file, this string, problem string) string {
	var why string
	switch problem {
	case "manifest":
		return "Keepsake's note of which chat log files this computer has read is damaged. No chats are lost: the next check for new chats reads the chat logs again and skips every line already in the archive."
	case "checksums":
		return "Keepsake's list of checksums for this notebook is damaged. No chats are lost: the chunks were checked with their own built-in checksums instead, and the next check for new chats writes the list again."
	case "merged":
		return "Keepsake's note of which small files Tidy archive merged is damaged. No chats are lost: every file is read as it is and lines found twice are counted once. Keep the merged-originals folder for now: Clean up (Settings, Storage and backup, Tidy archive) stays unavailable until this is put right. If you have a Keepsake backup, copy this file back from it (Help: “How to restore by hand” under Storage and backup)."
	case "profiles":
		return "Your friends' pictures and notes in this file are damaged. No chats are lost, and nothing new is saved to it until it is put right; Keepsake shows the last good copy, profiles.json.bak, if there is one. If you have a Keepsake backup, copy profiles.json back from it (Help: “How to restore by hand” under Storage and backup)."
	case "travel":
		return "Your trips, with your notes for them, are damaged in this file. No chats are lost, and Keepsake uses the last good copy, travel.json.bak, if there is one. If you have a Keepsake backup, copy travel.json back from it (Help: “How to restore by hand” under Storage and backup)."
	case "names":
		return "The names you gave your avatars, as kept for your other computers, are damaged in this file. No chats and no names are lost: this computer keeps its own copy with its settings, and writes this one again the next time it opens."
	case "sorting":
		return "Your sorting decisions (Change History) in this file are damaged. No chats are lost, and Keepsake uses the last good copy, sorting.json.bak, if there is one. If you have a Keepsake backup, copy sorting.json back from it (Help: “How to restore by hand” under Storage and backup)."
	case "cannot be opened":
		why = "This file cannot be opened, so the chat lines in it cannot be read."
	case "size":
		why = "This file is a different size from when Keepsake saved it, so it has been cut short or changed."
	case "checksum":
		why = "This file's contents differ from when Keepsake saved it, so some of the chat lines in it may be wrong or unreadable."
	default:
		why = "This file is damaged: some or all of the chat lines in it cannot be read."
	}
	why += " Keepsake has not changed it."
	if elsewhere(f, this) {
		why += " It belongs to another computer's notebook; if it is still syncing, wait and check again."
	}
	return why + restoreAdvice
}
