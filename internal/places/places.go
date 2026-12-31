// Package places answers questions about folders on this computer: is a
// folder inside a cloud-synced folder, how big is it, is one folder inside
// another, and what folders does a folder hold (for the folder picker).
//
// It only reads folder listings and file sizes. It never opens a file's
// contents and never changes anything.
package places

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// Cloud reports whether path is inside a folder that a sync service such as
// OneDrive, Dropbox, iCloud or Google Drive copies to the internet, and
// which one. It looks at the path only (the folder need not exist), so it
// works before a move as well as after.
//
// Detection is by the folder names these services use, and on a Mac by
// asking macOS about Documents and Desktop, which iCloud can sync without
// changing their path (macCloud). It cannot see every setup. The Settings
// wording says so.
func Cloud(path string) (string, bool) {
	if name, ok := cloudName(path); ok {
		return name, true
	}
	// Windows: a folder can be a link (a junction) into a synced one, as
	// some people make for Documents (v0.99.14). Not on macOS, where even
	// looking at Documents can ask for permission.
	if runtime.GOOS != "darwin" {
		return cloudLink(path)
	}
	return macCloud(path)
}

// cloudLink looks where the links on the way to path lead.
func cloudLink(path string) (string, bool) {
	path = filepath.Clean(path)
	for i := 0; i < 64; i++ {
		if to, err := os.Readlink(path); err == nil {
			if !filepath.IsAbs(to) {
				to = filepath.Join(filepath.Dir(path), to)
			}
			if name, ok := cloudName(to); ok {
				return name, true
			}
		}
		up := filepath.Dir(path)
		if up == path {
			break
		}
		path = up
	}
	return "", false
}

// cloudName goes by the names in the path alone.
func cloudName(path string) (string, bool) {
	if name, ok := oneDriveEnv(path); ok {
		return name, true
	}
	parts := strings.FieldsFunc(filepath.Clean(path), func(r rune) bool { return r == '/' || r == '\\' })
	for i, p := range parts {
		l := strings.ToLower(p)
		switch {
		case l == "dropbox" || strings.HasPrefix(l, "dropbox (") || strings.HasPrefix(l, "dropbox-"):
			return "Dropbox", true
		case l == "onedrive" || strings.HasPrefix(l, "onedrive - ") || strings.HasPrefix(l, "onedrive-"):
			return "OneDrive", true
		case l == "icloud drive" || l == "iclouddrive" || l == "mobile documents" || l == "com~apple~clouddocs":
			return "iCloud Drive", true
		case l == "google drive" || l == "googledrive" || l == "my drive" || strings.HasPrefix(l, "googledrive-"):
			return "Google Drive", true
		case l == "box sync" || l == "pcloud drive" || l == "pclouddrive":
			return p, true
		case l == "cloudstorage" && i+1 < len(parts):
			// macOS keeps every file-provider sync service here, in folders
			// named like "GoogleDrive-account".
			if name, ok := cloudName(parts[i+1]); ok {
				return name, true
			}
			return strings.SplitN(parts[i+1], "-", 2)[0], true
		}
	}
	return "", false
}

// oneDriveEnv catches OneDrive folders with custom names, which Windows
// announces in environment variables.
func oneDriveEnv(path string) (string, bool) {
	if runtime.GOOS != "windows" {
		return "", false
	}
	for _, v := range []string{"OneDrive", "OneDriveConsumer", "OneDriveCommercial"} {
		if d := os.Getenv(v); d != "" && Inside(path, d) {
			return "OneDrive", true
		}
	}
	return "", false
}

// Inside reports whether path is dir itself or somewhere inside it. Case is
// ignored on Windows and macOS, whose usual file systems ignore it too.
func Inside(path, dir string) bool {
	p, d := norm(path), norm(dir)
	if p == d {
		return true
	}
	if !strings.HasSuffix(d, string(filepath.Separator)) {
		d += string(filepath.Separator)
	}
	return strings.HasPrefix(p, d)
}

func norm(p string) string {
	p = filepath.Clean(p)
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		p = strings.ToLower(p)
	}
	return p
}

// Short is a folder as it is shown: on a Mac, one inside the home folder
// starts with ~, as macOS itself writes it (v1.2.2). It is for showing only.
func Short(path string) string {
	home, err := os.UserHomeDir()
	if runtime.GOOS != "darwin" || err != nil {
		return path
	}
	return underHome(path, home)
}

func underHome(path, home string) string {
	p, h := filepath.Clean(path), filepath.Clean(home)
	sep := string(filepath.Separator)
	if home == "" || h == sep || len(p) < len(h) || !strings.EqualFold(p[:len(h)], h) {
		return path
	}
	if rest := p[len(h):]; rest == "" || strings.HasPrefix(rest, sep) {
		return "~" + rest
	}
	return path
}

// Size adds up the sizes of all files under dir. A folder that does not
// exist has size 0. Files that vanish while counting are skipped.
func Size(dir string) (int64, error) {
	var total int64
	err := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total, err
}

// FileSizes adds up the sizes of the named files that exist.
func FileSizes(paths ...string) int64 {
	var total int64
	for _, p := range paths {
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
	}
	return total
}

// Listing is one folder's subfolders, for the folder picker.
type Listing struct {
	Path    string   `json:"path"`
	Parent  string   `json:"parent,omitempty"` // empty at the top of a drive
	Folders []string `json:"folders"`
}

// List returns the folders inside dir, sorted, leaving out hidden ones. It
// lists names only; nothing inside the folders is opened.
func List(dir string) (Listing, error) {
	dir = filepath.Clean(dir)
	if !filepath.IsAbs(dir) {
		return Listing{}, errors.New("give the whole path, starting from the drive or the top folder")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Listing{}, err
	}
	l := Listing{Path: dir, Folders: []string{}}
	if p := filepath.Dir(dir); p != dir {
		l.Parent = p
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "$") {
			continue
		}
		if e.IsDir() || (e.Type()&fs.ModeSymlink != 0 && isDir(filepath.Join(dir, name))) {
			l.Folders = append(l.Folders, name)
		}
	}
	sort.Slice(l.Folders, func(i, j int) bool { return strings.ToLower(l.Folders[i]) < strings.ToLower(l.Folders[j]) })
	return l, nil
}

// Exists reports whether path is a folder that can be seen now.
func Exists(path string) bool { return isDir(path) }

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// Shortcut is a starting point offered by the folder picker.
type Shortcut struct {
	Label string `json:"label"`
	Path  string `json:"path"`
	// Cloud marks a sync service's folder: not offered for the archive or
	// a backup (v0.99.14).
	Cloud bool `json:"cloud,omitempty"`
}

// Shortcuts lists useful starting points: the home folder, Documents, the
// usual cloud folders that exist, and on Windows each drive.
//
// On macOS, Documents is offered without checking it exists, because even
// looking at it can make macOS ask the user for permission; the picker only
// lists it if the user clicks it.
func Shortcuts() []Shortcut {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	out := []Shortcut{{Label: "Home", Path: home}, {Label: "Documents", Path: filepath.Join(home, "Documents")}}
	cloud := []Shortcut{{"Dropbox", filepath.Join(home, "Dropbox"), true}}
	if runtime.GOOS == "windows" {
		for _, v := range []string{"OneDrive", "OneDriveConsumer", "OneDriveCommercial"} {
			if d := os.Getenv(v); d != "" {
				cloud = append(cloud, Shortcut{"OneDrive", d, true})
			}
		}
		cloud = append(cloud, Shortcut{"iCloud Drive", filepath.Join(home, "iCloudDrive"), true})
	}
	seen := map[string]bool{}
	for _, c := range cloud {
		if !seen[norm(c.Path)] && isDir(c.Path) {
			seen[norm(c.Path)] = true
			out = append(out, c)
		}
	}
	if runtime.GOOS == "windows" {
		for d := 'C'; d <= 'Z'; d++ {
			root := string(d) + `:\`
			if isDir(root) {
				out = append(out, Shortcut{Label: "Drive " + string(d) + ":", Path: root})
			}
		}
	}
	return out
}
