package app

import (
	"errors"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/fsretry"
	"keepsake/internal/index"
	"keepsake/internal/profiles"
	"keepsake/internal/query"
	"keepsake/internal/sorting"
	"keepsake/internal/travel"
)

// A friend's picture and "Your notes" (v0.15.0), kept in profiles.json and
// the pictures folder in this computer's notebook folder (see package
// profiles). Every save, picture change or removal is an entry in that
// history, listed in the Inbox Archive with Undo like a sorting decision.
//
// They are keyed by the row, like the profile's numbers. A row that holds
// other rows (merged by the user, joined by a Yes to "Same chat?" or by
// a rule, or a name that once was a row of its own) shows their pictures
// and notes too, each under its own name and never mixed into the row's
// own: nothing is copied or changed by a merge, so unmerging, splitting
// off or undoing gives each row back exactly what it had.

// Limits on what the user types. More is refused with a plain message,
// never cut.
const (
	MaxNoteField = 200  // rezday, how we met, one tag
	MaxNotes     = 4000 // notes
	MaxTags      = 12
)

// profilesStore is this computer's profiles.json. The archive folder can
// be moved, so it is looked up each time.
func (a *App) profilesStore() *profiles.Store {
	cfg := a.Config()
	a.mu.Lock()
	defer a.mu.Unlock()
	path := profiles.Path(cfg.DataDir, a.Computer.ID)
	if a.profStore == nil || path != a.profPath {
		a.profStore, a.profPath = profiles.OpenAll(cfg.DataDir, a.Computer.ID), path
	}
	return a.profStore
}

// PictureFile is where a kept picture is, for the page to show it: this
// computer's pictures folder, or another computer's in the archive
// (v1.2.0), "" when it is in none.
func (a *App) PictureFile(name string) string {
	if _, ok := archive.PictureSum(name); !ok {
		return ""
	}
	own := filepath.Join(a.profilesStore().PicturesDir(), name)
	if _, err := os.Stat(own); err == nil {
		return own
	}
	root := filepath.Join(a.Config().DataDir, archive.NotebooksDir)
	books, _ := os.ReadDir(root)
	for _, b := range books {
		p := filepath.Join(root, b.Name(), archive.PicturesDir, name)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// keepOwn copies pictures another computer added into this computer's
// pictures folder, before this computer saves an entry naming them: each
// notebook holds every picture its own files name. One that is not there
// yet is left; it shows once its computer's copy arrives.
func (a *App) keepOwn(names []string) error {
	store := a.profilesStore()
	for _, n := range names {
		p := a.PictureFile(n)
		if p == "" || filepath.Dir(p) == store.PicturesDir() || profiles.CheckFile(p) != nil {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if err := store.Keep(profiles.Picture{Name: n, Data: b}); err != nil {
			return travel.ErrLocked{Why: travel.ErrUnwritable, Cause: fsretry.Why(err)}
		}
	}
	return nil
}

// Mine is the user's own part of a profile page.
type Mine struct {
	Notes   profiles.Notes `json:"notes"`             // the row's own notes, which the card edits
	Picture string         `json:"picture,omitempty"` // the row's own picture
	// Joined are the pictures and notes of the other rows (and names) in
	// this row, each shown under its own name and how it was joined.
	Joined []JoinedMine `json:"joined"`
	// Shown is the picture the page shows: the row's own, else the first
	// joined row's. ShownFrom names that row when it is not the row's own.
	Shown     string `json:"shown,omitempty"`
	ShownFrom string `json:"shownFrom,omitempty"`
	Warn      string `json:"warn,omitempty"`
	Locked    bool   `json:"locked,omitempty"` // nothing can be saved now (Warn says why)
}

// JoinedMine is one joined row's pictures and notes.
type JoinedMine struct {
	Key     string         `json:"key"`
	Name    string         `json:"name"`
	How     string         `json:"how"`             // index.Reason*, "merged", or howComputer
	Where   string         `json:"where,omitempty"` // the computer they were written on, when not this one
	Notes   profiles.Notes `json:"notes"`
	Picture string         `json:"picture,omitempty"`
}

// howComputer marks a friend's notes written on another computer, shown
// beside this computer's (v1.2.0).
const howComputer = "computer"

// rowKeys are the keys a row's pictures and notes may be saved under
// besides its own, each with how it is in the row: the rows joined into it
// (merged, a Yes to "Same chat?", a rule), then its other log names.
func rowKeys(row index.Person) []JoinedMine {
	reason := map[string]string{}
	for _, n := range row.Names {
		if _, ok := reason[n.Key]; !ok {
			reason[n.Key] = n.Reason
		}
	}
	seen := map[string]bool{row.Key: true}
	var out []JoinedMine
	for _, j := range row.Merged {
		if !seen[j.Key] {
			seen[j.Key] = true
			out = append(out, JoinedMine{Key: j.Key, Name: j.Name, How: or(reason[j.Key], index.ReasonMerged)})
		}
	}
	for _, n := range row.Names {
		if !seen[n.Key] {
			seen[n.Key] = true
			out = append(out, JoinedMine{Key: n.Key, Name: n.Name, How: n.Reason})
		}
	}
	return out
}

// mineOf works out the user's own part of row's profile from a history.
func mineOf(row index.Person, st profiles.State) Mine {
	m := Mine{Notes: st.Notes[row.Key], Picture: st.Picture[row.Key], Joined: []JoinedMine{}}
	m.Shown = m.Picture
	also := func(key, name string) {
		for _, e := range st.Also[key] {
			m.Joined = append(m.Joined, JoinedMine{Key: key, Name: name, How: howComputer, Where: e.Where, Notes: *e.Notes})
		}
	}
	also(row.Key, row.Name)
	for _, j := range rowKeys(row) {
		n, hasNotes := st.Notes[j.Key]
		pic := st.Picture[j.Key]
		if !hasNotes && pic == "" {
			continue
		}
		j.Notes, j.Picture = n, pic
		if m.Shown == "" && pic != "" {
			m.Shown, m.ShownFrom = pic, j.Name
		}
		m.Joined = append(m.Joined, j)
		also(j.Key, j.Name)
	}
	return m
}

// Mine returns the user's own pictures and notes for a Friends row.
func (a *App) mine(row index.Person) (Mine, error) {
	store := a.profilesStore()
	entries, warn, err := store.Entries()
	if err != nil {
		return Mine{}, err
	}
	locked, err := store.Locked()
	if err != nil {
		return Mine{}, err
	}
	m := mineOf(row, profiles.Derive(entries))
	m.Warn, m.Locked = warn, locked != ""
	return m, nil
}

// Pictures returns the picture each row shows, by row key, for the lists
// and the chat header: the row's own, else a joined row's. Rows without
// one are left out.
func (a *App) Pictures(rows []index.Person) map[string]string {
	out := map[string]string{}
	entries, _, err := a.profilesStore().Entries()
	if err != nil || len(entries) == 0 {
		return out
	}
	st := profiles.Derive(entries)
	if len(st.Picture) == 0 {
		return out
	}
	for _, row := range rows {
		if p := st.Picture[row.Key]; p != "" {
			out[row.Key] = p
			continue
		}
		for _, j := range rowKeys(row) {
			if p := st.Picture[j.Key]; p != "" {
				out[row.Key] = p
				break
			}
		}
	}
	return out
}

// friendRow finds a Friends row in every avatar's view, as the profile
// page names it.
func (a *App) friendRow(rowKey string) (index.Person, error) {
	lists, err := a.Lists("")
	if err != nil {
		return index.Person{}, err
	}
	row, ok := findRow(lists.Rows, rowKey)
	if !ok || row.Place != sorting.Friends {
		return index.Person{}, errNoProfile
	}
	return row, nil
}

func tooLong(what string, n, limit int) error {
	return &query.Error{Msg: what + " is too long: " + num(n) + " characters, and at most " + num(limit) + " fit. Nothing was saved, and your text is still in the box."}
}

// num writes a count with thousands commas ("4,000").
func num(n int) string {
	d := strconv.Itoa(n)
	var b strings.Builder
	for i := range d {
		if i > 0 && (len(d)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteByte(d[i])
	}
	return b.String()
}

// CleanNotes tidies what the user typed (spaces at the ends of each field
// taken off, Windows line ends made plain, empty and repeated tags left
// out) and refuses, in plain words, anything over the limits. Nothing is
// ever shortened.
func CleanNotes(n profiles.Notes) (profiles.Notes, error) {
	one := func(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n")) }
	out := profiles.Notes{Rezday: one(n.Rezday), Met: one(n.Met), Notes: one(n.Notes)}
	if c := len([]rune(out.Rezday)); c > MaxNoteField {
		return out, tooLong("The rezday", c, MaxNoteField)
	}
	if c := len([]rune(out.Met)); c > MaxNoteField {
		return out, tooLong("“How we met”", c, MaxNoteField)
	}
	if c := len([]rune(out.Notes)); c > MaxNotes {
		return out, tooLong("The notes", c, MaxNotes)
	}
	seen := map[string]bool{}
	for _, t := range n.Tags {
		t = strings.Join(strings.Fields(t), " ")
		if t == "" || seen[strings.ToLower(t)] {
			continue
		}
		if c := len([]rune(t)); c > MaxNoteField {
			return out, tooLong("A tag", c, MaxNoteField)
		}
		seen[strings.ToLower(t)] = true
		out.Tags = append(out.Tags, t)
	}
	if len(out.Tags) > MaxTags {
		return out, &query.Error{Msg: "A friend can have at most " + num(MaxTags) + " tags, and this has " + num(len(out.Tags)) + ". Remove some first. Nothing was saved."}
	}
	return out, nil
}

func sameNotes(a, b profiles.Notes) bool {
	if a.Rezday != b.Rezday || a.Met != b.Met || a.Notes != b.Notes || len(a.Tags) != len(b.Tags) {
		return false
	}
	for i := range a.Tags {
		if a.Tags[i] != b.Tags[i] {
			return false
		}
	}
	return true
}

// errNothingToRemove means the row has no picture of its own.
var errNothingToRemove = &query.Error{Msg: "This friend has no picture of their own to remove."}

// SaveNotes saves a friend's notes as one new entry. Saving what is
// already there adds nothing.
func (a *App) SaveNotes(rowKey string, n profiles.Notes, now time.Time) ([]profiles.Entry, error) {
	start := time.Now()
	n, err := CleanNotes(n)
	if err != nil {
		return nil, err
	}
	row, err := a.friendRow(rowKey)
	if err != nil {
		return nil, err
	}
	e := profiles.Entry{Kind: profiles.KindNotes, Key: row.Key, Name: row.Name, Notes: &n}
	same := false
	added, err := a.profilesStore().Add(now, func(st profiles.State, add []profiles.Entry) error {
		cur, had := st.Notes[row.Key]
		if had {
			add[0].From = profiles.KindNotes
		}
		if sameNotes(cur, n) || (!had && n.Empty()) {
			same = true
			return errSame
		}
		return nil
	}, e)
	if same {
		return []profiles.Entry{}, nil
	}
	if err != nil {
		return nil, err
	}
	// Counts and a time only: never the notes themselves.
	log.Printf("profiles: notes saved in %d ms (%d tags)", time.Since(start).Milliseconds(), len(n.Tags))
	return added, nil
}

var errSame = errors.New("same")

// SetPicture keeps a small copy of a picture file's bytes and makes it the
// friend's picture. The user's file is never kept, moved or changed.
func (a *App) SetPicture(rowKey string, src []byte, now time.Time) ([]profiles.Entry, error) {
	start := time.Now()
	row, err := a.friendRow(rowKey)
	if err != nil {
		return nil, err
	}
	store := a.profilesStore()
	if why, err := store.Locked(); err != nil {
		return nil, err
	} else if why != "" {
		return nil, profiles.ErrLocked{Why: why}
	}
	pic, err := profiles.Import(src)
	if err != nil {
		return nil, &query.Error{Msg: err.Error()}
	}
	if err := store.Keep(pic); err != nil {
		return nil, profiles.ErrLocked{Why: profiles.ErrUnwritable, Cause: fsretry.Why(err)}
	}
	e := profiles.Entry{Kind: profiles.KindPicture, Key: row.Key, Name: row.Name, Picture: pic.Name}
	same := false
	added, err := store.Add(now, func(st profiles.State, add []profiles.Entry) error {
		add[0].From = st.Picture[row.Key]
		if add[0].From == pic.Name {
			same = true
			return errSame
		}
		return nil
	}, e)
	if same {
		return []profiles.Entry{}, nil
	}
	if err != nil {
		return nil, err
	}
	log.Printf("profiles: picture kept in %d ms (%s, %d bytes from %d)", time.Since(start).Milliseconds(), pic.Format, len(pic.Data), len(src))
	return added, nil
}

// RemovePicture takes the friend's own picture away. The file stays in
// the pictures folder, so Undo brings it back.
func (a *App) RemovePicture(rowKey string, now time.Time) ([]profiles.Entry, error) {
	row, err := a.friendRow(rowKey)
	if err != nil {
		return nil, err
	}
	e := profiles.Entry{Kind: profiles.KindPicture, Key: row.Key, Name: row.Name}
	return a.profilesStore().Add(now, func(st profiles.State, add []profiles.Entry) error {
		add[0].From = st.Picture[row.Key]
		if add[0].From == "" {
			return errNothingToRemove
		}
		return nil
	}, e)
}

// UndoProfile undoes (or, redo true, redoes) one entry of profiles.json.
func (a *App) UndoProfile(id int, redo bool, now time.Time) ([]profiles.Entry, error) {
	kind := profiles.KindUndo
	if redo {
		kind = profiles.KindRedo
	}
	return a.profilesStore().Add(now, func(st profiles.State, _ []profiles.Entry) error {
		var err error
		if redo {
			err = st.CheckRedo(id)
		} else {
			err = st.CheckUndo(id)
		}
		if err != nil {
			return &query.Error{Msg: err.Error()}
		}
		return nil
	}, profiles.Entry{Kind: kind, Ref: id})
}

// profileHistory is profiles.json's saves for the Inbox Archive, in the
// same shape as sorting decisions (Store "profiles"). To says what the
// save did: "added", "changed", "cleared" or "removed".
func (a *App) profileHistory() ([]HistoryEntry, string, error) {
	entries, warn, err := a.profilesStore().Entries()
	if err != nil {
		return nil, "", err
	}
	st := profiles.Derive(entries)
	var out []HistoryEntry
	for _, e := range entries {
		if !profiles.IsDecision(e.Kind) {
			continue
		}
		what := "changed"
		switch {
		case e.Kind == profiles.KindPicture && e.Picture == "":
			what = "removed"
		case e.Kind == profiles.KindNotes && (e.Notes == nil || e.Notes.Empty()):
			what = "cleared"
		case e.From == "":
			what = "added"
		}
		out = append(out, HistoryEntry{
			Entry:   sorting.Entry{ID: e.ID, At: e.At, Kind: e.Kind, Key: e.Key, Name: e.Name, To: what, By: e.By, Where: e.Where},
			Store:   "profiles",
			Undone:  st.Undone[e.ID],
			Current: st.IsCurrent(e),
		})
	}
	return out, warn, nil
}
