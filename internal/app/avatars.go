package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"keepsake/internal/query"
	"keepsake/internal/textnorm"
	"keepsake/internal/update"
	"keepsake/internal/viewers"
)

// Which avatars Keepsake reads (v0.21.0, Settings, Chats, Avatars). Each
// avatar has one switch, "Use this avatar". OFF means: the scanner does
// not read that avatar's folder (by hand or by itself), Travel does not
// read its teleport_history.txt, and the Your avatar row, All my avatars, search
// and the Friends list leave it out. Nothing is deleted or rewritten: the
// lines already saved stay in the archive (they cannot be separated out),
// and Backup, Check archive health and Delete everything see the whole
// archive as before. ON again reads the avatar's folder at once; the
// archive's fingerprints keep out lines it already has.
//
// The list is this computer's own (avatars.json in the settings folder),
// keyed by the avatar's folder name, never in the synced archive: each
// computer reads its own folders, so each decides for itself. Reset
// settings keeps it (it is a hand decision, like sorting); Delete
// everything removes it with the settings.
//
// The first time the list is made, every avatar folder found and every
// avatar already in the archive is ON, so an existing install changes
// nothing and asks nothing. After that an avatar folder not on the list
// is new: it is never read until the user says Use it (the bell), and Not
// now keeps it off. Each switch is one entry, kept for ever (append-only,
// like the other hand decisions) so Change History can undo and redo it.
//
// Log lines say counts only, never an avatar's name.

const avatarsName = "avatars.json"

// The Change History kind of an avatar switch.
const KindAvatar = "avatar"

// avatarEntry is one switch, or the undo or redo of one.
type avatarEntry struct {
	ID   int       `json:"id"`
	At   time.Time `json:"at"`
	Kind string    `json:"kind"`           // KindAvatar, "undo" or "redo"
	Name string    `json:"name,omitempty"` // the avatar's folder name
	On   bool      `json:"on,omitempty"`
	Via  string    `json:"via,omitempty"` // "bell" (Use it), "notnow" (Not now) or "" (Settings)
	Ref  int       `json:"ref,omitempty"` // for undo and redo: the entry
	By   string    `json:"by"`
}

// avatarsFile is avatars.json.
type avatarsFile struct {
	Version int `json:"version"`
	// Start are the avatars that were ON when the list was first made,
	// by key, with their folder names.
	Start map[string]string `json:"start"`
	// StartOff are the avatars the first-run guide (v0.21.1) left
	// unticked: OFF from the start, with no Change History entry. A
	// Keepsake older than v0.21.1 does not know this key; to it these
	// avatars are new, so its bell asks before reading them.
	StartOff map[string]string `json:"startOff,omitempty"`
	Entries  []avatarEntry     `json:"entries"`
}

// avatarState is what the list adds up to now.
type avatarState struct {
	on     map[string]bool   // key -> on, for every avatar on the list
	names  map[string]string // key -> folder name
	undone map[int]bool
	latest map[string]int // key -> the switch in effect for it (0: none, Start)
	byID   map[int]avatarEntry
}

func deriveAvatars(f avatarsFile) avatarState {
	st := avatarState{on: map[string]bool{}, names: map[string]string{}, undone: map[int]bool{}, latest: map[string]int{}, byID: map[int]avatarEntry{}}
	for k, n := range f.Start {
		st.on[k], st.names[k] = true, n
	}
	for k, n := range f.StartOff {
		if _, ok := f.Start[k]; !ok {
			st.on[k], st.names[k] = false, n
		}
	}
	for _, e := range f.Entries {
		st.byID[e.ID] = e
		switch e.Kind {
		case "undo":
			st.undone[e.Ref] = true
		case "redo":
			delete(st.undone, e.Ref)
		}
	}
	for _, e := range f.Entries {
		if e.Kind != KindAvatar {
			continue
		}
		k := textnorm.Key(e.Name)
		st.names[k] = e.Name
		if st.undone[e.ID] {
			continue
		}
		st.on[k], st.latest[k] = e.On, e.ID
	}
	// An avatar whose every switch is undone goes back to how it started:
	// ON if it was there when the list was made, else new again.
	for k := range st.names {
		if st.latest[k] != 0 {
			continue
		}
		if _, ok := f.Start[k]; ok {
			st.on[k] = true
		} else if _, ok := f.StartOff[k]; ok {
			st.on[k] = false
		} else {
			delete(st.on, k)
		}
	}
	return st
}

func (st avatarState) decided(name string) bool { _, ok := st.on[textnorm.Key(name)]; return ok }
func (st avatarState) isOn(name string) bool    { return st.on[textnorm.Key(name)] }
func (st avatarState) isOff(name string) bool {
	on, ok := st.on[textnorm.Key(name)]
	return ok && !on
}

// avatarsCache is avatars.json as last read, kept until the file changes.
type avatarsCache struct {
	path string
	size int64
	mod  time.Time
	file avatarsFile
	ok   bool   // file was read without trouble (or is not there yet)
	have bool   // the file is there
	use  bool   // file holds a list to go by: read now, or the last good one when it is damaged
	warn string // why it could not be read
}

func (a *App) avatarsPath() string { return filepath.Join(a.Config().StateDir, avatarsName) }

// loadAvatars reads the list, from memory when the file has not changed.
// A damaged file is reported and not used: the last good list read this
// run stands in for it, or, with none, every avatar is read as before
// v0.21.0, so nothing is ever lost. The file is never rewritten until the
// user switches an avatar (see saveAvatars).
func (a *App) loadAvatars() avatarsCache {
	path := a.avatarsPath()
	a.avMu.Lock()
	defer a.avMu.Unlock()
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		a.av = avatarsCache{path: path, ok: true}
		return a.av
	}
	if err == nil && a.av.path == path && a.av.have && a.av.size == info.Size() && a.av.mod.Equal(info.ModTime()) {
		return a.av
	}
	c := avatarsCache{path: path, have: true}
	if err == nil {
		c.size, c.mod = info.Size(), info.ModTime()
		var b []byte
		if b, err = os.ReadFile(path); err == nil {
			err = json.Unmarshal(b, &c.file)
		}
	}
	if err != nil {
		c.warn = "Keepsake could not read its list of avatars (" + avatarsName + " in the settings folder), so it reads every avatar until you switch one on or off again."
		if a.av.use && a.av.path == path {
			c.file, c.use = a.av.file, true // the last good list read this run
			c.warn = "Keepsake could not read its list of avatars (" + avatarsName + " in the settings folder), so it goes by the list it read last until you switch an avatar on or off again."
		}
		// Never the error itself: it can hold the path.
		log.Printf("avatars: the list could not be read; using %s until it is fixed", map[bool]string{true: "the last good one", false: "every avatar"}[c.use])
		a.av = c
		return c
	}
	c.ok, c.use = true, true
	a.av = c
	return c
}

// saveAvatars writes the list in one step (a crash leaves the old file or
// the new one). A damaged file is first set aside, never overwritten.
func (a *App) saveAvatars(f avatarsFile) error {
	path := a.avatarsPath()
	c := a.loadAvatars()
	if c.have && !c.ok {
		aside := path + ".damaged-" + time.Now().Format("20060102-150405")
		if err := os.Rename(path, aside); err != nil {
			return err
		}
	}
	if f.Version == 0 {
		f.Version = 1
	}
	if f.Start == nil {
		f.Start = map[string]string{}
	}
	if f.Entries == nil {
		f.Entries = []avatarEntry{}
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".avatars-*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(append(b, '\n'))
	if err = errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	a.avMu.Lock()
	a.av = avatarsCache{} // read again next time
	a.avMu.Unlock()
	a.forgetCounts()
	return nil
}

// HiddenAvatars are the avatars turned off, by folder name, sorted. The
// Avatar row, search, the reading pane and the Friends list leave them
// out.
func (a *App) HiddenAvatars() []string {
	st := deriveAvatars(a.loadAvatars().file)
	var out []string
	for k, on := range st.on {
		if !on {
			out = append(out, st.names[k])
		}
	}
	sort.Strings(out)
	return out
}

// foundAvatars lists the avatar folders in the chat log folders, by key,
// first spelling found, each read deep or flat as cfg says (v0.22.1). It
// reads folder listings only.
func foundAvatars(cfg Config, roots []string) ([]update.Avatar, map[string]bool) {
	var out []update.Avatar
	seen := map[string]bool{}
	for _, root := range roots {
		avs, err := cfg.findAvatars(root)
		if err != nil {
			continue
		}
		for _, av := range avs {
			out = append(out, av)
			seen[textnorm.Key(av.Name)] = true
		}
	}
	return out, seen
}

// archiveAvatars are the avatars the search index holds chats of, with
// their line counts.
func (a *App) archiveAvatars() map[string]struct {
	name  string
	lines int
} {
	out := map[string]struct {
		name  string
		lines int
	}{}
	if st, err := a.Index().Stats(); err == nil {
		for _, av := range st.Avatars {
			out[textnorm.Key(av.Name)] = struct {
				name  string
				lines int
			}{av.Name, av.Lines}
		}
	}
	return out
}

// checkAvatars runs before an update reads the chat logs. The first time,
// it makes the list: every avatar folder found and every avatar already
// in the archive is ON. It notes which folders are new (not on the list)
// for the bell, and returns which folders the update may read.
func (a *App) checkAvatars(cfg Config, roots []string) func(name string) bool {
	found, _ := foundAvatars(cfg, roots)
	c := a.loadAvatars()
	if c.ok && !c.have && len(found) > 0 {
		f := avatarsFile{Version: 1, Start: map[string]string{}}
		for _, av := range found {
			if _, ok := f.Start[textnorm.Key(av.Name)]; !ok {
				f.Start[textnorm.Key(av.Name)] = av.Name
			}
		}
		for k, av := range a.archiveAvatars() {
			if _, ok := f.Start[k]; !ok {
				f.Start[k] = av.name
			}
		}
		if err := a.saveAvatars(f); err != nil {
			log.Printf("avatars: the list could not be made (%v); every avatar is read", err)
		} else {
			log.Printf("avatars: list made, %d on, 0 off", len(f.Start))
		}
		c = a.loadAvatars()
	}
	if !c.use {
		// No list (nothing found yet) or a damaged one with nothing
		// better: read every avatar, as before v0.21.0.
		a.avMu.Lock()
		a.avNew = nil
		a.avMu.Unlock()
		return nil
	}
	st := deriveAvatars(c.file)
	var fresh []string
	on, off := 0, 0
	seen := map[string]bool{}
	for _, av := range found {
		k := textnorm.Key(av.Name)
		if seen[k] {
			continue
		}
		seen[k] = true
		switch {
		case !st.decided(av.Name):
			fresh = append(fresh, av.Name)
		case st.isOn(av.Name):
			on++
		default:
			off++
		}
	}
	sort.Strings(fresh)
	a.avMu.Lock()
	a.avNew = fresh
	a.avMu.Unlock()
	// Counts only, never a name.
	log.Printf("avatars: %d on, %d off, %d new", on, off, len(fresh))
	return st.isOn
}

// NewAvatars are the avatar folders the last check for new chats found
// that are not on the list yet, for the bell. Each is asked about once
// ("Found chats from another avatar of yours…"); none is read until the user says Use
// it.
func (a *App) NewAvatars() []string {
	a.avMu.Lock()
	list := append([]string(nil), a.avNew...)
	a.avMu.Unlock()
	if len(list) == 0 {
		return nil
	}
	c := a.loadAvatars()
	if !c.use {
		return nil // no list (Delete everything removed it): nothing is new yet
	}
	st := deriveAvatars(c.file)
	var out []string
	for _, n := range list {
		if !st.decided(n) {
			out = append(out, n)
		}
	}
	return out
}

// AvatarRow is one avatar in Settings, Avatars.
type AvatarRow struct {
	Name   string     `json:"name"`
	Files  int        `json:"files"`            // chat files in its folder on this computer
	Newest *time.Time `json:"newest,omitempty"` // when the newest of them last changed
	Lines  int        `json:"lines"`            // its lines in the archive
	On     bool       `json:"on"`
	New    bool       `json:"new,omitempty"`    // a folder not on the list yet: not read until Use it
	Here   bool       `json:"here"`             // its folder is in this computer's chat log folders
	Locked bool       `json:"locked,omitempty"` // the last avatar on: it cannot be turned off
	// Label is what the page shows: an account's label (Aurora's,
	// v0.21.2, never the key), or the name the user gave any avatar
	// (v0.23.2). Own is the user's own name for it ("" for none), Beta set
	// for Aurora's.
	Account bool   `json:"account,omitempty"`
	Label   string `json:"label"`
	Own     string `json:"own,omitempty"`
	Beta    bool   `json:"beta,omitempty"`
	// Default is what it shows with no name of the user's: an account's
	// default label, "Aurora account 2" (v0.23.1), or the avatar's own
	// name (v0.23.2). KeyEnd is an account key's ending
	// (viewers.KeyEnd), shown beside its label.
	Default string `json:"default,omitempty"`
	KeyEnd  string `json:"keyEnd,omitempty"`
	// Also are the names it had before (v1.2.3, "Also known as…").
	Also []string `json:"also,omitempty"`
	// Where (v0.99.3) are its folders on this computer, in full, as the
	// page shows them: more than one when the same name is in two places.
	Where []string `json:"where,omitempty"`
	// NearbyQuiet: its nearby chat warning is turned off (v1.2.1, see
	// nearbywarn.go).
	NearbyQuiet bool `json:"nearbyQuiet,omitempty"`
}

// AvatarsView is Settings, Avatars.
type AvatarsView struct {
	Avatars []AvatarRow `json:"avatars"`
	On      int         `json:"on"`
	Off     int         `json:"off"`
	Warn    string      `json:"warn,omitempty"`
}

// Avatars lists every avatar Keepsake knows on this computer: the folders
// in the chat log folders, the avatars on the list, and the avatars the
// archive holds chats of (imported ones, or another computer's). It reads
// folder listings only.
func (a *App) Avatars() AvatarsView {
	c := a.loadAvatars()
	st := deriveAvatars(c.file)
	cfg := a.Config()
	found, _ := foundAvatars(cfg, cfg.LogRoots)
	rows := map[string]*AvatarRow{}
	dirs := map[string][]string{}
	var order []string
	row := func(name string) *AvatarRow {
		k := textnorm.Key(name)
		r := rows[k]
		if r == nil {
			r = &AvatarRow{Name: name}
			rows[k] = r
			order = append(order, k)
		}
		return r
	}
	for _, av := range found {
		r := row(av.Name)
		n, newest := update.Tally(av)
		r.Here, r.Files = true, r.Files+n
		dirs[textnorm.Key(av.Name)] = append(dirs[textnorm.Key(av.Name)], av.Dir)
		if !newest.IsZero() && (r.Newest == nil || newest.After(*r.Newest)) {
			t := newest
			r.Newest = &t
		}
	}
	for k, n := range st.names {
		if _, ok := rows[k]; !ok {
			row(n)
		}
	}
	for _, av := range a.archiveAvatars() {
		row(av.name).Lines = av.lines
	}
	v := AvatarsView{Avatars: []AvatarRow{}, Warn: c.warn}
	for _, k := range order {
		r := rows[k]
		r.NearbyQuiet = slices.Contains(cfg.Settings.NearbyQuiet, k)
		switch {
		case !c.use:
			r.On = true // no list yet: every avatar is read
		case st.decided(r.Name):
			r.On = st.isOn(r.Name)
		case r.Here:
			r.New = true // found, never decided: not read
		default:
			r.On = true // only in the archive: shown until turned off
		}
		if r.On {
			v.On++
		} else {
			v.Off++
		}
		v.Avatars = append(v.Avatars, *r)
	}
	if v.On == 1 {
		for i := range v.Avatars {
			v.Avatars[i].Locked = v.Avatars[i].On
		}
	}
	l := a.labeler()
	also, _ := a.oldNames()
	for i := range v.Avatars {
		r := &v.Avatars[i]
		r.Also = also[textnorm.Key(r.Name)]
		r.Label, r.Own, r.Default = l.label(r.Name), l.own(r.Name), l.defaultAs(r.Name, false)
		if viewers.IsAccount(r.Name) {
			r.Account, r.Beta, r.KeyEnd = true, l.isAurora(r.Name), viewers.KeyEnd(r.Name)
		}
		for _, d := range dirs[textnorm.Key(r.Name)] {
			r.Where = append(r.Where, l.shownPath(d, r.Beta))
		}
	}
	sort.Slice(v.Avatars, func(i, j int) bool {
		return strings.ToLower(v.Avatars[i].Label) < strings.ToLower(v.Avatars[j].Label)
	})
	return v
}

// errLastAvatar is the plain sentence when the user would turn off every
// avatar.
var errLastAvatar = &query.Error{Msg: "Keepsake needs at least one avatar to read. Turn another avatar on first, then turn this one off."}

// AvatarChange is what a switch did, for the page.
type AvatarChange struct {
	Name    string `json:"name"`
	On      bool   `json:"on"`
	Changed bool   `json:"changed"` // false: it was already so; nothing was written
	Reading bool   `json:"reading"` // an update was started to read it in now
}

// UseAvatar turns an avatar on or off: Settings' switch, or the bell's Use
// it (via "bell") and Not now (via "notnow", which keeps a new folder
// off). Turning one on reads it in at once.
func (a *App) UseAvatar(name string, on bool, via string, now time.Time) (AvatarChange, error) {
	if via != "" && via != "bell" && via != "notnow" {
		return AvatarChange{}, errors.New("unknown choice")
	}
	if via == "notnow" && on {
		return AvatarChange{}, errors.New("not now keeps an avatar off")
	}
	if strings.HasPrefix(name, "acct-") {
		// An account named by its ref (v0.21.2): the page never needs
		// the key.
		if n := a.resolveAvatar(name); n != "" {
			name = n
		}
	}
	v := a.Avatars()
	var row *AvatarRow
	for i := range v.Avatars {
		if textnorm.Key(v.Avatars[i].Name) == textnorm.Key(name) {
			row = &v.Avatars[i]
		}
	}
	if row == nil {
		return AvatarChange{}, &query.Error{Msg: "Keepsake doesn't know that avatar on this computer."}
	}
	out := AvatarChange{Name: row.Name, On: on}
	c := a.loadAvatars()
	st := deriveAvatars(c.file)
	if c.use && st.decided(row.Name) && st.isOn(row.Name) == on {
		return out, nil
	}
	if !on && row.On && v.On <= 1 {
		return out, errLastAvatar
	}
	f := c.file
	if !c.use {
		// No usable list yet: make one now from what every avatar is
		// (they are all read), then add this switch.
		f = avatarsFile{Version: 1, Start: map[string]string{}}
		for _, r := range v.Avatars {
			if r.On {
				f.Start[textnorm.Key(r.Name)] = r.Name
			}
		}
	}
	f.Entries = append(append([]avatarEntry{}, f.Entries...), avatarEntry{ID: nextAvatarID(f), At: now, Kind: KindAvatar, Name: row.Name, On: on, Via: via, By: "you"})
	if err := a.saveAvatars(f); err != nil {
		return out, err
	}
	out.Changed = true
	a.logAvatars()
	if on {
		out.Reading = a.readNow()
	}
	return out, nil
}

// UndoAvatar undoes (or, redo true, redoes) one avatar switch from Change
// History. It is refused when it would leave no avatar on. If the avatar
// ends up on, it is read in at once.
func (a *App) UndoAvatar(id int, redo bool, now time.Time) (AvatarChange, error) {
	c := a.loadAvatars()
	if !c.use {
		return AvatarChange{}, &query.Error{Msg: "That change is not in Change History any more."}
	}
	st := deriveAvatars(c.file)
	e, ok := st.byID[id]
	if !ok || e.Kind != KindAvatar {
		return AvatarChange{}, &query.Error{Msg: "That change is not in Change History any more."}
	}
	if redo != st.undone[id] {
		if redo {
			return AvatarChange{}, &query.Error{Msg: "That change is in effect already."}
		}
		return AvatarChange{}, &query.Error{Msg: "That change is undone already."}
	}
	kind := "undo"
	if redo {
		kind = "redo"
	}
	f := c.file
	f.Entries = append(append([]avatarEntry{}, f.Entries...), avatarEntry{ID: nextAvatarID(f), At: now, Kind: kind, Ref: id, By: "you"})
	after := deriveAvatars(f)
	on := 0
	for _, r := range a.Avatars().Avatars {
		switch {
		case after.decided(r.Name):
			if after.isOn(r.Name) {
				on++
			}
		case !r.Here:
			on++ // only in the archive: shown
		}
	}
	if on == 0 {
		return AvatarChange{}, errLastAvatar
	}
	if err := a.saveAvatars(f); err != nil {
		return AvatarChange{}, err
	}
	out := AvatarChange{Name: e.Name, On: after.isOn(e.Name), Changed: true}
	a.logAvatars()
	a.refreshNewAvatars()
	if out.On && !st.isOn(e.Name) {
		out.Reading = a.readNow()
	}
	return out, nil
}

// refreshNewAvatars puts an avatar back in the bell at once when an Undo or
// Redo leaves it undecided while its folder is in this computer's chat log
// folders (v0.21.1). Before, the bell asked again only after the next
// check for new chats.
func (a *App) refreshNewAvatars() {
	var add []string
	for _, r := range a.Avatars().Avatars {
		if r.New {
			add = append(add, r.Name)
		}
	}
	a.avMu.Lock()
	defer a.avMu.Unlock()
	have := map[string]bool{}
	for _, n := range a.avNew {
		have[textnorm.Key(n)] = true
	}
	for _, n := range add {
		if !have[textnorm.Key(n)] {
			a.avNew = append(a.avNew, n)
		}
	}
	sort.Strings(a.avNew)
}

func nextAvatarID(f avatarsFile) int {
	id := 0
	for _, e := range f.Entries {
		id = max(id, e.ID)
	}
	return id + 1
}

// readNow reads the chat logs at once, as Check for new chats does, so an
// avatar turned on is read in with the progress panel. It reports whether
// an update started (one may be running already; the next one reads it).
func (a *App) readNow() bool {
	return a.StartUpdate(true)
}

// logAvatars logs how many avatars are on and off: counts only.
func (a *App) logAvatars() {
	st := deriveAvatars(a.loadAvatars().file)
	on, off := 0, 0
	for _, v := range st.on {
		if v {
			on++
		} else {
			off++
		}
	}
	log.Printf("avatars: %d on, %d off", on, off)
}

// avatarHistory is the avatar switches for Change History, in the same
// shape as sorting decisions (Store "avatars"). To is "on" or "off"; Via
// "notnow" marks a new folder kept off with Not now.
//
// An account's entry (v0.23.2) answers with its label ("Aurora account
// 2", or the user's name for it) instead of its folder name, which is
// the whole key: the page never draws a key, and now the answer never
// holds one either. avatars.json still keeps the folder name, and Undo
// and Redo go by the entry's ID.
func (a *App) avatarHistory() ([]HistoryEntry, string) {
	c := a.loadAvatars()
	st := deriveAvatars(c.file)
	l := a.labeler()
	var out []HistoryEntry
	for _, e := range c.file.Entries {
		if e.Kind != KindAvatar {
			continue
		}
		to := "off"
		if e.On {
			to = "on"
		}
		he := HistoryEntry{Store: "avatars", Undone: st.undone[e.ID], Current: st.latest[textnorm.Key(e.Name)] == e.ID}
		he.ID, he.At, he.Kind, he.Name, he.To, he.Via, he.By = e.ID, e.At, KindAvatar, e.Name, to, e.Via, e.By
		if viewers.IsAccount(e.Name) {
			he.Name = l.label(e.Name)
		}
		out = append(out, he)
	}
	return out, c.warn
}

// avatarNoticeID is the bell's id for a new avatar folder: "avatar-" and
// the folder name when it is plain (small letters, digits, _ . -), else
// a short checksum of it, so the id stays a short word.
func avatarNoticeID(name string) string { return bellID("avatar-", name) }

// bellID is a bell id: prefix and the name when it is plain (small
// letters, digits, _ . -), else a short checksum of it, so the id stays
// a short word and never holds a path (v0.21.1: viewers and gone
// folders too).
func bellID(prefix, name string) string {
	k := textnorm.Key(name)
	plain := len(k) <= 32 && len(prefix)+len(k) <= 40 && k != ""
	for _, r := range k {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '.' || r == '-') {
			plain = false
		}
	}
	if plain {
		return prefix + k
	}
	var h uint32 = 2166136261
	for _, b := range []byte(k) {
		h = (h ^ uint32(b)) * 16777619
	}
	return fmt.Sprintf("%s%08x", prefix, h)
}
