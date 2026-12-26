// Package sorting keeps the user's own sorting decisions for the Friends,
// Conferences and Groups tabs (v0.11.1): moving a row to another tab,
// hiding it, merging it into another row, and naming a conference. The
// page calls the list of them the Inbox Archive.
//
// Decisions live in sorting.json in this computer's notebook folder, next
// to manifest.json. They are the user's own work, so they travel with the
// archive and are left alone by Reset settings and Delete search index;
// only Delete everything removes them. Like everything else in a notebook
// folder, only the computer that owns it writes it, so each computer has
// its own decisions.
//
// The file is a history, not a state: each decision is an entry that is
// never changed afterwards, and undoing or redoing one adds another entry.
// What the tabs show is worked out from the entries (see State). Nothing in
// the archive's chunks, the original chat logs or the search index changes.
package sorting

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

// Version is the sorting.json format this Keepsake writes. A file with a
// higher number was written by a newer Keepsake: it is read as far as it
// can be but never written, so nothing the newer version saved is lost.
//
// Version 2 (v0.11.2) adds the "notsame" kind and the keys and via fields
// of an entry. v0.11.1 wrote version 1, which this version reads as it is;
// once version 2 is written, v0.11.1 shows the file but never rewrites it,
// so it cannot drop the fields it does not know.
//
// Version 3 (v0.11.3) adds the "split" kind. It is only written once the
// history holds a split: until then the file stays version 2, which
// v0.11.2 reads and writes as before. A version 3 file is shown but never
// rewritten by v0.11.2, so a split is never lost or quietly ignored by a
// Keepsake that does not know it.
//
// Version 4 (v0.11.4) adds the "nickname" and "nofirst" kinds, the same
// way: only written once the history holds one of them, and a version 4
// file is shown but never rewritten by v0.11.3.
//
// Version 5 (v0.13.0) adds the "rule", "ruleoff" and "ruleorder" kinds and
// the rule field of an entry, the same way: only written once the history
// holds one of them, and a version 5 file is shown but never rewritten by
// v0.12.1, so it never drops a rule it does not know.
//
// Version 6 (v0.99.7) adds the System tab as a place, the same way: only
// written once the history holds a move, or a rule of the user's, to it.
// An older version would not know the place and would show the row in the
// tab its own rules give it, so it shows a version 6 file but never
// rewrites it.
//
// Version 7 (v0.99.14) adds the "agentname" kind, the same way: only
// written once the history holds one, and a version 7 file is shown but
// never rewritten by an older Keepsake, so no name is dropped.
const Version = 7

// version is the format a history needs: the lowest that knows all its
// kinds.
func version(entries []Entry) int {
	v := 2
	for _, e := range entries {
		if e.Kind == KindAgentName {
			return 7
		}
		if e.To == System && (e.Kind == KindMove || e.Kind == KindHide) || e.Rule != nil && e.Rule.Place == System {
			v = max(v, 6)
		}
		switch e.Kind {
		case KindRule, KindRuleOff, KindRuleOrder:
			v = max(v, 5)
		case KindNickname, KindNoFirst:
			v = max(v, 4)
		case KindSplit:
			v = max(v, 3)
		}
	}
	return v
}

// The kinds of entry. Strings are saved in the file and must not change.
const (
	KindMove   = "move"   // Move to... another tab, or back to automatic
	KindHide   = "hide"   // Hide from lists (a move to Hidden)
	KindMerge  = "merge"  // Merge into... another row; To "" is Unmerge
	KindRename = "rename" // a name of the user's own for a conference; To "" goes back to the log's name
	// KindComputer adds a name to "My other computers": sync copies of log
	// files often end in "-<computer name>", and the archive only knows the
	// computers that have a notebook in it. Key is the name's Loose form;
	// removing one is an Undo of its entry.
	KindComputer = "computer"
	// KindNotSame is a "No" to a "Same chat?" suggestion (v0.11.2), so it
	// is never asked again: Key "tail:<Loose form>" for a copy tail, or
	// "people:<keys>" with Keys listing the rows the user said are
	// different people. Undo asks again.
	KindNotSame = "notsame"
	// KindSplit is Split off (v0.11.3): the log name with NameKey Key
	// leaves the row From (shown as ToName) and is a row of its own,
	// whatever joined it (the automatic user-name join, a copy tail, a Yes
	// to a "Same chat?" card, or Merge into...). Keys holds the name and
	// the row, so they are never joined or suggested again. Undo joins it
	// again.
	KindSplit = "split"
	// KindNickname is an "Also called…" name of a friend (v0.11.4), which
	// Everywhere looks for as a whole word. Key is the row, To the
	// nickname as typed when it is added; removing it is an entry with To
	// "" and From the nickname. Each nickname of a row is its own aspect,
	// so a row can have several.
	KindNickname = "nickname"
	// KindNoFirst is the "Don't match first name" switch of a friend
	// (v0.11.4): To "on" turns first-name matching off for row Key, To ""
	// turns it back on.
	KindNoFirst = "nofirst"
	// KindRule is one of the user's own rules (v0.13.0): Key is the rule's
	// ID ("rule:<n>", or "computer:<name>" for a change to a copy-tail
	// rule), Rule what it says now; Rule nil deletes it. Changing a rule is
	// a new entry with the same Key and Ref the entry it changes, so Undo
	// brings back the rule as it was.
	KindRule = "rule"
	// KindRuleOff switches a rule off (To "off") or on again (To ""): Key
	// is a rule of the user's, or BuiltinKey of a built-in one.
	KindRuleOff = "ruleoff"
	// KindRuleOrder is the order of the user's rules after a drag: Key is
	// OrderKey and Keys the rules' IDs, top to bottom.
	KindRuleOrder = "ruleorder"
	// KindAgentName is an answer to "Who is this?" (v0.99.14): Key is the
	// id Second Life wrote in place of the person's name, To the name the
	// user gave.
	KindAgentName = "agentname"
	KindUndo      = "undo" // undoes the entry Ref
	KindRedo      = "redo" // redoes the entry Ref
)

// IsDecision reports whether kind is a decision, as opposed to an undo or
// redo of one.
func IsDecision(kind string) bool {
	switch kind {
	case KindMove, KindHide, KindMerge, KindRename, KindComputer, KindNotSame, KindSplit, KindNickname, KindNoFirst,
		KindRule, KindRuleOff, KindRuleOrder, KindAgentName:
		return true
	}
	return false
}

// Entry is one line of the history.
type Entry struct {
	ID     int       `json:"id"`
	At     time.Time `json:"at"`
	Kind   string    `json:"kind"`
	Key    string    `json:"key,omitempty"`    // the row's NameKey
	Name   string    `json:"name,omitempty"`   // the row's name as shown when decided
	Files  []string  `json:"files,omitempty"`  // the raw chat names in the row then, for the record
	From   string    `json:"from,omitempty"`   // what it was before: a place, a merge target key, a name; "" for automatic
	To     string    `json:"to,omitempty"`     // a place, a merge target key, a name
	ToName string    `json:"toName,omitempty"` // a merge target as shown
	Ref    int       `json:"ref,omitempty"`    // for undo and redo: the entry; for an edit: the entry it changes
	Keys   []string  `json:"keys,omitempty"`   // for "notsame" on people: the rows' keys; for "split": the name's and the row's
	// Via says how the user made the decision when it was not from a row's
	// menu: "suggestion" for an answer to a "Same chat?" card.
	Via string `json:"via,omitempty"`
	// Rule is what a "rule" entry says (v0.13.0); nil deletes the rule.
	Rule *RuleSpec `json:"rule,omitempty"`
	By   string    `json:"by"` // "you": every entry is the user's own, even an answer to a suggestion
}

// file is sorting.json.
type file struct {
	Version int     `json:"version"`
	Entries []Entry `json:"entries"`
}

// Store reads and writes one notebook's sorting.json. It is safe to use
// from several goroutines.
type Store struct {
	mu   sync.Mutex
	path string
	// Cache of the last read, kept while the file's size and time stay.
	cached  []Entry
	cacheOf fileStamp
	warn    string
	locked  string // why writing is refused, "" if it is not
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

// Path is where computer's sorting.json lives.
func Path(dataDir, computer string) string {
	return filepath.Join(dataDir, archive.NotebooksDir, computer, archive.SortingName)
}

// Dir is the notebook folder the store writes into.
func (s *Store) Dir() string { return filepath.Dir(s.path) }

func (s *Store) bak() string     { return s.path + archive.SortingBakSuffix }
func (s *Store) damaged() string { return s.path + archive.SortingDamagedSuffix }

// ErrLocked means decisions cannot be saved now; the error says why in
// words for the user.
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

// Entries returns the whole history, oldest first, and a warning for the
// user if the file had to be recovered or could not be read ("" if all is
// well). A missing file is simply an empty history.
func (s *Store) Entries() ([]Entry, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return nil, "", err
	}
	return append([]Entry(nil), s.cached...), s.warn, nil
}

func stamp(path string) fileStamp {
	info, err := os.Stat(path)
	if err != nil {
		return fileStamp{}
	}
	return fileStamp{size: info.Size(), mod: info.ModTime(), ok: true}
}

// load reads the file into the cache unless it is unchanged. A damaged
// file falls back to the .bak copy, never to an empty history: then the
// page says so, and the damaged file is kept beside it as
// sorting.json.damaged before anything new is saved.
func (s *Store) load() error {
	st := stamp(s.path)
	if s.cached != nil && st == s.cacheOf {
		return nil
	}
	s.warn, s.locked = "", ""
	entries, newer, err := readFile(s.path)
	switch {
	case err == nil:
		if newer {
			s.locked = "Your sorting decisions were saved by a newer Keepsake. They are shown, but this version will not change them."
			s.warn = s.locked
		}
		s.cached, s.cacheOf = entries, st
		return nil
	case errors.Is(err, fs.ErrNotExist):
		if b, _, berr := readFile(s.bak()); berr == nil && len(b) > 0 {
			s.warn = "Your sorting file was missing, so Keepsake is using its last good copy (" + archive.SortingName + archive.SortingBakSuffix + ")."
			s.cached, s.cacheOf = b, st
			return nil
		}
		s.cached, s.cacheOf = []Entry{}, st
		return nil
	case errors.As(err, new(*damage)):
		if b, _, berr := readFile(s.bak()); berr == nil {
			s.warn = "Your sorting file was damaged, so Keepsake is using its last good copy (" + archive.SortingName + archive.SortingBakSuffix + "). The damaged file will be kept as " + archive.SortingName + archive.SortingDamagedSuffix + "."
			s.cached, s.cacheOf = b, st
			return nil
		}
		s.locked = "Your sorting file is damaged and there is no good copy to fall back on, so the tabs use Keepsake's own sorting. Nothing was deleted. Restore " + archive.SortingName + " from a backup to get your decisions back."
		s.warn = s.locked
		s.cached, s.cacheOf = []Entry{}, st
		return nil
	default:
		return err
	}
}

type damage struct{ err error }

func (d *damage) Error() string { return "damaged: " + d.err.Error() }

// readFile reads one copy of the file. newer is true when a newer Keepsake
// wrote it.
func readFile(path string) ([]Entry, bool, error) {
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
// check, if not nil, sees the history first and may refuse.
func (s *Store) Add(now time.Time, check func(State) error, add ...Entry) ([]Entry, error) {
	return s.add(now, false, check, add...)
}

// AddStrict is Add for answers to "Same chat?" suggestions: it also
// refuses while the file had to be recovered (a damaged or missing
// sorting.json read from its .bak copy), so an answer is never saved on
// top of a history the user has not seen put right. A file that cannot be
// written refuses with a plain message, and nothing changes.
func (s *Store) AddStrict(now time.Time, check func(State) error, add ...Entry) ([]Entry, error) {
	return s.add(now, true, check, add...)
}

// ErrRecovered is why AddStrict refuses after a recovery.
const ErrRecovered = "Keepsake did not save your answer, so nothing changed. Your sorting file had to be recovered from its last good copy: open Change History to check your earlier choices, then make one change from a row's ⋯ menu (or restore sorting.json from a backup) and answer again."

// ErrUnwritable is why a save that failed is refused, in plain words.
const ErrUnwritable = "Keepsake could not save your choice, so nothing changed. The sorting file in your archive folder could not be written:"

func (s *Store) add(now time.Time, strict bool, check func(State) error, add ...Entry) ([]Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return nil, err
	}
	if s.locked != "" {
		return nil, ErrLocked{Why: s.locked}
	}
	if strict && s.warn != "" {
		return nil, ErrLocked{Why: ErrRecovered}
	}
	if check != nil {
		if err := check(Derive(s.cached)); err != nil {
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

// save writes the history: the last good file becomes the .bak copy first,
// then the new file replaces it in one step. A damaged file is kept as
// sorting.json.damaged instead of becoming the .bak copy.
func (s *Store) save(entries []Entry) error {
	if err := fsretry.MkdirAll(s.Dir(), 0o755); err != nil {
		return err
	}
	if old, err := os.ReadFile(s.path); err == nil {
		target := s.bak()
		if _, _, rerr := readFile(s.path); rerr != nil {
			target = s.damaged()
		}
		if err := writeAtomic(target, old); err != nil {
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

// Count returns how many decisions the history holds (undo and redo
// entries aside), for the Delete everything box. A damaged or missing
// file counts what can be read.
func Count(dataDir, computer string) int {
	entries, _, err := Open(dataDir, computer).Entries()
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if IsDecision(e.Kind) {
			n++
		}
	}
	return n
}
