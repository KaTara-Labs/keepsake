package travel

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
	"keepsake/internal/joined"
)

// travel.json lives in this computer's notebook folder, next to
// sorting.json and profiles.json, and follows the same rules: one writer
// (this computer), written whole to a temporary file in the same folder
// and renamed into place, with the last good copy kept as travel.json.bak.
// It holds two things:
//
//   - Seen: every arrival Keepsake has read from Firestorm's
//     teleport_history.txt, per avatar. Entries are only ever added (by
//     time and position, so reading the same file again adds nothing);
//     one Firestorm later prunes stays here.
//   - Entries: the user's own changes to trips (name, notes, tags, people,
//     origin; pictures; pin; hide), a history like profiles.json's: every
//     save is a new entry, Undo and Redo add entries, and what a trip
//     shows is worked out from them (see Derive).
//
// Since v1.2.0 the changes made on every computer with a notebook in the
// archive count, the newest first (see package joined and OpenAll).
//
// Reset settings and Delete search index leave it alone; only Delete
// everything removes it. Firestorm's own file and folder are never
// written.

// Version is the travel.json format this Keepsake writes. A file with a
// higher number is shown as far as it can be read but never written.
//
// Version 2 (v1.2.0) adds entries that point at another computer's (refIn,
// order), only written once the history holds one: until then the file
// stays version 1.
const Version = 2

// version is the format a history needs.
func version(entries []Entry) int {
	for _, e := range entries {
		if e.RefIn != nil || e.Order != nil {
			return 2
		}
	}
	return 1
}

// The kinds of entry. Strings are saved in the file and must not change.
const (
	KindTrip     = "trip"         // Details: the trip's name, notes, tags, people and origin
	KindPictures = "trippictures" // Pictures: the trip's pictures after the change (at most MaxPictures)
	KindPin      = "trippin"      // On: pinned or not
	KindHide     = "triphide"     // On: hidden or not
	// KindNotWith (v0.19.1): Details.With holds, after the change, the
	// people the user said were NOT on the trip, so their "guessing using
	// logs" suggestions are not shown again. It uses only fields v0.19.0
	// already knows, so an older Keepsake keeps these entries as they are.
	KindNotWith = "tripnotwith"
	KindUndo    = "undo"
	KindRedo    = "redo"
)

// MaxPictures is how many pictures a trip may have (2026-12-05).
const MaxPictures = 2

// IsDecision reports whether kind is a change, as opposed to an undo or
// redo of one.
func IsDecision(kind string) bool {
	return kind == KindTrip || kind == KindPictures || kind == KindPin || kind == KindHide || kind == KindNotWith
}

// Details are what the user typed about a trip. Everything is optional,
// and anything here wins over what Keepsake worked out.
type Details struct {
	Name   string   `json:"name,omitempty"`
	Notes  string   `json:"notes,omitempty"`
	Tags   []string `json:"tags,omitempty"`
	With   []string `json:"with,omitempty"`
	Origin string   `json:"origin,omitempty"` // where the hop started, typed by the user
}

// Empty reports whether nothing is written.
func (d Details) Empty() bool {
	return d.Name == "" && d.Notes == "" && len(d.Tags) == 0 && len(d.With) == 0 && d.Origin == ""
}

// Entry is one change.
type Entry struct {
	ID       int       `json:"id"`
	At       time.Time `json:"at"`
	Kind     string    `json:"kind"`
	Trip     string    `json:"trip,omitempty"` // TripKey of the trip
	Name     string    `json:"name,omitempty"` // the trip as shown when saved, for Change History
	Details  *Details  `json:"details,omitempty"`
	Pictures []string  `json:"pictures,omitempty"`
	On       bool      `json:"on,omitempty"`
	From     string    `json:"from,omitempty"` // what it was before, in short ("pinned", "notes", a picture count)
	Ref      int       `json:"ref,omitempty"`  // for undo and redo: the entry
	By       string    `json:"by"`

	// RefIn is Ref for an entry in another computer's file (v1.2.0), and
	// Order the time this entry is put in order by when At would not do
	// (see joined.Order).
	RefIn *joined.Ref `json:"refIn,omitempty"`
	Order *time.Time  `json:"order,omitempty"`

	// Computer and Where are the ID and the name of the computer the entry
	// was made on, when it is not this one. Never saved.
	Computer string `json:"-"`
	Where    string `json:"where,omitempty"`
}

func (e Entry) when() time.Time {
	if e.Order != nil {
		return *e.Order
	}
	return e.At
}

// seen is an entry of computer's file as own knows it.
func (e Entry) seen(s joined.Slots, computer, where, own string) Entry {
	switch {
	case e.RefIn != nil:
		e.Ref, e.RefIn = s.ID(e.RefIn.Computer, e.RefIn.ID), nil
	case e.Ref != 0:
		e.Ref = s.ID(computer, e.Ref)
	}
	e.ID = s.ID(computer, e.ID)
	if computer != own {
		e.Computer, e.Where = computer, where
	}
	return e
}

// File is the whole of travel.json.
type File struct {
	Version int                `json:"version"`
	Seen    map[string][]Visit `json:"seen"` // avatar folder name -> arrivals, oldest first
	Entries []Entry            `json:"entries"`
}

// TripKey names one trip: its avatar and its visit's key.
func TripKey(avatar string, v Visit) string { return avatar + "/" + v.Key() }

// State is what the history adds up to now.
type State struct {
	Details  map[string]Details
	Pictures map[string][]string
	Pinned   map[string]bool
	Hidden   map[string]bool
	NotWith  map[string][]string
	Undone   map[int]bool
	byID     map[int]Entry
	latest   map[[2]string]int
}

// Derive works out the State from a history.
func Derive(entries []Entry) State {
	st := State{Details: map[string]Details{}, Pictures: map[string][]string{}, Pinned: map[string]bool{}, Hidden: map[string]bool{}, NotWith: map[string][]string{},
		Undone: map[int]bool{}, byID: map[int]Entry{}, latest: map[[2]string]int{}}
	pos := map[int]int{}
	for i, e := range entries {
		st.byID[e.ID], pos[e.ID] = e, i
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
	sort.Slice(ids, func(i, j int) bool { return pos[ids[i]] < pos[ids[j]] })
	for _, id := range ids {
		e := st.byID[id]
		if !IsDecision(e.Kind) || st.Undone[id] || e.Trip == "" {
			continue
		}
		st.latest[[2]string{e.Kind, e.Trip}] = id
	}
	for k, id := range st.latest {
		e := st.byID[id]
		switch k[0] {
		case KindTrip:
			if e.Details != nil && !e.Details.Empty() {
				st.Details[k[1]] = *e.Details
			}
		case KindPictures:
			if len(e.Pictures) > 0 {
				st.Pictures[k[1]] = e.Pictures
			}
		case KindPin:
			if e.On {
				st.Pinned[k[1]] = true
			}
		case KindHide:
			if e.On {
				st.Hidden[k[1]] = true
			}
		case KindNotWith:
			if e.Details != nil && len(e.Details.With) > 0 {
				st.NotWith[k[1]] = e.Details.With
			}
		}
	}
	return st
}

// IsCurrent reports whether e is what its trip shows now.
func (st State) IsCurrent(e Entry) bool {
	id, ok := st.latest[[2]string{e.Kind, e.Trip}]
	return ok && id == e.ID
}

// Errors the page shows as they are.
var (
	ErrNoEntry   = errors.New("That change is not in Change History.")
	ErrNotUndone = errors.New("That change has not been undone, so there is nothing to redo.")
	ErrUndone    = errors.New("That change is already undone.")
)

// CheckUndo refuses undoing an entry that is not a live change.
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

// Pictures are every picture file the history names, undone ones too (an
// undo can be redone), sorted.
func Pictures(entries []Entry) []string {
	seen := map[string]bool{}
	var out []string
	for _, e := range entries {
		if e.Kind != KindPictures {
			continue
		}
		for _, p := range e.Pictures {
			if _, ok := archive.PictureSum(p); ok && !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	sort.Strings(out)
	return out
}

// Store reads and writes one notebook's travel.json. It is safe to use
// from several goroutines.
type Store struct {
	mu      sync.Mutex
	path    string
	cached  *File
	cacheOf fileStamp
	warn    string
	locked  string
	// others are the other computers' files (v1.2.0; nil for Open: this
	// computer's only), all what every file adds up to, slots the numbers
	// it uses and later the time of the other computers' latest entry.
	others *joined.Others[Entry]
	all    []Entry
	slots  joined.Slots
	later  time.Time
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

// OpenAll is Open with the changes made on every other computer counted
// too (v1.2.0): Read gives them all in one order, and Add still writes
// only this computer's file. Seen stays this computer's own.
func OpenAll(dataDir, computer string) *Store {
	s := Open(dataDir, computer)
	s.others = &joined.Others[Entry]{DataDir: dataDir, Own: computer, File: archive.TravelName,
		Read: func(path string) ([]Entry, error) {
			f, _, err := ReadFile(path)
			if err != nil {
				return nil, err
			}
			return f.Entries, nil
		}}
	return s
}

// Path is where computer's travel.json lives.
func Path(dataDir, computer string) string {
	return filepath.Join(dataDir, archive.NotebooksDir, computer, archive.TravelName)
}

// Dir is the notebook folder the store writes into.
func (s *Store) Dir() string { return filepath.Dir(s.path) }

func (s *Store) bak() string { return s.path + archive.SortingBakSuffix }

// ErrLocked means nothing can be saved now; the error says why.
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
	whyNewer      = "Your trips were saved by a newer Keepsake. They are shown, but this version will not change them."
	whyMissing    = "Your trips file was missing, so Keepsake is using its last good copy (" + archive.TravelName + archive.SortingBakSuffix + ")."
	whyDamagedBak = "Your trips file (" + archive.TravelName + ") is damaged, so Keepsake shows its last good copy and saves nothing new until it is put right. Nothing was deleted. Copy " + archive.TravelName + " back from a backup (Help: “How to restore by hand” under Storage and backup)."
	whyDamaged    = "Your trips file (" + archive.TravelName + ") is damaged and there is no good copy to fall back on, so only what Firestorm still lists is shown and nothing new is saved. Nothing was deleted. Copy " + archive.TravelName + " back from a backup (Help: “How to restore by hand” under Storage and backup)."
	// ErrUnwritable is why a save that failed is refused.
	ErrUnwritable = "Keepsake could not save that, so nothing changed. The file in your archive folder could not be written:"
)

func stamp(path string) fileStamp {
	info, err := os.Stat(path)
	if err != nil {
		return fileStamp{}
	}
	return fileStamp{size: info.Size(), mod: info.ModTime(), ok: true}
}

func emptyFile() *File {
	return &File{Version: Version, Seen: map[string][]Visit{}, Entries: []Entry{}}
}

// Read returns a copy of the whole file and a warning for the user if it
// had to be recovered, is damaged or is a newer Keepsake's ("" if all is
// well). A missing file is empty.
func (s *Store) Read() (File, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return File{}, "", err
	}
	f := s.cached.clone()
	f.Entries = append([]Entry(nil), s.all...)
	return f, s.warn, nil
}

// join puts this computer's entries and the others' in one order.
func (s *Store) join(books []joined.Book[Entry]) {
	own := filepath.Base(s.Dir())
	var ids []string
	for _, b := range books {
		ids = append(ids, b.Computer)
	}
	s.slots = joined.NewSlots(own, ids)
	seen := make([]joined.Book[Entry], 0, len(books)+1)
	for _, b := range append([]joined.Book[Entry]{{Computer: own, Entries: s.cached.Entries}}, books...) {
		list := make([]Entry, 0, len(b.Entries))
		for _, e := range b.Entries {
			list = append(list, e.seen(s.slots, b.Computer, b.Name, own))
		}
		seen = append(seen, joined.Book[Entry]{Computer: b.Computer, Entries: list})
	}
	s.all, s.later = joined.Merge(own, seen, Entry.when)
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

func (f *File) clone() File {
	out := File{Version: f.Version, Seen: make(map[string][]Visit, len(f.Seen)), Entries: append([]Entry(nil), f.Entries...)}
	for k, v := range f.Seen {
		out.Seen[k] = append([]Visit(nil), v...)
	}
	return out
}

// load reads the file into the cache unless it is unchanged. As with
// profiles.json, a damaged file refuses every new save, even when its
// .bak copy can be shown.
func (s *Store) load() error {
	was := s.cacheOf
	if err := s.loadOwn(); err != nil {
		return err
	}
	var books []joined.Book[Entry]
	changed := false
	if s.others != nil {
		books, changed = s.others.Books()
	}
	if changed || was != s.cacheOf || s.all == nil {
		s.join(books)
	}
	return nil
}

func (s *Store) loadOwn() error {
	st := stamp(s.path)
	if s.cached != nil && st == s.cacheOf {
		return nil
	}
	s.warn, s.locked = "", ""
	f, newer, err := ReadFile(s.path)
	switch {
	case err == nil:
		if newer {
			s.locked, s.warn = whyNewer, whyNewer
		}
		s.cached, s.cacheOf = f, st
		return nil
	case errors.Is(err, fs.ErrNotExist):
		if b, newer, berr := ReadFile(s.bak()); berr == nil && (len(b.Entries) > 0 || len(b.Seen) > 0) {
			s.warn = whyMissing
			if newer {
				s.locked, s.warn = whyNewer, whyNewer
			}
			s.cached, s.cacheOf = b, st
			return nil
		}
		s.cached, s.cacheOf = emptyFile(), st
		return nil
	case IsDamaged(err):
		if b, _, berr := ReadFile(s.bak()); berr == nil {
			s.locked, s.warn = whyDamagedBak, whyDamagedBak
			s.cached, s.cacheOf = b, st
			return nil
		}
		s.locked, s.warn = whyDamaged, whyDamaged
		s.cached, s.cacheOf = emptyFile(), st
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

// ReadFile reads one copy of the file. newer is true when a newer
// Keepsake wrote it.
func ReadFile(path string) (*File, bool, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, false, err
	}
	var f File
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, false, &damage{err}
	}
	if f.Version < 1 {
		return nil, false, &damage{errors.New("no version")}
	}
	if f.Seen == nil {
		f.Seen = map[string][]Visit{}
	}
	if f.Entries == nil {
		f.Entries = []Entry{}
	}
	for k := range f.Seen {
		sortVisits(f.Seen[k])
	}
	sort.SliceStable(f.Entries, func(i, j int) bool { return f.Entries[i].ID < f.Entries[j].ID })
	return &f, f.Version > Version, nil
}

func sortVisits(vs []Visit) {
	sort.SliceStable(vs, func(i, j int) bool { return vs[i].At.Before(vs[j].At) })
}

// Merge adds the visits of one avatar that travel.json does not have yet
// (by time and position) and saves, only if there is something new. It
// returns how many were added. Nothing already kept is ever removed or
// changed, so visits Firestorm has pruned stay.
func (s *Store) Merge(avatar string, visits []Visit) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return 0, err
	}
	have := map[string]bool{}
	for _, v := range s.cached.Seen[avatar] {
		have[v.Key()] = true
	}
	var add []Visit
	for _, v := range visits {
		k := v.Key()
		if have[k] {
			continue
		}
		have[k] = true
		v.At = v.At.UTC()
		add = append(add, v)
	}
	if len(add) == 0 {
		return 0, nil
	}
	if s.locked != "" {
		return 0, ErrLocked{Why: s.locked}
	}
	next := s.cached.clone()
	all := append(next.Seen[avatar], add...)
	sortVisits(all)
	next.Seen[avatar] = all
	if err := s.save(&next); err != nil {
		return 0, ErrLocked{Why: ErrUnwritable, Cause: fsretry.Why(err)}
	}
	return len(add), nil
}

// Add appends entries (their ID, time and By are filled in) and saves.
// check, if not nil, sees the history first and may refuse; it may also
// fill in what the entries need from it (their From).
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
		if err := check(Derive(s.all), add); err != nil {
			return nil, err
		}
	}
	nextID := 1
	if n := len(s.cached.Entries); n > 0 {
		nextID = s.cached.Entries[n-1].ID + 1
	}
	next := s.cached.clone()
	at := now.UTC().Truncate(time.Second)
	for i := range add {
		add[i].ID, add[i].At, add[i].By = nextID, at, "you"
		nextID++
		e := add[i]
		e.Order = joined.Order(at, s.later)
		if joined.IsOther(e.Ref) {
			ref, ok := s.slots.Split(e.Ref)
			if !ok {
				return nil, ErrNoEntry
			}
			e.Ref, e.RefIn = 0, &ref
		}
		next.Entries = append(next.Entries, e)
	}
	if err := s.save(&next); err != nil {
		return nil, ErrLocked{Why: ErrUnwritable, Cause: fsretry.Why(err)}
	}
	s.all = nil // put in order again at the next look
	return add, nil
}

// save writes the file: the last good file becomes the .bak copy first,
// then the new file replaces it in one step.
func (s *Store) save(f *File) error {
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
	f.Version = version(f.Entries)
	b, err := json.MarshalIndent(f, "", " ")
	if err != nil {
		return err
	}
	if err := writeAtomic(s.path, append(b, '\n')); err != nil {
		return err
	}
	s.cached, s.cacheOf, s.warn = f, stamp(s.path), ""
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

// Count returns how many trips travel.json keeps and how many changes the
// user made (undo and redo aside), for the Delete everything box. A
// damaged or missing file counts what can be read.
func Count(dataDir, computer string) (trips, changes int) {
	f, _, err := Open(dataDir, computer).Read()
	if err != nil {
		return 0, 0
	}
	for _, vs := range f.Seen {
		trips += len(vs)
	}
	for _, e := range f.Entries {
		if IsDecision(e.Kind) {
			changes++
		}
	}
	return trips, changes
}
