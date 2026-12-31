// Package joined reads the user's own changes (sorting decisions, notes and
// pictures, trip changes) from every computer's notebook in the archive and
// puts them in one order (v1.2.0).
//
// Each computer still writes only its own file. What is shown is worked out
// from all of them together: the newest change wins, whichever computer it
// was made on. Until v1.2.0 each computer showed only its own changes.
//
// Each file numbers its entries from 1, so the numbers of two files clash.
// This computer's entries keep their numbers; another computer's get a
// number made from its ID and theirs (Slots.ID), which is the same every
// time and still fits a number in the page. A saved entry that points at
// another computer's entry (an undo of it, say) names that computer and the
// number in its file (Ref), never the made-up number.
package joined

import (
	"hash/fnv"
	"os"
	"path/filepath"
	"sort"
	"time"

	"keepsake/internal/archive"
)

// Ref names an entry in another computer's file.
type Ref struct {
	Computer string `json:"in"`
	ID       int    `json:"id"`
}

// slotBits is the room for an entry's own number in a made-up one. Slot
// numbers have 31 bits, so all of it stays below 2^52, which the page's
// numbers hold exactly.
const slotBits = 20

// IsOther reports whether id is another computer's entry.
func IsOther(id int) bool { return id >= 1<<slotBits }

// Slots gives each other computer's entries their numbers.
type Slots struct {
	own  string
	slot map[string]int
	name map[int]string
}

// NewSlots makes the numbers for these computers' entries, seen from own.
func NewSlots(own string, computers []string) Slots {
	s := Slots{own: own, slot: map[string]int{}, name: map[int]string{}}
	list := append([]string(nil), computers...)
	sort.Strings(list)
	for _, c := range list {
		if _, ok := s.slot[c]; ok || c == own {
			continue
		}
		h := fnv.New32a()
		h.Write([]byte(c))
		n := int(h.Sum32()>>1) | 1
		for s.name[n] != "" {
			n++
		}
		s.slot[c], s.name[n] = n, c
	}
	return s
}

// ID is the number entry id of computer has here, 0 for a computer that has
// no file here.
func (s Slots) ID(computer string, id int) int {
	if computer == s.own {
		return id
	}
	n, ok := s.slot[computer]
	if !ok || id <= 0 || id >= 1<<slotBits {
		return 0
	}
	return n<<slotBits | id
}

// Split is the reverse of ID: whose entry id is, and its number there.
func (s Slots) Split(id int) (Ref, bool) {
	if !IsOther(id) {
		return Ref{Computer: s.own, ID: id}, id > 0
	}
	c, ok := s.name[id>>slotBits]
	return Ref{Computer: c, ID: id & (1<<slotBits - 1)}, ok
}

// NextID is the number this computer's next entry gets, given the numbers
// of every entry shown.
func NextID(ids []int) int {
	top := 0
	for _, id := range ids {
		if !IsOther(id) && id > top {
			top = id
		}
	}
	return top + 1
}

// Book is one computer's entries, in the order its file holds them.
type Book[E any] struct {
	Computer string
	Name     string // the computer's name, for the page
	Entries  []E
}

// Merge puts the entries of every book in one order: by when they were
// made, and never out of the order of their own file, whatever the
// computer's clock did meanwhile. when gives an entry's time (its Order if
// it has one). It returns the order and the latest time of another
// computer's entry.
func Merge[E any](own string, books []Book[E], when func(E) time.Time) (out []E, latestOther time.Time) {
	type item struct {
		e    E
		at   time.Time
		book int
		i    int
	}
	var all []item
	list := append([]Book[E](nil), books...)
	sort.SliceStable(list, func(i, j int) bool { return list[i].Computer < list[j].Computer })
	for b, book := range list {
		var last time.Time
		for i, e := range book.Entries {
			if t := when(e); t.After(last) {
				last = t
			}
			all = append(all, item{e, last, b, i})
		}
		if book.Computer != own && last.After(latestOther) {
			latestOther = last
		}
	}
	sort.Slice(all, func(i, j int) bool {
		a, b := all[i], all[j]
		switch {
		case !a.at.Equal(b.at):
			return a.at.Before(b.at)
		case a.book != b.book:
			return a.book < b.book
		}
		return a.i < b.i
	})
	out = make([]E, 0, len(all))
	for _, it := range all {
		out = append(out, it.e)
	}
	return out, latestOther
}

// Order is the time a new entry is put in order by when its own time would
// not do: another computer whose clock runs ahead has a later entry, and a
// choice made now must count as the newest. nil when now is fine.
func Order(now, latestOther time.Time) *time.Time {
	if now.After(latestOther) {
		return nil
	}
	t := latestOther.Add(time.Second)
	return &t
}

// Others reads one kind of file from every other computer's notebook. A
// file is read again only when its size or time changed. One that cannot
// be read now (half copied, damaged) counts as it was last time, else as
// its last good copy (.bak), else not at all; it is tried again next time.
type Others[E any] struct {
	DataDir, Own, File string
	Read               func(path string) ([]E, error)

	last map[string]other[E]
}

type other[E any] struct {
	size int64
	mod  time.Time
	book Book[E]
}

// Books returns the other computers' entries, by computer, and whether
// anything is different from last time. Imports are not computers.
func (o *Others[E]) Books() (books []Book[E], changed bool) {
	root := filepath.Join(o.DataDir, archive.NotebooksDir)
	dirs, err := os.ReadDir(root)
	next := map[string]other[E]{}
	if err != nil {
		dirs = nil
	}
	for _, d := range dirs {
		id := d.Name()
		if !d.IsDir() || id == o.Own || archive.IsImport(id) {
			continue
		}
		path := filepath.Join(root, id, o.File)
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		had, ok := o.last[id]
		if ok && had.size == info.Size() && had.mod.Equal(info.ModTime()) {
			next[id] = had
			continue
		}
		now := other[E]{size: info.Size(), mod: info.ModTime(), book: Book[E]{Computer: id, Name: archive.NameOf(o.DataDir, id)}}
		if now.book.Entries, err = o.Read(path); err != nil {
			if ok {
				next[id] = had
				continue
			}
			if now.book.Entries, err = o.Read(path + archive.SortingBakSuffix); err != nil {
				continue
			}
			now.size = -1 // looked at again next time
		}
		next[id] = now
		changed = true
	}
	changed = changed || len(next) != len(o.last)
	o.last = next
	for _, b := range next {
		books = append(books, b.book)
	}
	sort.Slice(books, func(i, j int) bool { return books[i].Computer < books[j].Computer })
	return books, changed
}
