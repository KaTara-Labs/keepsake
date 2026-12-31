package archive

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"

	"keepsake/internal/fsretry"
)

// Tidying the archive (v0.9.0) merges many small chunks of one notebook
// into a few larger ones. It never edits or deletes a chunk: the merged
// chunk is a new file with a new number, and the small ones are moved aside
// into SetAsideDir once the merged one has been checked. What was merged
// into what is written to MergedName, a file of its own beside the chunks.
//
// MergedName is a separate file, rather than more fields in manifest.json
// or checksums.json, on purpose: those two are rewritten by every update
// (and by older versions of Keepsake, which would drop fields they do not
// know), while this one is written only by a tidy. So the record of a tidy
// can never be lost to an update that happened to be running, or to an
// older Keepsake opened on this computer. checksums.json still gains the
// merged chunk's checksum in the usual way, and keeps the old chunks'
// entries, so their numbers are never used again.

// Names of the tidy's files in a notebook folder.
const (
	MergedName  = "merged.json"
	SetAsideDir = "merged-originals"
)

// Merge is one merged chunk: which chunks it holds, in order, and whether
// it has been checked. A merge is written down before its chunk exists
// (Verified false), so that a tidy cut short is recognised and either
// finished or forgotten by the next one. Only a verified merge retires
// its sources.
type Merge struct {
	Sources  []string  `json:"sources"` // chunk file names, in the order their records appear
	Records  int       `json:"records"`
	Size     int64     `json:"size,omitempty"`   // of the merged chunk, once written
	SHA256   string    `json:"sha256,omitempty"` // of the merged chunk, once written
	Started  time.Time `json:"started"`
	Verified time.Time `json:"verified,omitempty"` // zero until the merged chunk was read back and matched its sources
}

// Done reports whether the merge was checked and so retires its sources.
func (m Merge) Done() bool { return !m.Verified.IsZero() }

// Retired is a chunk whose records are now in a merged chunk.
type Retired struct {
	Into    string `json:"into"`    // the merged chunk's file name
	First   int    `json:"first"`   // position in Into of this chunk's first record
	Records int    `json:"records"` // how many records it holds
}

// Merged is a notebook's record of its tidies, kept in merged.json. Like
// the other files in a notebook, only the computer that owns it writes it.
type Merged struct {
	Computer string             `json:"computer"`
	LastTidy time.Time          `json:"lastTidy,omitempty"` // when a tidy last merged something
	Merges   map[string]Merge   `json:"merges"`             // key: merged chunk file name
	Retired  map[string]Retired `json:"retired"`            // key: retired chunk file name
}

// ErrMergedDamaged means a merged.json exists but cannot be read.
var ErrMergedDamaged = errors.New("the list of merged files is damaged")

// LoadMerged reads a notebook's merged.json. A missing file (a notebook
// never tidied) is empty. A damaged one comes back empty with
// ErrMergedDamaged: then nothing counts as retired, every chunk on disk is
// read as it is, and duplicates are dropped by fingerprint, so no line is
// lost or counted twice.
func LoadMerged(dataDir, computer string) (*Merged, error) {
	m := &Merged{Computer: computer, Merges: map[string]Merge{}, Retired: map[string]Retired{}}
	b, err := os.ReadFile(filepath.Join(dataDir, notebooksDir, computer, MergedName))
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return m, err
	}
	var got Merged
	if json.Unmarshal(b, &got) != nil {
		return m, ErrMergedDamaged
	}
	m.LastTidy = got.LastTidy
	for k, v := range got.Merges {
		m.Merges[k] = v
	}
	for k, v := range got.Retired {
		m.Retired[k] = v
	}
	return m, nil
}

// Save writes merged.json atomically.
func (m *Merged) Save(dataDir string) error {
	b, err := json.MarshalIndent(m, "", " ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(dataDir, notebooksDir, m.Computer, MergedName), b)
}

// RetiredBy reports whether name was retired by a verified merge, and
// into which chunk.
func (m *Merged) RetiredBy(name string) (Retired, bool) {
	r, ok := m.Retired[name]
	if !ok {
		return r, false
	}
	return r, m.Merges[r.Into].Done()
}

// Highest returns the highest chunk number the record mentions, so a new
// chunk never takes a number a tidy has used or reserved.
func (m *Merged) Highest() int {
	top := 0
	for name, mg := range m.Merges {
		for _, n := range append([]string{name}, mg.Sources...) {
			if v, ok := ChunkNumber(n); ok && v > top {
				top = v
			}
		}
	}
	return top
}

// active works out a notebook's chunks as the archive sees them: the
// chunks in the folder, less those a verified merge retired while the
// merged chunk is there, plus any set-aside chunk whose merged chunk has
// gone missing (so its lines are still read). Each comes with the name it
// sorts by: a merged chunk sorts where its first source was, so the
// records of the archive are read in the same order after a tidy as
// before it, and a rebuilt index comes out the same.
func active(dataDir, computer string) ([]Chunk, []string, error) {
	dir := filepath.Join(dataDir, notebooksDir, computer)
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	merged, _ := LoadMerged(dataDir, computer) // a damaged record retires nothing
	top := map[string]int64{}
	for _, f := range files {
		if !chunkName.MatchString(f.Name()) {
			continue
		}
		info, err := f.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue // removed or still syncing; try again next update
		}
		top[f.Name()] = info.Size()
	}
	rel := func(name string) string { return notebooksDir + "/" + computer + "/" + name }
	var out []Chunk
	var keys []string
	for name, size := range top {
		if r, ok := merged.RetiredBy(name); ok {
			if _, there := top[r.Into]; there {
				continue
			}
		}
		key := name
		if mg, ok := merged.Merges[name]; ok && mg.Done() && len(mg.Sources) > 0 {
			key = mg.Sources[0]
		}
		out = append(out, Chunk{Path: rel(name), Size: size})
		keys = append(keys, rel(key))
	}
	// A merged chunk that has gone missing: read its sources from where
	// the tidy put them, rather than lose their lines from search.
	for name, r := range merged.Retired {
		if _, there := top[name]; there || !merged.Merges[r.Into].Done() {
			continue
		}
		if _, there := top[r.Into]; there {
			continue
		}
		info, err := os.Stat(filepath.Join(dir, SetAsideDir, name))
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		out = append(out, Chunk{Path: rel(name), Size: info.Size()})
		keys = append(keys, rel(name))
	}
	return out, keys, nil
}

// ActiveChunks lists one notebook's chunks as the archive reads them (see
// active): each chunk's name and the file that holds it now, by name.
func ActiveChunks(dataDir, computer string) (map[string]string, error) {
	chunks, _, err := active(dataDir, computer)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, c := range chunks {
		path := filepath.Join(dataDir, filepath.FromSlash(c.Path))
		if _, err := os.Stat(path); err != nil {
			path = setAsidePath(dataDir, c.Path)
		}
		out[filepath.Base(path)] = path
	}
	return out, nil
}

// sortChunks orders chunks by their sort keys, then by path.
func sortChunks(chunks []Chunk, keys []string) {
	idx := make([]int, len(chunks))
	for i := range idx {
		idx[i] = i
	}
	sort.Slice(idx, func(a, b int) bool {
		i, j := idx[a], idx[b]
		if keys[i] != keys[j] {
			return keys[i] < keys[j]
		}
		return chunks[i].Path < chunks[j].Path
	})
	sorted := make([]Chunk, len(chunks))
	for k, i := range idx {
		sorted[k] = chunks[i]
	}
	copy(chunks, sorted)
}

// Retirement says that the records of one chunk, From, are now in Into
// starting at record First. Both are paths relative to the data location.
type Retirement struct {
	From, Into string
	First      int
}

// Retirements lists every verified merge of every computer's notebook, so
// the search index can point lines at the merged chunk instead of the
// retired one.
func Retirements(dataDir string) []Retirement {
	computers, _ := os.ReadDir(filepath.Join(dataDir, notebooksDir))
	var out []Retirement
	for _, c := range computers {
		if !c.IsDir() {
			continue
		}
		m, _ := LoadMerged(dataDir, c.Name())
		rel := func(name string) string { return notebooksDir + "/" + c.Name() + "/" + name }
		for name, r := range m.Retired {
			if m.Merges[r.Into].Done() {
				out = append(out, Retirement{From: rel(name), Into: rel(r.Into), First: r.First})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].From < out[j].From })
	return out
}

// Dir is this notebook's folder.
func (n *Notebook) Dir() string { return n.dir() }

// Raw reads a chunk of this notebook and returns its file bytes and its
// uncompressed contents (one JSON record per line), after checking that
// every record decodes. A tidy copies the uncompressed bytes as they are,
// so a merged chunk holds exactly the same records, byte for byte.
func (n *Notebook) Raw(name string) (file, plain []byte, records int, err error) {
	return n.ReadFile(name)
}

// unpack uncompresses a chunk file and checks that it holds whole records
// that all decode, one per line.
func unpack(file []byte) ([]byte, int, error) {
	gz, err := gzip.NewReader(bytes.NewReader(file))
	if err != nil {
		return nil, 0, err
	}
	plain, err := io.ReadAll(gz)
	if err == nil {
		err = gz.Close()
	}
	if err != nil {
		return nil, 0, err
	}
	recs, err := decode(bytes.NewReader(file))
	if err != nil {
		return nil, 0, err
	}
	if len(plain) > 0 && plain[len(plain)-1] != '\n' {
		return nil, 0, errors.New("the last record is not complete")
	}
	if bytes.Count(plain, []byte{'\n'}) != len(recs) {
		return nil, 0, errors.New("records and lines do not match")
	}
	return plain, len(recs), nil
}

// WriteTemp writes a chunk with exactly the given uncompressed contents
// to a temporary file in the notebook folder, flushed to disk. The
// temporary name is one no reader takes for a chunk, so the file is not
// part of the archive until Place gives it its real name; the caller can
// read it back and check it first.
func (n *Notebook) WriteTemp(plain []byte) (string, ChunkSum, error) {
	f, err := fsretry.CreateTemp(n.dir(), TempPrefix+"*.tmp")
	if err != nil {
		return "", ChunkSum{}, err
	}
	sum := sha256.New()
	var size int64
	gz := gzip.NewWriter(io.MultiWriter(countingWriter{f, &size}, sum))
	_, err = gz.Write(plain)
	if err = errors.Join(err, gz.Close(), f.Sync(), f.Close()); err != nil {
		os.Remove(f.Name())
		return "", ChunkSum{}, err
	}
	return f.Name(), ChunkSum{Size: size, SHA256: hex.EncodeToString(sum.Sum(nil)), Records: bytes.Count(plain, []byte{'\n'})}, nil
}

// Place gives a file written by WriteTemp its chunk name. It refuses a
// name that is already taken, so it can never replace a chunk.
func (n *Notebook) Place(tmp, name string) error {
	if !IsChunk(name) {
		return fmt.Errorf("%s is not a chunk name", name)
	}
	final := filepath.Join(n.dir(), name)
	if _, err := os.Lstat(final); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s already exists", name)
	}
	return fsretry.Rename(tmp, final)
}

// ReadFile reads a file in this notebook folder, or a temporary one
// written by WriteTemp (an absolute path), and returns its bytes, its
// uncompressed contents and its record count, as Raw does.
func (n *Notebook) ReadFile(path string) (file, plain []byte, records int, err error) {
	if !filepath.IsAbs(path) {
		path = filepath.Join(n.dir(), path)
	}
	file, err = os.ReadFile(path)
	if err != nil {
		return nil, nil, 0, err
	}
	plain, records, err = unpack(file)
	if err != nil {
		return nil, nil, 0, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return file, plain, records, nil
}

// NextNumber is the number a new chunk of this notebook should take: one
// past every number the folder, the set-aside folder, the checksum list
// and the tidy record have ever held.
func (n *Notebook) NextNumber() (int, error) {
	entries, err := os.ReadDir(n.dir())
	if err != nil {
		return 0, err
	}
	sums, _ := LoadChecksums(n.DataDir, n.Computer) // a damaged list counts as empty
	merged, _ := LoadMerged(n.DataDir, n.Computer)
	last := max(sums.Highest(), merged.Highest())
	aside, _ := os.ReadDir(filepath.Join(n.dir(), SetAsideDir))
	for _, e := range append(entries, aside...) {
		if v, ok := ChunkNumber(e.Name()); ok && v > last {
			last = v
		}
	}
	return last + 1, nil
}
