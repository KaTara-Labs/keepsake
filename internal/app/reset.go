package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"reflect"
	"slices"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/debugreport"
	"keepsake/internal/index"
	"keepsake/internal/parcel"
	"keepsake/internal/places"
	"keepsake/internal/progress"
	"keepsake/internal/reset"
	"keepsake/internal/settings"
	"keepsake/internal/version"
)

// Delete all data (v0.10.0): the Danger zone at the bottom of Settings,
// Storage and backup. See package reset for what each level deletes and
// the rules that keep everything else safe. It runs as a job, so nothing
// else reads or writes Keepsake's files meanwhile.

// ConfirmWord is what the user must type, exactly, before anything is
// deleted. The page checks it to unlock the button and the app checks it
// again, so nothing but a typed word can start a delete.
const ConfirmWord = "Delete"

// ResetView is what the confirmation box shows for one level.
type ResetView struct {
	reset.Plan
	Backup       *time.Time `json:"backup,omitempty"`       // the last complete backup to the chosen folder
	BackupFolder string     `json:"backupFolder,omitempty"` // the chosen backup folder
	Cloud        string     `json:"cloud,omitempty"`        // the sync service the archive is in (Delete everything only)
	ParcelFolder string     `json:"parcelFolder,omitempty"` // the drop-off folder, which both levels turn off (v1.2.0)
	KeepPlaces   bool       `json:"keepPlaces,omitempty"`   // Reset settings keeps where the archive, index and computer ID are
	Busy         string     `json:"busy,omitempty"`         // the job running now; a delete waits for it to end
}

// ResetResult is what a delete did, for the page.
type ResetResult struct {
	Level string `json:"level"`
	reset.Result
	Rebuilding bool `json:"rebuilding,omitempty"` // Delete search index: the index is being built again from the archive
}

// where says where this computer's Keepsake files are, for package reset.
// Only paths Keepsake itself uses go in, never one the page sent.
func (a *App) where(cfg Config, computer string) reset.Where {
	idx := filepath.Join(cfg.indexDir(), index.FileName)
	files := index.Files(idx)
	// The main file goes last: SQLite's two companions are only useful
	// beside it, so a delete cut short leaves an index that still opens.
	files = append(files[1:], files[0])
	w := reset.Where{
		DataDir: cfg.DataDir, Computer: computer,
		IndexFiles:   files,
		SettingsFile: filepath.Join(cfg.StateDir, settings.FileName),
		IdentityFile: filepath.Join(cfg.identityDir(), identityFile),
		HistoryFile:  filepath.Join(cfg.StateDir, historyName),
		AvatarsFile:  filepath.Join(cfg.StateDir, avatarsName),
		LabelsFile:   filepath.Join(cfg.StateDir, labelsName),
		NewChatsFile: filepath.Join(cfg.StateDir, newChatsName),
		DebugFile:    filepath.Join(cfg.StateDir, debugreport.FileName),
		ParcelFile:   cfg.parcelFile(),
	}
	for _, k := range a.parcels.rec.Get().Known {
		w.PickedUp = append(w.PickedUp, k.Placed...)
	}
	slices.Sort(w.PickedUp)
	if box := cfg.Settings.ParcelDir; box != "" {
		w.Protected = append(w.Protected, reset.Protected{Path: filepath.Join(box, parcel.FolderName), What: "the parcels in your drop-off folder"})
	}
	for _, root := range cfg.LogRoots {
		w.Protected = append(w.Protected, reset.Protected{Path: root, What: "a chat log folder"})
	}
	for _, b := range []string{cfg.Settings.BackupDir, cfg.Settings.LastBackupDir} {
		if b != "" {
			w.Protected = append(w.Protected, reset.Protected{Path: b, What: "your backup folder"})
		}
	}
	return w
}

// keptPlaces is what Reset settings keeps: where the archive, the search
// index and the computer ID are. Forgetting those would not delete them,
// but Keepsake would no longer find them: it would start a new, empty
// archive in the default folder and a new computer ID, and the old
// archive would look like another computer's.
func keptPlaces(s settings.Settings) settings.Settings {
	// The old copies of the archive (v0.23.6) are kept too, so Clean up
	// still finds them, and so is the parcel drop's question having been
	// answered (v1.2.1): it is asked once only.
	return settings.Settings{DataDir: s.DataDir, IndexDir: s.IndexDir, IdentityDir: s.IdentityDir, OldArchives: s.OldArchives, ParcelAsked: s.ParcelAsked}
}

// anyKept reports whether there is anything in what keptPlaces returned, so
// the settings file must stay (v1.2.2: it used to go when no place was
// chosen, and the rest was forgotten at the next start).
func anyKept(kept settings.Settings) bool { return !reflect.ValueOf(kept).IsZero() }

// anyPlace reports whether s names any of the places keptPlaces keeps. It
// is only for the words in the box (ResetView.KeepPlaces).
func anyPlace(s settings.Settings) bool {
	return s.DataDir != "" || s.IndexDir != "" || s.IdentityDir != ""
}

// PreviewReset works out what a level would delete now. It only reads.
func (a *App) PreviewReset(level string) (ResetView, error) {
	if !slices.Contains(reset.Levels, level) {
		return ResetView{}, errors.New("unknown level")
	}
	a.mu.Lock()
	cfg, me := a.cfg, a.Computer.ID
	v := ResetView{ParcelFolder: cfg.Settings.ParcelDir, BackupFolder: cfg.Settings.BackupDir, Backup: cfg.Settings.LastBackupHere()}
	if a.running {
		v.Busy = a.job
	}
	a.mu.Unlock()
	p, err := reset.Make(level, a.where(cfg, me))
	if err != nil {
		return ResetView{}, err
	}
	v.Plan = p
	switch level {
	case reset.Settings:
		v.KeepPlaces = anyPlace(cfg.Settings)
	case reset.Everything:
		v.Cloud, _ = places.Cloud(cfg.DataDir)
	}
	return v, nil
}

// StartReset deletes what a level lists, in the background, once the user
// has typed ConfirmWord. It is refused while another job runs.
func (a *App) StartReset(level, word string) error {
	if word != ConfirmWord {
		return fmt.Errorf("type %s (with a capital D) to unlock the button. Nothing was deleted", ConfirmWord)
	}
	if !slices.Contains(reset.Levels, level) {
		return errors.New("unknown level")
	}
	a.mu.Lock()
	ctx, t, err := a.startJob("reset", 1, "Your original chat logs are never touched.")
	cfg, me := a.cfg, a.Computer.ID
	a.mu.Unlock()
	if err != nil {
		return err
	}
	// The plan is made again now that the job slot is held, so it lists
	// what is there this moment, and nothing can change it meanwhile.
	w := a.where(cfg, me)
	plan, err := reset.Make(level, w)
	if err == nil && plan.Refused != "" {
		err = errors.New(plan.Refused)
	}
	if err != nil {
		a.endJob(JobResult{Job: "reset", Error: err.Error(), Reset: &ResetResult{Level: level}})
		return err
	}
	go func() {
		t.Step(1, "deleting", map[string]string{reset.Settings: "Resetting settings", reset.Index: "Deleting the search index", reset.Everything: "Deleting everything"}[level], "files", int64(plan.Files))
		var res ResetResult
		switch level {
		case reset.Settings:
			res, err = a.resetSettings(ctx, cfg, plan)
		case reset.Index:
			res, err = a.deleteIndex(ctx, t, plan)
		case reset.Everything:
			res, err = a.deleteEverything(ctx, t, cfg, w)
		}
		out := JobResult{Job: "reset", OK: err == nil, Reset: &res}
		if err != nil {
			out.Error = err.Error()
		}
		// Counts only: never a chat, a file name or a path.
		log.Printf("delete all data (%s): %d files deleted (%d KB), %d already gone, %d emptied folders removed, %d left%s",
			level, res.Deleted, res.Bytes>>10, res.Gone, res.Folders, res.Left, map[bool]string{true: ", stopped by an error", false: ""}[err != nil])
		if res.Rebuilding {
			// Build the index again at once, in the same breath as the
			// delete ends, so the page never sees an idle empty index.
			a.mu.Lock()
			if a.stop != nil {
				a.stop()
			}
			a.running, a.stop, a.result, a.endedAt = false, nil, &out, time.Now()
			a.tracker.End(false, false)
			if !a.closing {
				a.start(false, false)
				return
			}
			a.mu.Unlock()
			return
		}
		a.endJob(out)
	}()
	return nil
}

func progressTo(t *progress.Tracker) func(reset.Progress) {
	return func(p reset.Progress) {
		share := 1.0
		if p.Total > 0 {
			share = float64(p.Done) / float64(p.Total)
		}
		t.Set(int64(p.Done), share)
	}
}

// resetSettings puts every setting back to its default, except what
// keptPlaces keeps. With nothing to keep the settings file is simply
// deleted; otherwise it is replaced in one step by one that holds only
// that, so there is never a moment with no record of where the archive is.
func (a *App) resetSettings(ctx context.Context, cfg Config, plan reset.Plan) (ResetResult, error) {
	res := ResetResult{Level: reset.Settings}
	kept := keptPlaces(cfg.Settings)
	if anyKept(kept) {
		if err := kept.Save(cfg.StateDir); err != nil {
			return res, fmt.Errorf("could not reset the settings file, so nothing was changed: %w", err)
		}
		if plan.Files > 0 {
			res.Deleted, res.Bytes = 1, plan.Bytes
		}
	} else {
		r, err := reset.Run(ctx, plan, nil)
		res.Result = r
		if err != nil {
			return res, err
		}
	}
	a.mu.Lock()
	a.cfg.Settings = kept
	if a.cfg.Locked["logs"] == "" {
		a.cfg.LogRoots = append([]string(nil), a.cfg.DefaultLogRoots...)
	}
	a.backupTried, a.paused = time.Time{}, false
	a.mu.Unlock()
	a.parcels.clear() // the drop-off folder is a setting: off again
	return res, nil
}

// deleteIndex deletes the search index and has it built again from the
// archive. The index is closed first (Windows cannot delete an open
// file); searches running at that moment finish first.
func (a *App) deleteIndex(ctx context.Context, t *progress.Tracker, plan reset.Plan) (ResetResult, error) {
	res := ResetResult{Level: reset.Index}
	a.mu.Lock()
	defer a.mu.Unlock()
	path := a.ix.Path()
	a.ix.Close()
	r, err := reset.Run(ctx, plan, progressTo(t))
	res.Result = r
	// Whatever happened, open an index again so searches keep working: a
	// new empty one when the files went, the old one when they did not.
	ix, oerr := index.Open(path)
	if oerr != nil {
		return res, errors.Join(err, fmt.Errorf("the search index could not be opened again; quit and start Keepsake again: %w", oerr))
	}
	a.ix = ix
	if err != nil {
		return res, err
	}
	a.building, a.needTidy = true, true
	res.Rebuilding = true
	return res, nil
}

// deleteEverything deletes this computer's archive, the search index, the
// size history, the computer ID and the settings, then starts afresh as on
// a first launch. It does not read the chat logs again until the user
// presses Check for new chats: right after "delete everything", copying the chats
// straight back would be a surprise.
func (a *App) deleteEverything(ctx context.Context, t *progress.Tracker, cfg Config, w reset.Where) (ResetResult, error) {
	res := ResetResult{Level: reset.Everything}
	// Nothing may start by itself after this, success or not: an update
	// would write into the notebook being deleted.
	a.mu.Lock()
	a.paused, a.pendingSince = true, time.Time{}
	a.mu.Unlock()

	// The index first, closed while its files go; an empty one takes its
	// place at once, so searches and the status keep working.
	idxPlan, err := reset.Make(reset.Index, w)
	if err == nil && idxPlan.Refused != "" {
		err = errors.New(idxPlan.Refused)
	}
	if err != nil {
		return res, err
	}
	total := 0
	report := func(p reset.Progress) { progressTo(t)(reset.Progress{Done: total + p.Done, Total: total + p.Total}) }
	a.mu.Lock()
	path := a.ix.Path()
	a.ix.Close()
	r, err := reset.Run(ctx, idxPlan, report)
	ix, oerr := index.Open(path)
	if oerr == nil {
		a.ix = ix
		a.building = a.building || err == nil
	}
	a.mu.Unlock()
	add(&res.Result, r)
	if err = errors.Join(err, oerr); err != nil {
		return res, err
	}
	total = r.Deleted + r.Gone

	// Then the rest, with the settings file last (see reset.Make).
	rest := w
	rest.IndexFiles = nil
	plan, err := reset.Make(reset.Everything, rest)
	if err == nil && plan.Refused != "" {
		err = errors.New(plan.Refused)
	}
	if err != nil {
		return res, err
	}
	r, err = reset.Run(ctx, plan, report)
	add(&res.Result, r)
	if err != nil {
		return res, err
	}
	if err := a.startFresh(cfg); err != nil {
		return res, fmt.Errorf("everything was deleted, but Keepsake could not start afresh: %w. Quit Keepsake and start it again", err)
	}
	return res, nil
}

func add(to *reset.Result, r reset.Result) {
	to.Deleted += r.Deleted
	to.Bytes += r.Bytes
	to.Gone += r.Gone
	to.Left += r.Left
	to.Folders += r.Folders
	if r.Failed != "" {
		to.Failed = r.Failed
	}
}

// startFresh sets the app up as a first launch would: default settings
// and folders (those given with a command-line option stay), a new
// computer ID, an empty notebook and an empty search index in the
// settings folder.
func (a *App) startFresh(old Config) error {
	cfg := old
	cfg.Settings, cfg.IndexDir, cfg.IdentityDir = settings.Settings{}, "", ""
	if cfg.Locked["data"] == "" && cfg.DefaultDataDir != "" {
		cfg.DataDir = cfg.DefaultDataDir
	}
	if cfg.Locked["logs"] == "" {
		cfg.LogRoots = append([]string(nil), cfg.DefaultLogRoots...)
	}
	comp, err := archive.LoadComputer(cfg.identityDir())
	if err != nil {
		return err
	}
	nb, err := archive.OpenNotebook(cfg.DataDir, comp.ID)
	if err != nil {
		return err
	}
	archive.StampApp(cfg.DataDir, comp.ID, version.Version)

	a.newChats.load(cfg.StateDir)
	a.forgetAppChecks()
	a.parcels.rec.Forget()
	a.parcels.clear()

	a.mu.Lock()
	defer a.mu.Unlock()
	path := filepath.Join(cfg.indexDir(), index.FileName)
	if path != a.ix.Path() {
		// The empty index made a moment ago was in a folder chosen in the
		// settings just deleted; the fresh one goes to the default place.
		old := a.ix.Path()
		ix, err := index.Open(path)
		if err != nil {
			return err
		}
		a.ix.Close()
		index.Remove(old)
		a.ix = ix
	}
	a.cfg, a.Computer, a.nb = cfg, comp, nb
	a.building, a.needTidy, a.last, a.lastAt, a.watch, a.lastCheck = true, false, nil, time.Time{}, nil, nil
	a.tidyAt, a.noSum, a.backupTried, a.pendingSince = time.Time{}, nil, time.Time{}, time.Time{}
	a.paused, a.fresh = true, true
	return nil
}
