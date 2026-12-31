// Package parcel is the parcel drop (v1.2.0): it carries each computer's own
// notebook to the user's other computers through a folder they all see, the
// drop-off folder. That may be a folder in Dropbox or another sync service,
// a network drive or a USB stick. Keepsake itself never goes online for it.
//
// The live archive stays on each computer. In the drop-off folder each
// computer has a folder of its own, named with its computer ID, and writes
// nowhere else:
//
//	<drop-off folder>/Keepsake parcels/<computer>/
//	    notebooks/<computer>/...    its notebook, as in the archive
//	    notebooks/import-.../...    the chats it imported
//	    parcel.json                 the list of all of it, written last
//
// The list has the size and SHA-256 of every file, so a file that has not
// arrived yet, is damaged or is newer than the list is seen as such, and
// waits for the next time. A name that is not in the list (a sync service's
// "conflicted copy") is never read. Chunks and pictures never change once
// written; the small files do, one step at a time (a temporary name, then a
// rename). Nothing in the drop-off folder or the archive is ever deleted.
//
// A pick-up puts the files into the archive's notebooks folder under the
// other computer's ID, exactly where they would be if the two shared one
// archive, so everything that reads the archive just works.
package parcel

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"crypto/rand"
	"encoding/hex"

	"keepsake/internal/archive"
	"keepsake/internal/places"
)

const (
	// FolderName is the folder Keepsake makes in the folder the user picked.
	FolderName = "Keepsake parcels"
	// ListName is the list of a parcel's files.
	ListName = "parcel.json"
	// Format is the parcel format this version writes. A higher one was
	// written by a newer Keepsake and is not picked up.
	Format = 1
	// StateName is this computer's record of its parcels, beside its
	// settings.
	StateName = "parcel-drop.json"
)

// File is one file of a parcel, by its place in it (slash-separated).
type File struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// List is parcel.json.
type List struct {
	Format   int       `json:"format"`
	App      string    `json:"app"`      // the Keepsake version that wrote it
	Computer string    `json:"computer"` // the computer's ID, and the name of the folder it is in
	Name     string    `json:"name"`     // its friendly name
	Token    string    `json:"token"`    // made once per computer: two with one ID differ here
	Drop     string    `json:"drop"`     // made for each drop
	At       time.Time `json:"at"`
	Files    []File    `json:"files"`
}

// Bytes is the size of everything in the parcel.
func (l List) Bytes() int64 {
	var n int64
	for _, f := range l.Files {
		n += f.Size
	}
	return n
}

// Known is another computer this one has seen a parcel from.
type Known struct {
	Name    string `json:"name"`
	Token   string `json:"token"`
	Allowed bool   `json:"allowed"` // the user said yes; false: said no
	// LastDrop is the last drop picked up completely, and At its time.
	LastDrop string    `json:"lastDrop,omitempty"`
	At       time.Time `json:"at,omitempty"`
	// Placed are the notebook folders this computer made for it: copies,
	// which Delete everything takes with it.
	Placed []string `json:"placed,omitempty"`
}

// Stamp is how a file looked when it was dropped off.
type Stamp struct {
	Size int64 `json:"n"`
	Mod  int64 `json:"t,omitempty"` // for the small files, which change
}

// State is this computer's record of its parcels (StateName).
type State struct {
	Token string `json:"token"`
	// Drops are this computer's own drops, the latest last. One is written
	// here before the parcel it is for, so a parcel in this computer's
	// folder with another one was written by some other computer with the
	// same ID.
	Drops    []string         `json:"drops,omitempty"`
	Box      string           `json:"box,omitempty"` // the folder Dropped is about
	Dropped  map[string]Stamp `json:"dropped,omitempty"`
	LastDrop *time.Time       `json:"lastDrop,omitempty"`
	LastPick *time.Time       `json:"lastPick,omitempty"`
	Known    map[string]Known `json:"known,omitempty"`
}

// maxDrops is how many of its own drops a computer remembers: a sync
// service may bring an older parcel back.
const maxDrops = 200

func (s State) clone() State {
	c := s
	c.Drops = slices.Clone(s.Drops)
	c.Dropped = map[string]Stamp{}
	for k, v := range s.Dropped {
		c.Dropped[k] = v
	}
	c.Known = map[string]Known{}
	for k, v := range s.Known {
		v.Placed = slices.Clone(v.Placed)
		c.Known[k] = v
	}
	return c
}

// Record keeps the state in its file.
type Record struct {
	path string
	mu   sync.Mutex
	st   State
	read bool
}

// OpenRecord reads the state in dir. A missing or damaged file is a fresh
// start: every other computer is asked about again.
func OpenRecord(dir string) *Record { return &Record{path: filepath.Join(dir, StateName)} }

func (r *Record) load() {
	if r.read {
		return
	}
	r.read = true
	b, err := os.ReadFile(r.path)
	if err != nil || json.Unmarshal(b, &r.st) != nil {
		r.st = State{}
	}
	r.st = r.st.clone()
}

// Get returns a copy of the state.
func (r *Record) Get() State {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.load()
	return r.st.clone()
}

// Update changes the state and saves it.
func (r *Record) Update(change func(*State)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.load()
	next := r.st.clone()
	change(&next)
	b, err := json.MarshalIndent(next, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(r.path), 0o755); err != nil {
		return err
	}
	if err := archive.WriteFile(r.path, append(b, '\n')); err != nil {
		return err
	}
	r.st = next
	return nil
}

// Forget starts afresh once the file is deleted.
func (r *Record) Forget() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.st, r.read = State{}, false
}

func newID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return hex.EncodeToString([]byte(time.Now().Format("150405.000000000")))
	}
	return hex.EncodeToString(b)
}

// Errors the page shows as they are.
var (
	ErrNoFolder = errors.New("The drop-off folder cannot be found. If it is on a USB stick or another drive, check it is plugged in")
	ErrSameID   = errors.New("The drop-off folder already has a parcel from another computer that has the same computer ID as this one, so nothing was dropped off. This happens when Keepsake's settings folder was copied from one computer to another. See Help, “Two computers with one ID”")
)

// Target checks that the folder the user picked may be the drop-off folder
// and returns it. Unlike a backup folder it may hold other things: Keepsake
// makes a folder of its own in it. avoid are folders it must be kept apart
// from, with what each is in plain words.
func Target(picked string, avoid []Avoid) (string, error) {
	if strings.TrimSpace(picked) == "" {
		return "", errors.New("choose a folder first")
	}
	if !filepath.IsAbs(picked) {
		return "", errors.New("give the whole path to the folder, starting from the drive or the top folder")
	}
	picked = filepath.Clean(picked)
	if strings.EqualFold(filepath.Base(picked), FolderName) {
		picked = filepath.Dir(picked) // the folder Keepsake made on the other computer
	}
	info, err := os.Stat(picked)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", errors.New("that folder cannot be found. Make it first, or if it is on a USB stick or another drive, check it is plugged in")
	case err != nil:
		return "", err
	case !info.IsDir():
		return "", errors.New("that is a file, not a folder")
	}
	box := filepath.Join(picked, FolderName)
	for _, a := range avoid {
		if a.Path == "" {
			continue
		}
		if places.Inside(box, a.Path) || places.Inside(a.Path, box) || realInside(picked, a.Path) {
			return "", errors.New("that folder is inside " + a.What + ", or holds it. Choose a separate folder for the parcels")
		}
	}
	return picked, nil
}

// Avoid is a folder the parcels must be kept apart from.
type Avoid struct{ Path, What string }

// realInside is places.Inside with links followed on both sides.
func realInside(path, dir string) bool {
	p, err1 := filepath.EvalSymlinks(path)
	d, err2 := filepath.EvalSymlinks(dir)
	return err1 == nil && err2 == nil && places.Inside(p, d)
}

// goodID reports whether id can name a computer's folder: made of what
// archive.LoadComputer makes IDs of, and not an import's name.
func goodID(id string) bool {
	if id == "" || len(id) > 80 || archive.IsImport(id) || strings.HasPrefix(id, "-") {
		return false
	}
	for _, r := range id {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return true
}

// parts splits a parcel file's path into its notebook and its name there,
// and refuses anything that is not a file Keepsake puts in a parcel.
func parts(path string) (book, name string, ok bool) {
	p := strings.Split(path, "/")
	if len(p) < 3 || p[0] != archive.NotebooksDir || (!goodID(p[1]) && !archive.IsImport(p[1])) {
		return "", "", false
	}
	switch {
	case len(p) == 3:
		return p[1], p[2], archive.IsChunk(p[2]) || slices.Contains(lists, p[2])
	case len(p) == 4 && p[2] == archive.PicturesDir:
		_, pic := archive.PictureSum(p[3])
		return p[1], archive.PicturesDir + "/" + p[3], pic
	}
	return "", "", false
}

// lists are the small files a parcel carries, in the order they are written
// and placed: the ones that describe the chunks last.
var lists = []string{archive.SortingName, archive.ProfilesName, archive.TravelName, archive.NamesName,
	archive.ChecksumsName, archive.MergedName, archive.ManifestName}

// Progress is reported while files are copied.
type Progress struct {
	Files, FilesTotal int
	Bytes, BytesTotal int64
}

func (p Progress) share() float64 {
	switch {
	case p.BytesTotal > 0:
		return float64(p.Bytes) / float64(p.BytesTotal)
	case p.FilesTotal > 0:
		return float64(p.Files) / float64(p.FilesTotal)
	}
	return 1
}

// Share is how much is done, 0 to 1.
func (p Progress) Share() float64 { return p.share() }
