package app

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/logwalk"
	"keepsake/internal/places"
	"keepsake/internal/query"
	"keepsake/internal/settings"
	"keepsake/internal/textnorm"
	"keepsake/internal/update"
	"keepsake/internal/version"
	"keepsake/internal/viewers"
)

// The first-run Welcome guide (v0.21.1). It shows only on a truly fresh
// install: no settings file and no computer ID in the settings folder when
// Keepsake starts (main decides, Config.Welcome). An existing install
// never sees it unless the user asks (Settings, Troubleshooting, Run setup
// again) or a test forces it (-welcome).
//
// While the guide is open on a fresh install nothing is read and nothing
// is written outside Keepsake's own folders: no update runs at launch and
// none by itself. Settings.SetupPending is set in memory, so a settings
// file written meanwhile (the window's position, say) keeps the guide
// coming back until the user presses Start. Start writes the settings,
// makes the avatar list and builds the first archive.

// WelcomeView is what the guide needs: whether it shows, and the current
// choices to fill it with.
type WelcomeView struct {
	Show  bool `json:"show"`
	Fresh bool `json:"fresh"` // a first setup (not Run setup again)

	DataDir        string `json:"dataDir"`
	DefaultDataDir string `json:"defaultDataDir"`
	DataCloud      string `json:"dataCloud,omitempty"`
	// LocalDir is offered to a new user in place of a standard folder
	// that a sync service looks after (v0.99.14). Empty otherwise: an
	// archive in use stays where it is and only gets the warning.
	LocalDir string `json:"localDir,omitempty"`
	// DataFixed: the archive folder can't be chosen here: set with -data,
	// or an archive is already in use (Run setup again; Settings, Storage
	// moves it).
	DataFixed  bool   `json:"dataFixed"`
	DataLocked string `json:"dataLocked,omitempty"`
	BackupDir  string `json:"backupDir,omitempty"`
	Theme      string `json:"theme"`

	// AskParcels (v1.2.1): the guide has the step about the parcel drop,
	// which is asked once only.
	AskParcels bool `json:"askParcels,omitempty"`

	LogRoots   []string `json:"logRoots"`
	LogsLocked string   `json:"logsLocked,omitempty"`
	// Off are the avatars turned off now (Run setup again starts with
	// them unticked), by their ref (viewers.Ref): an account's key never
	// goes to the page.
	Off []string `json:"off"`
}

// Welcome says whether the guide is open, with the current choices.
func (a *App) Welcome() WelcomeView {
	a.mu.Lock()
	show, fresh := a.welcome, a.welcomeFresh
	a.mu.Unlock()
	cfg := a.Config()
	v := WelcomeView{Show: show, Fresh: fresh, DataDir: cfg.DataDir, DefaultDataDir: cfg.DefaultDataDir, DataLocked: cfg.Locked["data"],
		BackupDir: cfg.Settings.BackupDir, Theme: cfg.Settings.Look(), LogRoots: append([]string{}, cfg.LogRoots...), LogsLocked: cfg.Locked["logs"],
		Off: []string{}}
	v.AskParcels = a.parcelQuestion()
	v.DataCloud, _ = places.Cloud(cfg.DataDir)
	v.DataFixed = v.DataLocked != "" || !fresh || a.archiveUsed()
	if v.DataCloud != "" && !v.DataFixed && cfg.LocalDataDir != "" {
		if _, cloud := places.Cloud(cfg.LocalDataDir); !cloud {
			v.LocalDir = cfg.LocalDataDir
		}
	}
	if c := a.loadAvatars(); c.use {
		st := deriveAvatars(c.file)
		for k, on := range st.on {
			if !on {
				v.Off = append(v.Off, viewers.Ref(st.names[k]))
			}
		}
		slices.Sort(v.Off)
	}
	return v
}

// archiveUsed says whether this computer's archive holds anything yet, so
// the archive folder can no longer simply be chosen (it would have to be
// moved, in Settings, Storage).
func (a *App) archiveUsed() bool {
	if st, err := a.Index().Stats(); err == nil && st.Lines > 0 {
		return true
	}
	return hasArchive(a.Config().DataDir)
}

// hasArchive says whether a folder already holds a Keepsake archive: a
// notebook with files in it (this computer's empty one does not count).
func hasArchive(dir string) bool {
	for _, c := range archive.Computers(dir) {
		if c.Bytes > 0 {
			return true
		}
	}
	return false
}

// FolderCheck is what the guide is told about a folder picked for the
// archive, or for the parcel drop.
type FolderCheck struct {
	Path    string `json:"path"`
	Archive bool   `json:"archive"` // it holds a Keepsake archive already: "Use it?"
	Cloud   string `json:"cloud,omitempty"`
}

// CheckArchiveFolder looks at a folder picked for the archive. It only
// reads: nothing is made or changed until Start.
func (a *App) CheckArchiveFolder(path string) (FolderCheck, error) {
	if !filepath.IsAbs(path) {
		return FolderCheck{}, &query.Error{Msg: "Give the whole path to the folder, starting from the drive or the top folder."}
	}
	path = filepath.Clean(path)
	if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
		return FolderCheck{}, &query.Error{Msg: "That is a file, not a folder."}
	}
	for _, root := range a.Config().LogRoots {
		if places.Inside(path, root) || places.Inside(root, path) {
			return FolderCheck{}, &query.Error{Msg: "That is a chat log folder. Keep your archive somewhere else, such as Documents."}
		}
	}
	out := FolderCheck{Path: path, Archive: hasArchive(path)}
	out.Cloud, _ = places.Cloud(path)
	return out, nil
}

// CheckParcelFolder looks at a folder picked in the guide as the drop-off
// folder (v1.2.2). dataDir and backupDir are the guide's own choices so far
// ("" as they are now). It only reads: Start checks again and saves.
func (a *App) CheckParcelFolder(path, dataDir, backupDir string) (FolderCheck, error) {
	cfg := a.Config()
	if dataDir != "" {
		cfg.DataDir = dataDir
	}
	if backupDir != "" {
		cfg.Settings.BackupDir = backupDir
	}
	box, err := parcelTarget(cfg, path, true)
	if err != nil {
		return FolderCheck{}, err
	}
	out := FolderCheck{Path: box}
	out.Cloud, _ = places.Cloud(box)
	return out, nil
}

// SetupChoices are the guide's answers, sent with Start.
type SetupChoices struct {
	Viewers []string `json:"viewers"` // ids of the viewer folders ticked (step 2)
	Extra   []string `json:"extra"`   // "Anywhere else I should look?" folders
	Off     []string `json:"off"`     // avatars unticked (step 4), by ref (viewers.Ref)
	DataDir string   `json:"dataDir"` // the archive folder (step 5); "" keeps it
	// UseExisting is the answer Yes to "I found an existing Keepsake
	// archive here. Use it?".
	UseExisting bool   `json:"useExisting"`
	BackupDir   string `json:"backupDir"` // "" leaves it as it is
	// CloudOK: the user saw the warning about a cloud folder for the
	// archive or the backups and chose it anyway (v0.99.14).
	CloudOK bool   `json:"cloudOK"`
	Theme   string `json:"theme"`
	// Names are the names typed for Aurora accounts in step 2 (v0.21.2),
	// by ref: labels only, saved with the rest at Start ("" puts an
	// account's default label back).
	Names map[string]string `json:"names"`
	// Picks are the viewer picker's ticked lists (v0.22.2), one per step:
	// they replace Viewers and Extra. Folders are only ever added here;
	// Settings, Chats takes one away. Later is "Do this later": the guide
	// closes with nothing chosen and the archive empty and working.
	Picks []PickChoice `json:"picks"`
	Later bool         `json:"later"`
	// ParcelAsked: the step about the parcel drop was shown (v1.2.1), so it
	// is not asked again, whatever the answer.
	ParcelAsked bool `json:"parcelAsked"`
	// ParcelDir is the drop-off folder chosen in that step (v1.2.2); ""
	// leaves the parcel drop as it is. ParcelCloudOK: the user saw that it
	// is in a cloud folder and chose it anyway.
	ParcelDir     string `json:"parcelDir"`
	ParcelCloudOK bool   `json:"parcelCloudOK"`
}

// SetupResult is what Start did, for the page.
type SetupResult struct {
	Folders int  `json:"folders"` // chat log folders now
	On      int  `json:"on"`      // avatars read
	Off     int  `json:"off"`     // avatars kept off
	Reading bool `json:"reading"` // the first build started
}

// ErrExistingArchive is the question for an archive folder that already
// holds an archive: the page asks "Use it?" and sends Start again.
var ErrExistingArchive = &query.Error{Msg: "I found an existing Keepsake archive here. Use it?"}

// FinishSetup is the guide's Start: it writes the settings, makes the
// avatar list (a first setup writes the starting list directly, with no
// Change History entries; Run setup again switches avatars as Settings
// does, each kept in Change History), and builds the archive with the
// usual progress panel. It never deletes anything, and an archive already
// in a chosen folder is only used, never written over.
func (a *App) FinishSetup(ch SetupChoices) (SetupResult, error) {
	cfg := a.Config()
	w := a.Welcome()
	out := SetupResult{}
	if ch.Theme != "" && !slices.Contains(settings.Themes, ch.Theme) {
		return out, errors.New("unknown look")
	}

	// The chat log folders: the viewer folders ticked and the extra ones.
	// An extra folder is one chosen with Find my chat logs myself, read
	// with its subfolders (v0.22.1), unless it is a chat log folder
	// already (Run setup again lists those too): that one stays as it is
	// read now.
	roots := cfg.LogRoots
	deepRoots := cfg.Settings.DeepLogRoots
	var foldersOn, foldersOff, pickOn, pickOff []string
	pickNames := map[string]string{} // names typed in the picker's steps (v0.23.1), by folder name
	picked := ch.Picks != nil || ch.Later
	if picked && cfg.Locked["logs"] == "" {
		// The picker (v0.22.2): each step's ticks, worked out from a
		// fresh look. A folder already read stays.
		// A fresh install's default folder is only a guess, never
		// chosen: it is read only if a step ticked it.
		roots, deepRoots = nil, nil
		if cfg.Settings.LogRootsChosen {
			roots = slices.Clone(cfg.LogRoots)
			deepRoots = slices.Clone(cfg.Settings.DeepLogRoots)
		}
		for _, pc := range ch.Picks {
			p, _, err := a.plan(pc)
			if err != nil {
				return out, err
			}
			for _, r := range p.roots {
				if slices.ContainsFunc(roots, func(x string) bool {
					return !same(x, r.path) && (places.Inside(x, r.path) || places.Inside(r.path, x))
				}) {
					return out, &query.Error{Msg: "Already added: " + r.path + " is inside another folder you ticked, or holds one. Go back and keep only one of them."}
				}
				roots = addRoot(roots, r.path)
				if r.deep && !isAuroraRoot(r.path) {
					deepRoots = withDeep(deepRoots, r.path, true)
				}
			}
			foldersOn, foldersOff = append(foldersOn, p.foldersOn...), append(foldersOff, p.foldOff...)
			pickOn, pickOff = append(pickOn, p.on...), append(pickOff, p.off...)
			for n, l := range p.names {
				pickNames[n] = l
			}
		}
		deepRoots = nilIfEmpty(deepRoots)
		// What is off now stays off unless a step ticked it.
		if c := a.loadAvatars(); c.use {
			st := deriveAvatars(c.file)
			for k, on := range st.on {
				if !on {
					ch.Off = append(ch.Off, st.names[k])
				}
			}
		}
		ch.Off = append(ch.Off, pickOff...)
		ch.Off = slices.DeleteFunc(ch.Off, func(n string) bool {
			return slices.ContainsFunc(pickOn, func(o string) bool { return textnorm.Key(o) == textnorm.Key(n) })
		})
	} else if cfg.Locked["logs"] == "" {
		roots = nil
		found := a.lastViewers()
		for _, id := range ch.Viewers {
			ok := false
			for _, v := range found {
				// Firestorm's folders, and Aurora's (v0.21.2, Beta).
				if v.ID == id && v.Supported {
					roots, ok = addRoot(roots, v.Folder), true
				}
			}
			if !ok {
				return out, &query.Error{Msg: "A viewer folder you ticked is not there any more. Go back to step 2 and look again."}
			}
		}
		for _, p := range ch.Extra {
			if !filepath.IsAbs(p) {
				return out, &query.Error{Msg: "Give the whole path to each extra folder, starting from the drive or the top folder."}
			}
			if fi, err := os.Stat(p); err != nil || !fi.IsDir() {
				return out, &query.Error{Msg: "The extra folder " + filepath.Base(p) + " does not exist."}
			}
			p = filepath.Clean(p)
			roots = addRoot(roots, p)
			known := slices.ContainsFunc(cfg.LogRoots, func(r string) bool { return same(r, p) })
			if !known {
				deepRoots = withDeep(deepRoots, p, true)
			}
		}
		// A folder no longer read is no longer read deep either.
		deepRoots = slices.DeleteFunc(slices.Clone(deepRoots), func(d string) bool {
			return !slices.ContainsFunc(roots, func(r string) bool { return same(r, d) })
		})
		if len(deepRoots) == 0 {
			deepRoots = nil
		}
	}
	// next is how the folders will be read once saved.
	next := cfg
	next.Settings.DeepLogRoots = deepRoots

	// The page names an account by its ref, never its key (v0.21.2).
	offNames := make([]string, 0, len(ch.Off))
	for _, n := range ch.Off {
		offNames = append(offNames, a.resolveIn(next, roots, n))
	}
	ch.Off = offNames
	// At least one avatar stays ticked. Checked before anything is saved,
	// so a refused Start leaves the setup to finish (v0.21.1).
	var archived []string
	for k := range a.archiveAvatars() {
		archived = append(archived, k)
	}
	// A Start whose picks name a viewer but tick nothing in any of them is
	// refused too (v0.22.3): "nothing found" only lets an empty Start
	// through when no viewer was picked at all; Do this later is the way
	// to start with nothing.
	strict := picked && !ch.Later && len(ch.Picks) > 0 && len(pickOn) == 0
	if !anyAvatarLeft(next, roots, ch.Off, archived) || (strict && !anyFound(next, roots, archived)) {
		if picked {
			return out, errPickNoAvatar
		}
		return out, errSetupNoAvatar
	}

	// The archive folder: chosen only on a first setup with nothing in it
	// yet; otherwise it stays (Settings, Storage moves it).
	dataDir := cfg.DataDir
	if ch.DataDir != "" && !same(ch.DataDir, cfg.DataDir) {
		if w.DataFixed {
			return out, &query.Error{Msg: "Your archive folder is already in use. Move it in Settings, Storage and backup."}
		}
		chk, err := a.CheckArchiveFolder(ch.DataDir)
		if err != nil {
			return out, err
		}
		if chk.Archive && !ch.UseExisting {
			return out, ErrExistingArchive
		}
		dataDir = chk.Path
	}
	for _, r := range roots {
		if places.Inside(r, dataDir) || places.Inside(dataDir, r) {
			return out, &query.Error{Msg: "Your archive folder can't be a chat log folder. Pick another place for it in step 5."}
		}
	}
	// Do this later keeps the standard folder, which the page swaps for the
	// local one it offers; Settings then shows the warning if there was none.
	if !ch.CloudOK && !ch.Later {
		if svc, cloud := places.Cloud(dataDir); cloud && !w.DataFixed {
			return out, &CloudError{svc}
		}
		if svc, cloud := places.Cloud(ch.BackupDir); cloud && ch.BackupDir != "" {
			return out, &CloudError{svc}
		}
	}
	// The drop-off folder, checked against the folders as they will be.
	parcelDir := ""
	if ch.ParcelDir != "" {
		then := next
		then.DataDir, then.LogRoots = dataDir, roots
		if ch.BackupDir != "" {
			then.Settings.BackupDir = ch.BackupDir
		}
		var err error
		if parcelDir, err = parcelTarget(then, ch.ParcelDir, ch.ParcelCloudOK); err != nil {
			var ce *CloudError
			if errors.As(err, &ce) {
				return out, err
			}
			return out, &query.Error{Msg: "The drop-off folder for your parcels can't be used: " + err.Error() + ". Press Back to choose another one, or leave it empty."}
		}
	}
	if dataDir != cfg.DataDir {
		if err := a.useArchiveFolder(dataDir); err != nil {
			return out, err
		}
	}

	// Every viewer folder found is answered now (ticked or not), so the
	// bell never asks about one again; the user can add one later in
	// Settings, Chats.
	var seen []string
	for _, v := range a.lastViewers() {
		seen = append(seen, v.Folder)
	}
	err := a.switchTo(func(c *Config) {
		if c.Locked["logs"] == "" {
			c.LogRoots = roots
			c.Settings.LogRoots, c.Settings.LogRootsChosen = roots, true
			c.Settings.DeepLogRoots = deepRoots
			withFolders(c, foldersOn, foldersOff)
		}
		if ch.Theme != "" {
			c.Settings.Theme = ch.Theme
		}
		for _, f := range seen {
			if !slices.ContainsFunc(c.Settings.ViewersSeen, func(s string) bool { return same(s, f) }) {
				c.Settings.ViewersSeen = append(c.Settings.ViewersSeen, f)
			}
		}
		c.Settings.SetupPending = false
		c.Settings.ParcelAsked = c.Settings.ParcelAsked || ch.ParcelAsked
		if parcelDir != "" {
			c.Settings.ParcelDir, c.Settings.ParcelAsked = parcelDir, true
		}
	})
	if err != nil {
		return out, err
	}
	// The avatars, before the backup folder, so a backup folder that can't
	// be used never leaves the unticked avatars to be read by the first
	// check.
	on, off, err := a.setupAvatars(next, roots, ch.Off)
	if err != nil {
		return out, err
	}
	now := time.Now()
	for ref, label := range ch.Names {
		if _, err := a.SetAvatarLabel(a.resolveIn(next, roots, ref), label, "guide", now); err != nil {
			return out, fmt.Errorf("everything else is saved, but an account's name was not: %w", err)
		}
	}
	if err := a.nameAccounts(pickNames, "guide", now); err != nil {
		return out, fmt.Errorf("everything else is saved, but an account's name was not: %w", err)
	}
	if ch.BackupDir != "" {
		if _, err := a.SetBackupFolder(ch.BackupDir, true); err != nil {
			return out, fmt.Errorf("everything else is saved, but the backup folder was not: %w", err)
		}
	}
	out.Folders, out.On, out.Off = len(a.Config().LogRoots), on, off

	a.mu.Lock()
	a.welcome, a.welcomeFresh, a.paused, a.fresh = false, false, false, false
	if parcelDir != "" {
		// As when the folder is picked in Settings: this first check also
		// looks for the other computers' parcels and drops off its own.
		a.parcelNext = parcelWork{pick: true, drop: true}
	}
	a.mu.Unlock()
	log.Printf("setup: %d chat log folders, %d avatars on, %d off", out.Folders, out.On, out.Off)
	out.Reading = a.StartUpdate(true)
	if !out.Reading {
		// Turning an avatar on (Run setup again) started one already.
		a.mu.Lock()
		out.Reading = a.running
		a.mu.Unlock()
	}
	return out, nil
}

// errSetupNoAvatar is the guide's own words for unticking every avatar.
var errSetupNoAvatar = &query.Error{Msg: "Keepsake needs at least one of your avatars to read. Tick one in step 4."}

// errPickNoAvatar is the same for the viewer picker (v0.22.2).
var errPickNoAvatar = &query.Error{Msg: "Keepsake needs at least one of your avatars to read. Go back and tick one, or choose Do this later."}

// anyAvatarLeft says whether an avatar is still ticked: one found in the
// chat log folders or in the archive that is not in off. With none found
// at all there is nothing to untick, which is fine.
func anyAvatarLeft(cfg Config, roots, off, archived []string) bool {
	offKeys := map[string]bool{}
	for _, n := range off {
		offKeys[textnorm.Key(n)] = true
	}
	found, _ := foundAvatars(cfg, roots)
	if len(found) == 0 && len(archived) == 0 {
		return true
	}
	for _, av := range found {
		if !offKeys[textnorm.Key(av.Name)] {
			return true
		}
	}
	for _, k := range archived {
		if !offKeys[k] {
			return true
		}
	}
	return false
}

// anyFound says whether any avatar is there at all: in the chat log
// folders as they will be read, or in the archive.
func anyFound(cfg Config, roots, archived []string) bool {
	found, _ := foundAvatars(cfg, roots)
	return len(found) > 0 || len(archived) > 0
}

func addRoot(roots []string, p string) []string {
	for _, r := range roots {
		if same(r, p) {
			return roots
		}
	}
	return append(roots, p)
}

// setupAvatars makes the avatar list from the guide's ticks. A first setup
// (no list yet) writes the starting list directly: ticked avatars ON,
// unticked OFF, no Change History entries. With a list already (Run setup
// again), each avatar whose tick changed is switched as in Settings, one
// Change History entry each.
func (a *App) setupAvatars(cfg Config, roots []string, offNames []string) (on, off int, err error) {
	offKeys := map[string]bool{}
	for _, n := range offNames {
		offKeys[textnorm.Key(n)] = true
	}
	found, _ := foundAvatars(cfg, roots)
	c := a.loadAvatars()
	if c.ok && !c.have {
		f := avatarsFile{Version: 1, Start: map[string]string{}, StartOff: map[string]string{}}
		add := func(name string) {
			k := textnorm.Key(name)
			if _, ok := f.Start[k]; ok {
				return
			}
			if _, ok := f.StartOff[k]; ok {
				return
			}
			if offKeys[k] {
				f.StartOff[k] = name
			} else {
				f.Start[k] = name
			}
		}
		for _, av := range found {
			add(av.Name)
		}
		for _, av := range a.archiveAvatars() {
			add(av.name)
		}
		if len(f.Start) == 0 && len(f.StartOff) > 0 {
			return 0, 0, errLastAvatar
		}
		if len(f.Start)+len(f.StartOff) == 0 {
			return 0, 0, nil // nothing found yet: the list is made at the first check
		}
		if err := a.saveAvatars(f); err != nil {
			return 0, 0, err
		}
		return len(f.Start), len(f.StartOff), nil
	}
	// Run setup again: switch what changed, turning on before off, so the
	// last avatar on is never refused on the way.
	st := deriveAvatars(c.file)
	names := map[string]string{}
	for _, av := range found {
		names[textnorm.Key(av.Name)] = av.Name
	}
	for _, r := range a.Avatars().Avatars {
		names[textnorm.Key(r.Name)] = r.Name
	}
	var turnOn, turnOff []string
	for k, n := range names {
		want := !offKeys[k]
		if want {
			on++
		} else {
			off++
		}
		if !st.decided(n) || st.isOn(n) != want {
			if want {
				turnOn = append(turnOn, n)
			} else {
				turnOff = append(turnOff, n)
			}
		}
	}
	slices.Sort(turnOn)
	slices.Sort(turnOff)
	for _, n := range turnOn {
		if _, err := a.UseAvatar(n, true, "", time.Now()); err != nil {
			return on, off, err
		}
	}
	for _, n := range turnOff {
		if _, err := a.UseAvatar(n, false, "", time.Now()); err != nil {
			return on, off, err
		}
	}
	return on, off, nil
}

// useArchiveFolder switches a first setup's empty archive to another
// folder, before anything is built: no move is needed. The empty folders
// Keepsake made a moment ago in the old place are removed again (only
// when still empty; anything else there is left alone).
func (a *App) useArchiveFolder(dir string) error {
	a.mu.Lock()
	comp, old, made := a.Computer, a.cfg.DataDir, a.madeData
	a.mu.Unlock()
	nb, err := archive.OpenNotebook(dir, comp.ID)
	if err != nil {
		return fmt.Errorf("could not use that archive folder: %w", err)
	}
	if err := a.switchTo(func(c *Config) { c.DataDir = dir; c.Settings.DataDir = dir }); err != nil {
		return err
	}
	archive.StampApp(dir, comp.ID, version.Version)
	a.mu.Lock()
	a.nb, a.madeData = nb, false
	a.mu.Unlock()
	own := filepath.Join(old, "notebooks", comp.ID)
	if entries, err := os.ReadDir(own); err == nil && len(entries) == 0 {
		os.Remove(own)
		os.Remove(filepath.Dir(own)) // only if empty
		if made {
			os.Remove(old) // only if empty, and only one Keepsake made
		}
	}
	return nil
}

// OpenWelcome opens the guide again (Settings, Troubleshooting, Run setup
// again; Reset settings offers it). It never deletes anything.
func (a *App) OpenWelcome() {
	a.mu.Lock()
	a.welcome = true
	a.mu.Unlock()
}

// CloseWelcome closes a guide opened again without finishing it. A first
// setup can't be closed: Start is how it ends (every step can be
// skipped).
func (a *App) CloseWelcome() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.welcomeFresh {
		return &query.Error{Msg: "Press Start to finish setting up. Every step can be skipped."}
	}
	a.welcome = false
	return nil
}

// FolderAvatars is a chat folder the guide was given ("Anywhere else I
// should look?") with the avatar folders in it.
type FolderAvatars struct {
	Path    string           `json:"path"`
	Avatars []viewers.Avatar `json:"avatars"`
}

// LookInFolder lists the avatar folders in a chat folder picked in the
// guide, with their chat file counts and newest dates. It reads folder
// listings only, and adds nothing until Start. A folder picked with Find
// my chat logs myself is read with its subfolders (v0.22.1), as Start
// will read it; a chat log folder already chosen is read as it is now.
func (a *App) LookInFolder(path string) (FolderAvatars, error) {
	if !filepath.IsAbs(path) {
		return FolderAvatars{}, &query.Error{Msg: "Give the whole path to the folder, starting from the drive or the top folder."}
	}
	path = filepath.Clean(path)
	if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
		return FolderAvatars{}, &query.Error{Msg: "That folder does not exist."}
	}
	if d := a.Config().DataDir; places.Inside(path, d) || places.Inside(d, path) {
		return FolderAvatars{}, &query.Error{Msg: "That is Keepsake's own archive folder, not a chat log folder."}
	}
	cfg := a.Config()
	deep := !slices.ContainsFunc(cfg.LogRoots, func(r string) bool { return same(r, path) }) || cfg.deep(path)
	avs, err := update.FindAvatarsIn(path, deep)
	if logwalk.TooMany(err) {
		return FolderAvatars{}, errTooMany
	}
	if err != nil {
		return FolderAvatars{}, &query.Error{Msg: "That folder can't be read."}
	}
	out := FolderAvatars{Path: path, Avatars: []viewers.Avatar{}}
	l := a.labeler()
	aurora := isAuroraRoot(path)
	for _, av := range avs {
		n, newest := update.Tally(av)
		v := l.avatar(av.Name, aurora)
		v.Files, v.Newest = n, newest
		out.Avatars = append(out.Avatars, v)
	}
	return out, nil
}
