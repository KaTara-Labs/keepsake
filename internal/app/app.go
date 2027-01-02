// Package app ties the pieces together: it owns the configuration, the
// notebook and the index, and runs long jobs (updates, rebuilds and folder
// moves) one at a time.
package app

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"keepsake/internal/appcheck"
	"keepsake/internal/archive"
	"keepsake/internal/backup"
	"keepsake/internal/debugreport"
	"keepsake/internal/health"
	"keepsake/internal/importer"
	"keepsake/internal/index"
	"keepsake/internal/logwalk"
	"keepsake/internal/parcel"
	"keepsake/internal/parser"
	"keepsake/internal/profiles"
	"keepsake/internal/progress"
	"keepsake/internal/settings"
	"keepsake/internal/sorting"
	"keepsake/internal/textnorm"
	"keepsake/internal/tidy"
	"keepsake/internal/travel"
	"keepsake/internal/update"
	"keepsake/internal/version"
	"keepsake/internal/viewers"
)

// Config says where things are on this computer.
type Config struct {
	LogRoots []string // Firestorm chat log folders; only ever read
	DataDir  string   // shared data location holding the notebooks (the archive)

	// StateDir is this computer's own folder (Local AppData on Windows). It
	// holds the settings file, and the identity and index unless they were
	// moved.
	StateDir    string
	IndexDir    string // the search index's folder; empty means StateDir
	IdentityDir string // computer.json's folder; empty means StateDir

	DefaultDataDir  string   // where the archive goes when none is chosen, for the Settings screen and Delete everything
	LocalDataDir    string   // offered to a new user instead when DefaultDataDir is in a cloud folder (v0.99.14)
	DefaultLogRoots []string // the chat log folders used when none is chosen; for Reset settings and Delete everything
	// DefaultFirestormDir is Firestorm's usual folder on this computer,
	// if it exists: where the Travel tab looks for each avatar's
	// teleport_history.txt when no folder was chosen (v0.19.0).
	DefaultFirestormDir string
	Locked              map[string]string // "logs" or "data" set by a command-line option this run, mapped to its name
	Settings            settings.Settings // as saved in StateDir; changes are saved back there

	// NoAutoUpdate switches off updating by itself while open, for this
	// run only (the -no-update option), whatever Settings says.
	NoAutoUpdate bool

	// ViewerBases are the folders to look for viewers' chat folders in
	// (v0.21.1, package viewers): Roaming AppData on Windows, or what the
	// -viewers option gives. Empty: Keepsake never looks (a -logs run).
	ViewerBases []string

	// Welcome is a truly fresh install (no settings file and no computer
	// ID when Keepsake started): the first-run guide shows, and nothing is
	// read until its Start (v0.21.1, see welcome.go). ForceWelcome (the
	// -welcome option, for tests) opens the guide even when settings
	// exist.
	Welcome      bool
	ForceWelcome bool

	// AppChecker asks GitHub for a newer Keepsake (v0.99.9). Only main
	// sets the real one; without one Keepsake can't go online at all, so
	// no test does.
	AppChecker *appcheck.Checker

	// RunFrom says Keepsake runs from the Downloads folder or a temporary
	// one (v0.99.3, package runfrom): main works it out, so nothing but
	// the real program ever shows the box about it.
	RunFrom string
}

func (c Config) indexDir() string    { return or(c.IndexDir, c.StateDir) }
func (c Config) identityDir() string { return or(c.IdentityDir, c.StateDir) }

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// ErrBusy means another long job is running; jobs run one at a time.
var ErrBusy = errors.New("Keepsake is busy with another job. Wait for it to finish, or stop it first")

// ErrClosing means Keepsake is closing, so no new job may start.
var ErrClosing = errors.New("Keepsake is closing")

// ErrAutoBusy means an automatic update was still running after
// WaitForAuto gave up waiting. errors.Is counts it as ErrBusy.
var ErrAutoBusy error = autoBusy{}

type autoBusy struct{}

func (autoBusy) Error() string {
	return "An automatic check for new chats is still running and is taking longer than usual. Try again in a minute"
}
func (autoBusy) Is(target error) bool { return target == ErrBusy }

// App is the running application.
type App struct {
	Computer archive.Computer

	tally tally // the Change History entries written this run (v0.23.2)

	mu       sync.Mutex // guards the fields below
	cfg      Config
	ix       *index.Index
	ask      *indexAsk // the index is another version's: the question, or the rebuild after it (v1.2.10)
	nb       *archive.Notebook
	running  bool   // a job is running
	job      string // which: "update", "rebuild", "move", "check", "backup", "tidy", "reset" or "import"
	asked    bool   // the user asked for the rebuild under way
	result   *JobResult
	watch    *SizeWatch
	tracker  *progress.Tracker
	stop     context.CancelFunc
	building bool // the index has never been filled completely, so results are incomplete
	needTidy bool // the index was built from empty; tidy it once that is done
	last     *Summary
	lastAt   time.Time // when the last update that read the logs finished without trouble

	auto    bool      // the running update was started by the automatic timer
	quiet   bool      // the running job is an ordinary check for new chats, or an automatic backup (v0.99.5, see Status.Quiet)
	paused  bool      // the user stopped an update, or deleted everything: no automatic ones until Check for new chats is pressed
	fresh   bool      // Delete everything has run: Keepsake is as on a first launch until Check for new chats is pressed
	endedAt time.Time // when the last job finished, for spacing automatic updates
	hold    int       // callers of WaitForAuto: no automatic update may start meanwhile
	closing bool      // Shutdown was called: no new job may start

	// pendingSince is when an automatic update first left new lines
	// unwritten (see liveSave); zero when nothing is waiting.
	pendingSince time.Time

	backupTried time.Time       // when the last automatic backup was started this run
	noSum       map[string]bool // chunks that could not be read to note their checksums; not tried again this run
	lastCheck   *health.Report  // the last archive health check this run, for Settings

	// sortStore is this computer's sorting.json (see sorting.go), opened
	// again when the archive folder moves.
	sortStore *sorting.Store
	sortPath  string
	// profStore is this computer's profiles.json and pictures folder
	// (v0.15.0, see notes.go), opened again when the archive folder moves.
	profStore *profiles.Store
	profPath  string

	// travStore is this computer's travel.json (v0.19.0, see travel.go),
	// opened again when the archive folder moves; trav holds what was
	// last read from Firestorm's files and the chat, under travMu.
	travStore *travel.Store
	travPath  string
	travMu    sync.Mutex
	trav      travelCache

	// searchStart is how the search box started this time when the user has
	// not chosen; "" until the first look at the archive (v1.2.7, see
	// searchmode.go).
	searchStart string

	rows keptRows // the lists' rows (v1.2.7, see keptrows.go)

	// calGuesses are the Calendar's last guesses from chat (v0.16.0),
	// kept until the index or the rows change.
	calGuesses *guessCache

	tidyAt    time.Time // when tidyState was last worked out
	tidyState TidyState // for the tidy reminder; see App.tidyNow

	// Settings, Avatars (v0.21.0, see avatars.go): avatars.json as last
	// read, and the avatar folders the last check found that are not on
	// the list yet, under avMu.
	avMu  sync.Mutex
	av    avatarsCache
	avNew []string

	// Day/month answers (v0.23.0, see dateorder.go): doMu keeps two
	// answers from writing dateorder.json at once; doAsked is how many
	// folders the bell asked about when that was last logged.
	doMu    sync.Mutex
	doAsked int

	// Account names (v0.23.1, see labels.go): lblMu keeps two changes
	// (a name, or an account's number) from writing avatar-labels.json at
	// once.
	lblMu sync.Mutex

	// Viewer detection (v0.21.1, see viewers.go): what the last look
	// found, under vwMu.
	vwMu     sync.Mutex
	vw       []viewers.Viewer
	vwLooked bool

	// The first-run guide (v0.21.1, see welcome.go), under mu: open, and
	// whether it is a first setup. madeData: Open made the archive folder
	// (it was not there), so a first setup that picks another may remove
	// it again while it is still empty.
	welcome, welcomeFresh, madeData bool
	askParcels                      bool // the box about the parcel drop may show in this run (v1.2.1); set once at the start

	// newFolders are the folders the last update found in a chat log
	// folder read with its subfolders that the user never answered for
	// (v0.22.2, see picker.go), under mu: the bell asks, and they are not
	// read until the user says.
	newFolders []newFolder

	// The first hour (v0.99.3, see firsthour.go), under mu: the Downloads
	// box hidden for this run, and where the first copy of the user's
	// chats has got to. looks has its own lock.
	runFromHidden bool
	firstCopy     string
	looks         looks

	// The parcel drop (v1.2.0, see parcels.go), with its own locks.
	// parcelNext, under mu, is what the next update also does about it.
	parcels    parcels
	parcelNext parcelWork

	// v0.99.9, each with its own lock: the checks for a newer Keepsake
	// (appcheck.go), and the last checks that found new chats
	// (newchats.go).
	appChecks appChecks
	newChats  newChats

	// The debug report (v1.2.4, see debugreport.go): the last checks for
	// new chats in counts and times, and the report being made, both under
	// mu. lookOnly marks the stand-in the report works on: what usually
	// saves something while showing a list then does not.
	checks   []checkRun
	debug    debugRun
	lookOnly bool
}

// Summary is the outcome of the last update, for the status line.
type Summary struct {
	Files      int      `json:"files"`
	Changed    int      `json:"changed"`
	LinesAdded int      `json:"linesAdded"`
	Indexed    int      `json:"indexed"`
	Held       int      `json:"held,omitempty"` // chats whose newest message was still being written; added next update
	Problems   []string `json:"problems,omitempty"`
	// Unread is Problems sorted out for the status line (v0.23.6): file
	// or folder, where, and why in plain words; UnreadLine is the line's
	// own words for them, worked out here so every look says the same.
	Unread     []ReadProblem `json:"unread,omitempty"`
	UnreadLine string        `json:"unreadLine,omitempty"`
	Rewritten  []string      `json:"rewritten,omitempty"` // files whose archived part keeps changing (not chat logs)
	Error      string        `json:"error,omitempty"`
	// NoSave (v0.23.9) is the plain words when Error is Keepsake failing
	// to write to its archive folder (see NoSaveWords), else "".
	NoSave  string `json:"noSave,omitempty"`
	Stopped bool   `json:"stopped,omitempty"` // Stop was pressed; the rest is done next time

	// Pending is how many new lines an automatic update found and left
	// for a later one to write (see liveSave). PendingFor is how many
	// seconds after they were first found they are written at the latest.
	Pending    int `json:"pending,omitempty"`
	PendingFor int `json:"pendingFor,omitempty"`

	// NoNearby lists avatars whose nearby (local) chat the viewer seems not
	// to be saving; see nearbywarn.go.
	NoNearby []NearbyGap `json:"noNearby,omitempty"`

	// UnknownStyle is how many of the files read have many lines in a
	// date or time style Keepsake does not know yet (v0.23.0); the bell
	// asks the user to tell us. UnknownLines counts those lines in every
	// file read. Counts only.
	UnknownStyle int `json:"unknownStyle,omitempty"`
	UnknownLines int `json:"unknownLines,omitempty"`
}

// Open prepares the app: identity, notebook and index. It does not read any
// logs; call StartUpdate for that.
func Open(cfg Config) (*App, error) {
	if cfg.DataDir == "" || cfg.StateDir == "" {
		return nil, errors.New("data and state folders must be set")
	}
	comp, err := archive.LoadComputer(cfg.identityDir())
	if err != nil {
		return nil, err
	}
	_, statErr := os.Stat(cfg.DataDir)
	madeData := errors.Is(statErr, os.ErrNotExist)
	// A setup not finished last time (v0.21.1) is a first setup still.
	fresh := cfg.Welcome || cfg.Settings.SetupPending
	if fresh && !cfg.Settings.SetupPending {
		// Saved at once in the settings folder (Keepsake's own), so the
		// guide comes back if Keepsake is closed before Start: the
		// computer ID made just above would otherwise make the next
		// launch look like an existing install.
		cfg.Settings.SetupPending = true
		if err := cfg.Settings.Save(cfg.StateDir); err != nil {
			return nil, err
		}
	}
	nb, err := archive.OpenNotebook(cfg.DataDir, comp.ID)
	if err != nil {
		return nil, err
	}
	ix, ask, err := openIndex(cfg)
	if err != nil {
		return nil, err
	}
	// Say in this computer's manifest which Keepsake uses it, so a tidy on
	// another computer can tell whether this one understands it. It
	// changes nothing else, and failing to only loses that warning. Not yet
	// if a newer Keepsake was used here: then nothing at all is changed
	// before the user has answered (v1.2.10).
	if ask == nil || ask.why != AskNewer {
		archive.StampApp(cfg.DataDir, comp.ID, version.Version)
	}
	a := &App{cfg: cfg, Computer: comp, ix: ix, ask: ask, nb: nb, building: !ix.Built(), endedAt: time.Now()}
	a.madeData = madeData
	a.parcels.rec = parcel.OpenRecord(cfg.StateDir)
	a.askParcels = !fresh && a.parcelQuestion()
	a.newChats.load(cfg.StateDir)
	a.tellNames(ix) // for what is shown before the first Sync
	if fresh || cfg.ForceWelcome {
		a.welcome, a.welcomeFresh = true, fresh
	}
	if fresh {
		// Nothing is read by itself until the guide's Start.
		a.paused = true
	}
	if ms, err := archive.LoadManifests(cfg.DataDir, comp.ID, comp.Name); err == nil && !ms.Own.Updated.IsZero() {
		a.lastAt = ms.Own.Updated
	}
	if f, bad := a.readLabels(); !bad {
		a.shareLabels(f)
	}
	// The Change History button counts from here (v0.23.2).
	a.SessionChanges()
	if ask != nil {
		a.measure()
	}
	return a, nil
}

// Close releases the index.
func (a *App) Close() error {
	a.mu.Lock()
	ix, ask := a.ix, a.ask
	a.mu.Unlock()
	if ask != nil {
		ask.stopMeasuring()
	}
	err := ix.Close()
	if ask != nil && ask.standIn != "" {
		err = errors.Join(err, os.RemoveAll(ask.standIn))
	}
	return err
}

// Index is the search index in use. It changes when the index is rebuilt or
// moved, so callers should ask for it each time rather than keep it.
func (a *App) Index() *index.Index {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.ix
}

// Config returns a copy of the current configuration. Folders change when
// the user moves them in Settings.
func (a *App) Config() Config {
	a.mu.Lock()
	defer a.mu.Unlock()
	c := a.cfg
	c.LogRoots = append([]string(nil), c.LogRoots...)
	return c
}

// Rebuild throws the search index away and starts an empty one; the next
// update fills it again from the archive. It is the same for the -rebuild
// option and the Settings button. The archive and the chat logs are not
// touched: the index is only a cache.
//
// Searches running at that moment finish first (closing the index waits
// for them); new ones wait the moment it takes to start the empty index.
func (a *App) Rebuild() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closing {
		return ErrClosing
	}
	if a.running {
		return a.busy()
	}
	if a.debug.running {
		return errDebugBusy // it is reading the index
	}
	if q := a.ask; q != nil {
		return a.rebuildAsked(q)
	}
	path := a.ix.Path()
	a.ix.Close()
	if err := index.Remove(path); err != nil {
		// Could not delete it (for example another program has it open):
		// carry on with the old index rather than none.
		if ix, err2 := index.Open(path); err2 == nil {
			a.ix = ix
		}
		return err
	}
	ix, err := index.Open(path)
	if err != nil {
		return err
	}
	a.ix, a.building, a.needTidy, a.asked = ix, true, true, true
	return nil
}

// StartRebuild rebuilds the index and fills it again in the background from
// the notebooks only, without reading the chat logs.
func (a *App) StartRebuild() error {
	if err := a.Rebuild(); err != nil {
		return err
	}
	if !a.StartUpdate(false) {
		return ErrBusy
	}
	return nil
}

// Status is a snapshot for the UI.
type Status struct {
	Running bool `json:"running"` // a job is running; Progress.Job says which
	Auto    bool `json:"auto"`    // the running update was started by the automatic timer
	// Quiet (v0.99.5) says the running job is an ordinary check for new
	// chats (the timer's, the one at launch or the button's) or an
	// automatic backup: the page shows it in the status pill only, never
	// in the big progress panel. The first copy, an index not filled yet
	// and every job the user starts (adding a folder, an import, a
	// rebuild) are not quiet.
	Quiet     bool              `json:"quiet,omitempty"`
	Building  bool              `json:"building"` // the index is not filled yet: results may be incomplete
	Progress  progress.Snapshot `json:"progress"`
	Last      *Summary          `json:"last,omitempty"`
	LastAt    *time.Time        `json:"lastAt,omitempty"`
	Computers int               `json:"computers"`
	LogRoots  []string          `json:"logRoots"`
	Stats     index.Stats       `json:"stats"`
	Job       *JobResult        `json:"job,omitempty"`   // how the last rebuild or move ended
	Watch     *SizeWatch        `json:"watch,omitempty"` // the archive's size, checked after each update
	TextSize  string            `json:"textSize"`
	Theme     string            `json:"theme"`
	Search    SearchMode        `json:"search"` // when the search box looks (v1.2.7)

	// AutoEvery is how many seconds apart automatic updates run; 0 when
	// they are off. AutoPaused is true after the user stopped an update,
	// until Check for new chats is pressed.
	AutoEvery  int  `json:"autoEvery"`
	AutoPaused bool `json:"autoPaused,omitempty"`

	Backup BackupState `json:"backup"` // for the backup reminder
	Tidy   TidyState   `json:"tidy"`   // for the tidy reminder

	// Fresh is true after Delete everything, until Check for new chats is pressed:
	// the welcome then says nothing is read until the user asks.
	Fresh bool `json:"fresh,omitempty"`

	// Settings, Avatars (v0.21.0). HiddenAvatars are the avatars turned
	// off (Stats.Avatars, the Avatar row, leaves them out); NewAvatars
	// the avatar folders found that are not on the list yet, for the
	// bell, each with the notice id the page uses.
	HiddenAvatars []string    `json:"hiddenAvatars,omitempty"`
	NewAvatars    []NewAvatar `json:"newAvatars,omitempty"`
	// Changes (v0.23.2) is the Change History button's number: the
	// entries written since Keepsake was started this time, Undo and Redo
	// included (SessionChanges).
	Changes int `json:"changes"`
	// AvatarLabels (v0.21.2) maps each avatar named with a key (Aurora's
	// accounts) to what the page shows instead: "Aurora account 2"
	// (v0.23.1) or the user's own name for it; since v0.23.2 also every
	// other avatar the user gave a name. The page never shows a key.
	AvatarLabels map[string]string `json:"avatarLabels,omitempty"`
	// Accounts (v0.23.1; every avatar since v0.23.2) is what renaming an
	// avatar needs where it shows (the Your avatar row): what it shows
	// with no name of the user's, the user's own name, and for an account
	// the key's ending.
	Accounts map[string]AccountInfo `json:"accounts,omitempty"`

	// Viewer detection (v0.21.1). NewViewers are viewer folders found and
	// never answered, for the bell ("Found a new viewer folder");
	// GoneFolders the chat log folders that are not there any more.
	NewViewers []NewViewer `json:"newViewers,omitempty"`
	// NewFolders (v0.22.2) are folders found later in a chat log folder
	// read with its subfolders (a new grid's chat_logs folder), never
	// read until the user says: the bell asks "Found a new chat folder.
	// Want it?".
	NewFolders  []NewFolder  `json:"newFolders,omitempty"`
	GoneFolders []GoneFolder `json:"goneFolders,omitempty"`

	// Welcome is the first-run guide open (v0.21.1); WelcomeFresh a
	// first setup, which the page can't leave without Start.
	Welcome      bool `json:"welcome,omitempty"`
	WelcomeFresh bool `json:"welcomeFresh,omitempty"`

	// RunFrom (v0.99.3) is "downloads" or "temp" when Keepsake runs from
	// the Downloads folder or a temporary one and the box about it is not
	// hidden for this run.
	RunFrom string `json:"runFrom,omitempty"`
	// FirstCopy (v0.99.3) is "running" while the empty archive is being
	// filled for the first time, "done" once it ended well (until the page
	// hides that message), "stopped" when it was cut short.
	FirstCopy string `json:"firstCopy,omitempty"`

	// NewChats (v0.99.9) are the last checks that added lines, newest
	// first. AppUpdate is the newer Keepsake an automatic check found this
	// run, for the bell.
	NewChats  []NewChats `json:"newChats,omitempty"`
	AppUpdate string     `json:"appUpdate,omitempty"`

	// Parcels (v1.2.0) is the parcel drop, nil while it is off.
	Parcels *ParcelStatus `json:"parcels,omitempty"`
	// Index (v1.2.10) is the question about an index another version made,
	// or the rebuild after it. OldIndex says that the user put it off: the
	// index in use is from an older reader.
	Index    *IndexAsk `json:"index,omitempty"`
	OldIndex bool      `json:"oldIndex,omitempty"`
	// AskParcels (v1.2.1): ask once whether to set the parcel drop up. Only
	// for someone who had Keepsake before this start; a new user is asked
	// in the first-run guide.
	AskParcels bool `json:"askParcels,omitempty"`
}

// NewAvatar is a new avatar folder for the bell: its name and the
// notice's id (a short word; see avatarNoticeID).
type NewAvatar struct {
	Name string `json:"name"`
	ID   string `json:"id"`
	// Label is shown instead of the name: an account's label (v0.21.2),
	// or the name the user gave any avatar (v0.23.2). Own is the user's
	// own name for it, Beta marks Aurora's.
	Label   string `json:"label"`
	Account bool   `json:"account,omitempty"`
	Own     string `json:"own,omitempty"`
	Beta    bool   `json:"beta,omitempty"`
	// Default is what it shows with no name of the user's: an account's
	// default label, "Aurora account 2" (v0.23.1), or the avatar's own
	// name (v0.23.2).
	Default string `json:"default,omitempty"`
}

// JobResult says how the last rebuild, folder move, archive check or
// backup ended.
type JobResult struct {
	Job       string `json:"job"`
	What      string `json:"what,omitempty"` // for a move: "data", "index" or "identity"
	OK        bool   `json:"ok"`
	Cancelled bool   `json:"cancelled,omitempty"`
	Error     string `json:"error,omitempty"`
	From      string `json:"from,omitempty"`
	To        string `json:"to,omitempty"`
	OldKept   bool   `json:"oldKept,omitempty"` // the old copy was left where it was

	Check  *health.Report   `json:"check,omitempty"`  // what Check Archive Health found
	Backup *backup.Result   `json:"backup,omitempty"` // what the backup did
	Tidy   *tidy.Result     `json:"tidy,omitempty"`   // what Tidy archive did
	Reset  *ResetResult     `json:"reset,omitempty"`  // what Delete all data did
	Import *importer.Result `json:"import,omitempty"` // what Import chats did (v0.20.0)
	// Cleanup is what Clean up did (v0.23.6).
	Cleanup *CleanupResult `json:"cleanup,omitempty"`
	// Parcels is what Sync now did (v1.2.0).
	Parcels *ParcelDone `json:"parcels,omitempty"`
}

// Status reports what the app is doing and what it holds.
func (a *App) Status() (Status, error) {
	// Take the running state before counting lines, never after: then a
	// status that says "finished" always carries the finished counts.
	a.mu.Lock()
	s := Status{Running: a.running, Auto: a.running && a.auto,
		Quiet: a.running && a.quiet && !a.building && a.firstCopy != firstCopyRunning, Building: a.building, Last: a.last, LogRoots: a.cfg.LogRoots,
		Job: a.result, Watch: a.watch, TextSize: a.cfg.Settings.Text(), Theme: a.cfg.Settings.Look(),
		AutoEvery: int(a.every().Seconds()), AutoPaused: a.paused, Backup: a.backupState(time.Now()), Fresh: a.fresh,
		Welcome: a.welcome, WelcomeFresh: a.welcomeFresh, RunFrom: a.runFromNow(), FirstCopy: a.firstCopy}
	ix, dataDir := a.ix, a.cfg.DataDir
	if a.tracker != nil {
		s.Progress = a.tracker.Snapshot()
	}
	if !a.lastAt.IsZero() {
		t := a.lastAt
		s.LastAt = &t
	}
	a.mu.Unlock()
	s.Tidy = a.tidyNow(time.Now())
	stats, err := ix.Stats()
	if err != nil {
		return Status{}, err
	}
	s.Stats, s.Search = stats, a.searchMode(stats.Lines)
	if s.HiddenAvatars = a.HiddenAvatars(); len(s.HiddenAvatars) > 0 {
		// A new list, so the index's own counts are never changed.
		off := map[string]bool{}
		for _, n := range s.HiddenAvatars {
			off[textnorm.Key(n)] = true
		}
		s.Stats.Avatars = nil
		for _, av := range stats.Avatars {
			if !off[textnorm.Key(av.Name)] {
				s.Stats.Avatars = append(s.Stats.Avatars, av)
			}
		}
	}
	l := a.labeler()
	var named []string
	for _, n := range a.NewAvatars() {
		na := NewAvatar{Name: n, ID: avatarNoticeID(n), Label: l.label(n), Own: l.own(n), Default: l.defaultAs(n, false)}
		if viewers.IsAccount(n) {
			na.Account, na.Beta = true, l.isAurora(n)
		}
		s.NewAvatars = append(s.NewAvatars, na)
		named = append(named, n)
	}
	for _, av := range stats.Avatars {
		named = append(named, av.Name)
	}
	named = append(named, s.HiddenAvatars...)
	if s.Last != nil {
		// The last update's notes name avatars by folder: an account's is
		// its key, so the page gets its label for them too (v0.21.2).
		last := *s.Last
		last.NoNearby = a.shownGaps(last.NoNearby)
		s.Last = &last
		for _, g := range last.NoNearby {
			named = append(named, g.Avatar)
		}
	}
	if m := l.labels(named...); len(m) > 0 {
		s.AvatarLabels = m
	}
	if m := l.accounts(named...); len(m) > 0 {
		s.Accounts = m
	}
	s.NewViewers = a.newViewers()
	s.NewFolders = a.newFolderNotes(a.Config())
	if g := a.goneFolders(a.Config()); len(g) > 0 {
		s.GoneFolders = g
	}
	s.Computers = archive.Count(dataDir)
	s.Changes = a.SessionChanges()
	s.NewChats, s.AppUpdate = a.newChats.list(), a.appUpdateFound()
	s.Parcels = a.parcelStatus()
	s.Index, s.OldIndex = a.AskIndex(), ix.Older
	s.AskParcels = a.askParcels && !s.Welcome && s.Index == nil && a.parcelQuestion()
	return s, nil
}

// StartUpdate runs an update in the background unless one is running. It
// reports whether it started one.
//
// With readLogs false it only indexes what is already in the notebooks and
// opens no log files. That still matters: after a rebuild, a schema change or
// lines synced from another computer, the index would otherwise stay empty
// or behind until the next full update.
func (a *App) StartUpdate(readLogs bool) bool {
	return a.startUpdate(readLogs, false)
}

// CheckNew is StartUpdate for an ordinary check for new chats (v0.99.5):
// the button's and the one at launch. Status.Quiet tells the page to keep
// it out of the way. StartUpdate is for reading the user waits for, such
// as a folder just added.
func (a *App) CheckNew(readLogs bool) bool {
	return a.startUpdate(readLogs, true)
}

func (a *App) startUpdate(readLogs, quiet bool) bool {
	if readLogs {
		// Launch and Check for new chats also look for new viewer
		// folders (v0.21.1); the automatic timer never does.
		a.scanViewers()
	}
	used := !readLogs || a.archiveUsed()
	a.mu.Lock()
	if a.running || a.closing || a.waits() {
		a.mu.Unlock()
		return false
	}
	if readLogs {
		a.firstCopyStarts(used)
	}
	a.paused = false // asking for an update starts automatic ones again after a Stop
	a.fresh = false
	a.quiet = quiet
	return a.start(readLogs, false)
}

// start runs an update in the background. a.mu must be held and no job
// running; start unlocks it.
func (a *App) start(readLogs, auto bool) bool {
	ctx, stop := context.WithCancel(context.Background())
	a.running, a.stop, a.job, a.auto = true, stop, "update", auto
	if a.asked {
		a.job = "rebuild"
		a.quiet = false
	}
	a.building = !a.ix.Built()
	a.needTidy = a.needTidy || a.building
	steps := 4
	if !readLogs {
		steps = 1
	}
	if a.needTidy {
		steps++
	}
	work := a.parcelNext
	a.parcelNext = parcelWork{}
	if a.cfg.Settings.ParcelDir == "" {
		work = parcelWork{}
	}
	if work.pick {
		steps += 2 // the pick-up, and indexing what came
	}
	if work.drop {
		steps++
	}
	if work.asked {
		a.job = "parcel"
	}
	a.tracker = progress.New(a.job, steps, a.why())
	cfg, ix, nb := a.cfg, a.ix, a.nb
	a.mu.Unlock()

	go func() {
		sum := a.update(ctx, cfg, ix, nb, readLogs, auto, work)
		if work.asked {
			a.syncDone(sum)
		}
		stop()
		a.finish(sum, readLogs, a.checkSize(cfg))
	}()
	return true
}

// finish records how an update ended.
func (a *App) finish(sum Summary, readLogs bool, watch *SizeWatch) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.running, a.last, a.stop, a.watch, a.auto, a.endedAt = false, &sum, nil, watch, false, time.Now()
	a.tracker.End(sum.Stopped, sum.Error != "")
	if readLogs {
		a.firstCopyEnds(sum)
	}
	if sum.Stopped {
		// The user pressed Stop, perhaps because the computer is busy: do
		// not start again by itself until asked (Check for new chats, or the next
		// launch).
		a.paused = true
	}
	if !sum.Stopped && sum.Error == "" {
		a.building = false
		if readLogs {
			a.lastAt = time.Now()
		}
	}
	if a.asked {
		a.result = &JobResult{Job: "rebuild", OK: !sum.Stopped && sum.Error == "", Cancelled: sum.Stopped, Error: sum.Error}
		a.asked = false
	}
}

// every is how often to update automatically; 0 means not at all.
// a.mu must be held.
func (a *App) every() time.Duration {
	if a.cfg.NoAutoUpdate {
		return 0
	}
	return a.cfg.Settings.Every()
}

// liveSave is how long new lines found by automatic updates may wait
// before they are written to the archive. Without it, live chat with
// updates every 30 seconds wrote a new chunk file nearly every time, each
// holding a line or two: about 70 an hour while chatting, which a sync
// service, Check Archive Health and Backup each have to handle one by one.
// Waiting a few minutes puts a few minutes of chat in one chunk.
//
// Nothing can be lost by waiting: an update that waits writes nothing and
// records nothing, so the lines are read again from Firestorm's logs on
// the next update, even after Keepsake was killed. Check for new chats, the update
// at launch and quitting Keepsake write at once.
var liveSave = 5 * time.Minute

// holdNew is asked by an automatic update that found a few new lines
// whether to leave them for a later one. It says yes while waiting for
// the next automatic update would still keep the oldest of them within
// liveSave; so with updates 5 minutes or more apart it never waits.
func (a *App) holdNew(int) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closing {
		return false
	}
	now := time.Now()
	if a.pendingSince.IsZero() {
		a.pendingSince = now
	}
	return now.Sub(a.pendingSince)+a.every() < liveSave
}

// soonAfterHeld is how soon an automatic update looks again at a chat whose
// newest message was still being written: just after it has been quiet for
// update.Grace, rather than a whole interval later.
func soonAfterHeld() time.Duration { return update.Grace + 2*time.Second }

// autoDue reports whether an automatic update should start now: they are
// on, nothing is running, the user has not stopped one, and the last job
// finished long enough ago.
func (a *App) autoDue(now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	every := a.every()
	if every == 0 || a.running || a.paused || a.hold > 0 || a.waits() {
		return false
	}
	if a.last != nil && a.last.Held > 0 {
		every = min(every, soonAfterHeld())
	}
	return now.Sub(a.endedAt) >= every
}

// startAuto starts an automatic update if one is due.
func (a *App) startAuto(now time.Time) bool {
	if !a.autoDue(now) {
		return false
	}
	a.mu.Lock()
	if a.running || a.closing || a.waits() {
		a.mu.Unlock()
		return false
	}
	a.quiet = true
	return a.start(true, true)
}

// autoTick is how often the automatic timer checks whether an update is
// due. Checking costs nothing; the update itself only reads files that
// changed (see update.Run), so an update with nothing new is quick.
var autoTick = time.Second

// KeepUpToDate updates by itself while the app is open, as often as
// Settings says, until ctx is cancelled. When no update is due it also
// starts an automatic backup if one is (see startAutoBackup); both wait
// for any running job. Automatic updates never overlap a
// running update, rebuild or move: they wait their turn, and the next one
// is counted from when the last job finished.
func (a *App) KeepUpToDate(ctx context.Context) {
	t := time.NewTicker(autoTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			if !a.startAuto(now) {
				a.startAutoBackup(now)
			}
		}
	}
}

// autoWait is how long WaitForAuto waits for an automatic update to end.
// One with nothing new takes well under a second; one that reads many new
// lines can take longer, and a user waiting longer than this would rather
// be told.
var autoWait = 90 * time.Second

// WaitForAuto lets a running automatic update finish before a job the user
// asked for (a rebuild or a move) starts. With an update every 30 seconds,
// a Rebuild pressed at the wrong moment would otherwise be refused as busy
// for an update the user never asked for and that ends in a moment.
//
// Waiting is simpler and safer than stopping the update: it leaves the
// update to save its work in its own time, so nothing is half done. While
// anyone waits, no new automatic update may start, so one cannot slip in
// between the end of the wait and the start of the job. Call the returned
// function once the job has started (or failed to); until then automatic
// updates stay held.
//
// It returns at once when no automatic update is running. An update or job
// the user started is not waited for: the job is then refused as busy, as
// before. If ctx ends or the update outlasts autoWait, it returns anyway
// and the job's own busy check answers with ErrAutoBusy.
func (a *App) WaitForAuto(ctx context.Context) (release func()) {
	a.mu.Lock()
	a.hold++
	a.mu.Unlock()
	release = func() {
		a.mu.Lock()
		a.hold--
		a.mu.Unlock()
	}
	deadline := time.Now().Add(autoWait)
	for {
		a.mu.Lock()
		busy := a.running && a.auto
		a.mu.Unlock()
		if !busy || time.Now().After(deadline) {
			return release
		}
		select {
		case <-ctx.Done():
			return release
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// busy is the error for a job refused because another is running. a.mu
// must be held.
func (a *App) busy() error {
	if a.auto {
		return ErrAutoBusy
	}
	return ErrBusy
}

// why says, for the progress bar, why a long rebuild is happening and that it
// will not happen every time. Ordinary updates need no explanation.
func (a *App) why() string {
	switch {
	case !a.building:
		return ""
	case a.asked:
		return "Rebuilding the search index from your archive, as you asked. Your archive and chat logs are not touched."
	default:
		return "The search index is built once; after this, only new lines are read."
	}
}

// Stop asks the running job to stop. An update stops after the file or
// chunk it is working on, which is saved, so nothing is lost and the next
// update carries on from there. A move stops and removes its unfinished
// copy, and the old folder stays in use. It reports whether a job was
// running.
func (a *App) Stop() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.running || a.stop == nil || a.job == "reset" || a.job == "cleanup" {
		// A delete is not stopped halfway on request: it is quick, and
		// stopping would only leave some files deleted and some not.
		return false
	}
	a.stop()
	a.tracker.Stopping()
	return true
}

// Shutdown gets the app ready to quit. From now on no job may start; a
// running one is asked to stop exactly as the Stop button does (an update
// saves the file or chunk it is on, a move removes its unfinished copy and
// keeps the old folder in use), and Shutdown waits until it has. It returns
// ctx's error if the job is still running when ctx ends.
//
// Call Close afterwards to release the index.
func (a *App) Shutdown(ctx context.Context) error {
	a.endClosing()
	a.mu.Lock()
	a.closing = true
	if a.debug.running {
		a.debug.stop()
	}
	if a.running && a.stop != nil {
		a.stop()
		a.tracker.Stopping()
	}
	a.mu.Unlock()
	for {
		a.mu.Lock()
		running := a.running || a.debug.running
		a.mu.Unlock()
		if !running {
			return a.writePending(ctx, false)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// writePending writes the lines automatic updates left for later (see
// liveSave) before Keepsake quits, so the archive on disk is complete when
// it closes. It runs one ordinary update within ctx. If that cannot finish,
// nothing is lost: the lines are still in Firestorm's logs and the next
// launch archives them. With look it also looks for lines written since the
// last check, for the parcel about to be dropped off (v1.2.0).
func (a *App) writePending(ctx context.Context, look bool) error {
	a.mu.Lock()
	if (a.pendingSince.IsZero() && !look) || a.running || a.ask != nil {
		a.mu.Unlock()
		return nil
	}
	a.running, a.job, a.tracker = true, "update", progress.New("update", 4, "")
	cfg, ix, nb := a.cfg, a.ix, a.nb
	a.mu.Unlock()
	sum := a.update(ctx, cfg, ix, nb, true, false, parcelWork{})
	a.mu.Lock()
	a.running, a.last = false, &sum
	a.mu.Unlock()
	if sum.Error != "" {
		return errors.New(sum.Error)
	}
	return ctx.Err()
}

// tidyAfter is how many new lines make an update worth tidying up after.
const tidyAfter = 50000

// The steps of an update, in order, as the progress bar names them.
const (
	stepFinding  = "finding"
	stepReading  = "reading"
	stepIndexing = "indexing"
	stepTidying  = "tidying"

	stepChecksums = "checksums"
)

// update brings everything up to date, in an order that keeps duplicates
// out: first index what other computers archived, so their lines count as
// known; then archive this computer's new lines; then index those; then,
// after a big change, tidy the index. With readLogs false it does only the
// first and last steps. work is what it does about the parcel drop: other
// computers' parcels are picked up before the logs are read, so lines they
// bring count as known, and this computer's is dropped off at the end.
func (a *App) update(ctx context.Context, cfg Config, ix *index.Index, nb *archive.Notebook, readLogs, auto bool, work parcelWork) (sum Summary) {
	// The status line's words for what could not be read (v0.23.6),
	// whichever way the update ends.
	defer func() { sum.UnreadLine = unreadLine(sum.Unread, runtime.GOOS) }()
	// Counts and times for the debug report (v1.2.4), kept in memory only.
	run := checkRun{at: time.Now(), auto: auto, logs: readLogs}
	defer func() { a.noteCheck(run, sum) }()
	t := a.trackerNow()
	step := 0
	syncProgress := func(p index.SyncProgress) {
		if p.Saving {
			// The last chunk is in; folding the work into the index file
			// can take a moment after a big build, so say so.
			t.Label("Saving the search index")
			return
		}
		if p.Counting {
			// Every chunk is in; Show profile's numbers are worked out
			// for the IM chats that changed (v0.14.0).
			t.Label("Counting talking days for Show profile")
			return
		}
		share := -1.0
		if p.BytesTotal > 0 {
			share = float64(p.Bytes) / float64(p.BytesTotal)
		}
		t.Set(int64(p.Lines), share)
	}
	syncIndex := func() (index.SyncResult, error) {
		step++
		t.Step(step, stepIndexing, "Building the search index", "lines", 0)
		a.tellDates(ix)
		a.tellAgents(ix)
		a.tellNames(ix)
		began := time.Now()
		read, wrote, _ := debugreport.FileBytes()
		r, err := ix.Sync(ctx, cfg.DataDir, syncProgress)
		run.index += time.Since(began)
		run.sync.Add(r.Took)
		if r, w, ok := debugreport.FileBytes(); ok {
			run.ioKnown, run.ioRead, run.ioWrote = true, run.ioRead+r-read, run.ioWrote+w-wrote
		}
		sum.Indexed += r.Lines
		sum.Problems = append(sum.Problems, r.Problems...)
		sum.Unread = append(sum.Unread, readProblems(r.Problems, 0, "")...)
		sum.Stopped = sum.Stopped || r.Stopped
		return r, err
	}
	if _, err := syncIndex(); err != nil {
		sum.Error = err.Error()
		return sum
	}
	if work.pick && !sum.Stopped {
		step++
		if a.pickUp(ctx, cfg, ix, t, step) {
			r, err := syncIndex()
			if err != nil {
				sum.Error = err.Error()
				return sum
			}
			a.arrivedLines(r.Lines)
		}
		sum.Stopped = sum.Stopped || ctx.Err() != nil
	}
	if readLogs && !sum.Stopped {
		ms, err := archive.LoadManifests(cfg.DataDir, a.Computer.ID, a.Computer.Name)
		if err != nil {
			sum.Error = err.Error()
			return sum
		}
		ms.Own.App = version.Version
		a.mu.Lock()
		first := a.firstCopy == firstCopyRunning
		a.mu.Unlock()
		if first {
			a.newChats.fills()
		}
		var opts update.Options
		if auto {
			opts.Hold = a.holdNew
		}
		// Only the avatars turned on are read (v0.21.0); a folder not on
		// the list yet waits for the bell's Use it.
		opts.Read = a.checkAvatars(cfg, cfg.LogRoots)
		// Aurora's folder and Find my chat logs myself's are read with
		// their subfolders (v0.22.1); Firestorm's stay flat. Only the
		// folders ticked in them are read (v0.22.2).
		opts.Deep = cfg.deep
		opts.Folder = a.notePlaces(cfg, opts.Read)
		res, err := update.RunWith(ctx, cfg.LogRoots, nb, ms, ix, func(p update.Progress) { a.reading(t, &step, p) }, opts)
		sum.Files, sum.Changed, sum.LinesAdded, sum.Held = res.Files, res.Changed, res.LinesAdded, res.Held
		run.list, run.parse, run.archive, run.read = res.ListTook, res.ParseTook, res.ArchiveTook, res.LinesRead
		a.mu.Lock()
		if res.Pending > 0 {
			sum.Pending = res.Pending
			sum.PendingFor = int(liveSave.Seconds())
		} else if err == nil && !res.Stopped {
			// Everything found has been written (or there was nothing).
			a.pendingSince = time.Time{}
		}
		a.mu.Unlock()
		sum.Problems = append(sum.Problems, res.Problems...)
		sum.Unread = append(sum.Unread, readProblems(res.Problems, res.ProblemFolders, cfg.DataDir)...)
		sum.Rewritten = res.Rewritten
		sum.Stopped = res.Stopped
		sum.UnknownStyle, sum.UnknownLines = res.UnknownFiles, res.UnknownLines
		if res.UnknownLines > 0 {
			log.Printf("dates: %d lines in a date or time style not known yet, %d files with many", res.UnknownLines, res.UnknownFiles)
		}
		sum.NoNearby = nearbyGaps(res, time.Now())
		if err != nil {
			sum.Error = err.Error()
			sum.NoSave = noSave(err, cfg.DataDir)
			return sum
		}
		a.newChats.archived(time.Now(), res.LinesAdded, res.Chats)
		if _, err := syncIndex(); err != nil {
			sum.Error = err.Error()
			return sum
		}
	}
	if sum.Stopped {
		return sum
	}
	a.newChats.searchable(readLogs)
	// Chunks written before v0.8.0 get their checksums once, for Check
	// Archive Health. It never fails the update: the chunks are unchanged
	// either way.
	a.recordChecksums(ctx, t, &step, nb)
	if ctx.Err() != nil {
		sum.Stopped = true
		return sum
	}
	if err := ix.MarkBuilt(); err != nil {
		sum.Error = err.Error()
		return sum
	}
	a.mu.Lock()
	tidy := a.needTidy || sum.Indexed >= tidyAfter
	a.mu.Unlock()
	if tidy {
		step++
		// No count to show while the pieces merge, so the bar shows its
		// moving stripe and the label counts the merge steps; the parts
		// after that fill the bar.
		t.Step(step, stepTidying, "Tidying up the search index", "", 0)
		err := ix.Tidy(func(done int, label string) {
			t.Label("Tidying up the search index: " + label)
			share := -1.0
			if done > 0 {
				share = float64(done) / float64(len(index.TidyParts))
			}
			t.Set(int64(done), share)
		})
		if err != nil {
			sum.Error = err.Error()
			return sum
		}
		a.mu.Lock()
		a.needTidy = false
		a.mu.Unlock()
	}
	if work.drop {
		step++
		a.dropOff(ctx, cfg, t, step)
		sum.Stopped = sum.Stopped || ctx.Err() != nil
	}
	return sum
}

// reading turns update.Run's progress into the "finding" and "reading"
// steps of the bar.
func (a *App) reading(t *progress.Tracker, step *int, p update.Progress) {
	switch p.Phase {
	case "scanning":
		if *step < 2 {
			*step = 2
			t.Step(2, stepFinding, "Finding your chat files", "files", 0)
		}
		t.Set(int64(p.Done), -1)
	case "reading":
		if *step < 3 {
			*step = 3
			t.Step(3, stepReading, "Reading chats", "files", int64(p.Total))
		}
		share := 1.0
		if p.BytesTotal > 0 {
			share = float64(p.Bytes) / float64(p.BytesTotal)
		}
		t.Set(int64(p.Done), share)
	}
}

func (a *App) trackerNow() *progress.Tracker {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.tracker
}

// Locate finds an archived log file's original on this computer's disk. It
// matches names the way the archive does (ignoring case and accent form), so
// the result is always a real file inside a configured log folder, never a
// path built from what the browser sent.
func (a *App) Locate(avatar, file string) (string, bool) {
	cfg := a.Config()
	for _, root := range cfg.LogRoots {
		avs, err := cfg.findAvatars(root)
		if err != nil {
			continue
		}
		for _, av := range avs {
			if textnorm.Key(av.Name) != textnorm.Key(avatar) {
				continue
			}
			if p, ok := locateIn(av, file); ok {
				return p, true
			}
		}
	}
	return "", false
}

// locateIn finds a file in an avatar folder by the name the archive keeps
// for it: its own name, or for a file in a subfolder of a deep avatar
// folder its path inside it, "/" between parts (v0.22.1). Each part is
// matched case and accents aside; only real folders are gone into (never
// a link or junction, never a hidden folder), and no deeper than a read
// goes.
func locateIn(av update.Avatar, file string) (string, bool) {
	parts := strings.Split(file, "/")
	if len(parts) > 1 && (!av.Deep || len(parts)-1 > logwalk.MaxDepth) {
		return "", false
	}
	dir := av.Dir
	for i, part := range parts {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return "", false
		}
		last, found := i == len(parts)-1, ""
		for _, e := range entries {
			if textnorm.Key(e.Name()) != textnorm.Key(part) {
				continue
			}
			switch {
			case last && i == 0 && !e.IsDir():
				found = e.Name() // a file directly in the folder, as before
			case last && logwalk.IsChat(e):
				found = e.Name()
			case !last && e.IsDir() && parser.IsAvatarFolderName(e.Name()):
				found = e.Name()
			}
			if found != "" {
				break
			}
		}
		if found == "" {
			return "", false
		}
		dir = filepath.Join(dir, found)
	}
	return dir, true
}
