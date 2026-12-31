package parcel

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/fsretry"
	"keepsake/internal/profiles"
)

// What a parcel found in the drop-off folder is to this computer.
const (
	Ready   = "ready"   // from a computer the user said yes to
	Ask     = "ask"     // from one not seen before: the user is asked
	Refused = "refused" // from one the user said no to
	Changed = "changed" // the ID of a computer said yes to, but not that computer: the user is asked
	Newer   = "newer"   // written by a newer Keepsake than this one can read
	Waiting = "waiting" // its list has not arrived yet, or is online only
)

// Found is one other computer's parcel in the drop-off folder.
type Found struct {
	List   List
	Status string
	// OnlineOnly says it waits because the file is not on this computer:
	// the sync service shows it but has not downloaded it.
	OnlineOnly bool
	// Done says everything in it was picked up already.
	Done bool
}

var errDamaged = errors.New("not a parcel list")

// maxList is the biggest list read.
const maxList = 64 << 20

func readList(path string) (List, error) {
	var l List
	f, err := os.Open(path)
	if err != nil {
		return l, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxList))
	if err != nil {
		return l, err
	}
	if json.Unmarshal(b, &l) != nil || l.Format < 1 || l.Computer == "" || l.Drop == "" {
		return List{}, errDamaged
	}
	return l, nil
}

// Look lists the other computers' parcels in box. It reads only their lists.
func Look(box, own string, st State) ([]Found, error) {
	if info, err := os.Stat(box); err != nil || !info.IsDir() {
		return nil, ErrNoFolder
	}
	dirs, err := os.ReadDir(filepath.Join(box, FolderName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Found
	for _, d := range dirs {
		id := d.Name()
		if !d.IsDir() || !goodID(id) || strings.EqualFold(id, own) {
			continue // a "conflicted copy" has a space in its name, so it is none
		}
		known, seen := st.Known[id]
		f := Found{List: List{Computer: id, Name: known.Name}, Status: Waiting}
		if f.List.Name == "" {
			f.List.Name = id
		}
		path := filepath.Join(box, FolderName, id, ListName)
		info, err := os.Stat(path)
		if err != nil {
			out = append(out, f)
			continue
		}
		if onlineOnly(info) {
			f.OnlineOnly = true
			out = append(out, f)
			continue
		}
		l, err := readList(path)
		if err != nil || l.Computer != id {
			out = append(out, f)
			continue
		}
		if strings.TrimSpace(l.Name) == "" {
			l.Name = id
		}
		f.List = l
		switch {
		case l.Format > Format:
			f.Status = Newer
		case !seen:
			f.Status = Ask
		case known.Token != l.Token:
			f.Status = Changed
		case !known.Allowed:
			f.Status = Refused
		default:
			f.Status = Ready
			f.Done = known.LastDrop == l.Drop
		}
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].List.Computer < out[j].List.Computer })
	return out, nil
}

// PickResult says what a pick-up of one parcel did.
type PickResult struct {
	Files      int // files put into the archive
	Waiting    int // files not here yet or not as listed: next time
	OnlineOnly int // of those, the ones the sync service has not downloaded
	// Differs counts chunks the archive already has under the same name
	// with other contents: never overwritten.
	Differs int
	Stopped bool
	Chunks  int  // chunks added, of Files
	Yours   bool // sorting, notes, pictures, trip changes or names came
}

// PickUp puts what is new in a parcel into the archive at dataDir. Every
// file is checked against the list first. A chunk or picture already there
// is never written over; a small file only by a newer one; and the lists
// that say what the chunks hold only once every chunk is in. chunk, if not
// nil, is given the records of each chunk added.
func PickUp(ctx context.Context, box, dataDir, own string, l List, rec *Record, progress func(Progress), chunk func([]archive.Record)) (res PickResult, err error) {
	if progress == nil {
		progress = func(Progress) {}
	}
	from := filepath.Join(box, FolderName, l.Computer)
	books := map[string][]File{}
	for _, f := range l.Files {
		book, _, ok := parts(f.Path)
		if !ok || strings.EqualFold(book, own) || (!archive.IsImport(book) && book != l.Computer) {
			continue // nothing Keepsake puts in this computer's parcel
		}
		books[book] = append(books[book], f)
	}
	var p Progress
	var names []string
	for b, files := range books {
		if archive.IsImport(b) && !importOf(dataDir, b, l.Computer) {
			delete(books, b) // some other computer's import with this name
			continue
		}
		names = append(names, b)
		sort.SliceStable(files, func(i, j int) bool { return rank(files[i].Path) < rank(files[j].Path) })
	}
	sort.Strings(names)
	var todo []File
	need := map[string]bool{} // notebooks not all of whose chunks are in
	for _, b := range names {
		sums, _ := archive.LoadChecksums(dataDir, b)
		for _, f := range books[b] {
			if rank(f.Path) == 0 {
				name := filepath.Base(f.Path)
				size := sizeOf(filepath.Join(dataDir, filepath.FromSlash(f.Path)))
				sum, listed := sums.Chunks[name]
				if size >= 0 && archive.IsChunk(name) && (size != f.Size || (listed && sum.SHA256 != f.SHA256)) {
					res.Differs++
					need[b] = true
					continue
				}
				if size >= 0 {
					continue
				}
			}
			todo = append(todo, f)
			p.BytesTotal += f.Size
		}
	}
	p.FilesTotal = len(todo)
	progress(p)

	for _, f := range todo {
		if ctx.Err() != nil {
			res.Stopped = true
			return res, nil
		}
		book, name, _ := parts(f.Path)
		to := filepath.Join(dataDir, filepath.FromSlash(f.Path))
		describes := name == archive.ChecksumsName || name == archive.MergedName || name == archive.ManifestName
		if describes && need[book] {
			res.Waiting++
			continue
		}
		b, online := fetch(filepath.Join(from, filepath.FromSlash(f.Path)), f)
		if b == nil || !fits(name, b, book, l.Computer) {
			res.Waiting++
			if online {
				res.OnlineOnly++
			}
			if archive.IsChunk(name) {
				need[book] = true
			}
			p.Files, p.Bytes = p.Files+1, p.Bytes+f.Size
			progress(p)
			continue
		}
		if rank(f.Path) > 0 {
			have, err := os.ReadFile(to)
			if err == nil {
				if b = newer(name, have, b); b == nil {
					p.Files, p.Bytes = p.Files+1, p.Bytes+f.Size
					progress(p)
					continue
				}
			}
		}
		if err := place(dataDir, book, to, b, l, rec); err != nil {
			return res, err
		}
		res.Files++
		describes = describes || archive.IsChunk(name)
		res.Yours = res.Yours || !describes
		if archive.IsChunk(name) {
			res.Chunks++
			if chunk != nil {
				if recs, err := archive.DecodeChunk(b); err == nil {
					chunk(recs)
				}
			}
		}
		p.Files, p.Bytes = p.Files+1, p.Bytes+f.Size
		progress(p)
	}
	return res, nil
}

// Finish notes that a parcel was picked up; whole is false when part of it
// still waits, and then it is looked at again next time.
func Finish(rec *Record, l List, whole bool) error {
	now := time.Now().UTC().Truncate(time.Second)
	return rec.Update(func(s *State) {
		k := s.Known[l.Computer]
		k.Name = l.Name
		if whole {
			k.LastDrop, k.At = l.Drop, l.At
		}
		s.Known[l.Computer] = k
		s.LastPick = &now
	})
}

// Answer keeps the user's answer about a computer: pick up from it or not.
func Answer(rec *Record, l List, yes bool) error {
	return rec.Update(func(s *State) {
		k := s.Known[l.Computer]
		if k.Token != l.Token {
			k.LastDrop = ""
		}
		k.Name, k.Token, k.Allowed = l.Name, l.Token, yes
		s.Known[l.Computer] = k
	})
}

// importOf reports whether the import with this name in the archive, if
// there is one, was made by computer.
func importOf(dataDir, id, computer string) bool {
	b, err := os.ReadFile(filepath.Join(dataDir, archive.NotebooksDir, id, archive.ManifestName))
	if err != nil {
		return true // not there, or only its chunks so far
	}
	var m archive.Manifest
	return json.Unmarshal(b, &m) != nil || m.Import == nil || m.Import.By == computer
}

// fetch reads one file of a parcel, nil when it is not here as listed. A
// file the sync service shows but has not downloaded is not opened: that
// would wait for the internet.
func fetch(path string, f File) (b []byte, online bool) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != f.Size {
		return nil, false
	}
	if onlineOnly(info) {
		return nil, true
	}
	if b, err = os.ReadFile(path); err != nil || archive.SumBytes(b) != f.SHA256 {
		return nil, false
	}
	return b, false
}

// fits checks a file's contents are what its name says.
func fits(name string, b []byte, book, computer string) bool {
	switch {
	case archive.IsChunk(name):
		_, err := archive.DecodeChunk(b)
		return err == nil
	case name == archive.ManifestName:
		var m archive.Manifest
		if json.Unmarshal(b, &m) != nil || m.Computer != book {
			return false
		}
		return !archive.IsImport(book) || (m.Import != nil && m.Import.By == computer)
	case strings.HasPrefix(name, archive.PicturesDir+"/"):
		sum, _ := archive.PictureSum(strings.TrimPrefix(name, archive.PicturesDir+"/"))
		return archive.SumBytes(b) == sum && profiles.CheckBytes(b) == nil
	}
	return json.Valid(b)
}

// place writes one file into the archive, and first notes the notebook as
// a copy this computer made, if it is new here.
func place(dataDir, book, to string, b []byte, l List, rec *Record) error {
	dir := filepath.Join(dataDir, archive.NotebooksDir, book)
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		if err := rec.Update(func(s *State) {
			k := s.Known[l.Computer]
			if !slices.Contains(k.Placed, book) {
				k.Placed = append(k.Placed, book)
			}
			s.Known[l.Computer] = k
		}); err != nil {
			return err
		}
	}
	if err := fsretry.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	return archive.WriteFile(to, b)
}

// newer returns what to write over have, a small file of another computer's
// already in the archive, or nil when have is as new. A sync service may
// bring an old parcel back, and the two computers may share an archive too,
// so an older file never replaces a newer one.
func newer(name string, have, got []byte) []byte {
	type hist struct {
		Entries []struct {
			ID int `json:"id"`
		} `json:"entries"`
		Seen map[string][]json.RawMessage `json:"seen"`
	}
	top := func(b []byte) (id, seen int, ok bool) {
		var h hist
		if json.Unmarshal(b, &h) != nil {
			return 0, 0, false
		}
		for _, e := range h.Entries {
			id = max(id, e.ID)
		}
		for _, v := range h.Seen {
			seen += len(v)
		}
		return id, seen, true
	}
	switch name {
	case archive.SortingName, archive.ProfilesName, archive.TravelName:
		h, hs, ok := top(have)
		g, gs, _ := top(got)
		if !ok || g > h || (g == h && gs > hs) {
			return got
		}
	case archive.NamesName:
		at := func(b []byte) (last time.Time, ok bool) {
			var f struct {
				Names map[string]struct {
					At time.Time `json:"at"`
				} `json:"names"`
			}
			if json.Unmarshal(b, &f) != nil {
				return last, false
			}
			for _, n := range f.Names {
				if n.At.After(last) {
					last = n.At
				}
			}
			return last, true
		}
		h, ok := at(have)
		if g, _ := at(got); !ok || g.After(h) {
			return got
		}
	case archive.ChecksumsName:
		var h, g archive.Checksums
		if json.Unmarshal(have, &h) != nil || (json.Unmarshal(got, &g) == nil && len(g.Chunks) > len(h.Chunks)) {
			return got
		}
	case archive.MergedName:
		var h, g archive.Merged
		if json.Unmarshal(have, &h) != nil || (json.Unmarshal(got, &g) == nil && g.LastTidy.After(h.LastTidy)) {
			return got
		}
	case archive.ManifestName:
		var h, g archive.Manifest
		if json.Unmarshal(have, &h) != nil {
			return got
		}
		if json.Unmarshal(got, &g) != nil {
			return nil
		}
		if g.Updated.After(h.Updated) || (g.Updated.Equal(h.Updated) && g.App != h.App && len(h.Reads) == 0) {
			// An archive the two computers shared holds how far the other
			// one read its logs, which a parcel leaves out: kept.
			if len(h.Reads) == 0 {
				return got
			}
			g.Reads = h.Reads
			b, err := json.MarshalIndent(g, "", " ")
			if err != nil {
				return nil
			}
			return b
		}
	}
	return nil
}
