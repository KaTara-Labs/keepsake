package app

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"keepsake/internal/archive"
	"keepsake/internal/joined"
	"keepsake/internal/query"
	"keepsake/internal/textnorm"
	"keepsake/internal/update"
	"keepsake/internal/viewers"
)

// Account names (v0.21.2). Aurora names each account's folder with the
// avatar's key, so the archive files that account's lines under the key,
// as it files a Firestorm avatar's under its folder name: the archive and
// its fingerprints are exactly as before. The page never shows the whole
// key. It shows "Aurora account 2" (v0.23.1; before that "Aurora account
// (key ending 4c3d)"), or the name the user gave the account with "Name
// this account".
//
// The number is given the first time Keepsake sees the account (in a
// look for viewers, a chat log folder, the picker or the archive) and
// kept, so it never shuffles when another account turns up, and two
// accounts never share one. Since v0.23.2 the key's last AccountEndLen
// characters show beside the label ("Aurora account 1 ending in 3ff23")
// where there is room, and in the hover tip where there is not.
//
// Since v0.23.2 every avatar can be given a name the page shows instead
// of its own (someone may not like "bubba_jones343" and want to see
// the name they took in world): Firestorm's and the official viewer's
// avatars too, not only Aurora's accounts. Their own name stays the
// avatar's id, so searching, filters and "Your avatar" go on working,
// chat text is never rewritten, and exports keep the original name.
//
// A name is a label, with one more use since v1.2.3: a folder named with a
// key is always the user's own account, so the name they give it also says
// which lines in it are theirs (ownnames.go, index/self.go). It is kept on
// this computer, beside the avatar list (avatar-labels.json in the settings
// folder), keyed by the folder's name. It never renames or touches a folder or a chat file, and no chat
// in the archive changes. Since v1.2.0 a copy of the names in effect is in
// this computer's notebook, for the other computers (shareLabels). An empty name goes back to the default label.
// Since v0.23.1 every name given, changed or cleared is an entry kept for
// ever (append-only, like the other hand decisions), so Change History
// can undo and redo it. Reset settings keeps the file (a hand decision,
// like the avatar list); Delete everything removes it with the list.
//
// Log lines say counts only, never a key, a name or a label.

const labelsName = "avatar-labels.json"

// maxLabel bounds a label's length, in characters.
const maxLabel = 60

// The Change History kind of a name given, changed or cleared.
const KindLabel = "label"

// labelEntry is one name given, changed or cleared, or the undo or redo
// of one.
type labelEntry struct {
	ID    int       `json:"id"`
	At    time.Time `json:"at"`
	Kind  string    `json:"kind"`            // KindLabel, "undo" or "redo"
	Key   string    `json:"key,omitempty"`   // textnorm.Key of the account's folder name
	Label string    `json:"label,omitempty"` // the name given; "" puts the default label back
	// Via is where it was done: "picker", "guide", "bell", "chip" (the
	// Search page's Your avatar row), "profile" (v1.2.3) or "" (Settings).
	Via string `json:"via,omitempty"`
	Ref int    `json:"ref,omitempty"` // for undo and redo: the entry
	// Name is the avatar's own name (v0.23.2), for an avatar that is not
	// an account, so Change History can say whose name it was. Never set
	// for an account: its folder name is the key.
	Name string `json:"name,omitempty"`
	By   string `json:"by"`
	// Order is the time this entry counts from when At would not do:
	// another computer whose clock runs ahead gave a later name (v1.2.0).
	Order *time.Time `json:"order,omitempty"`
}

func (e labelEntry) when() time.Time {
	if e.Order != nil {
		return *e.Order
	}
	return e.At
}

// labelsFile is avatar-labels.json. Version 1 (v0.21.2 to v0.23.0) had
// Labels only; a Keepsake that old still reads Labels, which always holds
// the names in effect now.
type labelsFile struct {
	Version int               `json:"version"`
	Labels  map[string]string `json:"labels"` // textnorm.Key of the folder name -> the user's label, as in effect now
	// Start are the names given before Change History kept them (a
	// version 1 file's Labels).
	Start map[string]string `json:"start,omitempty"`
	// Numbers are the accounts' numbers, by key (v0.23.1).
	Numbers map[string]int `json:"numbers,omitempty"`
	Entries []labelEntry   `json:"entries,omitempty"`
}

// labelState is what the entries add up to now.
type labelState struct {
	cur    map[string]string // key -> the user's label in effect
	undone map[int]bool
	latest map[string]int // key -> the entry in effect for it (0: none, Start)
	byID   map[int]labelEntry
	over   map[string]time.Time // key -> when another computer gave the name in effect
	at     map[string]time.Time // key -> when it last changed, by an undo or redo too
}

func deriveLabels(f labelsFile) labelState {
	st := labelState{cur: map[string]string{}, undone: map[int]bool{}, latest: map[string]int{}, byID: map[int]labelEntry{}, at: map[string]time.Time{}}
	for k, v := range f.Start {
		if v != "" {
			st.cur[k] = v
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
		k := e.Key
		if e.Kind != KindLabel {
			k = st.byID[e.Ref].Key
		}
		if t := e.when(); t.After(st.at[k]) {
			st.at[k] = t
		}
	}
	for _, e := range f.Entries {
		if e.Kind != KindLabel || st.undone[e.ID] {
			continue
		}
		st.latest[e.Key] = e.ID
		if e.Label == "" {
			delete(st.cur, e.Key)
		} else {
			st.cur[e.Key] = e.Label
		}
	}
	return st
}

func (a *App) labelsPath() string { return filepath.Join(a.Config().StateDir, labelsName) }

// readLabels reads avatar-labels.json. A missing file is an empty one; a
// damaged one is too, and says so (bad), and is set aside, never written
// over, at the next save.
func (a *App) readLabels() (f labelsFile, bad bool) {
	b, err := os.ReadFile(a.labelsPath())
	if err == nil {
		err = json.Unmarshal(b, &f)
		bad = err != nil
	}
	if err != nil {
		f = labelsFile{}
	}
	if f.Version < 2 {
		// A version 1 file: its names become the start, kept as they are.
		f.Start, f.Entries = f.Labels, nil
	}
	if f.Numbers == nil {
		f.Numbers = map[string]int{}
	}
	return f, bad
}

// loadLabels is the user's labels in effect now. A missing or damaged
// file is no labels: every account then shows its default label, and
// nothing else depends on it.
func (a *App) loadLabels() map[string]string {
	f, _ := a.readLabels()
	return a.withOthers(deriveLabels(f)).cur
}

// The names every computer in the archive gave count (v1.2.0), the newest
// first. avatar-labels.json is in the settings folder, which no other
// computer sees, so each computer keeps what its file adds up to in its
// notebook too (archive.NamesName): never read back by the computer that
// wrote it, only by the others.

// namesFile is avatar-names.json.
type namesFile struct {
	Version int                  `json:"version"`
	Names   map[string]namedThen `json:"names"` // textnorm.Key of the folder name -> its name
}

// namedThen is one avatar's name and when it was given ("" and a time: put
// back to its own).
type namedThen struct {
	Label string    `json:"label"`
	At    time.Time `json:"at"`
}

// shareLabels writes this computer's names into its notebook, if they are
// not there as they are now. A failure costs nothing here: it is tried
// again at the next start or change.
func (a *App) shareLabels(f labelsFile) {
	a.mu.Lock()
	dir, id := a.cfg.DataDir, a.Computer.ID
	a.mu.Unlock()
	st := deriveLabels(f)
	out := namesFile{Version: 1, Names: map[string]namedThen{}}
	for k, v := range st.cur {
		out.Names[k] = namedThen{Label: v, At: st.at[k]}
	}
	for k, t := range st.at {
		if _, ok := out.Names[k]; !ok && k != "" {
			out.Names[k] = namedThen{At: t}
		}
	}
	path := filepath.Join(dir, archive.NotebooksDir, id, archive.NamesName)
	was, err := os.ReadFile(path)
	if err != nil && len(out.Names) == 0 {
		return
	}
	b, err := json.MarshalIndent(out, "", " ")
	if err != nil || bytes.Equal(was, append(b, '\n')) {
		return
	}
	if err := archive.WriteFile(path, append(b, '\n')); err != nil {
		log.Print("avatars: the names could not be written beside the archive; tried again next time")
	}
}

// withOthers adds the names given on other computers to st: for each
// avatar the newest counts. over holds the avatars whose name is another
// computer's.
func (a *App) withOthers(st labelState) labelState {
	st.over = map[string]time.Time{}
	a.mu.Lock()
	dir, id := a.cfg.DataDir, a.Computer.ID
	a.mu.Unlock()
	root := filepath.Join(dir, archive.NotebooksDir)
	books, _ := os.ReadDir(root)
	for _, b := range books {
		if !b.IsDir() || b.Name() == id {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, b.Name(), archive.NamesName))
		if err != nil {
			continue
		}
		var f namesFile
		if json.Unmarshal(data, &f) != nil {
			continue
		}
		for k, n := range f.Names {
			mine, named := st.at[k]
			if _, start := st.cur[k]; start && !named && n.At.IsZero() {
				continue // both from before times were kept: this computer's
			}
			if named && !n.At.After(mine) {
				continue
			}
			st.at[k], st.over[k] = n.At, n.At
			if n.Label == "" {
				delete(st.cur, k)
			} else {
				st.cur[k] = n.Label
			}
		}
	}
	return st
}

// writeLabels writes the file in one step, with Labels brought up to date
// for older versions. A damaged file is set aside first, never written
// over. The caller holds lblMu.
func (a *App) writeLabels(f labelsFile) error {
	path := a.labelsPath()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if b, err := os.ReadFile(path); err == nil {
		var probe labelsFile
		if json.Unmarshal(b, &probe) != nil {
			if err := os.Rename(path, path+".damaged-"+time.Now().Format("20060102-150405")); err != nil {
				return err
			}
		}
	}
	f.Version = 2
	f.Labels = deriveLabels(f).cur
	if len(f.Numbers) == 0 {
		f.Numbers = nil
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".avatar-labels-*.tmp")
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
	a.shareLabels(f)
	return nil
}

// numberAccount is an account's number: the one it was given, or the
// next one free, kept now. A number is never taken back or given twice.
func (a *App) numberAccount(k string) int {
	a.lblMu.Lock()
	defer a.lblMu.Unlock()
	f, _ := a.readLabels()
	if n := f.Numbers[k]; n > 0 {
		return n
	}
	n := 1
	for _, x := range f.Numbers {
		n = max(n, x+1)
	}
	if a.lookOnly {
		return n // nothing is kept
	}
	f.Numbers[k] = n
	if err := a.writeLabels(f); err != nil {
		log.Print("avatars: an account's number could not be saved; it is given again next time")
	} else {
		// Counts only: never the key.
		log.Printf("avatars: %d accounts numbered", len(f.Numbers))
	}
	return n
}

// auroraFolders are the Aurora account folders the last look for viewers
// found, by key, so their default label can say Aurora.
func (a *App) auroraFolders() map[string]bool {
	out := map[string]bool{}
	a.vwMu.Lock()
	vs := a.vw
	a.vwMu.Unlock()
	for _, v := range vs {
		if v.Kind != viewers.KindAurora {
			continue
		}
		for _, av := range v.Avatars {
			out[textnorm.Key(av.Folder)] = true
		}
	}
	// A chat log folder that is Aurora's accounts folder, found before a
	// look (or with -logs): its key folders are Aurora's too.
	for _, root := range a.Config().LogRoots {
		if !isAuroraRoot(root) {
			continue
		}
		avs, _ := update.FindAvatarsIn(root, true)
		for _, av := range avs {
			out[textnorm.Key(av.Name)] = true
		}
	}
	return out
}

// deep says whether a chat log folder is read with its subfolders
// (v0.22.1): Aurora's accounts folder, by its path, and the folders added
// with Find my chat logs myself (Settings.DeepLogRoots). Every other
// folder, Firestorm's above all, is read flat, exactly as before.
func (c Config) deep(root string) bool {
	if isAuroraRoot(root) {
		return true
	}
	for _, d := range c.Settings.DeepLogRoots {
		if same(d, root) {
			return true
		}
	}
	return false
}

// findAvatars lists a chat log folder's avatar folders, deep or flat as
// the folder is read.
func (c Config) findAvatars(root string) ([]update.Avatar, error) {
	return update.FindAvatarsIn(root, c.deep(root))
}

// isAuroraRoot says whether a folder is Aurora's accounts folder, by the
// path Aurora uses for it (…/Aurora/AuroraViewer/config/accounts).
func isAuroraRoot(dir string) bool {
	parts := strings.Split(filepath.ToSlash(filepath.Clean(dir)), "/")
	if len(parts) < 4 {
		return false
	}
	tail := strings.ToLower(strings.Join(parts[len(parts)-4:], "/"))
	return tail == "aurora/auroraviewer/config/accounts"
}

// labeler gives an avatar folder's name as the page shows it: the name
// the user gave it, an account's default label, or the folder name.
type labeler struct {
	a      *App
	user   map[string]string
	nums   map[string]int
	aurora map[string]bool
}

func (a *App) labeler() labeler {
	f, _ := a.readLabels()
	return labeler{a: a, user: a.withOthers(deriveLabels(f)).cur, nums: f.Numbers, aurora: a.auroraFolders()}
}

// label is what the page shows for an avatar: the user's label, the
// account's default label, or the folder name itself. Since v0.23.2 the
// user's label counts for every avatar, not only accounts.
func (l labeler) label(name string) string { return l.labelAs(name, false) }

// labelAs is label for a folder known to be Aurora's (aurora), as in the
// picker's Aurora step before the folder is added.
func (l labeler) labelAs(name string, aurora bool) string {
	if s := l.user[textnorm.Key(name)]; s != "" {
		return s
	}
	return l.defaultAs(name, aurora)
}

// defaultAs is what an avatar shows with no name of the user's: an
// account's default label, "Aurora account 2", or any other avatar's own
// (folder) name.
func (l labeler) defaultAs(name string, aurora bool) string {
	if !viewers.IsAccount(name) {
		return name
	}
	return viewers.AccountLabel(l.number(name), aurora || l.isAurora(name))
}

// shownPath is a folder's path as the page shows it (v0.99.3): a folder
// named with an account's key is written as the account's label and the
// key's ending, so a whole key never goes to the page. aurora as in
// labelAs.
func (l labeler) shownPath(path string, aurora bool) string {
	parts := strings.Split(path, string(filepath.Separator))
	for i, p := range parts {
		if viewers.IsAccount(p) {
			parts[i] = l.labelAs(p, aurora) + " ending in " + viewers.KeyEnd(p)
		}
	}
	return strings.Join(parts, string(filepath.Separator))
}

// number is an account's number, given now if it has none yet.
func (l labeler) number(name string) int {
	k := textnorm.Key(name)
	if n := l.nums[k]; n > 0 {
		return n
	}
	if l.a == nil {
		return 0
	}
	n := l.a.numberAccount(k)
	if l.nums != nil {
		l.nums[k] = n
	}
	return n
}

// own is the user's label for an account, "" for none.
func (l labeler) own(name string) string { return l.user[textnorm.Key(name)] }

func (l labeler) isAurora(name string) bool { return l.aurora[textnorm.Key(name)] }

// avatar is viewers.NewAvatar with the account's label, own name and
// default label filled in. Any other avatar keeps its folder name as Name
// (the page sends it back), with the user's own name for it in Own.
func (l labeler) avatar(name string, aurora bool) viewers.Avatar {
	aurora = aurora || l.isAurora(name)
	av := viewers.NewAvatar(name, aurora)
	if viewers.IsAccount(name) {
		av.Name, av.Own, av.Default = l.labelAs(name, aurora), l.own(name), l.defaultAs(name, aurora)
	} else {
		av.Own = l.own(name)
	}
	return av
}

// labels maps every account among names, and every avatar the user gave
// a name (v0.23.2), to what the page shows for it (the avatar row,
// results, the reading pane, Travel, Calendar): the page never shows a
// key.
func (l labeler) labels(names ...string) map[string]string {
	out := map[string]string{}
	for _, n := range names {
		if viewers.IsAccount(n) || l.own(n) != "" {
			out[n] = l.label(n)
		}
	}
	return out
}

// AccountInfo is what the page needs to rename an avatar where it shows
// (v0.23.1 for accounts, v0.23.2 for every avatar: the Your avatar row's
// Rename): what it shows with no name of the user's (an account's
// default label, any other avatar's own name), the user's own name, and
// for an account the key's ending (viewers.KeyEnd).
type AccountInfo struct {
	Default string `json:"default"`
	Own     string `json:"own,omitempty"`
	End     string `json:"keyEnd,omitempty"`
	Account bool   `json:"account,omitempty"`
}

// accounts is AccountInfo for every avatar among names.
func (l labeler) accounts(names ...string) map[string]AccountInfo {
	out := map[string]AccountInfo{}
	for _, n := range names {
		if n == "" {
			continue
		}
		out[n] = AccountInfo{Default: l.defaultAs(n, false), Own: l.own(n), End: viewers.KeyEnd(n), Account: viewers.IsAccount(n)}
	}
	return out
}

// LabelChange is what Name this account did.
type LabelChange struct {
	Label   string `json:"label"`   // the label shown now
	Own     string `json:"own"`     // the user's own label, "" for the default
	Default string `json:"default"` // the default label ("Aurora account 2")
	Changed bool   `json:"changed"` // false: it was already so, nothing was written
}

// defaultWords matches a default label: a name like it is refused, so no
// two accounts can ever show the same words.
var defaultWords = regexp.MustCompile(`(?i)^(aurora\s+)?account(\s+\d+)?$`)

// cleanLabel tidies a name typed for an avatar (spaces folded) and says
// what is wrong with it, if anything: too long, a key, markup or control
// characters (it is text only), a name like Keepsake's own for an account
// ("Aurora account 3"), another avatar's shown name, or another avatar's
// own name (v0.23.2), so two avatars never look alike. The avatar's own
// name (or an account's default label), typed again, is the same as
// clearing it: back to the original.
func (l labeler) cleanLabel(name, label string) (string, error) {
	label = strings.Join(strings.Fields(label), " ")
	if utf8.RuneCountInString(label) > maxLabel {
		return "", &query.Error{Msg: "Keep the name to 60 characters or fewer."}
	}
	if viewers.IsAccount(label) {
		return "", &query.Error{Msg: "Give the avatar a name, not a key."}
	}
	if strings.ContainsAny(label, "<>") || strings.IndexFunc(label, unicode.IsControl) >= 0 {
		return "", &query.Error{Msg: "A name is plain text: leave out < and >."}
	}
	if label == "" {
		return "", nil
	}
	k, lk := textnorm.Key(name), textnorm.Key(label)
	if lk == textnorm.Key(l.defaultAs(name, false)) {
		return "", nil // its own name or default label: the same as clearing it
	}
	if defaultWords.MatchString(label) {
		return "", &query.Error{Msg: "That is how Keepsake names an account it has no name for. Choose a name of your own."}
	}
	for o, v := range l.user {
		if o != k && textnorm.Key(v) == lk {
			return "", &query.Error{Msg: "Another avatar already shows that name. Choose a different one."}
		}
	}
	if l.a != nil {
		for _, n := range l.a.knownAvatars() {
			if textnorm.Key(n) != k && textnorm.Key(n) == lk {
				return "", &query.Error{Msg: "That is the name of another of your avatars. Choose a different one."}
			}
		}
	}
	return label, nil
}

// SetAvatarLabel gives an avatar the user's own label, or with an empty
// label puts the original back. ref names the avatar as the page knows it
// (an avatar's name, or viewers.Ref). Since v0.23.2 any avatar Keepsake
// knows on this computer can be named, not only accounts, and nothing but
// the labels file is written. via says where (see labelEntry); each
// change is kept in Change History.
func (a *App) SetAvatarLabel(ref, label, via string, now time.Time) (LabelChange, error) {
	name := a.resolveAvatar(ref)
	if name == "" {
		return LabelChange{}, &query.Error{Msg: "Keepsake does not know that avatar on this computer."}
	}
	return a.setLabel(name, label, via, now)
}

// setLabel is SetAvatarLabel for an account's folder name.
func (a *App) setLabel(name, label, via string, now time.Time) (LabelChange, error) {
	l := a.labeler()
	label, err := l.cleanLabel(name, label)
	if err != nil {
		return LabelChange{}, err
	}
	def := l.defaultAs(name, false)
	k := textnorm.Key(name)
	a.lblMu.Lock()
	f, _ := a.readLabels()
	st := a.withOthers(deriveLabels(f))
	out := LabelChange{Own: label, Default: def}
	if st.cur[k] == label {
		a.lblMu.Unlock()
		out.Label = a.labeler().label(name)
		return out, nil
	}
	e := labelEntry{ID: nextLabelID(f), At: now, Kind: KindLabel, Key: k, Label: label, Via: via, By: "you"}
	e.Order = joined.Order(now, st.over[k])
	if !viewers.IsAccount(name) {
		e.Name = name
	}
	f.Entries = append(append([]labelEntry{}, f.Entries...), e)
	err = a.writeLabels(f)
	a.lblMu.Unlock()
	if err != nil {
		return out, err
	}
	out.Changed, out.Label = true, a.labeler().label(name)
	a.applyNames()
	// Counts only: never the key, the name or the label.
	log.Printf("avatars: %d avatars named", len(deriveLabels(f).cur))
	return out, nil
}

// nameAccounts names several accounts at once (the picker's Add the
// ticked ones, the guide's Start), by folder name; an empty name is left
// out, as nothing was typed.
func (a *App) nameAccounts(names map[string]string, via string, now time.Time) error {
	for name, label := range names {
		if strings.TrimSpace(label) == "" || !viewers.IsAccount(name) {
			continue
		}
		if _, err := a.setLabel(name, label, via, now); err != nil {
			return err
		}
	}
	return nil
}

// UndoLabel undoes (or, redo true, redoes) a name given, changed or
// cleared, from Change History.
func (a *App) UndoLabel(id int, redo bool, now time.Time) (LabelChange, error) {
	a.lblMu.Lock()
	f, _ := a.readLabels()
	st := deriveLabels(f)
	e, ok := st.byID[id]
	if !ok || e.Kind != KindLabel {
		a.lblMu.Unlock()
		return LabelChange{}, &query.Error{Msg: "That change is not in Change History any more."}
	}
	if redo != st.undone[id] {
		a.lblMu.Unlock()
		if redo {
			return LabelChange{}, &query.Error{Msg: "That change is in effect already."}
		}
		return LabelChange{}, &query.Error{Msg: "That change is undone already."}
	}
	kind := "undo"
	if redo {
		kind = "redo"
	}
	f.Entries = append(append([]labelEntry{}, f.Entries...), labelEntry{ID: nextLabelID(f), At: now, Kind: kind, Ref: id, By: "you",
		Order: joined.Order(now, a.withOthers(st).over[e.Key])})
	err := a.writeLabels(f)
	a.lblMu.Unlock()
	if err != nil {
		return LabelChange{}, err
	}
	a.applyNames()
	log.Printf("avatars: an avatar's name %s", map[bool]string{true: "redone", false: "undone"}[redo])
	cur := a.withOthers(deriveLabels(f)).cur[e.Key]
	return LabelChange{Changed: true, Own: cur}, nil
}

func nextLabelID(f labelsFile) int {
	id := 0
	for _, e := range f.Entries {
		id = max(id, e.ID)
	}
	return id + 1
}

// labelHistory is the names given, changed and cleared for Change History
// (Store "names"). Name is an account's default label ("Aurora account
// 2"), never its key, or any other avatar's own name (v0.23.2); From is
// the name before, To the name after ("" the original).
func (a *App) labelHistory() []HistoryEntry {
	f, _ := a.readLabels()
	st := deriveLabels(f)
	over := a.withOthers(deriveLabels(f)).over
	aurora := a.auroraFolders()
	var listed map[string]string // avatars.json's names, by key, read once if needed
	before := map[string]string{}
	for k, v := range f.Start {
		before[k] = v
	}
	var out []HistoryEntry
	for _, e := range f.Entries {
		if e.Kind != KindLabel {
			continue
		}
		he := HistoryEntry{Store: "names", Undone: st.undone[e.ID], Current: st.latest[e.Key] == e.ID && over[e.Key].IsZero()}
		he.ID, he.At, he.Kind, he.Via, he.By = e.ID, e.At, KindLabel, e.Via, e.By
		switch {
		case viewers.IsAccount(e.Key):
			he.Name = viewers.AccountLabel(f.Numbers[e.Key], aurora[e.Key])
		case e.Name != "":
			he.Name = e.Name
		default:
			// An entry an older Keepsake wrote the file over (it keeps no
			// Name): the avatar list knows the name by its key.
			if listed == nil {
				listed = deriveAvatars(a.loadAvatars().file).names
			}
			he.Name = cmp.Or(listed[e.Key], e.Key)
		}
		he.From, he.To = before[e.Key], e.Label
		before[e.Key] = e.Label
		out = append(out, he)
	}
	return out
}

// resolveAvatar finds the avatar folder name a page's ref stands for: a
// name Keepsake knows (in the chat log folders, on the avatar list, in
// the archive or in a viewer folder found), or an account's viewers.Ref.
// It answers "" when it knows none.
func (a *App) resolveAvatar(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	for _, n := range a.knownAvatars() {
		if textnorm.Key(n) == textnorm.Key(ref) || viewers.Ref(n) == ref {
			return n
		}
	}
	return ""
}

// knownAvatars are the avatar folder names Keepsake knows: in the chat
// log folders, on the avatar list, in the archive and in the viewer
// folders found (some more than once).
func (a *App) knownAvatars() []string {
	var names []string
	cfg := a.Config()
	found, _ := foundAvatars(cfg, cfg.LogRoots)
	for _, av := range found {
		names = append(names, av.Name)
	}
	for _, n := range deriveAvatars(a.loadAvatars().file).names {
		names = append(names, n)
	}
	for _, av := range a.archiveAvatars() {
		names = append(names, av.name)
	}
	a.vwMu.Lock()
	for _, v := range a.vw {
		for _, av := range v.Avatars {
			names = append(names, av.Folder)
		}
	}
	a.vwMu.Unlock()
	return names
}

// resolveIn is resolveAvatar for the guide's choices, before they are
// saved: an account's ref is looked for in the folders chosen first, then
// among the avatars Keepsake knows; a name is kept as it is.
func (a *App) resolveIn(cfg Config, roots []string, ref string) string {
	if !strings.HasPrefix(ref, "acct-") {
		return ref
	}
	found, _ := foundAvatars(cfg, roots)
	for _, av := range found {
		if viewers.Ref(av.Name) == ref {
			return av.Name
		}
	}
	if n := a.resolveAvatar(ref); n != "" {
		return n
	}
	return ref
}
