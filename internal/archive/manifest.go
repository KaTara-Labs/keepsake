package archive

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"keepsake/internal/fsretry"
	"keepsake/internal/textnorm"
)

const manifestName = "manifest.json"

// FileState is what we remember about a source log file: only its size and
// modification time. Comparing these is enough to know whether a file needs
// reading again, and getting them never opens the file, so an online-only
// cloud placeholder is not downloaded just to be checked.
type FileState struct {
	Size    int64 `json:"size"`
	ModTime int64 `json:"mtime"` // Unix seconds
}

// StateOf builds a FileState from a directory listing.
//
// Times are kept to whole seconds because sync services and file systems
// round them differently; finer precision would make an unchanged file look
// changed on another computer and cost a needless re-read.
func StateOf(info os.FileInfo) FileState {
	return FileState{Size: info.Size(), ModTime: info.ModTime().Unix()}
}

// Manifest is one computer's record of the source files it has archived.
// Like chunks, each computer writes only its own manifest; the shared view
// is the union of everyone's.
type Manifest struct {
	Computer string               `json:"computer"`
	Name     string               `json:"name"` // friendly computer name for the Settings table
	Updated  time.Time            `json:"updated"`
	Files    map[string]FileState `json:"files"` // key: SourceKey(avatar, file)

	// Reads says how far this computer has read each log file and what that
	// part looked like, keyed by ReadKey(full path). It is this computer's
	// own business: other computers have their own copies of the logs at
	// their own paths. Added in v0.5.1; older manifests simply lack it.
	Reads map[string]ReadMark `json:"reads,omitempty"`

	// App is the version of Keepsake that last saved this manifest (added
	// in v0.9.0). Older versions leave it out, and drop it when they save,
	// so a manifest without it was saved by an older Keepsake. A tidy uses
	// it to warn when another computer may still run one (see
	// OtherVersions).
	App string `json:"app,omitempty"`

	// Import is set only in an import's notebook (v0.20.0, see
	// imports.go): when it was made and what it holds. Older versions
	// never save another computer's manifest, so they never drop it.
	Import *ImportInfo `json:"import,omitempty"`
}

// ReadMark is how far this computer read a log file last time: the part
// that was archived. A later read checks that part is unchanged, which tells
// a file that only grew at the end (every chat log) from one rewritten in
// place (Firestorm's own lists, or a file replaced by something else).
type ReadMark struct {
	Bytes int64  `json:"n"`            // bytes archived, ending at the end of a line, except a file that stayed unfinished
	Lines int    `json:"l"`            // physical lines in those bytes
	Hash  string `json:"h"`            // HashPrefix of those bytes
	Rewr  int    `json:"rw,omitempty"` // how many updates in a row found the archived part changed
}

// HashPrefix fingerprints the archived part of a log file for ReadMark.
func HashPrefix(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:16])
}

// ReadKey names a log file on this computer for Manifest.Reads.
func ReadKey(path string) string { return textnorm.Key(filepath.Clean(path)) }

// Manifests is the union of every computer's manifest, plus this computer's
// own, which is the only one that gets saved.
type Manifests struct {
	Own  *Manifest
	seen map[string]map[FileState]bool
}

// SourceKey names a source file the same way on every computer: by avatar
// folder and file name, ignoring case and accent encoding, and never by its
// full path, which differs between computers.
func SourceKey(avatarKey, fileKey string) string { return avatarKey + "/" + fileKey }

// LoadManifests reads every computer's manifest. A manifest that is missing
// or mid-sync is skipped; the only cost is re-reading some files, which the
// fingerprint check makes harmless.
func LoadManifests(dataDir, computer, name string) (*Manifests, error) {
	ms := &Manifests{
		Own:  &Manifest{Computer: computer, Name: name, Files: map[string]FileState{}, Reads: map[string]ReadMark{}},
		seen: map[string]map[FileState]bool{},
	}
	dirs, err := os.ReadDir(filepath.Join(dataDir, notebooksDir))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dataDir, notebooksDir, d.Name(), manifestName))
		if err != nil {
			continue
		}
		var m Manifest
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		if d.Name() == computer {
			for k, v := range m.Files {
				ms.Own.Files[k] = v
			}
			for k, v := range m.Reads {
				ms.Own.Reads[k] = v
			}
		}
		for k, v := range m.Files {
			ms.mark(k, v)
		}
	}
	return ms, nil
}

// Seen reports whether any computer has already archived this exact version
// of the file.
func (ms *Manifests) Seen(key string, st FileState) bool { return ms.seen[key][st] }

// Record notes that this computer has archived the file in this state.
func (ms *Manifests) Record(key string, st FileState) {
	ms.Own.Files[key] = st
	ms.mark(key, st)
}

// Read returns how far this computer read a log file last time.
func (ms *Manifests) Read(key string) (ReadMark, bool) {
	m, ok := ms.Own.Reads[key]
	return m, ok
}

// SetRead notes how far this computer has now read a log file. It is saved
// with the next Save.
func (ms *Manifests) SetRead(key string, m ReadMark) { ms.Own.Reads[key] = m }

func (ms *Manifests) mark(key string, st FileState) {
	if ms.seen[key] == nil {
		ms.seen[key] = map[FileState]bool{}
	}
	ms.seen[key][st] = true
}

// Count returns how many computers have a notebook in the data location.
// Imports (v0.20.0) are not computers and are not counted.
func Count(dataDir string) int {
	dirs, _ := os.ReadDir(filepath.Join(dataDir, notebooksDir))
	n := 0
	for _, d := range dirs {
		if d.IsDir() && !IsImport(d.Name()) {
			n++
		}
	}
	return n
}

// Save writes this computer's manifest. It must be called only after the
// chunks it describes are safely on disk: if we crash in between, the files
// are simply read again next time and the duplicates are dropped.
func (ms *Manifests) Save(dataDir string) error {
	ms.Own.Updated = time.Now().UTC()
	b, err := json.MarshalIndent(ms.Own, "", " ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(dataDir, notebooksDir, ms.Own.Computer, manifestName), b)
}

// WriteFile replaces one small file of a notebook in one step.
func WriteFile(path string, data []byte) error { return writeFileAtomic(path, data) }

// writeFileAtomic replaces a file by writing a temporary copy and renaming it
// over the old one, so readers see either the old or the new file, never half.
func writeFileAtomic(path string, data []byte) error {
	tmp, err := fsretry.CreateTemp(filepath.Dir(path), ".writing-*.tmp")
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

// Computer identifies this computer in the data location.
type Computer struct {
	ID   string `json:"id"`   // names this computer's notebook folder; never changes
	Name string `json:"name"` // friendly name shown to the user
}

// LoadComputer reads this computer's identity from the local state folder,
// creating one the first time. The identity lives outside the shared data
// location on purpose: if it were synced, two computers could end up
// believing they own the same notebook.
func LoadComputer(stateDir string) (Computer, error) {
	path := filepath.Join(stateDir, "computer.json")
	var c Computer
	if b, err := os.ReadFile(path); err == nil && json.Unmarshal(b, &c) == nil && c.ID != "" {
		return c, nil
	}
	host, _ := os.Hostname()
	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		return c, err
	}
	// The random part keeps IDs unique even if two computers share a name.
	c = Computer{ID: slug(host) + "-" + hex.EncodeToString(buf), Name: host}
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		return c, err
	}
	b, _ := json.MarshalIndent(c, "", " ")
	return c, writeFileAtomic(path, b)
}

// slug reduces a computer name to letters, digits and dashes so it is safe
// as a folder name on every system.
func slug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
		if b.Len() >= 24 {
			break
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "computer"
	}
	return out
}

// ComputerInfo describes one computer's notebook, for the Settings table.
type ComputerInfo struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Updated time.Time `json:"updated"` // last time it archived; zero if never
	Files   int       `json:"files"`   // log files it has archived
	Chunks  int       `json:"chunks"`
	Bytes   int64     `json:"bytes"` // size of its notebook folder
}

// Computers lists every computer with a notebook in the data location. It
// reads only manifests and file sizes, never chunk contents. Imports
// (v0.20.0) are listed apart (see Imports).
func Computers(dataDir string) []ComputerInfo {
	dirs, _ := os.ReadDir(filepath.Join(dataDir, notebooksDir))
	var out []ComputerInfo
	for _, d := range dirs {
		if !d.IsDir() || IsImport(d.Name()) {
			continue
		}
		c := ComputerInfo{ID: d.Name(), Name: d.Name()}
		dir := filepath.Join(dataDir, notebooksDir, d.Name())
		if b, err := os.ReadFile(filepath.Join(dir, manifestName)); err == nil {
			var m Manifest
			if json.Unmarshal(b, &m) == nil {
				if m.Name != "" {
					c.Name = m.Name
				}
				c.Updated, c.Files = m.Updated, len(m.Files)
			}
		}
		files, _ := os.ReadDir(dir)
		for _, f := range files {
			info, err := f.Info()
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			c.Bytes += info.Size()
			if chunkName.MatchString(f.Name()) {
				c.Chunks++
			}
		}
		out = append(out, c)
	}
	return out
}

// ComputerNames gives the ID and Name of what Computers lists, in the same
// order, and nothing else of it. A manifest names every log file, so it can
// be megabytes long; each is read again only when it changed.
func ComputerNames(dataDir string) []ComputerInfo {
	dirs, _ := os.ReadDir(filepath.Join(dataDir, notebooksDir))
	var out []ComputerInfo
	for _, d := range dirs {
		if !d.IsDir() || IsImport(d.Name()) {
			continue
		}
		path := filepath.Join(dataDir, notebooksDir, d.Name(), manifestName)
		var at manifestStamp
		if fi, err := os.Stat(path); err == nil {
			at = manifestStamp{fi.Size(), fi.ModTime()}
		}
		manifestNames.Lock()
		was, ok := manifestNames.by[path]
		manifestNames.Unlock()
		if !ok || was.at != at {
			was = manifestNamed{at, NameOf(dataDir, d.Name())}
			manifestNames.Lock()
			if manifestNames.by == nil {
				manifestNames.by = map[string]manifestNamed{}
			}
			manifestNames.by[path] = was
			manifestNames.Unlock()
		}
		out = append(out, ComputerInfo{ID: d.Name(), Name: was.name})
	}
	return out
}

type manifestStamp struct {
	size int64
	mod  time.Time
}

type manifestNamed struct {
	at   manifestStamp
	name string
}

// manifestNames are the names ComputerNames read, by the manifest's path.
var manifestNames struct {
	sync.Mutex
	by map[string]manifestNamed
}

// NameOf is the friendly name of the computer with this notebook, or its
// ID when its manifest does not say.
func NameOf(dataDir, computer string) string {
	b, err := os.ReadFile(filepath.Join(dataDir, notebooksDir, computer, manifestName))
	if err != nil {
		return computer
	}
	var m struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(b, &m) != nil || m.Name == "" {
		return computer
	}
	return m.Name
}

// StampApp records in this computer's manifest which version of Keepsake
// uses it, if the manifest exists and says otherwise. Nothing else in it
// changes, not even the time it was last updated, which the Settings table
// shows as when this computer last added chats.
func StampApp(dataDir, computer, app string) error {
	path := filepath.Join(dataDir, notebooksDir, computer, manifestName)
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var m Manifest
	if json.Unmarshal(b, &m) != nil || m.App == app {
		return nil // a damaged manifest is left for the next update to replace
	}
	m.App = app
	out, err := json.MarshalIndent(m, "", " ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, out)
}

// OtherVersion is another computer's notebook and the Keepsake version that
// last saved its manifest ("" when older than v0.9.0 or unknown).
type OtherVersion struct {
	ID, Name, App string
	Updated       time.Time
}

// OtherVersions lists every other computer's notebook with the version
// of Keepsake its manifest was last saved by. Imports (v0.20.0) are not
// computers and never run Keepsake, so they are left out.
func OtherVersions(dataDir, computer string) []OtherVersion {
	dirs, _ := os.ReadDir(filepath.Join(dataDir, notebooksDir))
	var out []OtherVersion
	for _, d := range dirs {
		if !d.IsDir() || d.Name() == computer || IsImport(d.Name()) {
			continue
		}
		o := OtherVersion{ID: d.Name(), Name: d.Name()}
		if b, err := os.ReadFile(filepath.Join(dataDir, notebooksDir, d.Name(), manifestName)); err == nil {
			var m Manifest
			if json.Unmarshal(b, &m) == nil {
				if m.Name != "" {
					o.Name = m.Name
				}
				o.App, o.Updated = m.App, m.Updated
			}
		}
		out = append(out, o)
	}
	return out
}
