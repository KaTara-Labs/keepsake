package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/health"
	"keepsake/internal/index"
	"keepsake/internal/places"
	"keepsake/internal/settings"
	"keepsake/internal/update"
)

// Place is one of the folders Keepsake keeps things in, as the Settings
// screen shows it.
type Place struct {
	Key      string `json:"key"` // "data", "index", "identity" or "settings"
	Path     string `json:"path"`
	Bytes    int64  `json:"bytes"`
	Cloud    string `json:"cloud,omitempty"` // the sync service the folder is in, if any
	Default  bool   `json:"default"`
	Locked   string `json:"locked,omitempty"` // the command-line option that set it this run
	Movable  bool   `json:"movable"`
	BackedUp bool   `json:"backedUp"` // what the Backup button will include
}

// LogFolder is one chat log folder.
type LogFolder struct {
	Path    string `json:"path"`
	Exists  bool   `json:"exists"`
	Avatars int    `json:"avatars"` // avatar folders found in it
	Cloud   string `json:"cloud,omitempty"`
	// Default is true for Firestorm's standard folder, used because no
	// folder was ever chosen. The page says so, so it is not mistaken for a
	// deliberate choice.
	Default bool `json:"default,omitempty"`
	// Viewer is the viewer a folder belongs to when it is one Keepsake
	// knows ("Aurora"), and Beta marks one read but not tried on a live
	// install yet (v0.21.2).
	Viewer string `json:"viewer,omitempty"`
	Beta   bool   `json:"beta,omitempty"`
	// Pick is the viewer picker's row it belongs to (v0.22.2:
	// "secondlife", "firestorm", "aurora" or "other"). Folders are what is
	// in it, each with its tick (read or not): its avatars, or, for one
	// read with its subfolders (Deep), every folder holding chats.
	Pick    string    `json:"pick"`
	Deep    bool      `json:"deep,omitempty"`
	Folders []PickRow `json:"folders,omitempty"`
	// Ref is the folder by ref, for Show me this folder (v0.22.4).
	Ref string `json:"ref"`
}

// SettingsView is everything the Settings screen shows.
type SettingsView struct {
	Places     []Place                `json:"places"`
	Logs       []LogFolder            `json:"logs"`
	LogsLocked string                 `json:"logsLocked,omitempty"`
	Computers  []archive.ComputerInfo `json:"computers"`
	// Imports are the folders imported with Import chats (v0.20.0), each
	// a notebook of its own: when, how many lines and how big.
	Imports    []archive.Import `json:"imports"`
	ThisID     string           `json:"thisComputer"`
	Watch      *SizeWatch       `json:"watch,omitempty"`
	NoticeMB   int              `json:"noticeMB"`
	WarnMB     int              `json:"warnMB"`
	TextSize   string           `json:"textSize"`
	Theme      string           `json:"theme"`
	AutoUpdate string           `json:"autoUpdate"`           // one of settings.AutoUpdates
	AutoLocked string           `json:"autoLocked,omitempty"` // the option that switched it off for this run
	Lines      int              `json:"lines"`
	Tab        string           `json:"tab"` // the Settings tab shown last on this computer
	Backup     BackupState      `json:"backup"`
	LastCheck  *health.Report   `json:"lastCheck,omitempty"` // the last archive health check this run
	Tidy       TidyState        `json:"tidy"`
	// RezdayBanner is the switch "Show the rezday banner when Keepsake
	// opens" (v0.16.0).
	RezdayBanner bool `json:"rezdayBanner"`
	// Search is when the search box looks (v1.2.7).
	Search SearchMode `json:"search"`
	// Firestorm is Firestorm's own folder, for Travel (v0.19.0), and
	// PicturesBytes how much room the kept pictures (friends' and
	// trips') take.
	Firestorm     FirestormFolder `json:"firestorm"`
	PicturesBytes int64           `json:"picturesBytes"`
	// Avatars is Settings, Avatars (v0.21.0): every avatar Keepsake
	// knows on this computer and whether it is used.
	Avatars AvatarsView `json:"avatars"`
	// Parcels is the parcel drop (v1.2.0), nil while it is off.
	Parcels *ParcelStatus `json:"parcels,omitempty"`
}

// Settings gathers the Settings screen. Measuring folder sizes reads only
// file listings, so it is quick even for a big archive.
func (a *App) Settings() (SettingsView, error) {
	cfg := a.Config()
	a.mu.Lock()
	watch, bk, check := a.watch, a.backupState(time.Now()), a.lastCheck
	a.mu.Unlock()
	stats, err := a.Index().Stats()
	if err != nil {
		return SettingsView{}, err
	}
	dataSize, _ := places.Size(cfg.DataDir)
	v := SettingsView{
		LogsLocked: cfg.Locked["logs"],
		Computers:  archive.Computers(cfg.DataDir),
		Imports:    archive.Imports(cfg.DataDir),
		ThisID:     a.Computer.ID,
		Watch:      watch,
		NoticeMB:   int(cfg.Settings.Notice() >> 20),
		WarnMB:     int(cfg.Settings.Warn() >> 20),
		TextSize:   cfg.Settings.Text(),
		Theme:      cfg.Settings.Look(),
		AutoUpdate: cfg.Settings.Auto(),
		Lines:      stats.Lines,
		Tab:        cfg.Settings.Tab(),
		Backup:     bk,
		LastCheck:  check,
		Tidy:       a.tidyNow(time.Now()),

		RezdayBanner: !cfg.Settings.RezdayBannerOff,
		Search:       a.searchMode(stats.Lines),

		Firestorm:     a.firestormFolder(),
		PicturesBytes: a.PicturesBytes(),
		Avatars:       a.Avatars(),
		Parcels:       a.parcelStatus(),
	}
	if cfg.NoAutoUpdate {
		v.AutoLocked = "-no-update"
	}
	idx := filepath.Join(cfg.indexDir(), index.FileName)
	v.Places = []Place{
		place("data", cfg.DataDir, dataSize, cfg.DefaultDataDir == "" || same(cfg.DataDir, cfg.DefaultDataDir), cfg.Locked["data"], true, true),
		place("index", cfg.indexDir(), places.FileSizes(index.Files(idx)...), same(cfg.indexDir(), cfg.StateDir), "", true, false),
		place("identity", cfg.identityDir(), places.FileSizes(filepath.Join(cfg.identityDir(), identityFile)), same(cfg.identityDir(), cfg.StateDir), "", true, false),
		place("settings", cfg.StateDir, places.FileSizes(filepath.Join(cfg.StateDir, settings.FileName), filepath.Join(cfg.StateDir, historyName), filepath.Join(cfg.StateDir, avatarsName), filepath.Join(cfg.StateDir, labelsName), filepath.Join(cfg.StateDir, newChatsName), cfg.parcelFile()), true, "", false, false),
	}
	for _, root := range cfg.LogRoots {
		f := LogFolder{Path: root, Default: !cfg.Settings.LogRootsChosen && cfg.Locked["logs"] == "", Ref: folderRef(filepath.Clean(root))}
		if info, err := os.Stat(root); err == nil && info.IsDir() {
			f.Exists = true
			avs, _ := cfg.findAvatars(root)
			f.Avatars = len(avs)
			if isAuroraRoot(root) {
				f.Viewer, f.Beta = "Aurora", true
			}
			f.Pick, f.Deep = pickOfRoot(root, a.lastViewersQuiet()), cfg.deep(root)
			st := PickStep{Viewer: PickOther, Rows: []PickRow{}, roots: []pickRoot{{path: root, deep: f.Deep, exists: true}}}
			if a.fillRows(cfg, &st) == nil {
				f.Folders = st.Rows
			}
		}
		f.Cloud, _ = places.Cloud(root)
		v.Logs = append(v.Logs, f)
	}
	return v, nil
}

func place(key, path string, size int64, def bool, locked string, movable, backedUp bool) Place {
	p := Place{Key: key, Path: path, Bytes: size, Default: def, Locked: locked, Movable: movable && locked == "", BackedUp: backedUp}
	p.Cloud, _ = places.Cloud(path)
	return p
}

func same(a, b string) bool { return places.Inside(a, b) && places.Inside(b, a) }

// Folder returns the folder behind a Settings key, for "Show in folder".
// Only folders Keepsake itself uses can be shown, never a path sent by the
// page. n picks a chat log folder.
func (a *App) Folder(key string, n int) (string, bool) {
	cfg := a.Config()
	switch key {
	case "data":
		return cfg.DataDir, true
	case "index":
		return cfg.indexDir(), true
	case "identity":
		return cfg.identityDir(), true
	case "settings":
		return cfg.StateDir, true
	case "backup":
		return cfg.Settings.BackupDir, cfg.Settings.BackupDir != ""
	case "parcels":
		if box := cfg.Settings.ParcelDir; box != "" {
			return box, true
		}
		return "", false
	case "setaside":
		// The small files Tidy archive set aside (v0.23.6).
		p := filepath.Join(cfg.DataDir, archive.NotebooksDir, a.Computer.ID, archive.SetAsideDir)
		info, err := os.Stat(p)
		return p, err == nil && info.IsDir()
	case "log":
		if n >= 0 && n < len(cfg.LogRoots) {
			return cfg.LogRoots[n], true
		}
	}
	return "", false
}

// AddLogFolder adds a chat log folder. Keepsake only ever reads it. It
// returns how many avatar folders it found there, so the page can say if
// it looks like the wrong folder. deep reads it with its subfolders
// (v0.22.1: Find my chat logs myself's folders); Aurora's accounts folder
// is read so whatever deep says.
func (a *App) AddLogFolder(path string, deep bool) (int, error) {
	if !filepath.IsAbs(path) {
		return 0, errors.New("give the whole path to the folder, starting from the drive or the top folder")
	}
	path = filepath.Clean(path)
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return 0, errors.New("that folder does not exist")
	}
	avs, err := update.FindAvatarsIn(path, deep || isAuroraRoot(path))
	if err != nil {
		return 0, err
	}
	return len(avs), a.changeLogs(func(roots []string) ([]string, error) {
		for _, r := range roots {
			if same(r, path) {
				return nil, errors.New("that folder is already in the list")
			}
		}
		cfg := a.Config()
		if places.Inside(path, cfg.DataDir) || places.Inside(cfg.DataDir, path) {
			return nil, errors.New("that is Keepsake's own archive folder, not a chat log folder")
		}
		return append(roots, path), nil
	}, func(c *Config) {
		c.Settings.DeepLogRoots = withDeep(c.Settings.DeepLogRoots, path, deep)
	})
}

// withDeep puts a folder on the list of folders read deep, or takes it
// off, leaving the list as it is when nothing changes.
func withDeep(list []string, path string, deep bool) []string {
	out := make([]string, 0, len(list)+1)
	for _, d := range list {
		if !same(d, path) {
			out = append(out, d)
		}
	}
	if deep {
		out = append(out, path)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// RemoveLogFolder stops reading a chat log folder. Everything already
// archived from it stays in the archive.
func (a *App) RemoveLogFolder(path string) error {
	return a.changeLogs(func(roots []string) ([]string, error) {
		for i, r := range roots {
			if r == path {
				return append(roots[:i:i], roots[i+1:]...), nil
			}
		}
		return nil, errors.New("that folder is not in the list")
	}, func(c *Config) {
		c.Settings.DeepLogRoots = withDeep(c.Settings.DeepLogRoots, path, false)
	})
}

// changeLogs edits the log folder list and saves it. Updates take their own
// copy of the list when they start, so this is safe while one runs.
func (a *App) changeLogs(edit func([]string) ([]string, error), also ...func(*Config)) error {
	a.mu.Lock()
	locked := a.cfg.Locked["logs"]
	roots := append([]string(nil), a.cfg.LogRoots...)
	a.mu.Unlock()
	if locked != "" {
		return fmt.Errorf("the chat log folders were set with the %s option for this run. Start Keepsake without it to change them here", locked)
	}
	next, err := edit(roots)
	if err != nil {
		return err
	}
	return a.switchTo(func(c *Config) {
		c.LogRoots = next
		c.Settings.LogRoots, c.Settings.LogRootsChosen = next, true
		for _, f := range also {
			f(c)
		}
	})
}

// Prefs are the display, size-watch and automatic update choices.
type Prefs struct {
	TextSize string `json:"textSize"`
	Theme    string `json:"theme"`
	NoticeMB int    `json:"noticeMB"`
	WarnMB   int    `json:"warnMB"`

	// AutoUpdate is one of settings.AutoUpdates; empty leaves it as it is,
	// so a page that only changes the theme cannot switch it back on.
	AutoUpdate string `json:"autoUpdate,omitempty"`
}

// SetPrefs saves display and size-watch choices and re-checks the size.
func (a *App) SetPrefs(p Prefs) error {
	if p.NoticeMB < 1 || p.WarnMB < 1 {
		return errors.New("size levels must be at least 1 MB")
	}
	if p.WarnMB < p.NoticeMB {
		return errors.New("the warning level must be at least the notice level")
	}
	if p.AutoUpdate != "" && !slices.Contains(settings.AutoUpdates, p.AutoUpdate) {
		return errors.New("unknown choice for updating by itself")
	}
	err := a.switchTo(func(c *Config) {
		c.Settings.TextSize = settings.Settings{TextSize: p.TextSize}.Text()
		c.Settings.Theme = settings.Settings{Theme: p.Theme}.Look()
		c.Settings.NoticeMB, c.Settings.WarnMB = p.NoticeMB, p.WarnMB
		if p.AutoUpdate != "" {
			c.Settings.AutoUpdate = p.AutoUpdate
		}
	})
	if err != nil {
		return err
	}
	w := a.checkSize(a.Config())
	a.mu.Lock()
	a.watch = w
	a.mu.Unlock()
	return nil
}

// SetTab remembers the Settings tab the user is on, so Settings opens there
// next time on this computer.
func (a *App) SetTab(tab string) error {
	if !slices.Contains(settings.SettingsTabs, tab) {
		return errors.New("unknown Settings tab")
	}
	if a.Config().Settings.Tab() == tab {
		return nil
	}
	return a.switchTo(func(c *Config) { c.Settings.SettingsTab = tab })
}

// PageState is what the page remembers between runs (v0.18.0): whether
// the Search filters are opened out (v0.18.1: folded unless opened),
// which notices the bell had already shown, whether Travel's Pinned
// group is folded (v0.19.0), and which Settings sections are open
// (v0.23.3).
type PageState struct {
	FiltersOpen bool     `json:"filtersOpen"`
	NoticesSeen []string `json:"noticesSeen"`
	// PinnedFolded is the Travel page's Pinned group folded (v0.19.0).
	PinnedFolded bool `json:"travelPinnedFolded"`
	// SettingsOpen are the Settings sections left open (v0.23.3).
	SettingsOpen []string `json:"settingsOpen"`
}

// MaxOpenSections is the most Settings sections kept as open: more than
// the Settings tabs have, so every one can be.
const MaxOpenSections = 40

// sectionID is a Settings section's id as the page gives it: a short word
// of small letters and dashes ("sec-backup", "privacy"), never a name or
// path. DangerSection, the Danger zone, is never kept open (v0.23.3): it
// starts folded every visit.
var sectionID = regexp.MustCompile(`^[a-z][a-z-]{0,39}$`)

const DangerSection = "sec-danger"

// MaxNotices is the most notice ids kept as seen.
const MaxNotices = 20

// noticeID is a notice's id as the page makes it: a short word of small
// letters, digits and dashes, never a name or path.
// v0.21.0: a new avatar folder's notice is "avatar-" and the folder's
// name when that is plain (see avatarNoticeID), so _ and . are allowed.
var noticeID = regexp.MustCompile(`^[a-z0-9._-]{1,40}$`)

// Page returns what the Search page remembers.
func (a *App) Page() PageState {
	s := a.Config().Settings
	return PageState{FiltersOpen: s.SearchFiltersOpen, NoticesSeen: append([]string{}, s.NoticesSeen...), PinnedFolded: s.TravelPinnedFolded,
		SettingsOpen: append([]string{}, s.SettingsOpen...)}
}

// SetSettingsOpen remembers which Settings sections are open (v0.23.3). It
// replaces the list. It changes how the page looks, never a setting, so it
// is no change in Change History and has no Undo. The Danger zone is
// dropped: it is never kept open.
func (a *App) SetSettingsOpen(ids []string) error {
	if len(ids) > MaxOpenSections {
		return errors.New("too many sections")
	}
	open := make([]string, 0, len(ids))
	for _, id := range ids {
		if !sectionID.MatchString(id) {
			return errors.New("unknown section")
		}
		if id != DangerSection && !slices.Contains(open, id) {
			open = append(open, id)
		}
	}
	slices.Sort(open)
	if slices.Equal(open, a.Config().Settings.SettingsOpen) {
		return nil
	}
	if len(open) == 0 {
		open = nil
	}
	return a.switchTo(func(c *Config) { c.Settings.SettingsOpen = open })
}

// SetPinnedFolded remembers whether the Travel page's Pinned group is
// folded away. It changes how the page looks, never what it lists.
func (a *App) SetPinnedFolded(folded bool) error {
	if a.Config().Settings.TravelPinnedFolded == folded {
		return nil
	}
	return a.switchTo(func(c *Config) { c.Settings.TravelPinnedFolded = folded })
}

// SetFiltersOpen remembers whether the search area's filters are opened
// out. It changes how the page looks, never what a search finds.
func (a *App) SetFiltersOpen(open bool) error {
	if a.Config().Settings.SearchFiltersOpen == open {
		return nil
	}
	return a.switchTo(func(c *Config) { c.Settings.SearchFiltersOpen = open })
}

// SetNoticesSeen remembers the notices the bell listed when its panel was
// opened. It replaces the list, so a notice that went away and comes back
// counts as new again.
func (a *App) SetNoticesSeen(ids []string) error {
	if len(ids) > MaxNotices {
		return errors.New("too many notices")
	}
	seen := make([]string, 0, len(ids))
	for _, id := range ids {
		if !noticeID.MatchString(id) {
			return errors.New("unknown notice")
		}
		if !slices.Contains(seen, id) {
			seen = append(seen, id)
		}
	}
	slices.Sort(seen)
	if slices.Equal(seen, a.Config().Settings.NoticesSeen) {
		return nil
	}
	if len(seen) == 0 {
		seen = nil
	}
	return a.switchTo(func(c *Config) { c.Settings.NoticesSeen = seen })
}

// SaveWindow remembers where Keepsake's own window was when it closed, so
// it opens there next time on this computer.
func (a *App) SaveWindow(w settings.Window) error {
	return a.switchTo(func(c *Config) { c.Settings.Window = &w })
}
