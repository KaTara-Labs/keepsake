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
//
// Since v1.2.0 what the user saved on every computer with a notebook in
// the archive counts (see package joined and OpenAll). For a picture the
// newest wins. Notes are the user's own words, so none is hidden: a save
// says which other computer's notes were on the card when it was made
// (Over), and notes nobody has replaced that way are all shown, each under
// its computer's name.
package profiles

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/fsretry"
	"keepsake/internal/joined"
)

// Version is the profiles.json format this Keepsake writes. A file with a
// higher number was written by a newer Keepsake: it is shown as far as it
// can be read but never written, so nothing the newer version saved is
// lost.
//
// Version 2 (v1.2.0) adds entries that point at another computer's (refIn,
// over, order). It is only written once the history holds one: until then
// the file stays version 1, and a version 2 file is shown but never
// rewritten by an older Keepsake.
const Version = 2

// version is the format a history needs.
func version(entries []Entry) int {
	for _, e := range entries {
		if e.RefIn != nil || e.Order != nil || len(e.Over) > 0 {
			return 2
		}
	}
	return 1
}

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

	// RefIn is Ref for an entry in another computer's file (v1.2.0), Order
	// the time this entry is put in order by when At would not do (see
	// joined.Order), and Over, for notes, the other computers' notes these
	// were written over.
	RefIn *joined.Ref  `json:"refIn,omitempty"`
	Order *time.Time   `json:"order,omitempty"`
	Over  []joined.Ref `json:"over,omitempty"`

	// Computer and Where are the ID and the name of the computer the entry
	// was made on. Computer is "" and Where empty for this one's. Never
	// saved.
	Computer string `json:"-"`
	Where    string `json:"where,omitempty"`
	local    int    // its number in its own file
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
	if len(e.Over) > 0 {
		// This computer is "" in what is shown, as in Computer.
		e.Over = slices.Clone(e.Over)
		for i := range e.Over {
			if e.Over[i].Computer == own {
				e.Over[i].Computer = ""
			}
		}
	}
	e.local, e.ID = e.ID, s.ID(computer, e.ID)
	if computer != own {
		e.Computer, e.Where = computer, where
	}
	return e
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
	// Also are a friend's other notes: those of other computers that none
	// has written over (v1.2.0). Notes holds this computer's then, or the
	// newest when it has none.
	Also   map[string][]Entry
	Undone map[int]bool // entry ID -> undone now
	byID   map[int]Entry
	latest map[[2]string]int // {kind, key} -> the live entry
	shown  map[int]bool      // the notes entries that show
	over   map[string][]joined.Ref
}

// Derive works out the State from a history, oldest entry first.
func Derive(entries []Entry) State {
	st := State{Notes: map[string]Notes{}, Picture: map[string]string{}, Undone: map[int]bool{}, Also: map[string][]Entry{},
		byID: map[int]Entry{}, latest: map[[2]string]int{}, shown: map[int]bool{}, over: map[string][]joined.Ref{}}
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
	notes := map[string]map[string]Entry{} // friend -> computer -> its newest live notes
	for _, id := range ids {
		e := st.byID[id]
		if !IsDecision(e.Kind) || st.Undone[id] || e.Key == "" {
			continue
		}
		if e.Kind == KindNotes {
			if notes[e.Key] == nil {
				notes[e.Key] = map[string]Entry{}
			}
			notes[e.Key][e.Computer] = e
			continue
		}
		st.latest[[2]string{e.Kind, e.Key}] = id
	}
	for key, by := range notes {
		st.derive(key, by, pos)
	}
	for k, id := range st.latest {
		e := st.byID[id]
		switch k[0] {
		case KindPicture:
			if e.Picture != "" {
				st.Picture[k[1]] = e.Picture
			}
		}
	}
	return st
}

// derive works out one friend's notes from each computer's newest ones.
func (st *State) derive(key string, by map[string]Entry, pos map[int]int) {
	var heads []Entry
	for c, e := range by {
		replaced := false
		for c2, o := range by {
			if c2 == c || pos[o.ID] < pos[e.ID] {
				continue
			}
			replaced = replaced || slices.ContainsFunc(o.Over, func(r joined.Ref) bool { return r.Computer == c && r.ID >= e.local })
		}
		if !replaced {
			heads = append(heads, e)
		}
	}
	sort.Slice(heads, func(i, j int) bool { return pos[heads[i].ID] > pos[heads[j].ID] })
	// The card is this computer's notes, else the newest.
	main := -1
	for i, e := range heads {
		if e.Notes == nil || e.Notes.Empty() {
			continue
		}
		if main < 0 || e.Computer == "" {
			main = i
		}
	}
	over := slices.Clone(by[""].Over)
	if main < 0 {
		// Cleared, or nothing written: the newest says so.
		if len(heads) > 0 {
			st.latest[[2]string{KindNotes, key}], st.shown[heads[0].ID] = heads[0].ID, true
		}
	} else {
		m := heads[main]
		st.Notes[key] = *m.Notes
		st.latest[[2]string{KindNotes, key}], st.shown[m.ID] = m.ID, true
		if m.Computer != "" {
			over = append(append(over, joined.Ref{Computer: m.Computer, ID: m.local}), m.Over...)
		}
		for i, e := range heads {
			if i == main || e.Notes == nil || e.Notes.Empty() {
				continue
			}
			st.shown[e.ID] = true
			if !e.Notes.Same(*m.Notes) {
				st.Also[key] = append(st.Also[key], e)
			} else if e.Computer != "" {
				over = append(over, joined.Ref{Computer: e.Computer, ID: e.local})
			}
		}
	}
	// Notes cleared on another computer stay replaced by what is saved next.
	st.over[key] = tidyOver(over)
}

// tidyOver keeps the highest number of each computer, this one left out.
func tidyOver(over []joined.Ref) []joined.Ref {
	top := map[string]int{}
	for _, r := range over {
		if r.Computer != "" && r.ID > top[r.Computer] {
			top[r.Computer] = r.ID
		}
	}
	var out []joined.Ref
	for c, id := range top {
		out = append(out, joined.Ref{Computer: c, ID: id})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Computer < out[j].Computer })
	return out
}

// Same reports whether two notes say the same.
func (n Notes) Same(o Notes) bool {
	return n.Rezday == o.Rezday && n.Met == o.Met && n.Notes == o.Notes && slices.Equal(n.Tags, o.Tags)
}

// Rezday is the rezday typed for a friend, on whichever computer.
func (st State) Rezday(key string) string {
	if r := st.Notes[key].Rezday; r != "" {
		return r
	}
	for _, e := range st.Also[key] {
		if e.Notes.Rezday != "" {
			return e.Notes.Rezday
		}
	}
	return ""
}

// IsCurrent reports whether e is what its friend shows now.
func (st State) IsCurrent(e Entry) bool {
	if e.Kind == KindNotes {
		return st.shown[e.ID]
	}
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

// OpenAll is Open with what every other computer saved counted too
// (v1.2.0): Entries gives them all in one order, and Add still writes only
// this computer's file.
func OpenAll(dataDir, computer string) *Store {
	s := Open(dataDir, computer)
	s.others = &joined.Others[Entry]{DataDir: dataDir, Own: computer, File: archive.ProfilesName,
		Read: func(path string) ([]Entry, error) { e, _, err := ReadFile(path); return e, err }}
	return s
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
	return append([]Entry(nil), s.all...), s.warn, nil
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
	for _, b := range append([]joined.Book[Entry]{{Computer: own, Entries: s.cached}}, books...) {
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
		if err := check(Derive(s.all), add); err != nil {
			return nil, err
		}
	}
	next := 1
	if n := len(s.cached); n > 0 {
		next = s.cached[n-1].ID + 1
	}
	all := append([]Entry(nil), s.cached...)
	at := now.UTC().Truncate(time.Second)
	for i := range add {
		add[i].ID, add[i].At, add[i].By = next, at, "you"
		next++
		e := add[i]
		e.Order = joined.Order(at, s.later)
		if e.Kind == KindNotes {
			e.Over = Derive(s.all).over[e.Key]
		}
		if joined.IsOther(e.Ref) {
			ref, ok := s.slots.Split(e.Ref)
			if !ok {
				return nil, ErrNoEntry
			}
			e.Ref, e.RefIn = 0, &ref
		}
		all = append(all, e)
	}
	if err := s.save(all); err != nil {
		return nil, ErrLocked{Why: ErrUnwritable, Cause: fsretry.Why(err)}
	}
	s.all = nil // put in order again at the next look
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
	b, err := json.MarshalIndent(file{Version: version(entries), Entries: entries}, "", " ")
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
