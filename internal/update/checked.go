package update

import (
	"crypto/sha256"
	"encoding/binary"
	"hash"
	"slices"

	"keepsake/internal/archive"
	"keepsake/internal/parser"
)

// Checking a long log file that grew by a few lines (v1.2.7).
//
// Every line of a changed file is looked up in the index. For a log of a
// hundred thousand lines that is two hundred thousand lookups, every time
// somebody says something in that chat. So once a file's first lines were
// all found, how many and a checksum of them is noted in the index, and the
// next run only works out the checksum: when it is the same, those are the
// same lines at the same places, and each was found already. Anything else
// (a log that was cleared, changed, or is new) is looked up as always, a
// long one in one go.
//
// Nothing is noted about a line that was not found in the index itself, so
// a line this run archives is looked up on the next one.

// wholeFile is what a Known may also be able to do; the search index does.
type wholeFile interface {
	Checked(log string) (entries int, sum []byte, err error)
	SetChecked(log string, entries int, sum []byte) error
	PlacesIn(avatar, file string, from int) (map[int][]string, error)
}

// Looking up this many lines one at a time takes no time worth saving.
const checkOneByOne = 200

type checker struct {
	known  wholeFile // nil when Known can't, or the file is short
	log    string
	skip   int              // entries to pass over: found on an earlier run
	places map[int][]string // the others that are in the index, for a long file

	// The checksum of the first n entries, all of them found. It never
	// takes in the file's last one, which may still grow (a wrapped
	// message) and would change the checksum.
	sum  hash.Hash
	n    int
	last int
}

func newChecker(known Known, f sourceFile, info parser.FileInfo, entries []parser.Entry) (*checker, error) {
	w, ok := known.(wholeFile)
	if !ok || len(entries) <= checkOneByOne {
		return &checker{}, nil
	}
	c := &checker{known: w, log: archive.ReadKey(f.path), last: len(entries) - 1}
	n, want, err := w.Checked(c.log)
	if err != nil {
		return nil, err
	}
	c.restart(f)
	if n > 0 && n <= len(entries) {
		for _, e := range entries[:n] {
			c.write(archive.Fingerprint(f.avatar.Name, info, e), e.Line)
		}
		if slices.Equal(c.sum.Sum(nil), want) {
			c.skip, c.n = n, n
		} else {
			c.restart(f)
		}
	}
	if len(entries)-c.skip > checkOneByOne {
		rec := archive.LineRecord(f.avatar.Name, f.rel, info, entries[c.skip])
		if c.places, err = w.PlacesIn(rec.Avatar, rec.File, rec.Line); err != nil {
			return nil, err
		}
	}
	return c, nil
}

func (c *checker) restart(f sourceFile) {
	c.sum = sha256.New()
	c.sum.Write([]byte(f.key + "\x00")) // the avatar and the file's name
}

func (c *checker) write(fp string, line int) {
	c.sum.Write([]byte(fp))
	c.sum.Write(binary.LittleEndian.AppendUint64(nil, uint64(line)))
}

// found reports whether entry i is in the index, with this place. No means
// only that it has to be looked up.
func (c *checker) found(i int, r archive.Record) bool {
	if !slices.Contains(c.places[r.Line], r.FP) {
		return false
	}
	c.add(i, r)
	return true
}

// add notes that entry i was found in the index, with this place.
func (c *checker) add(i int, r archive.Record) {
	if c.known == nil || i != c.n || i >= c.last {
		return // one before it was not found, or it may still grow
	}
	c.write(r.FP, r.Line)
	c.n++
}

// save notes how far the file was found, when that is well past what was
// noted before: a few more lines are not worth writing for.
func (c *checker) save() error {
	if c.known == nil || c.n-c.skip <= checkOneByOne {
		return nil
	}
	return c.known.SetChecked(c.log, c.n, c.sum.Sum(nil))
}
