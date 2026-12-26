// Package viewers finds the Second Life viewers' chat folders on this
// computer (v0.21.1), for the first-run guide and the bell's "Found a new
// viewer folder". It looks for the DATA a viewer leaves, not for
// installed programs: only a few known folder names under a base folder
// (Roaming AppData on Windows), never a whole-disk scan.
//
// It reads folder listings only: names, file counts and the files' last
// change times. It never opens a file, so no chat text is ever read, and
// it never follows a link (a symbolic link, or a junction on Windows) out
// of the base. Detection only suggests: the folders the user confirms
// become Keepsake's usual chat log folders.
package viewers

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"keepsake/internal/logwalk"
	"keepsake/internal/parser"
	"keepsake/internal/textnorm"
)

// Kinds of viewer folder.
const (
	// KindChats is a folder with one folder per avatar holding chat logs
	// in the format Keepsake reads (Firestorm's).
	KindChats = "chats"
	// KindAurora is Aurora's accounts folder: one folder per account,
	// named with the avatar's key. Since v0.21.2 it is read like
	// Firestorm's (its chat logs have the same shape), marked Beta: it
	// has not been tried on a live Aurora install yet.
	KindAurora = "aurora"
)

// Place is one known viewer folder, relative to a base folder. Rels are
// tried in order; the first that is there is used.
type Place struct {
	ID   string   // a short word, used in notice ids: never a name or path
	Name string   // what the user sees
	Rels []string // the folder under the base, with / between parts
	Kind string
	Beta bool // read, but not tried on a live install yet (v0.21.2)
}

// Places are the known viewer folders. Each spelling is a folder name the
// viewer itself uses; Linux keeps Firestorm in a dotted folder in the
// home folder.
var Places = []Place{
	{ID: "firestorm_x64", Name: "Firestorm", Rels: []string{"Firestorm_x64", ".firestorm_x64"}, Kind: KindChats},
	{ID: "firestorm", Name: "Firestorm", Rels: []string{"Firestorm", ".firestorm"}, Kind: KindChats},
	{ID: "aurora", Name: "Aurora", Rels: []string{"Aurora/AuroraViewer/config/accounts"}, Kind: KindAurora, Beta: true},
	{ID: "secondlife", Name: "Second Life", Rels: []string{"SecondLife"}, Kind: KindChats}, // tried on a real install (v0.22.5)
}

// Avatar is one avatar (or, for Aurora, one account) in a viewer folder.
type Avatar struct {
	Name   string    `json:"name"`             // the folder name, as Keepsake uses it; for an account a label
	Ref    string    `json:"ref"`              // what the page sends back for it: the name, or for an account a checksum (see Ref)
	Files  int       `json:"files"`            // chat files in it
	Newest time.Time `json:"newest,omitzero"`  // when the newest of them last changed
	End    string    `json:"keyEnd,omitempty"` // an account: the key's last AccountEndLen characters, never the whole key
	Own    string    `json:"own,omitempty"`    // an account: the user's own name for it (the app fills it in)
	// Default is an account's default label, "Aurora account 2" (v0.23.1):
	// what it shows again when its own name is cleared.
	Default string `json:"default,omitempty"`
	// Folder is the folder's own name (for an account, the whole key).
	// It never goes to the page.
	Folder string `json:"-"`
}

// Viewer is one viewer folder found.
type Viewer struct {
	ID        string    `json:"id"` // Place.ID, with "-2", "-3" for a second base
	Name      string    `json:"name"`
	Folder    string    `json:"folder"`
	Kind      string    `json:"kind"`
	Beta      bool      `json:"beta,omitempty"` // read, but not tried on a live install yet (v0.21.2)
	Supported bool      `json:"supported"`      // Keepsake can read its chats now
	Avatars   []Avatar  `json:"avatars"`
	Files     int       `json:"files"`
	Newest    time.Time `json:"newest,omitzero"`
	// Unreadable is a viewer folder that could not be listed; Skipped
	// counts avatar folders in it that could not be.
	Unreadable bool `json:"unreadable,omitempty"`
	Skipped    int  `json:"skipped,omitempty"`
}

// Bases are the folders to look in on this computer: Roaming AppData on
// Windows, Application Support on a Mac, and on Linux ~/.local/share,
// ~/.config and the home folder (Firestorm's own dotted folder).
func Bases(goos, home, appData string) []string {
	switch goos {
	case "windows":
		if appData != "" {
			return []string{appData}
		}
		return nil
	case "darwin":
		return []string{filepath.Join(home, "Library", "Application Support")}
	default:
		return []string{filepath.Join(home, ".local", "share"), filepath.Join(home, ".config"), home}
	}
}

// Detect looks in each base for the known viewer folders. A folder found
// under two bases (or two spellings that are one folder) is listed once.
func Detect(bases []string) []Viewer {
	var out []Viewer
	seen := map[string]bool{}
	ids := map[string]int{}
	for _, base := range bases {
		if base == "" {
			continue
		}
		for _, p := range Places {
			for _, rel := range p.Rels {
				dir, ok := inside(base, rel)
				if !ok {
					continue
				}
				if seen[key(dir)] {
					break
				}
				seen[key(dir)] = true
				ids[p.ID]++
				v := look(p, dir)
				if ids[p.ID] > 1 {
					v.ID = p.ID + "-" + itoa(ids[p.ID])
				}
				out = append(out, v)
				break
			}
		}
	}
	return out
}

// inside returns base/rel when every part of it is a plain folder: no
// part may be a link, so nothing outside the base is ever reached.
func inside(base, rel string) (string, bool) {
	dir := base
	for _, part := range strings.Split(rel, "/") {
		dir = filepath.Join(dir, part)
		fi, err := os.Lstat(dir)
		if err != nil || !fi.IsDir() || fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return "", false
		}
	}
	return dir, true
}

func key(dir string) string { return strings.ToLower(filepath.Clean(dir)) }

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

// IsAccount says whether an avatar folder is named with an avatar's key,
// as Aurora names its account folders. Such a name is never shown whole:
// the page shows a label (AccountLabel, or the user's own name for it).
func IsAccount(name string) bool { return parser.IsAccountKey(name) }

// AccountEndLen is how many of an account key's last characters the page
// shows ("Aurora account 1 ending in 3ff23"), and the one place that
// number is kept (v0.23.2: "the last 5"; the request calls it
// ACCOUNT_END_LEN). The page reads it from index.html, which the server
// fills in from here; every self-test uses it too. It must stay well
// short of a whole key: 12 at most (the key's last group).
const AccountEndLen = 5

// KeyEnd is the last AccountEndLen characters of an account folder's key,
// in small letters; "" for any other name. Never the whole key.
func KeyEnd(name string) string {
	if !IsAccount(name) {
		return ""
	}
	return strings.ToLower(name[len(name)-AccountEndLen:])
}

// AccountLabel is an account's default label (v0.23.1): "Aurora account
// 2" for Aurora's, "Account 2" for a folder named with a key anywhere
// else. n is the account's number, given the first time Keepsake sees it
// and kept (the app's avatar-labels.json), so it never shuffles; 0 (not
// numbered yet) gives the words alone. The key's ending (KeyEnd) is shown
// beside the label where there is room, never in it.
func AccountLabel(n int, aurora bool) string {
	word := "Account"
	if aurora {
		word = "Aurora account"
	}
	if n <= 0 {
		return word
	}
	return word + " " + itoa(n)
}

// Ref is what the page sends back to name an avatar folder: the name
// itself, or for an account "acct-" and a checksum of the key, so the
// whole key never needs to reach the page.
func Ref(name string) string {
	if !IsAccount(name) {
		return name
	}
	var h uint32 = 2166136261
	for _, b := range []byte(strings.ToLower(name)) {
		h = (h ^ uint32(b)) * 16777619
	}
	const hex = "0123456789abcdef"
	out := []byte("acct-")
	for i := 28; i >= 0; i -= 4 {
		out = append(out, hex[h>>uint(i)&0xf])
	}
	return string(out)
}

// NewAvatar is the Avatar for a folder name: the name, or for an account
// its label and the end of its key. The app gives an account its number
// (or the user's own name) before the page sees it.
func NewAvatar(name string, aurora bool) Avatar {
	av := Avatar{Name: textnorm.Compose(name), Ref: Ref(textnorm.Compose(name)), Folder: textnorm.Compose(name)}
	if IsAccount(name) {
		av.End, av.Name = KeyEnd(name), AccountLabel(0, aurora)
	}
	return av
}

// look lists one viewer folder.
func look(p Place, dir string) Viewer {
	v := Viewer{ID: p.ID, Name: p.Name, Folder: dir, Kind: p.Kind, Beta: p.Beta, Avatars: []Avatar{}}
	entries, err := os.ReadDir(dir)
	if err != nil {
		v.Unreadable = true
		return v
	}
	for _, e := range entries {
		// A link's DirEntry is not a directory, so links are never
		// followed; Windows junctions are irregular, not directories.
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		var av Avatar
		switch p.Kind {
		case KindAurora:
			if !parser.IsAccountKey(name) {
				continue
			}
			av = NewAvatar(name, true)
		default:
			if !parser.IsAvatarFolderName(name) {
				continue
			}
			av = NewAvatar(name, false)
		}
		// Aurora's chats are in each account's chat_logs\<grid>\ folders
		// (v0.22.1), so its account folders are counted deep, the way
		// they are read; Firestorm's are flat.
		files, newest, ok := tally(filepath.Join(dir, name), p.Kind == KindAurora)
		if !ok {
			v.Skipped++
			continue
		}
		if files == 0 {
			// Firestorm's own folders, an avatar with no chats yet, or an
			// Aurora account with only its settings: Keepsake would not
			// read it (update.FindAvatars), so it is not offered.
			continue
		}
		av.Files, av.Newest = files, newest
		v.Avatars = append(v.Avatars, av)
		v.Files += files
		if newest.After(v.Newest) {
			v.Newest = newest
		}
	}
	sort.Slice(v.Avatars, func(i, j int) bool { return strings.ToLower(v.Avatars[i].Name) < strings.ToLower(v.Avatars[j].Name) })
	// A folder Keepsake reads in Firestorm's format. The official viewer's
	// is not verified yet: it counts only when its files have names the
	// reader takes (it reads names only, never a file). Aurora's is read
	// the same way since v0.21.2 (Beta).
	v.Supported = len(v.Avatars) > 0
	return v
}

// tally counts the chat files in one folder by name (plain files only)
// and finds the newest change; deep counts its subfolders' too, with the
// walk the reader uses (package logwalk). It never opens a file. A deep
// folder with too many folders inside is not counted at all (ok false).
func tally(dir string, deep bool) (int, time.Time, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, time.Time{}, false
	}
	n, newest := 0, time.Time{}
	count := func(entries []os.DirEntry) {
		for _, e := range entries {
			if !logwalk.IsChat(e) {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			n++
			if info.ModTime().After(newest) {
				newest = info.ModTime()
			}
		}
	}
	count(entries)
	if deep {
		var b logwalk.Budget
		err := logwalk.Walk(&b, dir, entries, func(f logwalk.Folder) bool { count(f.Entries); return true })
		if err != nil {
			return 0, time.Time{}, false
		}
	}
	return n, newest, true
}

// Counts are a list's numbers for a log line: viewer folders, avatars and
// chat files. Never a name, key or path.
func Counts(vs []Viewer) (folders, avatars, files int) {
	for _, v := range vs {
		folders++
		avatars += len(v.Avatars)
		files += v.Files
	}
	return
}
