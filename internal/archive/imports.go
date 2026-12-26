package archive

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"

	"keepsake/internal/fsretry"
)

// Imports (v0.20.0, Import chats). Chat logs from another computer, an old
// backup or a USB stick are read only when the user imports them. Each
// import is a notebook of its own in the notebooks folder, named
// "import-YYYYMMDD-HHMMSS-xxxxxxxx", written once and never added to, so
// it can be seen, and one day removed, as a unit. It holds chunks in the
// usual format plus a manifest whose Import field says when it was made
// and how many lines it holds. Everything that reads the archive reads an
// import's chunks like any other notebook's, older Keepsake versions
// included.
//
// An import is built in a staging folder beside the notebooks folder
// (StagePrefix, this computer's ID and the import's ID) and moved into the
// notebooks folder in one rename when it is complete, so a crash or Stop
// never leaves half an import in the archive.

// ImportInfo is what an import notebook's manifest says about the import.
type ImportInfo struct {
	At    time.Time `json:"at"`    // when it was made
	Lines int       `json:"lines"` // chat lines it holds
	Files int       `json:"files"` // chat files those lines came from
	By    string    `json:"by"`    // the computer that made it
}

// StagePrefix starts the name of the folder an import is built in.
const StagePrefix = ".importing-"

var importID = regexp.MustCompile(`^import-\d{8}-\d{6}-[0-9a-f]{8}$`)

// IsImport reports whether a notebook folder's name is an import's.
func IsImport(id string) bool { return importID.MatchString(id) }

// NewImportID names a new import.
func NewImportID(now time.Time) (string, error) {
	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "import-" + now.UTC().Format("20060102-150405") + "-" + hex.EncodeToString(buf), nil
}

// StageDir is where this computer builds an import before it goes into
// the notebooks folder.
func StageDir(dataDir, computer, id string) string {
	return filepath.Join(dataDir, StagePrefix+computer+"-"+id)
}

// IsStage reports whether a name in the archive folder is a staging
// folder of this computer's (see StageDir).
func IsStage(name, computer string) bool {
	rest, ok := cutPrefix(name, StagePrefix+computer+"-")
	return ok && IsImport(rest)
}

func cutPrefix(s, p string) (string, bool) {
	if len(s) >= len(p) && s[:len(p)] == p {
		return s[len(p):], true
	}
	return "", false
}

// SaveImportManifest writes an import notebook's manifest in the staging
// folder (dataDir is the staging folder, which holds notebooks/<id>).
func SaveImportManifest(dataDir, id, name, app string, info ImportInfo) error {
	m := Manifest{Computer: id, Name: name, Updated: info.At.UTC(), Files: map[string]FileState{}, App: app, Import: &info}
	b, err := json.MarshalIndent(m, "", " ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(dataDir, notebooksDir, id, manifestName), b)
}

// PlaceImport moves a finished import from its staging folder into the
// archive's notebooks folder in one rename, then removes the staging
// folder, which is empty by then.
func PlaceImport(dataDir, computer, id string) error {
	stage := StageDir(dataDir, computer, id)
	if err := os.MkdirAll(filepath.Join(dataDir, notebooksDir), 0o755); err != nil {
		return err
	}
	to := filepath.Join(dataDir, notebooksDir, id)
	if _, err := os.Lstat(to); err == nil {
		return errors.New("an import with this name is already in the archive")
	}
	if err := fsretry.Rename(filepath.Join(stage, notebooksDir, id), to); err != nil {
		return err
	}
	return os.RemoveAll(stage)
}

// CleanStages removes this computer's staging folders that a crash or a
// stop left behind: they hold only copies of lines still in the folder
// that was being imported, never the only copy of anything. Other
// computers' staging folders are left alone (one may be importing now).
func CleanStages(dataDir, computer string) (removed int, err error) {
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	for _, e := range entries {
		if e.IsDir() && IsStage(e.Name(), computer) {
			if err := os.RemoveAll(filepath.Join(dataDir, e.Name())); err != nil {
				return removed, err
			}
			removed++
		}
	}
	return removed, nil
}

// Import is one import in the archive, for Settings.
type Import struct {
	ID     string    `json:"id"`
	At     time.Time `json:"at"`
	Lines  int       `json:"lines"`
	Files  int       `json:"files"`
	By     string    `json:"by"`
	Chunks int       `json:"chunks"`
	Bytes  int64     `json:"bytes"`
}

// Imports lists the imports in the archive, oldest first. It reads only
// manifests and file sizes. An import whose manifest has not arrived yet
// (a sync service still copying it) shows with its date from the name.
func Imports(dataDir string) []Import {
	dirs, _ := os.ReadDir(filepath.Join(dataDir, notebooksDir))
	var out []Import
	for _, d := range dirs {
		if !d.IsDir() || !IsImport(d.Name()) {
			continue
		}
		im := Import{ID: d.Name()}
		if t, err := time.Parse("20060102-150405", d.Name()[len("import-"):len("import-")+15]); err == nil {
			im.At = t
		}
		dir := filepath.Join(dataDir, notebooksDir, d.Name())
		if b, err := os.ReadFile(filepath.Join(dir, manifestName)); err == nil {
			var m Manifest
			if json.Unmarshal(b, &m) == nil && m.Import != nil {
				im.At, im.Lines, im.Files, im.By = m.Import.At, m.Import.Lines, m.Import.Files, m.Import.By
			}
		}
		files, _ := os.ReadDir(dir)
		for _, f := range files {
			info, err := f.Info()
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			im.Bytes += info.Size()
			if chunkName.MatchString(f.Name()) {
				im.Chunks++
			}
		}
		out = append(out, im)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}
