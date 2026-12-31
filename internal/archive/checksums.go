package archive

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"
)

// Names of the files a notebook folder holds besides its chunks. They are
// exported for the health check and the backup, which must know exactly
// which files belong to the archive.
const (
	NotebooksDir  = notebooksDir
	ManifestName  = manifestName
	ChecksumsName = "checksums.json"
	TempPrefix    = ".writing-" // a chunk or manifest still being written

	// SortingName holds the user's own sorting decisions (v0.11.1, see
	// internal/sorting): not chat lines, but the user's work, so it is
	// backed up with the archive and only Delete everything removes it.
	// Its last good copy is kept beside it with SortingBakSuffix, and a
	// damaged copy that was replaced with SortingDamagedSuffix.
	SortingName          = "sorting.json"
	SortingBakSuffix     = ".bak"
	SortingDamagedSuffix = ".damaged"

	// ProfilesName holds the user's own pictures and notes for friends
	// (v0.15.0, see internal/profiles), with the same two companion copies
	// as sorting.json. The pictures themselves are in PicturesDir beside
	// it, each named by the SHA-256 of its contents. Both are the user's
	// work: backed up with the archive, and only Delete everything
	// removes them.
	ProfilesName = "profiles.json"
	PicturesDir  = "pictures"

	// TravelName holds the Travel tab's trips (v0.19.0, see
	// internal/travel): Keepsake's own append-only copy of every
	// teleport Firestorm listed, plus the user's names, notes, pictures,
	// pins and hides for them, with the same two companion copies as
	// sorting.json. Its pictures share PicturesDir. The user's work, like
	// profiles.json: backed up with the archive, and only Delete
	// everything removes it.
	TravelName = "travel.json"

	// NamesName holds the names the user gave their avatars on this
	// computer (v1.2.0), as they are now: a copy of what
	// avatar-labels.json in the settings folder adds up to, so other
	// computers can show them too.
	NamesName = "avatar-names.json"
)

// IsSortingFile reports whether name is sorting.json or one of its two
// companion copies.
func IsSortingFile(name string) bool {
	return name == SortingName || name == SortingName+SortingBakSuffix || name == SortingName+SortingDamagedSuffix
}

// IsProfilesFile reports whether name is profiles.json or one of its two
// companion copies.
func IsProfilesFile(name string) bool {
	return name == ProfilesName || name == ProfilesName+SortingBakSuffix || name == ProfilesName+SortingDamagedSuffix
}

// IsTravelFile reports whether name is travel.json or one of its two
// companion copies.
func IsTravelFile(name string) bool {
	return name == TravelName || name == TravelName+SortingBakSuffix || name == TravelName+SortingDamagedSuffix
}

// IsList reports whether name is one of the small files a notebook folder
// holds beside its chunks: its lists and the user's own work, with their
// companion copies.
func IsList(name string) bool {
	return name == ManifestName || name == ChecksumsName || name == MergedName || name == NamesName ||
		IsSortingFile(name) || IsProfilesFile(name) || IsTravelFile(name)
}

// pictureName is a picture's file name: the SHA-256 of its contents in
// lower-case hex, then .png or .jpg.
var pictureName = regexp.MustCompile(`^([0-9a-f]{64})\.(png|jpg)$`)

// PictureSum returns the SHA-256 a picture's file name promises, and
// whether name is a picture's name at all.
func PictureSum(name string) (string, bool) {
	m := pictureName.FindStringSubmatch(name)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// IsChunk reports whether name is a completed chunk file's name.
func IsChunk(name string) bool { return chunkName.MatchString(name) }

// ChunkNumber returns the number in a chunk file's name.
func ChunkNumber(name string) (int, bool) {
	m := chunkName.FindStringSubmatch(name)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	return n, err == nil
}

// ChunkFile is the file name of chunk number n.
func ChunkFile(n int) string { return fmt.Sprintf("chunk-%06d.jsonl.gz", n) }

// ChunkSum is what a notebook remembers about one of its chunks, so damage
// can be found later: the exact size, the SHA-256 of the whole file and how
// many records it holds.
type ChunkSum struct {
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
	Records int    `json:"records"`
}

// Checksums is a notebook's list of its own chunks' checksums (added in
// v0.8.0), kept in checksums.json beside the chunks.
//
// It is a separate file on purpose: chunks and their records are never
// rewritten, so the archive format and every fingerprint stay exactly as
// they were, and older versions simply ignore the extra file. Like the
// manifest, only the computer that owns the notebook writes it. Chunks
// written before v0.8.0 are added once by RecordOld, and only after they
// have been read back in full without an error, so a chunk that was
// already damaged is never given a checksum that would call it intact.
type Checksums struct {
	Computer string              `json:"computer"`
	Updated  time.Time           `json:"updated"`
	Chunks   map[string]ChunkSum `json:"chunks"` // key: chunk file name
}

// ErrChecksumsDamaged means a checksums.json exists but cannot be read.
var ErrChecksumsDamaged = errors.New("the checksum list is damaged")

// LoadChecksums reads a notebook's checksum list. A missing list (every
// notebook from before v0.8.0) is empty. A damaged one comes back empty
// with ErrChecksumsDamaged; the next save writes a fresh one, which
// RecordOld fills again from the chunks themselves.
func LoadChecksums(dataDir, computer string) (*Checksums, error) {
	c := &Checksums{Computer: computer, Chunks: map[string]ChunkSum{}}
	b, err := os.ReadFile(filepath.Join(dataDir, notebooksDir, computer, ChecksumsName))
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	var got Checksums
	if json.Unmarshal(b, &got) != nil {
		return c, ErrChecksumsDamaged
	}
	for k, v := range got.Chunks {
		c.Chunks[k] = v
	}
	c.Updated = got.Updated
	return c, nil
}

// Save writes the checksum list atomically.
func (c *Checksums) Save(dataDir string) error {
	c.Updated = time.Now().UTC()
	b, err := json.MarshalIndent(c, "", " ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(dataDir, notebooksDir, c.Computer, ChecksumsName), b)
}

// Highest returns the highest chunk number the list has ever recorded.
func (c *Checksums) Highest() int {
	top := 0
	for name := range c.Chunks {
		if n, ok := ChunkNumber(name); ok && n > top {
			top = n
		}
	}
	return top
}

// SumBytes returns the checksum of a chunk file's bytes.
func SumBytes(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// DecodeChunk decodes a whole chunk held in memory: the gzip layer, whose
// own CRC-32 catches damage, and every record. It is what ReadRecords
// does, for callers that also need the file's bytes (to hash them).
func DecodeChunk(b []byte) ([]Record, error) { return decode(bytes.NewReader(b)) }

func decode(r io.Reader) ([]Record, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, err
	}
	var recs []Record
	dec := json.NewDecoder(gz)
	for {
		var rec Record
		err := dec.Decode(&rec)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		recs = append(recs, rec)
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return recs, nil
}

// Unrecorded lists this notebook's chunks that have no checksum yet, in
// order. It reads only the folder listing and the checksum list.
func (n *Notebook) Unrecorded() ([]string, error) {
	sums, _ := LoadChecksums(n.DataDir, n.Computer) // a damaged list counts as empty
	entries, err := os.ReadDir(n.dir())
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if IsChunk(e.Name()) {
			if _, ok := sums.Chunks[e.Name()]; !ok {
				out = append(out, e.Name())
			}
		}
	}
	return out, nil
}

// RecordOld adds checksums for this notebook's chunks that have none: the
// ones written before v0.8.0, or any whose checksum could not be saved when
// it was written. Each chunk is read in full and decoded first; one that
// does not decode is left without a checksum (and named in bad), so it is
// never vouched for. Nothing but checksums.json is written. It stops early
// when ctx ends, keeping what it has recorded so far.
//
// done is called after each chunk with how many of the list are done. bad
// names the chunks that could not be read.
func (n *Notebook) RecordOld(ctx context.Context, names []string, done func(int)) (recorded int, bad []string, err error) {
	sums, _ := LoadChecksums(n.DataDir, n.Computer)
	for i, name := range names {
		if ctx.Err() != nil {
			break
		}
		if _, ok := sums.Chunks[name]; ok {
			continue
		}
		b, rerr := os.ReadFile(filepath.Join(n.dir(), name))
		var recs []Record
		if rerr == nil {
			recs, rerr = DecodeChunk(b)
		}
		if rerr != nil {
			bad = append(bad, name)
		} else {
			sums.Chunks[name] = ChunkSum{Size: int64(len(b)), SHA256: SumBytes(b), Records: len(recs)}
			recorded++
		}
		if done != nil {
			done(i + 1)
		}
	}
	if recorded > 0 {
		err = sums.Save(n.DataDir)
	}
	return recorded, bad, err
}
