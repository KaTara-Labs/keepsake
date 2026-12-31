package parcel

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/fsretry"
)

// Source is the notebook to drop off.
type Source struct {
	DataDir  string
	Computer string // this computer's ID
	Name     string
	App      string
}

// DropResult says what a drop did.
type DropResult struct {
	Files int   // files copied into the drop-off folder
	Bytes int64 // their size
	All   int   // files in the parcel
	// Damaged counts chunks and pictures left out because the archive's own
	// copy is damaged. Check Archive Health says which.
	Damaged int
	Stopped bool
}

// item is one file of this computer's to drop off.
type item struct {
	rel   string // its place in the parcel
	path  string // where it is
	small bool   // one of lists: it changes
	sum   *archive.ChunkSum
	stamp Stamp
}

// plan lists everything a complete parcel holds: this computer's notebook
// and the chats it imported (nobody else's), without the chunks a tidy has
// merged into others.
func (s Source) plan() ([]item, error) {
	var out []item
	books := []string{s.Computer}
	for _, im := range archive.Imports(s.DataDir) {
		if im.By == s.Computer {
			books = append(books, im.ID)
		}
	}
	for _, book := range books {
		dir := filepath.Join(s.DataDir, archive.NotebooksDir, book)
		rel := archive.NotebooksDir + "/" + book + "/"
		chunks, err := archive.ActiveChunks(s.DataDir, book)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		sums, _ := archive.LoadChecksums(s.DataDir, book)
		for name, path := range chunks {
			it := item{rel: rel + name, path: path}
			if sum, ok := sums.Chunks[name]; ok {
				it.sum = &sum
			}
			out = append(out, it)
		}
		pics, _ := os.ReadDir(filepath.Join(dir, archive.PicturesDir))
		for _, p := range pics {
			if _, ok := archive.PictureSum(p.Name()); ok {
				out = append(out, item{rel: rel + archive.PicturesDir + "/" + p.Name(), path: filepath.Join(dir, archive.PicturesDir, p.Name())})
			}
		}
		for _, name := range lists {
			out = append(out, item{rel: rel + name, path: filepath.Join(dir, name), small: true})
		}
	}
	there := out[:0]
	for _, it := range out {
		info, err := os.Stat(it.path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		it.stamp = Stamp{Size: info.Size()}
		if it.small {
			it.stamp.Mod = info.ModTime().UnixNano()
		}
		there = append(there, it)
	}
	sort.SliceStable(there, func(i, j int) bool {
		if a, b := rank(there[i].rel), rank(there[j].rel); a != b {
			return a < b
		}
		return there[i].rel < there[j].rel
	})
	return there, nil
}

// rank puts chunks and pictures first and the lists after them.
func rank(rel string) int {
	name := rel[strings.LastIndexByte(rel, '/')+1:]
	for i, l := range lists {
		if name == l {
			return i + 1
		}
	}
	return 0
}

// News reports whether this computer has anything the drop-off folder box
// does not have yet, by what it dropped off there last. It looks at this
// computer's own files only, never at box. A manifest or a checksum list on
// its own is not news: they change with nothing in them for the user.
func News(box string, src Source, st State) bool {
	all, err := src.plan()
	if err != nil {
		return false
	}
	same := st.Box == box
	for _, it := range all {
		name := it.rel[strings.LastIndexByte(it.rel, '/')+1:]
		if name == archive.ManifestName || name == archive.ChecksumsName {
			continue
		}
		if had, ok := st.Dropped[it.rel]; !same || !ok || had != it.stamp {
			return true
		}
	}
	return false
}

// Drop brings this computer's parcel in box up to date: it copies what is
// not there yet, and writes the list last. Stopping it (ctx) leaves what is
// copied so far, which the next drop carries on from; until the list is
// written the other computers go by the one before.
func Drop(ctx context.Context, box string, src Source, rec *Record, progress func(Progress)) (res DropResult, err error) {
	if progress == nil {
		progress = func(Progress) {}
	}
	if info, err := os.Stat(box); err != nil || !info.IsDir() {
		return res, ErrNoFolder
	}
	dir := filepath.Join(box, FolderName, src.Computer)
	st := rec.Get()
	was, err := readList(filepath.Join(dir, ListName))
	if err == nil && (was.Computer != src.Computer || !ours(was, st)) {
		return res, ErrSameID
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, errDamaged) {
		return res, err
	}
	listed := map[string]File{}
	if err == nil {
		for _, f := range was.Files {
			listed[f.Path] = f
		}
	}
	all, err := src.plan()
	if err != nil {
		return res, err
	}
	res.All = len(all)

	var todo []item
	var p Progress
	files := map[string]File{}
	for _, it := range all {
		if f, ok := listed[it.rel]; ok && !it.small && f.Size == it.stamp.Size && sizeOf(filepath.Join(dir, filepath.FromSlash(it.rel))) == f.Size {
			files[it.rel] = f // a chunk or picture never changes
			continue
		}
		todo = append(todo, it)
		p.BytesTotal += it.stamp.Size
	}
	p.FilesTotal = len(todo)
	progress(p)

	// The new drop is on record here before any of it is in the box.
	drop, token := newID(), st.Token
	if token == "" {
		token = newID()
	}
	if err := rec.Update(func(s *State) {
		s.Token = token
		s.Drops = append(s.Drops, drop)
		if n := len(s.Drops); n > maxDrops {
			s.Drops = s.Drops[n-maxDrops:]
			if was.Drop != "" && !slices.Contains(s.Drops, was.Drop) {
				s.Drops = append([]string{was.Drop}, s.Drops...) // the one in the box now
			}
		}
	}); err != nil {
		return res, err
	}

	changed := err != nil || len(listed) == 0
	for _, it := range todo {
		if ctx.Err() != nil {
			res.Stopped = true
			return res, nil
		}
		b, ok, err := it.read(res.Damaged == 0)
		if err != nil {
			return res, err
		}
		to := filepath.Join(dir, filepath.FromSlash(it.rel))
		f := File{Path: it.rel, Size: int64(len(b)), SHA256: archive.SumBytes(b)}
		switch {
		case !ok:
			// The archive's copy is damaged. What the box has from before
			// is better, and stays listed.
			res.Damaged++
			if had, was := listed[it.rel]; was {
				files[it.rel] = had
			}
		case it.small && listed[it.rel] == f && sizeOf(to) == f.Size:
			files[it.rel] = f
		default:
			if err := put(ctx, to, b); err != nil {
				if ctx.Err() != nil {
					res.Stopped = true
					return res, nil
				}
				return res, err
			}
			files[it.rel] = f
			res.Files++
			res.Bytes += f.Size
			changed = true
		}
		p.Files++
		p.Bytes += it.stamp.Size
		progress(p)
	}
	changed = changed || len(files) != len(listed)
	if changed {
		l := List{Format: Format, App: src.App, Computer: src.Computer, Name: src.Name, Token: token, Drop: drop, At: time.Now().UTC().Truncate(time.Second)}
		for _, it := range all {
			if f, ok := files[it.rel]; ok {
				l.Files = append(l.Files, f)
			}
		}
		b, err := json.MarshalIndent(l, "", " ")
		if err != nil {
			return res, err
		}
		if err := put(ctx, filepath.Join(dir, ListName), append(b, '\n')); err != nil {
			if ctx.Err() != nil {
				res.Stopped = true
				return res, nil
			}
			return res, err
		}
	}
	now := time.Now().UTC().Truncate(time.Second)
	return res, rec.Update(func(s *State) {
		s.Box, s.LastDrop, s.Dropped = box, &now, map[string]Stamp{}
		for _, it := range all {
			// A damaged one counts as dropped off too: asking again at
			// every close would not mend it.
			s.Dropped[it.rel] = it.stamp
		}
	})
}

// ours reports whether this computer wrote the parcel l.
func ours(l List, st State) bool {
	if l.Token != st.Token || st.Token == "" {
		return false
	}
	for _, d := range st.Drops {
		if d == l.Drop {
			return true
		}
	}
	return false
}

// read reads the file and checks it (false: damaged). The manifest leaves
// out how far each log was read: that is this computer's business and names
// its folders. When a chunk had to be left out (whole is false) it also
// leaves out which logs are archived, so another computer that has the same
// logs reads them itself.
func (it item) read(whole bool) (b []byte, ok bool, err error) {
	b, err = os.ReadFile(it.path)
	if err != nil {
		return nil, false, err
	}
	name := filepath.Base(it.path)
	switch {
	case name == archive.ManifestName:
		var m archive.Manifest
		if json.Unmarshal(b, &m) != nil {
			return b, false, nil
		}
		m.Reads = nil
		if !whole {
			m.Files = map[string]archive.FileState{}
		}
		b, err = json.MarshalIndent(m, "", " ")
		return b, err == nil, err
	case it.small:
		return b, json.Valid(b), nil
	case it.sum != nil:
		return b, int64(len(b)) == it.sum.Size && archive.SumBytes(b) == it.sum.SHA256, nil
	case archive.IsChunk(name):
		_, err := archive.DecodeChunk(b)
		return b, err == nil, nil
	}
	sum, _ := archive.PictureSum(name)
	return b, archive.SumBytes(b) == sum, nil
}

func sizeOf(path string) int64 {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return -1
	}
	return info.Size()
}

// put writes a file in the box in one step. The temporary name is always
// the same for a file, so a write cut short leaves at most one, and sync
// services that skip temporary files know it by its "~" and ".tmp".
func put(ctx context.Context, path string, b []byte) error {
	if err := fsretry.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(filepath.Dir(path), "~"+filepath.Base(path)+".tmp")
	err := fsretry.Do(ctx, "create", tmp, func() error {
		f, err := os.Create(tmp)
		if err != nil {
			return err
		}
		_, err = f.Write(b)
		return errors.Join(err, f.Sync(), f.Close())
	})
	if err == nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	if err == nil {
		err = fsretry.RenameContext(ctx, tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}
