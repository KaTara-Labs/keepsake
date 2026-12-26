package archive

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"keepsake/internal/fsretry"
)

// notebooksDir is the folder inside the data location holding one notebook
// folder per computer.
const notebooksDir = "notebooks"

// MaxChunkRecords caps a chunk so one huge import does not become one huge
// file that a sync service has to upload in a single piece.
const MaxChunkRecords = 20000

var chunkName = regexp.MustCompile(`^chunk-(\d{6,})\.jsonl\.gz$`)

// Notebook is this computer's own folder in the data location.
type Notebook struct {
	DataDir  string // the shared data location
	Computer string // this computer's ID, which names the folder
}

// OpenNotebook makes sure this computer's notebook folder exists.
func OpenNotebook(dataDir, computer string) (*Notebook, error) {
	if err := os.MkdirAll(filepath.Join(dataDir, notebooksDir, computer), 0o755); err != nil {
		return nil, err
	}
	return &Notebook{DataDir: dataDir, Computer: computer}, nil
}

func (n *Notebook) dir() string { return filepath.Join(n.DataDir, notebooksDir, n.Computer) }

// Writer appends records to new chunk files in a notebook.
type Writer struct {
	nb    *Notebook
	next  int // number of the next chunk to create
	tmp   *os.File
	gz    *gzip.Writer
	enc   *json.Encoder
	sum   hash.Hash // SHA-256 of the bytes written to tmp
	size  int64     // bytes written to tmp
	count int
	sums  *Checksums
	Wrote []string // names of chunks completed so far
}

// NewWriter starts writing after the highest-numbered chunk already in the
// notebook. Nothing is written to disk until the first Add.
//
// A number the checksum list has recorded is never used again, even if its
// chunk has gone missing: a new chunk under the old name would hide the
// loss from the health check, and the search index, which knows chunks by
// name, would never read it. The same goes for numbers a tidy has used or
// set aside (see NextNumber).
func (n *Notebook) NewWriter() (*Writer, error) {
	next, err := n.NextNumber()
	if err != nil {
		return nil, err
	}
	sums, _ := LoadChecksums(n.DataDir, n.Computer) // a damaged list counts as empty
	return &Writer{nb: n, next: next, sums: sums}, nil
}

// countingWriter counts the bytes passed through to w.
type countingWriter struct {
	w io.Writer
	n *int64
}

func (c countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	*c.n += int64(n)
	return n, err
}

// Add appends one record, starting a new chunk when the current one is full.
func (w *Writer) Add(r Record) error {
	if w.tmp == nil {
		// The temporary name starts with a dot and lacks the chunk suffix,
		// so readers on other computers never pick up a half-written chunk.
		f, err := fsretry.CreateTemp(w.nb.dir(), ".writing-*.tmp")
		if err != nil {
			return err
		}
		w.sum, w.size = sha256.New(), 0
		w.tmp, w.gz = f, gzip.NewWriter(io.MultiWriter(countingWriter{f, &w.size}, w.sum))
		w.enc = json.NewEncoder(w.gz)
		w.enc.SetEscapeHTML(false)
	}
	if err := w.enc.Encode(r); err != nil {
		return err
	}
	w.count++
	if w.count >= MaxChunkRecords {
		return w.finish()
	}
	return nil
}

// Close completes the open chunk, if any.
func (w *Writer) Close() error { return w.finish() }

// Abort drops the open chunk, if any, without putting it in place: its
// temporary file is closed and removed (v0.20.0, a stopped import).
// Chunks already completed stay.
func (w *Writer) Abort() {
	if w.tmp == nil {
		return
	}
	tmp := w.tmp
	w.tmp = nil
	tmp.Close()
	os.Remove(tmp.Name())
	w.count = 0
}

// finish flushes the open chunk to disk and renames it into place.
func (w *Writer) finish() error {
	if w.tmp == nil {
		return nil
	}
	tmp := w.tmp
	w.tmp = nil
	err := errors.Join(w.gz.Close(), tmp.Sync(), tmp.Close())
	if err != nil {
		os.Remove(tmp.Name())
		return err
	}
	name := ChunkFile(w.next)
	if err := fsretry.Rename(tmp.Name(), filepath.Join(w.nb.dir(), name)); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	// The chunk is safely in place. Its checksum is saved now; if that
	// fails, the chunk is still fine and RecordOld adds the checksum on a
	// later update, after reading the chunk back, so the error is not
	// passed on.
	w.sums.Chunks[name] = ChunkSum{Size: w.size, SHA256: hex.EncodeToString(w.sum.Sum(nil)), Records: w.count}
	w.sums.Save(w.nb.DataDir)
	w.next++
	w.count = 0
	w.Wrote = append(w.Wrote, name)
	return nil
}

// Chunk names one chunk file in the data location.
type Chunk struct {
	Path string // slash-separated, relative to the data location
	Size int64
}

// ListChunks finds every completed chunk of every computer's notebook, in a
// stable order. After a tidy, a merged chunk takes the place of the chunks
// it holds, both in the list and in the order (see active), so the
// archive's records come out exactly as they did before.
func ListChunks(dataDir string) ([]Chunk, error) {
	computers, err := os.ReadDir(filepath.Join(dataDir, notebooksDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Chunk
	var keys []string
	for _, c := range computers {
		if !c.IsDir() {
			continue
		}
		chunks, k, err := active(dataDir, c.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, chunks...)
		keys = append(keys, k...)
	}
	sortChunks(out, keys)
	return out, nil
}

// ReadChunk decodes every record of a chunk and passes it to fn. A chunk that
// is still arriving from a sync service fails to decompress; the caller
// should skip it and try again on the next update rather than treat it as
// read.
func ReadChunk(dataDir string, c Chunk, fn func(Record) error) error {
	recs, err := ReadRecords(dataDir, c)
	if err != nil {
		return err
	}
	for _, r := range recs {
		if err := fn(r); err != nil {
			return err
		}
	}
	return nil
}

// ReadRecords decodes a whole chunk. The whole chunk is read before any
// record is returned, so a truncated chunk is rejected as a whole instead of
// being half applied. Knowing the number of records up front also lets a
// caller report progress inside the chunk.
func ReadRecords(dataDir string, c Chunk) ([]Record, error) {
	b, err := os.ReadFile(filepath.Join(dataDir, filepath.FromSlash(c.Path)))
	if errors.Is(err, os.ErrNotExist) {
		// A tidy may have set this chunk aside since the caller learnt its
		// name; it is the same file, only in another folder.
		if aside, aerr := os.ReadFile(setAsidePath(dataDir, c.Path)); aerr == nil {
			b, err = aside, nil
		}
	}
	if err != nil {
		return nil, err
	}
	recs, err := DecodeChunk(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", c.Path, err)
	}
	return recs, nil
}

// setAsidePath is where a tidy puts a chunk it retired: in SetAsideDir
// inside the same notebook folder.
func setAsidePath(dataDir, rel string) string {
	p := filepath.Join(dataDir, filepath.FromSlash(rel))
	return filepath.Join(filepath.Dir(p), SetAsideDir, filepath.Base(p))
}
