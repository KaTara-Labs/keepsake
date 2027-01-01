// Package settings keeps this computer's choices in one small JSON file:
// where the chat logs, the archive, the search index and the computer's
// identity live, plus display preferences.
//
// The file sits in the app's home folder on this computer (Local AppData on
// Windows). It is never synced: each computer has its own folders. Empty
// values mean "the default", so a default that changes in a later version
// is picked up instead of being frozen into the file.
package settings

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// FileName is the settings file inside the home folder.
const FileName = "settings.json"

// Size watch defaults, in megabytes (spec 5e): a notice at 1 GB and a
// stronger warning at 5 GB.
const (
	DefaultNoticeMB = 1024
	DefaultWarnMB   = 5120
)

// Text sizes and themes the page knows. Anything else falls back to the
// first of each. KaTara Labs is the look Keepsake starts in (v0.13.5).
var (
	TextSizes = []string{"normal", "small", "large", "xlarge"}
	Themes    = []string{"katara", "plum", "light", "system"}

	// AutoUpdates are the choices for updating by itself while the app is
	// open, default first.
	AutoUpdates = []string{"30s", "1m", "5m", "off"}

	// BackupEveries are the choices for backing up by itself while the app
	// is open, default (off) first.
	BackupEveries = []string{"off", "7d", "14d", "30d"}

	// SettingsTabs are the Settings screen's tabs, first shown first.
	SettingsTabs = []string{"chats", "storage", "look", "troubleshooting", "about"}
)

// backupEvery says how often each BackupEveries choice backs up.
var backupEvery = map[string]time.Duration{"off": 0, "7d": 7 * 24 * time.Hour, "14d": 14 * 24 * time.Hour, "30d": 30 * 24 * time.Hour}

// autoEvery says how often each AutoUpdates choice updates.
var autoEvery = map[string]time.Duration{"30s": 30 * time.Second, "1m": time.Minute, "5m": 5 * time.Minute, "off": 0}

// Settings is everything the user can change in the Settings screen.
type Settings struct {
	// LogRoots are the Firestorm chat log folders. LogRootsChosen tells an
	// empty list the user chose apart from "never set", which means "look
	// for Firestorm's usual folder".
	LogRoots       []string `json:"logRoots,omitempty"`
	LogRootsChosen bool     `json:"logRootsChosen,omitempty"`

	// DeepLogRoots are the chat log folders read with their subfolders
	// (v0.22.1): the ones added with Find my chat logs myself. Aurora's
	// accounts folder is always read so, by its path; every other folder
	// is read flat, as Firestorm's always is. An older Keepsake ignores
	// it and reads these folders flat.
	DeepLogRoots []string `json:"deepLogRoots,omitempty"`

	// LogFolders and LogFoldersOff are the folders inside a chat log
	// folder read with its subfolders (v0.22.2) that the user answered:
	// each a folder holding chat logs directly (an Aurora account's own
	// folder, or one of its chat_logs\<grid> folders), by its whole path
	// on this computer. Ticked ones are read, unticked ones are not. An
	// account none of whose folders was answered yet has every folder
	// read, and they are written here the first time it is read; after
	// that a new folder in it is never read until the user says (the
	// bell asks). Firestorm's folders are never listed here: their
	// avatars are ticked on the avatar list as before. An older Keepsake
	// ignores both lists.
	LogFolders    []string `json:"logFolders,omitempty"`
	LogFoldersOff []string `json:"logFoldersOff,omitempty"`

	DataDir     string `json:"dataDir,omitempty"`     // the archive; default Documents/Keepsake
	IndexDir    string `json:"indexDir,omitempty"`    // the search index; default the home folder
	IdentityDir string `json:"identityDir,omitempty"` // computer.json; default the home folder

	NoticeMB int    `json:"sizeNoticeMB,omitempty"`
	WarnMB   int    `json:"sizeWarnMB,omitempty"`
	TextSize string `json:"textSize,omitempty"`
	Theme    string `json:"theme,omitempty"`

	// AutoUpdate is how often Keepsake looks for new chat lines by itself
	// while it is open: one of AutoUpdates. Empty means the default.
	AutoUpdate string `json:"autoUpdate,omitempty"`

	// SettingsTab is the Settings tab shown last on this computer, so the
	// screen opens there next time: one of SettingsTabs. It is kept here
	// and not in the browser, because the page's address (and so the
	// browser's storage for it) changes with every run.
	SettingsTab string `json:"settingsTab,omitempty"`

	// BackupDir is the folder backups go to; empty until one is chosen
	// (v0.8.0). BackupEvery is one of BackupEveries. LastBackup is when the
	// last complete backup into LastBackupDir finished: a backup only
	// counts for the reminder if it went to the folder chosen now.
	BackupDir     string     `json:"backupDir,omitempty"`
	BackupEvery   string     `json:"backupEvery,omitempty"`
	LastBackup    *time.Time `json:"lastBackup,omitempty"`
	LastBackupDir string     `json:"lastBackupDir,omitempty"`

	// ParcelDir is the drop-off folder of the parcel drop (v1.2.0, package
	// parcel); empty, as until the user picks one, is off. Reset settings
	// clears it.
	ParcelDir string `json:"parcelDir,omitempty"`

	// ParcelAsked is set once the user answered, or was past, the question
	// whether to set up the parcel drop (v1.2.1: a step of the first-run
	// guide, or a box for people who had Keepsake already). It is asked
	// once, so Reset settings keeps it.
	ParcelAsked bool `json:"parcelAsked,omitempty"`

	// NearbyQuiet are the avatars whose nearby chat warning was turned off
	// with Don't show again (v1.2.1), by folder name as textnorm.Key writes
	// it. Settings, Chats, Your avatars turns it on again. Reset settings
	// clears it.
	NearbyQuiet []string `json:"nearbyQuiet,omitempty"`

	// The rezday banner (v0.16.0). RezdayBannerOff is the Settings switch
	// "Show the rezday banner when Keepsake opens" turned off (the banner
	// is on by default). RezdayBannerNotToday is the day ("YYYY-MM-DD",
	// this computer's own date) Not today was pressed: the banner stays
	// hidden for the rest of that day. Reset settings clears both.
	RezdayBannerOff      bool   `json:"rezdayBannerOff,omitempty"`
	RezdayBannerNotToday string `json:"rezdayBannerNotToday,omitempty"`

	// AppCheckAuto is "Auto check on app launch" (v0.99.9): look on GitHub
	// for a newer Keepsake once per start. Off until the user turns it on;
	// nothing else may set it. Reset settings clears it.
	AppCheckAuto bool `json:"appCheckAuto,omitempty"`

	// The Search page (v0.18.0). SearchFiltersOpen is the search area's
	// filters opened out (v0.18.1: they start folded; written only when
	// opened; the old v0.18.0 key "searchFiltersClosed" is ignored and
	// dropped the next time the file is written). NoticesSeen are the ids
	// of the notices the bell listed when its panel was last opened, so the next run can say which are new.
	// The ids are short words Keepsake makes ("backup-none", "size-notice"),
	// never names or paths. Reset settings clears both.
	SearchFiltersOpen bool     `json:"searchFiltersOpen,omitempty"`
	NoticesSeen       []string `json:"noticesSeen,omitempty"`

	// SearchMode is when the search box and the small name box look
	// (v1.2.7): SearchAsType, SearchOnEnter, or empty until the user
	// clicks one of the two in Settings. Until then Keepsake decides at
	// each start, from how many lines the archive holds (see
	// internal/app/searchmode.go), and writes nothing here. Reset settings
	// clears it.
	SearchMode string `json:"searchMode,omitempty"`

	// SameAsked are the "Same chat?" matches the user was already asked
	// about (v0.99.7), oldest first: short codes made from the pair of
	// names, never the names. The box opens by itself only for a match not
	// in the list. Reset settings clears it; the answers themselves are in
	// sorting.json and stay.
	SameAsked []string `json:"sameAsked,omitempty"`

	// TravelPinnedFolded is the Travel page's Pinned group folded away
	// (v0.19.0: it starts open; written only when folded). Reset settings
	// clears it.
	TravelPinnedFolded bool `json:"travelPinnedFolded,omitempty"`

	// SettingsOpen are the Settings sections left open (v0.23.3: each
	// section folds down to its header, and starts folded): the ids the
	// page gives them ("sec-backup", "privacy"), never names or paths.
	// Written only while one is open; the Danger zone is never kept open.
	// Reset settings clears it.
	SettingsOpen []string `json:"settingsOpen,omitempty"`

	// FirestormDir is Firestorm's own folder, for the Travel tab
	// (v0.19.0): the one holding a folder per avatar, each with
	// Firestorm's teleport_history.txt. Empty means Firestorm's usual
	// folder (the same one the chat logs are looked for in first). It is
	// only ever read. Reset settings clears it.
	FirestormDir string `json:"firestormDir,omitempty"`

	// ViewersSeen are the viewer folders (v0.21.1, package viewers) the
	// user already answered on this computer: unticked in the first-run
	// guide, added with the bell's Add it, or Aurora noted. A viewer
	// folder found that is neither here nor in the chat log folders is
	// new, and the bell asks about it. Reset settings clears it, so the
	// guide (Run setup again) asks again.
	ViewersSeen []string `json:"viewersSeen,omitempty"`

	// SetupPending is the first-run Welcome guide (v0.21.1) not finished
	// yet: set on a fresh install while the guide is open, so a settings
	// file written meanwhile (the window's position, say) still brings the
	// guide back next time; Start clears it. An older Keepsake ignores it.
	SetupPending bool `json:"setupPending,omitempty"`

	// OldArchives are the old copies moves of the archive left where they
	// were (v0.23.6): each folder, when it was moved from, and the id the
	// move also wrote into a marker file in it (internal/app/oldcopy.go).
	// Settings lists them with Clean up…, which deletes one only when its
	// marker matches and it holds nothing but an archive's own files. An
	// older Keepsake ignores the list. Reset settings keeps it, like the
	// places of the archive, the index and the computer ID.
	OldArchives []OldArchive `json:"oldArchives,omitempty"`

	// Window is where Keepsake's own window was when it last closed on this
	// computer, so it opens there again. Nil lets the system choose. It is
	// kept per computer like everything here: screens differ between
	// machines.
	Window *Window `json:"window,omitempty"`
}

// OldArchive is one old copy of the archive a move left behind.
type OldArchive struct {
	ID      string    `json:"id"`
	Path    string    `json:"path"`
	MovedAt time.Time `json:"movedAt"`
}

// Window is a window's normal (not maximised) position and size in the
// system's own units, and whether it was maximised.
type Window struct {
	X         int  `json:"x"`
	Y         int  `json:"y"`
	W         int  `json:"w"`
	H         int  `json:"h"`
	Maximised bool `json:"maximised,omitempty"`
}

// The choices for SearchMode.
const (
	SearchAsType  = "type"
	SearchOnEnter = "enter"
)

// SearchChoice is the user's choice of SearchMode, "" when there is none.
func (s Settings) SearchChoice() string {
	if s.SearchMode == SearchAsType || s.SearchMode == SearchOnEnter {
		return s.SearchMode
	}
	return ""
}

// Load reads the settings in home. A missing file gives the defaults.
func Load(home string) (Settings, error) {
	var s Settings
	b, err := os.ReadFile(filepath.Join(home, FileName))
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return s, errors.New("the settings file " + filepath.Join(home, FileName) + " is damaged: " + err.Error())
	}
	return s, nil
}

// Save writes the settings atomically: a crash leaves the old file or the
// new one, never half of one. That matters because a move switches folders
// by saving this file.
func (s Settings) Save(home string) error {
	if err := os.MkdirAll(home, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(home, ".settings-*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(append(b, '\n'))
	if err = errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(home, FileName)); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

// Notice and Warn are the size watch levels in bytes, with the defaults
// filled in.
func (s Settings) Notice() int64 { return mb(s.NoticeMB, DefaultNoticeMB) }
func (s Settings) Warn() int64   { return mb(s.WarnMB, DefaultWarnMB) }

func mb(v, def int) int64 {
	if v <= 0 {
		v = def
	}
	return int64(v) << 20
}

// Text and Look return the text size and theme, falling back to the
// defaults for unknown values.
func (s Settings) Text() string { return oneOf(s.TextSize, TextSizes) }
func (s Settings) Look() string { return oneOf(s.Theme, Themes) }

// Auto returns the automatic update choice, falling back to the default.
func (s Settings) Auto() string { return oneOf(s.AutoUpdate, AutoUpdates) }

// Tab returns the Settings tab to open, falling back to the first.
func (s Settings) Tab() string { return oneOf(s.SettingsTab, SettingsTabs) }

// Backups returns the automatic backup choice, falling back to off.
func (s Settings) Backups() string { return oneOf(s.BackupEvery, BackupEveries) }

// BackupInterval returns how often to back up automatically; 0 means never.
func (s Settings) BackupInterval() time.Duration { return backupEvery[s.Backups()] }

// LastBackupHere returns when the last complete backup into the chosen
// backup folder finished, or nil if there has been none.
func (s Settings) LastBackupHere() *time.Time {
	if s.LastBackup == nil || s.BackupDir == "" || filepath.Clean(s.LastBackupDir) != filepath.Clean(s.BackupDir) {
		return nil
	}
	return s.LastBackup
}

// Every returns how often to update automatically; 0 means never.
func (s Settings) Every() time.Duration { return autoEvery[s.Auto()] }

func oneOf(v string, allowed []string) string {
	for _, a := range allowed {
		if v == a {
			return v
		}
	}
	return allowed[0]
}
