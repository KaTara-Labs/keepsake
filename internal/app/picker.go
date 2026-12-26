package app

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"keepsake/internal/logwalk"
	"keepsake/internal/places"
	"keepsake/internal/query"
	"keepsake/internal/textnorm"
	"keepsake/internal/update"
	"keepsake/internal/viewers"
)

// The viewer picker (v0.22.2): one window for the first-run
// guide's "Where does your viewer keep your chats?", the "Add chats" and
// "Add Aurora chats" buttons, Settings, Chats and the bell's "Found a new
// chat folder". It always offers the same four rows (the official Second
// Life Viewer, Firestorm, Aurora and Other), then one step per row ticked
// with a ticked list of what is there: avatars for a viewer read flat
// (Firestorm's, the official viewer's), folders for one read with its
// subfolders (Aurora's accounts and their chat_logs\<grid> folders, and
// Other). Nothing is read until the user presses a clear button, and no
// chat folder is ever written to.
//
// What a tick means:
//
//   - An avatar row (a flat viewer): the avatar is on or off on the avatar
//     list (v0.21.0). Its viewer folder becomes a chat log folder when any
//     of its avatars is ticked.
//   - A folder row (a deep folder): the folder is in Settings.LogFolders
//     (read) or Settings.LogFoldersOff (not read), and its account is on
//     when any of its folders is ticked.
//
// Rows are named by refs, never by a path or a whole key: an avatar by
// viewers.Ref, a folder by folderRef. Log lines say counts only.

// The four rows, in the order the picker shows them.
const (
	PickSecondLife = "secondlife"
	PickFirestorm  = "firestorm"
	PickAurora     = "aurora"
	PickOther      = "other"
)

// PickViewer is one of the four rows.
type PickViewer struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Beta    bool   `json:"beta,omitempty"`
	Found   bool   `json:"found"`   // found in the usual place, with chats in it
	Avatars int    `json:"avatars"` // avatars (accounts) found there
	Files   int    `json:"files"`
	Added   bool   `json:"added"` // one of its folders is a chat log folder already
}

// PickerView is the picker's first screen.
type PickerView struct {
	Viewers []PickViewer `json:"viewers"`
	Fresh   bool         `json:"fresh"` // the first-run guide's first setup
	// ByHand are the chat log folders added by hand (v0.99.3), each with
	// its avatars: the picker lists them under "Added chats".
	ByHand []PickStep `json:"byHand,omitempty"`
}

// PickRow is one row of a step's ticked list.
type PickRow struct {
	Ref     string `json:"ref"`
	Kind    string `json:"kind"`  // "avatar" or "folder"
	Label   string `json:"label"` // the avatar's name, or an account's label
	Account bool   `json:"account,omitempty"`
	// For an account (v0.23.1): the user's own name for it, its default
	// label ("Aurora account 2") and the key's last four, for the small
	// print. The picker's Aurora step names accounts with them.
	Own     string    `json:"own,omitempty"`
	Default string    `json:"default,omitempty"`
	KeyEnd  string    `json:"keyEnd,omitempty"`
	Sub     string    `json:"sub,omitempty"` // a folder row's folder inside the avatar folder, with this computer's separators; "" its own folder
	Files   int       `json:"files"`
	Newest  time.Time `json:"newest,omitzero"`
	Ticked  bool      `json:"ticked"`           // as it should start: what is read now, or the suggestion
	Read    bool      `json:"read,omitempty"`   // read now
	New     bool      `json:"new,omitempty"`    // found since the user last answered for this folder
	Group   string    `json:"group,omitempty"`  // a folder row's avatar, by ref, so rows can be shown under it
	Folder  string    `json:"folder,omitempty"` // its folder, by ref, for Show me this folder (v0.22.4)
	// Where (v0.99.3) is the row's folder as the page shows it, in full,
	// and Home a folder row's avatar folder: shown under every avatar's
	// name, since the same name can be in two places. A folder named with
	// an account's key is written as the account's label (shownPath).
	Where string `json:"where"`
	Home  string `json:"home,omitempty"`

	root, name, dir string
	deep            bool
}

// PickStep is a step's ticked list: what is in the usual place, or in a
// folder the user chose.
type PickStep struct {
	Viewer  string    `json:"viewer"`
	Found   bool      `json:"found"` // there is something to tick
	Path    string    `json:"path,omitempty"`
	Deep    bool      `json:"deep"`
	Rows    []PickRow `json:"rows"`
	Avatars int       `json:"avatars"`
	Files   int       `json:"files"`
	// Already: the folder chosen is a chat log folder already, or inside
	// or holding one; adding it does nothing.
	Already bool `json:"already,omitempty"`
	// PathRef is Path by ref, for Show me this folder (v0.22.4).
	PathRef string `json:"pathRef,omitempty"`
	// Looked is the folder the step looked in (the usual place when there
	// is one, or the folder chosen), shown under "What we found" with its
	// Show me this folder ref, also when nothing was found (v0.22.6).
	Looked    string `json:"looked,omitempty"`
	LookedRef string `json:"lookedRef,omitempty"`
	// Usual (v0.99.3) are the folders of the viewer's usual place this
	// step looked in, so the page can tell one added by hand meanwhile.
	Usual []string `json:"usual,omitempty"`
	// Inner is a folder one level inside a chosen folder with no chats,
	// that has chats (v0.22.6): the page offers it with one click and
	// never adds it by itself. InnerFiles is its count of chat files.
	Inner      string `json:"inner,omitempty"`
	InnerFiles int    `json:"innerFiles,omitempty"`

	roots []pickRoot
}

type pickRoot struct {
	path   string
	deep   bool
	exists bool // a chat log folder already
}

// PickChoice is what the user ticked on one step, sent back by ref.
type PickChoice struct {
	Viewer   string   `json:"viewer"`
	Path     string   `json:"path"` // "" for the usual place
	Ticked   []string `json:"ticked"`
	Unticked []string `json:"unticked"`
	// Names are the names typed for accounts on this step (v0.23.1), by
	// the account's ref: labels only, saved with Add the ticked ones (in
	// the guide, with Start). An account with nothing ticked is never
	// named, as nothing of it is read.
	Names map[string]string `json:"names,omitempty"`
}

// pickPlan is what a choice changes.
type pickPlan struct {
	roots              []pickRoot        // to add
	on, off            []string          // avatar folder names
	foldersOn, foldOff []string          // folder paths
	seen               []string          // viewer folders answered
	names              map[string]string // account folder name -> the name typed (ticked accounts only)
}

// PickerViewers is the picker's first screen: the four rows, always.
func (a *App) PickerViewers(rescan bool) PickerView {
	vs := a.lastViewers()
	if rescan {
		vs = a.scanViewers()
	}
	cfg := a.Config()
	a.mu.Lock()
	out := PickerView{Fresh: a.welcomeFresh && a.welcome}
	a.mu.Unlock()
	names := map[string]string{PickSecondLife: "Second Life Viewer", PickFirestorm: "Firestorm", PickAurora: "Aurora", PickOther: "Other (another location, or a viewer not listed)"}
	for _, id := range []string{PickSecondLife, PickFirestorm, PickAurora, PickOther} {
		pv := PickViewer{ID: id, Name: names[id], Beta: id == PickAurora} // the official viewer is no longer Beta (v0.22.5)
		for _, v := range vs {
			if pickOf(v) != id || v.Unreadable {
				continue
			}
			if v.Supported {
				pv.Found = true
				pv.Avatars += len(v.Avatars)
				pv.Files += v.Files
			}
			for _, r := range cfg.LogRoots {
				if isRoot(cfg, r) && (places.Inside(r, v.Folder) || places.Inside(v.Folder, r)) {
					pv.Added = true
				}
			}
		}
		if id == PickOther {
			for _, r := range cfg.LogRoots {
				if isRoot(cfg, r) && pickOfRoot(r, vs) == PickOther {
					pv.Added = true
				}
			}
		}
		out.Viewers = append(out.Viewers, pv)
	}
	for _, r := range cfg.LogRoots {
		if !isRoot(cfg, r) || pickOfRoot(r, vs) != PickOther {
			continue
		}
		deep := cfg.deep(r)
		st := PickStep{Viewer: PickOther, Path: r, Deep: deep, Rows: []PickRow{}, PathRef: shown.remember(r), roots: []pickRoot{{path: r, deep: deep, exists: true}}}
		// One that can't be read now is still listed, with no avatars.
		if a.fillRows(cfg, &st) != nil {
			st.Rows, st.Avatars, st.Files = []PickRow{}, 0, 0
		}
		st.Found = len(st.Rows) > 0
		out.ByHand = append(out.ByHand, st)
	}
	return out
}

// pickOf is the picker row a viewer folder found belongs to.
func pickOf(v viewers.Viewer) string {
	id := strings.SplitN(v.ID, "-", 2)[0]
	switch id {
	case "firestorm_x64", "firestorm":
		return PickFirestorm
	case "secondlife":
		return PickSecondLife
	case "aurora":
		return PickAurora
	}
	return PickOther
}

// pickOfRoot is the picker row a chat log folder belongs to: the viewer
// whose usual folder it is, Aurora's by its path, or Other.
func pickOfRoot(root string, vs []viewers.Viewer) string {
	if isAuroraRoot(root) {
		return PickAurora
	}
	for _, v := range vs {
		if places.Inside(root, v.Folder) || places.Inside(v.Folder, root) {
			return pickOf(v)
		}
	}
	return PickOther
}

// PickerLook is a step's ticked list: the viewer's usual place (path "")
// or a folder the user chose, read flat for Firestorm and the official
// viewer and with its subfolders for Aurora and Other. It reads folder
// listings only, and changes nothing.
func (a *App) PickerLook(viewer, path string) (PickStep, error) {
	cfg := a.Config()
	if !slices.Contains([]string{PickSecondLife, PickFirestorm, PickAurora, PickOther}, viewer) {
		return PickStep{}, errors.New("unknown viewer")
	}
	deep := viewer == PickAurora || viewer == PickOther
	st := PickStep{Viewer: viewer, Deep: deep, Rows: []PickRow{}}
	if path == "" {
		if viewer == PickOther {
			return st, &query.Error{Msg: "Choose a folder first."}
		}
		for _, v := range a.lastViewers() {
			if pickOf(v) == viewer && v.Supported && !v.Unreadable {
				st.roots = append(st.roots, pickRoot{path: v.Folder, deep: deep, exists: isRoot(cfg, v.Folder)})
				st.Usual = append(st.Usual, v.Folder)
			}
		}
	} else {
		p, err := a.checkChatFolder(path)
		if err != nil {
			return st, err
		}
		st.Path = p
		for _, r := range cfg.LogRoots {
			// The same folder is not "already added": its list opens, to
			// tick more (the bell's Show me).
			if isRoot(cfg, r) && !same(r, p) && (places.Inside(p, r) || places.Inside(r, p)) {
				st.Already = true
			}
		}
		exists := isRoot(cfg, p)
		if exists {
			deep = cfg.deep(p)
			st.Deep = deep
		}
		st.roots = []pickRoot{{path: p, deep: deep, exists: exists}}
	}
	if err := a.fillRows(cfg, &st); err != nil {
		return st, err
	}
	st.Found = len(st.Rows) > 0
	if st.Path != "" && st.Found {
		st.PathRef = shown.remember(st.Path)
	}
	switch {
	case st.Path != "":
		st.Looked = st.Path
	case len(st.roots) > 0:
		st.Looked = st.roots[0].path
	}
	if st.Looked != "" {
		st.LookedRef = shown.remember(st.Looked)
	}
	if st.Path != "" && !st.Found {
		st.Inner, st.InnerFiles = a.innerChats(cfg, viewer, st.Path, deep)
	}
	return st, nil
}

// innerMax is how many folders inside a chosen folder innerChats looks
// in, so a huge folder never makes the picker slow.
const innerMax = 64

// innerChats looks one level inside a folder with no chats, as the step
// would read it, for the folder holding the most chat files (v0.22.6:
// the user often picks the folder just above the right one). It reads
// folder listings only, changes nothing and adds nothing.
func (a *App) innerChats(cfg Config, viewer, path string, deep bool) (string, int) {
	ents, err := os.ReadDir(path)
	if err != nil {
		return "", 0
	}
	best, most, seen := "", 0, 0
	for _, e := range ents {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if seen++; seen > innerMax {
			break
		}
		dir := filepath.Join(path, e.Name())
		if _, err := a.checkChatFolder(dir); err != nil {
			continue
		}
		st := PickStep{Viewer: viewer, Deep: deep, roots: []pickRoot{{path: dir, deep: deep, exists: isRoot(cfg, dir)}}}
		if a.fillRows(cfg, &st) != nil || len(st.Rows) == 0 {
			continue
		}
		if st.Files > most {
			best, most = dir, st.Files
		}
	}
	return best, most
}

// checkChatFolder checks a folder the user chose for chats: a whole path
// to a folder, never one of Keepsake's own (the archive, its backup, the
// search index, the settings, the computer ID). Exports have no folder
// of their own: the browser saves them where it saves downloads.
func (a *App) checkChatFolder(path string) (string, error) {
	path = strings.TrimSpace(path)
	if !filepath.IsAbs(path) {
		return "", &query.Error{Msg: "Give the whole path to the folder, starting from the drive or the top folder."}
	}
	path = filepath.Clean(path)
	if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
		return "", &query.Error{Msg: "That folder does not exist."}
	}
	cfg := a.Config()
	own := []struct{ dir, what string }{
		{cfg.DataDir, "Keepsake's own archive folder"},
		{cfg.Settings.BackupDir, "Keepsake's backup folder"},
		{cfg.Settings.LastBackupDir, "Keepsake's backup folder"},
		{cfg.indexDir(), "Keepsake's search index folder"},
		{cfg.StateDir, "Keepsake's settings folder"},
		{cfg.identityDir(), "Keepsake's settings folder"},
	}
	for _, o := range own {
		if o.dir != "" && (places.Inside(path, o.dir) || places.Inside(o.dir, path)) {
			return "", &query.Error{Msg: "That is " + o.what + ", not a chat log folder. Choose the folder where your viewer saves chats."}
		}
	}
	return path, nil
}

func isRoot(cfg Config, p string) bool {
	// A fresh install's default folder is only a guess until the guide's
	// Start: nothing chose it yet.
	if !cfg.Settings.LogRootsChosen && cfg.Locked["logs"] == "" {
		return false
	}
	return slices.ContainsFunc(cfg.LogRoots, func(r string) bool { return same(r, p) })
}

// fillRows lists the rows of a step's folders.
func (a *App) fillRows(cfg Config, st *PickStep) error {
	l := a.labeler()
	c := a.loadAvatars()
	ds := deriveAvatars(c.file)
	on := folderSet(cfg.Settings.LogFolders)
	off := folderSet(cfg.Settings.LogFoldersOff)
	for _, r := range st.roots {
		avs, err := update.FindAvatarsIn(r.path, r.deep)
		if logwalk.TooMany(err) {
			return errTooMany
		}
		if err != nil {
			return &query.Error{Msg: "That folder can't be read."}
		}
		aurora := isAuroraRoot(r.path) || st.Viewer == PickAurora
		for _, av := range avs {
			acct := l.avatar(av.Name, aurora)
			// What the page shows: an account's label, or since v0.23.2 the
			// name the user gave any avatar (acct.Name stays its folder
			// name for an avatar that is not an account).
			label := l.labelAs(av.Name, aurora)
			// What is read now: an avatar folder of a chat log folder whose
			// avatar is on.
			avOn := r.exists && (!c.use || !ds.decided(av.Name) || ds.isOn(av.Name))
			if !r.deep {
				n, newest := update.Tally(av)
				if n == 0 {
					continue
				}
				st.Rows = append(st.Rows, PickRow{Ref: viewers.Ref(av.Name), Kind: "avatar", Label: label, Account: viewers.IsAccount(av.Name),
					Own: acct.Own, Default: acct.Default, KeyEnd: acct.End, Files: n, Newest: newest, Ticked: !r.exists || avOn, Read: avOn, Folder: shown.remember(av.Dir), Where: l.shownPath(av.Dir, aurora), root: r.path, name: av.Name})
				st.Avatars++
				st.Files += n
				continue
			}
			pls, err := update.Places(av)
			if logwalk.TooMany(err) {
				return errTooMany
			}
			if err != nil {
				continue
			}
			answered := false
			for _, p := range pls {
				if on[folderKey(p.Dir)] || off[folderKey(p.Dir)] {
					answered = true
				}
			}
			if len(pls) > 0 {
				st.Avatars++
			}
			for _, p := range pls {
				k := folderKey(p.Dir)
				row := PickRow{Ref: folderRef(p.Dir), Kind: "folder", Label: label, Account: viewers.IsAccount(av.Name), Sub: filepath.FromSlash(p.Rel),
					Own: acct.Own, Default: acct.Default, KeyEnd: acct.End,
					Files: p.Files, Newest: p.Newest, Group: viewers.Ref(av.Name), Folder: shown.remember(p.Dir),
					Where: l.shownPath(p.Dir, aurora), Home: l.shownPath(av.Dir, aurora), root: r.path, name: av.Name, dir: p.Dir, deep: true}
				switch {
				case on[k]:
					row.Ticked, row.Read = true, avOn
				case off[k]:
				case answered:
					row.New = true // found since the user answered: asked, never read by itself
				case avOn:
					row.Ticked, row.Read = true, true // read now, as every folder of an account not answered yet
				default:
					row.Ticked = suggestFolder(p.Rel)
				}
				st.Rows = append(st.Rows, row)
				st.Files += p.Files
			}
		}
	}
	return nil
}

// slGrid is a grid folder's name that is Second Life's own grid.
var slGrid = regexp.MustCompile(`(?i)^(second[ _-]?life|agni|aditi|sl)$`)

// suggestFolder says whether a folder found starts ticked: the folder's
// own chats and Second Life's grids are, another grid's (OSgrid and the
// like) are not.
func suggestFolder(rel string) bool {
	parts := strings.Split(rel, "/")
	for i, p := range parts {
		if strings.EqualFold(p, "chat_logs") && i+1 < len(parts) {
			return slGrid.MatchString(parts[i+1])
		}
	}
	return true
}

// folderRef names a folder row for the page: a checksum of its path, so
// no path or key needs to reach the page.
func folderRef(dir string) string {
	var h uint32 = 2166136261
	for _, b := range []byte(folderKey(dir)) {
		h = (h ^ uint32(b)) * 16777619
	}
	return fmt.Sprintf("dir-%08x", h)
}

func folderKey(p string) string { return textnorm.Key(filepath.Clean(p)) }

func folderSet(list []string) map[string]bool {
	m := map[string]bool{}
	for _, p := range list {
		m[folderKey(p)] = true
	}
	return m
}

// plan works out what a choice changes, from a fresh look at the same
// place: a ref the look does not know is refused, so the page can only
// tick what is there.
func (a *App) plan(ch PickChoice) (pickPlan, PickStep, error) {
	st, err := a.PickerLook(ch.Viewer, ch.Path)
	if err != nil {
		return pickPlan{}, st, err
	}
	if ch.Path != "" && st.Already && !isRoot(a.Config(), st.Path) {
		return pickPlan{}, st, &query.Error{Msg: "Already added: this folder, or one inside it or holding it, is one of your chat folders."}
	}
	ticked := map[string]bool{}
	for _, r := range ch.Ticked {
		ticked[r] = true
	}
	known := map[string]bool{}
	for _, r := range st.Rows {
		known[r.Ref] = true
	}
	for _, r := range append(append([]string{}, ch.Ticked...), ch.Unticked...) {
		if !known[r] {
			return pickPlan{}, st, &query.Error{Msg: "That list changed meanwhile. Look again, then tick what you want."}
		}
	}
	answered := map[string]bool{}
	for _, r := range ch.Unticked {
		answered[r] = true
	}
	for r := range ticked {
		answered[r] = true
	}
	var p pickPlan
	rootTicked := map[string]bool{}
	accountOn := map[string]bool{}
	accountSeen := map[string]bool{}
	for _, r := range st.Rows {
		if !answered[r.Ref] {
			continue
		}
		if ticked[r.Ref] {
			rootTicked[r.root] = true
		}
		if r.Kind == "avatar" {
			if ticked[r.Ref] {
				p.on = append(p.on, r.name)
			} else {
				p.off = append(p.off, r.name)
			}
			continue
		}
		accountSeen[r.name] = true
		if ticked[r.Ref] {
			p.foldersOn = append(p.foldersOn, r.dir)
			accountOn[r.name] = true
		} else {
			p.foldOff = append(p.foldOff, r.dir)
		}
	}
	for name := range accountSeen {
		if accountOn[name] {
			p.on = append(p.on, name)
		} else {
			p.off = append(p.off, name)
		}
	}
	slices.Sort(p.on)
	slices.Sort(p.off)
	// Names typed for accounts: only for an account read now.
	if len(ch.Names) > 0 {
		byRef := map[string]string{}
		for _, r := range st.Rows {
			if r.Account {
				byRef[viewers.Ref(r.name)] = r.name
			}
		}
		for ref, label := range ch.Names {
			name, ok := byRef[ref]
			if !ok {
				return pickPlan{}, st, &query.Error{Msg: "That list changed meanwhile. Look again, then tick what you want."}
			}
			if strings.TrimSpace(label) == "" || !slices.Contains(p.on, name) {
				continue
			}
			if p.names == nil {
				p.names = map[string]string{}
			}
			p.names[name] = label
		}
		// A name that can't be used is said before anything is added.
		l := a.labeler()
		seen := map[string]bool{}
		for name, label := range p.names {
			clean, err := l.cleanLabel(name, label)
			if err != nil {
				return pickPlan{}, st, err
			}
			if clean != "" && seen[textnorm.Key(clean)] {
				return pickPlan{}, st, &query.Error{Msg: "Two accounts have the same name. Give each its own."}
			}
			seen[textnorm.Key(clean)] = true
		}
	}
	for _, r := range st.roots {
		if !r.exists && rootTicked[r.path] {
			p.roots = append(p.roots, r)
		}
		if ch.Path == "" {
			p.seen = append(p.seen, r.path)
		}
	}
	return p, st, nil
}

// withFolders records folder answers: on ones read, off ones not.
func withFolders(c *Config, on, off []string) {
	onList := slices.DeleteFunc(slices.Clone(c.Settings.LogFolders), func(p string) bool {
		return slices.ContainsFunc(off, func(o string) bool { return folderKey(o) == folderKey(p) })
	})
	offList := slices.DeleteFunc(slices.Clone(c.Settings.LogFoldersOff), func(p string) bool {
		return slices.ContainsFunc(on, func(o string) bool { return folderKey(o) == folderKey(p) })
	})
	have := folderSet(onList)
	for _, p := range on {
		if !have[folderKey(p)] {
			onList, have[folderKey(p)] = append(onList, p), true
		}
	}
	haveOff := folderSet(offList)
	for _, p := range off {
		if !haveOff[folderKey(p)] {
			offList, haveOff[folderKey(p)] = append(offList, p), true
		}
	}
	c.Settings.LogFolders, c.Settings.LogFoldersOff = nilIfEmpty(onList), nilIfEmpty(offList)
}

func nilIfEmpty(s []string) []string {
	if len(s) == 0 {
		return nil
	}
	return s
}

// PickAdded is what "Add the ticked ones" did.
type PickAdded struct {
	Folders int  `json:"folders"` // chat log folders added
	On      int  `json:"on"`      // avatars or accounts read
	Off     int  `json:"off"`
	Reading bool `json:"reading"`
}

// PickerAdd is "Add the ticked ones" outside the first-run guide (the Add
// chats buttons, Settings, the bell): it adds the folders, turns the
// avatars on and off, records the folders ticked and unticked, and reads
// at once. The guide sends its choices with Start instead
// (SetupChoices.Picks), so nothing is saved before Start.
func (a *App) PickerAdd(ch PickChoice) (PickAdded, error) {
	if l := a.Config().Locked["logs"]; l != "" {
		return PickAdded{}, fmt.Errorf("the chat log folders were set with the %s option for this run. Start Keepsake without it to change them here", l)
	}
	p, _, err := a.plan(ch)
	if err != nil {
		return PickAdded{}, err
	}
	if len(p.on) == 0 && len(p.roots) > 0 {
		return PickAdded{}, &query.Error{Msg: "Tick at least one first."}
	}
	err = a.switchTo(func(c *Config) {
		roots := slices.Clone(c.LogRoots)
		deep := slices.Clone(c.Settings.DeepLogRoots)
		for _, r := range p.roots {
			roots = addRoot(roots, r.path)
			if r.deep && !isAuroraRoot(r.path) {
				deep = withDeep(deep, r.path, true)
			}
		}
		c.LogRoots = roots
		c.Settings.LogRoots, c.Settings.LogRootsChosen = roots, true
		c.Settings.DeepLogRoots = nilIfEmpty(deep)
		withFolders(c, p.foldersOn, p.foldOff)
		for _, f := range p.seen {
			if !slices.ContainsFunc(c.Settings.ViewersSeen, func(s string) bool { return same(s, f) }) {
				c.Settings.ViewersSeen = append(slices.Clone(c.Settings.ViewersSeen), f)
			}
		}
	})
	if err != nil {
		return PickAdded{}, err
	}
	out := PickAdded{Folders: len(p.roots), On: len(p.on), Off: len(p.off)}
	now := time.Now()
	for _, n := range p.on {
		if _, err := a.UseAvatar(n, true, "", now); err != nil {
			return out, err
		}
	}
	for _, n := range p.off {
		if _, err := a.UseAvatar(n, false, "", now); err != nil && !errors.Is(err, errLastAvatar) {
			return out, err
		}
	}
	if err := a.nameAccounts(p.names, "picker", now); err != nil {
		return out, fmt.Errorf("the ticked ones are added, but an account's name was not saved: %w", err)
	}
	a.clearNewFolders()
	// Counts only: never a name, key or path.
	log.Printf("picker: %d chat log folders added, %d avatars or accounts on, %d off, %d folders ticked, %d unticked",
		out.Folders, out.On, out.Off, len(p.foldersOn), len(p.foldOff))
	out.Reading = a.StartUpdate(true)
	if !out.Reading {
		// Turning an avatar on started one already.
		a.mu.Lock()
		out.Reading = a.running
		a.mu.Unlock()
	}
	return out, nil
}

// SetFolder ticks or unticks one folder of a chat log folder read with
// its subfolders (Settings, Chats). Unticking stops reading it; nothing is
// deleted from the archive. Ticking reads it at once, with its account.
func (a *App) SetFolder(root, ref string, on bool) (PickAdded, error) {
	cfg := a.Config()
	if !isRoot(cfg, root) {
		return PickAdded{}, &query.Error{Msg: "That folder is not in the list."}
	}
	st := PickStep{Viewer: PickOther, Rows: []PickRow{}, roots: []pickRoot{{path: root, deep: cfg.deep(root), exists: true}}}
	if err := a.fillRows(cfg, &st); err != nil {
		return PickAdded{}, err
	}
	var row *PickRow
	for i := range st.Rows {
		if st.Rows[i].Ref == ref && st.Rows[i].Kind == "folder" {
			row = &st.Rows[i]
		}
	}
	if row == nil {
		return PickAdded{}, &query.Error{Msg: "That folder is not there any more."}
	}
	var onList, offList []string
	if on {
		onList = []string{row.dir}
	} else {
		offList = []string{row.dir}
	}
	// The account's other folders keep what they are now: an account not
	// answered yet has them all read, so they are written down as read.
	for _, r := range st.Rows {
		if r.name == row.name && r.Ref != ref && r.Kind == "folder" && !r.New {
			if r.Ticked {
				onList = append(onList, r.dir)
			} else {
				offList = append(offList, r.dir)
			}
		}
	}
	if err := a.switchTo(func(c *Config) { withFolders(c, onList, offList) }); err != nil {
		return PickAdded{}, err
	}
	out := PickAdded{}
	if on {
		if _, err := a.UseAvatar(row.name, true, "", time.Now()); err != nil {
			return out, err
		}
		out.On, out.Reading = 1, a.StartUpdate(true)
	} else {
		out.Off = 1
	}
	a.clearNewFolders()
	log.Printf("picker: 1 folder %s", map[bool]string{true: "ticked", false: "unticked"}[on])
	return out, nil
}

// NewFolder is the bell's "Found a new chat folder. Want it?" for one
// chat log folder: Count folders found in it since the user last answered.
type NewFolder struct {
	Root     int    `json:"root"` // the chat log folder, by its place in Status.LogRoots
	Viewer   string `json:"viewer"`
	Count    int    `json:"count"`
	NoticeID string `json:"notice"`
	// Folder is, by ref, the new folder (one found) or the chat log
	// folder it is in (several), for Show me this folder (v0.22.4).
	Folder string `json:"folder,omitempty"`
}

// newFolder is one folder found that the user has not answered for.
type newFolder struct{ root, dir string }

// notePlaces runs before an update reads: in each chat log folder read
// with its subfolders, an account none of whose folders was answered yet
// has them all written down as read (they are read now, as before); in an
// account answered already, a folder never answered is new, kept for the
// bell and not read. It returns the folder rule for the update. Folder
// listings only.
func (a *App) notePlaces(cfg Config, read func(string) bool) func(update.Avatar, string) bool {
	on := folderSet(cfg.Settings.LogFolders)
	off := folderSet(cfg.Settings.LogFoldersOff)
	var record []string
	var fresh []newFolder
	answeredAv := map[string]bool{}
	for _, root := range cfg.LogRoots {
		if !cfg.deep(root) {
			continue
		}
		avs, err := cfg.findAvatars(root)
		if err != nil {
			continue
		}
		for _, av := range avs {
			pls, err := update.Places(av)
			if err != nil {
				continue
			}
			answered := false
			for _, p := range pls {
				if on[folderKey(p.Dir)] || off[folderKey(p.Dir)] {
					answered = true
				}
			}
			if !answered {
				if read != nil && !read(av.Name) {
					continue
				}
				for _, p := range pls {
					record = append(record, p.Dir)
					on[folderKey(p.Dir)] = true
				}
				answeredAv[folderKey(av.Dir)] = true
				continue
			}
			answeredAv[folderKey(av.Dir)] = true
			for _, p := range pls {
				if !on[folderKey(p.Dir)] && !off[folderKey(p.Dir)] {
					fresh = append(fresh, newFolder{root: root, dir: p.Dir})
				}
			}
		}
	}
	if len(record) > 0 {
		if err := a.switchTo(func(c *Config) { withFolders(c, record, nil) }); err != nil {
			log.Printf("picker: %d folders could not be written down as read (%v)", len(record), err)
		} else {
			log.Printf("picker: %d folders written down as read", len(record))
		}
	}
	a.mu.Lock()
	before := a.newFolders
	a.newFolders = fresh
	a.mu.Unlock()
	// Logged once per folder (v0.22.3): one still waiting for an answer
	// from an earlier check is not new again.
	waiting := map[string]bool{}
	for _, f := range before {
		waiting[folderKey(f.dir)] = true
	}
	added := 0
	for _, f := range fresh {
		if !waiting[folderKey(f.dir)] {
			added++
		}
	}
	if added > 0 {
		log.Printf("picker: %d new chat folders found, not read until answered", added)
	}
	return func(av update.Avatar, dir string) bool {
		if !answeredAv[folderKey(av.Dir)] {
			return true
		}
		return on[folderKey(dir)]
	}
}

func (a *App) clearNewFolders() {
	a.mu.Lock()
	a.newFolders = nil
	a.mu.Unlock()
}

// newFolderNotes are the bell's notes, one per chat log folder.
func (a *App) newFolderNotes(cfg Config) []NewFolder {
	a.mu.Lock()
	fresh := a.newFolders
	a.mu.Unlock()
	var out []NewFolder
	for _, f := range fresh {
		n := slices.IndexFunc(cfg.LogRoots, func(r string) bool { return same(r, f.root) })
		if n < 0 {
			continue
		}
		if i := slices.IndexFunc(out, func(x NewFolder) bool { return x.Root == n }); i >= 0 {
			out[i].Count++
			out[i].Folder = shown.remember(f.root)
			continue
		}
		out = append(out, NewFolder{Root: n, Viewer: pickOfRoot(f.root, a.lastViewersQuiet()), Count: 1, NoticeID: bellID("folder-new-", f.root), Folder: shown.remember(f.dir)})
	}
	return out
}

// lastViewersQuiet is what the last look found, without looking.
func (a *App) lastViewersQuiet() []viewers.Viewer {
	a.vwMu.Lock()
	defer a.vwMu.Unlock()
	return a.vw
}

// NotNowFolders answers the bell's Not now: the new folders in one chat
// log folder are written down as not read, so the bell never asks about
// them again. Settings, Chats can still tick them.
func (a *App) NotNowFolders(n int) error {
	cfg := a.Config()
	if n < 0 || n >= len(cfg.LogRoots) {
		return &query.Error{Msg: "That folder is not in the list."}
	}
	a.mu.Lock()
	var off []string
	var keep []newFolder
	for _, f := range a.newFolders {
		if same(f.root, cfg.LogRoots[n]) {
			off = append(off, f.dir)
		} else {
			keep = append(keep, f)
		}
	}
	a.newFolders = keep
	a.mu.Unlock()
	if len(off) == 0 {
		return nil
	}
	log.Printf("picker: %d new folders kept unread", len(off))
	return a.switchTo(func(c *Config) { withFolders(c, nil, off) })
}
