// Package profiles keeps the user's own pictures and notes for friends
// (v0.15.0): a profile picture, a rezday, how they met, free notes and
// tags, shown on the profile page.
//
// They live in profiles.json in this computer's notebook folder, next to
// sorting.json, and the pictures in the pictures folder beside it, so they
// travel with the archive and are backed up with it. Like sorting.json,
// the file is a history, not a state: each save, picture change or
// removal is an entry that is never changed afterwards, and Undo and Redo
// add entries. What the page shows is worked out from the entries (see
// Derive). Reset settings and Delete search index leave both alone; only
// Delete everything removes them. Nothing here ever touches the original
// chat logs, the archive's chunks or the search index.
package profiles

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/fsretry"
)

// Version is the profiles.json format this Keepsake writes. A file with a
// higher number was written by a newer Keepsake: it is shown as far as it
// can be read but never written, so nothing the newer version saved is
// lost.
const Version = 1

// The kinds of entry. Strings are saved in the file and must not change.
const (
	// KindNotes saves a friend's notes: Notes is everything the card
	// holds after the save (empty fields cleared). From is "notes" when
	// the friend had notes before, "" for the first ones.
	KindNotes = "notes"
	// KindPicture sets a friend's picture: Picture is the file in the
	// pictures folder, "" removes it. From is the picture before ("" for
	// none).
	KindPicture = "picture"
	KindUndo    = "undo" // undoes the entry Ref
	KindRedo    = "redo" // redoes the entry Ref
)

// IsDecision reports whether kind is a save, as opposed to an undo or redo
// of one.
func IsDecision(kind string) bool { return kind == KindNotes || kind == KindPicture }

// Notes is what the "Your notes" card holds for one friend.
type Notes struct {
	Rezday string   `json:"rezday,omitempty"`
	Met    string   `json:"met,omitempty"` // how we met
	Notes  string   `json:"notes,omitempty"`
	Tags   []string `json:"tags,omitempty"`
}

// Empty reports whether nothing is written.
func (n Notes) Empty() bool {
	return n.Rezday == "" && n.Met == "" && n.Notes == "" && len(n.Tags) == 0
}

// Entry is one line of the history.
type Entry struct {
	ID      int       `json:"id"`
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"`
	Key     string    `json:"key,omitempty"`  // the friend's row key, as for sorting decisions
	Name    string    `json:"name,omitempty"` // the row's name as shown when saved
	Notes   *Notes    `json:"notes,omitempty"`
	Picture string    `json:"picture,omitempty"`
	From    string    `json:"from,omitempty"`
	Ref     int       `json:"ref,omitempty"` // for undo and redo: the entry
	By      string    `json:"by"`            // "you": every entry is the user's own
}

type file struct {
	Version int     `json:"version"`
	Entries []Entry `json:"entries"`
}

// State is what the history adds up to now: each friend's notes and
// picture, the newest save of each that has not been undone.
type State struct {
	Notes   map[string]Notes  // row key -> notes (absent: none)
	Picture map[string]string // row key -> picture file (absent: none)
	Undone  map[int]bool      // entry ID -> undone now
	byID    map[int]Entry
	latest  map[[2]string]int // {kind, key} -> the live entry
}

// Derive works out the State from a history, oldest entry first.
func Derive(entries []Entry) State {
	st := State{Notes: map[string]Notes{}, Picture: map[string]string{}, Undone: map[int]bool{},
		byID: map[int]Entry{}, latest: map[[2]string]int{}}
	for _, e := range entries {
		st.byID[e.ID] = e
		switch e.Kind {
		case KindUndo:
			st.Undone[e.Ref] = true
		case KindRedo:
			delete(st.Undone, e.Ref)
		}
	}
	ids := make([]int, 0, len(st.byID))
	for id := range st.byID {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		e := st.byID[id]
		if !IsDecision(e.Kind) || st.Undone[id] || e.Key == "" {
			continue
		}
		st.latest[[2]string{e.Kind, e.Key}] = id
	}
	for k, id := range st.latest {
		e := st.byID[id]
		switch k[0] {
		case KindNotes:
			if e.Notes != nil && !e.Notes.Empty() {
				st.Notes[k[1]] = *e.Notes
			}
		case KindPicture:
			if e.Picture != "" {
				st.Picture[k[1]] = e.Picture
			}
		}
	}
	return st
}

// IsCurrent reports whether e is what its friend shows now.
func (st State) IsCurrent(e Entry) bool {
	id, ok := st.latest[[2]string{e.Kind, e.Key}]
	return ok && id == e.ID
}

// Entry returns the entry with the given ID.
func (st State) Entry(id int) (Entry, bool) {
	e, ok := st.byID[id]
	return e, ok
}

// Pictures are every picture file the history names, undone ones too (an
// undo can be redone), sorted.
func Pictures(entries []Entry) []string {
	seen := map[string]bool{}
	var out []string
	for _, e := range entries {
		for _, p := range []string{e.Picture, e.From} {
			if _, ok := archive.PictureSum(p); ok && e.Kind == KindPicture && !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	sort.Strings(out)
	return out
}

// Errors the page shows as they are.
var (
	ErrNoEntry   = errors.New("That change is not in Change History.")
	ErrNotUndone = errors.New("That change has not been undone, so there is nothing to redo.")
	ErrUndone    = errors.New("That change is already undone.")
)

// CheckUndo refuses undoing an entry that is not a live save.
func (st State) CheckUndo(id int) error {
	e, ok := st.byID[id]
	if !ok || !IsDecision(e.Kind) {
		return ErrNoEntry
	}
	if st.Undone[id] {
		return ErrUndone
	}
	return nil
}

// CheckRedo refuses redoing an entry that is not undone.
func (st State) CheckRedo(id int) error {
	e, ok := st.byID[id]
	if !ok || !IsDecision(e.Kind) {
		return ErrNoEntry
	}
	if !st.Undone[id] {
		return ErrNotUndone
	}
	return nil
}

// Store reads and writes one notebook's profiles.json and pictures
// folder. It is safe to use from several goroutines.
type Store struct {
	mu      sync.Mutex
	path    string
	cached  []Entry
	cacheOf fileStamp
	warn    string
	locked  string // why saving is refused, "" if it is not
}

type fileStamp struct {
	size int64
	mod  time.Time
	ok   bool
}

// Open returns the store for computer's notebook in dataDir. Nothing is
// read or written until it is used.
func Open(dataDir, computer string) *Store {
	return &Store{path: Path(dataDir, computer)}
}

// Path is where computer's profiles.json lives.
func Path(dataDir, computer string) string {
	return filepath.Join(dataDir, archive.NotebooksDir, computer, archive.ProfilesName)
}

// Dir is the notebook folder the store writes into.
func (s *Store) Dir() string { return filepath.Dir(s.path) }

// PicturesDir is the folder the pictures are kept in.
func (s *Store) PicturesDir() string { return filepath.Join(s.Dir(), archive.PicturesDir) }

func (s *Store) bak() string { return s.path + archive.SortingBakSuffix }

// ErrLocked means nothing can be saved now; the error says why in words
// for the user.
type ErrLocked struct {
	Why string
	// Cause ends Why when a file could not be written: the likely reason
	// (v0.99.14, see fsretry.Why).
	Cause string
}

func (e ErrLocked) Error() string {
	if e.Cause == "" {
		return e.Why
	}
	return e.Why + " " + e.Cause + "."
}

// Plain words for the page.
const (
	whyNewer      = "Your pictures and notes were saved by a newer Keepsake. They are shown, but this version will not change them."
	whyMissing    = "Your pictures and notes file was missing, so Keepsake is using its last good copy (" + archive.ProfilesName + archive.SortingBakSuffix + ")."
	whyDamagedBak = "Your pictures and notes file (" + archive.ProfilesName + ") is damaged, so Keepsake shows its last good copy and saves nothing new until it is put right. Nothing was deleted. Copy " + archive.ProfilesName + " back from a backup (Help: “How to restore by hand” under Storage and backup)."
	whyDamaged    = "Your pictures and notes file (" + archive.ProfilesName + ") is damaged and there is no good copy to fall back on, so no notes are shown and nothing new is saved. Nothing was deleted. Copy " + archive.ProfilesName + " back from a backup (Help: “How to restore by hand” under Storage and backup)."
	// ErrUnwritable is why a save that failed is refused.
	ErrUnwritable = "Keepsake could not save that, so nothing changed. The file in your archive folder could not be written:"
)

// Entries returns the whole history, oldest first, and a warning for the
// user if the file had to be recovered, is damaged or is a newer
// Keepsake's ("" if all is well). A missing file is an empty history.
func (s *Store) Entries() ([]Entry, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return nil, "", err
	}
	return append([]Entry(nil), s.cached...), s.warn, nil
}

// Locked returns why saving is refused now ("" if it is not).
func (s *Store) Locked() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return "", err
	}
	return s.locked, nil
}

func stamp(path string) fileStamp {
	info, err := os.Stat(path)
	if err != nil {
		return fileStamp{}
	}
	return fileStamp{size: info.Size(), mod: info.ModTime(), ok: true}
}

// load reads the file into the cache unless it is unchanged. Unlike
// sorting.json, a damaged file refuses every new save, even when its .bak
// copy can be shown: the user's notes are their own words, so nothing is
// saved on top of a history that is not whole.
func (s *Store) load() error {
	st := stamp(s.path)
	if s.cached != nil && st == s.cacheOf {
		return nil
	}
	s.warn, s.locked = "", ""
	entries, newer, err := ReadFile(s.path)
	switch {
	case err == nil:
		if newer {
			s.locked, s.warn = whyNewer, whyNewer
		}
		s.cached, s.cacheOf = entries, st
		return nil
	case errors.Is(err, fs.ErrNotExist):
		if b, newer, berr := ReadFile(s.bak()); berr == nil && len(b) > 0 {
			s.warn = whyMissing
			if newer {
				s.locked, s.warn = whyNewer, whyNewer
			}
			s.cached, s.cacheOf = b, st
			return nil
		}
		s.cached, s.cacheOf = []Entry{}, st
		return nil
	case errors.As(err, new(*damage)):
		if b, _, berr := ReadFile(s.bak()); berr == nil {
			s.locked, s.warn = whyDamagedBak, whyDamagedBak
			s.cached, s.cacheOf = b, st
			return nil
		}
		s.locked, s.warn = whyDamaged, whyDamaged
		s.cached, s.cacheOf = []Entry{}, st
		return nil
	default:
		return err
	}
}

type damage struct{ err error }

func (d *damage) Error() string { return "damaged: " + d.err.Error() }

// IsDamaged reports whether err from ReadFile means the file is damaged
// (as opposed to missing or unreadable).
func IsDamaged(err error) bool { return errors.As(err, new(*damage)) }

// ReadFile reads one copy of the file. newer is true when a newer Keepsake
// wrote it.
func ReadFile(path string) ([]Entry, bool, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, false, err
	}
	var f file
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, false, &damage{err}
	}
	if f.Version < 1 {
		return nil, false, &damage{errors.New("no version")}
	}
	if f.Entries == nil {
		f.Entries = []Entry{}
	}
	sort.SliceStable(f.Entries, func(i, j int) bool { return f.Entries[i].ID < f.Entries[j].ID })
	return f.Entries, f.Version > Version, nil
}

// Add appends entries (their ID, time and By are filled in) and saves.
// check, if not nil, sees the history first and may refuse; it may also
// fill in what the entries about to be added need from it (their From).
func (s *Store) Add(now time.Time, check func(st State, add []Entry) error, add ...Entry) ([]Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return nil, err
	}
	if s.locked != "" {
		return nil, ErrLocked{Why: s.locked}
	}
	if check != nil {
		if err := check(Derive(s.cached), add); err != nil {
			return nil, err
		}
	}
	next := 1
	if n := len(s.cached); n > 0 {
		next = s.cached[n-1].ID + 1
	}
	all := append([]Entry(nil), s.cached...)
	for i := range add {
		add[i].ID, add[i].At, add[i].By = next, now.UTC().Truncate(time.Second), "you"
		next++
		all = append(all, add[i])
	}
	if err := s.save(all); err != nil {
		return nil, ErrLocked{Why: ErrUnwritable, Cause: fsretry.Why(err)}
	}
	return add, nil
}

// save writes the history: the last good file becomes the .bak copy
// first, then the new file replaces it in one step. It is only reached
// when the file is whole (load refuses a damaged one).
func (s *Store) save(entries []Entry) error {
	if err := fsretry.MkdirAll(s.Dir(), 0o755); err != nil {
		return err
	}
	if old, err := os.ReadFile(s.path); err == nil {
		if err := writeAtomic(s.bak(), old); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	b, err := json.MarshalIndent(file{Version: Version, Entries: entries}, "", " ")
	if err != nil {
		return err
	}
	if err := writeAtomic(s.path, append(b, '\n')); err != nil {
		return err
	}
	s.cached, s.cacheOf, s.warn = entries, stamp(s.path), ""
	return nil
}

// writeAtomic writes a temporary file in the same folder, named the way
// Keepsake names all its half-written files, and renames it into place.
func writeAtomic(path string, data []byte) error {
	tmp, err := fsretry.CreateTemp(filepath.Dir(path), archive.TempPrefix+"*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := fsretry.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

// Count returns how many saves the history holds (undo and redo entries
// aside) and how many pictures the pictures folder holds, for the Delete
// everything box. A damaged or missing file counts what can be read.
func Count(dataDir, computer string) (saves, pictures int) {
	s := Open(dataDir, computer)
	if entries, _, err := s.Entries(); err == nil {
		for _, e := range entries {
			if IsDecision(e.Kind) {
				saves++
			}
		}
	}
	files, _ := os.ReadDir(s.PicturesDir())
	for _, f := range files {
		if _, ok := archive.PictureSum(f.Name()); ok {
			pictures++
		}
	}
	return saves, pictures
}
