package index

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/parser"
)

// Opening the index only to look (v1.2.4), for the debug report: its own
// handle with its own empty caches, so what it times is what the page
// waits for, and so nothing it does can change the index.

var (
	// ErrNoIndex means there is no search index to look at yet.
	ErrNoIndex = errors.New("there is no search index yet. Open Keepsake once and let it read your chats, then try again")
	// ErrOtherIndex means another version of Keepsake made the index.
	// Open would rebuild it; a look never does.
	ErrOtherIndex = errors.New("the search index was made by another version of Keepsake. Open this version once, wait until it has finished, then try again")
	// ErrUnsavedIndex means Keepsake did not close properly: part of the
	// index is still in its side file, and folding that in would change it.
	ErrUnsavedIndex = errors.New("Keepsake was not closed properly last time. Open it once and close it again, then try again")
)

// OpenReadOnly opens the index at path for reading only. It never makes,
// rebuilds or changes one. live says that this program has the index open
// already, with its side files; without it nothing may be using the index,
// and SQLite is told that the file cannot change, so it makes no side files.
func OpenReadOnly(path string, live bool) (*Index, error) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil, ErrNoIndex
	} else if err != nil {
		return nil, err
	}
	if !live {
		if fi, err := os.Stat(path + "-wal"); err == nil && fi.Size() > 0 {
			return nil, ErrUnsavedIndex
		}
	}
	db, err := openToRead(path, live)
	if err != nil {
		return nil, err
	}
	made, err := madeBy(db)
	if err == nil && !made.Usable {
		err = ErrOtherIndex
	}
	kept := namesWhole
	if err == nil && made.Age == AgeOlder {
		kept, err = lookAtNames(db)
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Index{db: db, path: path, dirty: true, gen: gens.Add(1), Older: made.Age == AgeOlder, keptNames: kept}, nil
}

// openToRead opens an index file for reading only. live is as in
// OpenReadOnly.
func openToRead(path string, live bool) (*sql.DB, error) {
	mode := "mode=ro"
	if !live {
		mode += "&immutable=1"
	}
	name := strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23").Replace(filepath.ToSlash(path))
	return sql.Open("sqlite", "file:"+name+"?"+mode+"&_pragma=query_only(1)&_pragma=busy_timeout(10000)")
}

// CloseReadOnly closes an index from OpenReadOnly, without the saving that
// Close does.
func (ix *Index) CloseReadOnly() error { return ix.db.Close() }

// NewChunks counts the archive's chunk files and those of them the index
// has not read: what Sync looks at first, without reading any.
func (ix *Index) NewChunks(dataDir string) (all, unread int, err error) {
	chunks, err := archive.ListChunks(dataDir)
	if err != nil {
		return 0, 0, err
	}
	for _, c := range chunks {
		var n int
		err := ix.db.QueryRow(`SELECT 1 FROM chunks WHERE path=?`, c.Path).Scan(&n)
		if errors.Is(err, sql.ErrNoRows) {
			unread++
		} else if err != nil {
			return 0, 0, err
		}
	}
	return len(chunks), unread, nil
}

// SelfTotal is how the user's own dated lines in one avatar's private
// chats were found, in counts. It names nobody.
type SelfTotal struct {
	Hidden  bool // the avatar is turned off in Settings
	Account bool // its log folder is named with a key
	Lines   int  // every line of the avatar's, in any chat
	Private int  // its private chats

	Given, Folder, Also, Word int // see SelfInfo
	// Other are lines by somebody who is neither the user nor the friend.
	Other int
	// Unsure is how many of its private chats have messages and none found
	// to be the user's.
	Unsure int
}

// SelfTotals works that out for every avatar, most lines first. hidden are
// the avatars turned off.
func (ix *Index) SelfTotals(hidden []string) ([]SelfTotal, error) {
	t, err := ix.talk()
	if err != nil {
		return nil, err
	}
	totals, err := ix.chatTotals()
	if err != nil {
		return nil, err
	}
	off := keySet(hidden)
	at := map[string]*SelfTotal{}
	var order []*SelfTotal // as first met, so equal ones always come in the same order
	for _, c := range totals {
		s := at[c.avatarKey]
		if s == nil {
			s = &SelfTotal{Hidden: off[c.avatarKey], Account: parser.IsAccountKey(c.avatar)}
			at[c.avatarKey] = s
			order = append(order, s)
		}
		s.Lines += c.lines
		if c.typ != "im" {
			continue
		}
		s.Private++
		cv := t.cover[c.id]
		s.Given += cv[selfGiven]
		s.Folder += cv[selfFolder]
		s.Also += cv[selfAlso]
		s.Word += cv[selfWord]
		s.Other += cv[selfOther]
		them := 0
		for _, d := range t.days[c.id] {
			them += d.them
		}
		if them > 0 && ownLines(cv) == 0 {
			s.Unsure++
		}
	}
	out := make([]SelfTotal, 0, len(order))
	for _, s := range order {
		out = append(out, *s)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Lines > out[j].Lines })
	return out, nil
}

// Whose says whose line one in the avatar's private chat with partner is:
// the user's, the partner's, or neither as far as Keepsake can tell.
func (s Self) Whose(speaker, partner string) (you, them bool) {
	if s.InIM(speaker, partner) != "" {
		return true, false
	}
	return false, isPartner(speaker, partner)
}

// ProfileTook says where the time of one Profile went, for the debug
// report.
type ProfileTook struct {
	Talk   time.Duration // loading every chat's talk rows, 0 when they were kept
	Totals time.Duration // counting every chat's lines, 0 when they were kept
	Own    time.Duration // the friend's own numbers
	Others time.Duration // every other friend's, for the rank and the coverage of all
}
