package app

import (
	"context"
	"errors"
	"log"
	"slices"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/backup"
	"keepsake/internal/health"
	"keepsake/internal/places"
	"keepsake/internal/progress"
	"keepsake/internal/settings"
)

// The safety net (v0.8.0): Check Archive Health and Backup. Both run as
// jobs, one at a time with updates, rebuilds and moves, so nothing writes
// to the archive while they read it.

// remindAfter is how old the last backup may be before the status area
// suggests another.
const remindAfter = 30 * 24 * time.Hour

// retryAutoBackup is how long an automatic backup that did not finish (the
// drive unplugged, say) waits before trying again. A new launch tries at
// once.
const retryAutoBackup = 24 * time.Hour

// BackupState is what the page shows about backups.
type BackupState struct {
	Folder string     `json:"folder,omitempty"` // the chosen backup folder
	Cloud  string     `json:"cloud,omitempty"`  // the sync service it is in, if any
	Last   *time.Time `json:"last,omitempty"`   // the last complete backup into Folder
	Due    bool       `json:"due"`              // no backup yet, or the last is over 30 days old
	Every  string     `json:"every"`            // one of settings.BackupEveries
}

// backupState works it out. a.mu must be held.
func (a *App) backupState(now time.Time) BackupState {
	s := a.cfg.Settings
	b := BackupState{Folder: s.BackupDir, Last: s.LastBackupHere(), Every: s.Backups()}
	if b.Folder != "" {
		b.Cloud, _ = places.Cloud(b.Folder)
	}
	b.Due = b.Last == nil || now.Sub(*b.Last) > remindAfter
	return b
}

// startJob claims the one job slot. a.mu must be held.
func (a *App) startJob(job string, steps int, note string) (context.Context, *progress.Tracker, error) {
	if a.closing {
		return nil, nil, ErrClosing
	}
	if a.running {
		return nil, nil, a.busy()
	}
	if a.waits() {
		return nil, nil, ErrAsk
	}
	if a.debug.running {
		return nil, nil, errDebugBusy
	}
	ctx, stop := context.WithCancel(context.Background())
	a.running, a.stop, a.job, a.result, a.auto, a.quiet = true, stop, job, nil, false, false
	a.tracker = progress.New(job, steps, note)
	return ctx, a.tracker, nil
}

// endJob records how a job ended and frees the slot.
func (a *App) endJob(res JobResult) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stop != nil {
		a.stop()
	}
	a.running, a.stop, a.result, a.endedAt = false, nil, &res, time.Now()
	if res.Check != nil && !res.Check.Stopped {
		a.lastCheck = res.Check
	}
	a.tracker.End(res.Cancelled, !res.OK && !res.Cancelled)
}

// StartCheck checks every archive file in the background (see package
// health). It only reads: nothing is fixed or changed.
func (a *App) StartCheck() error {
	a.mu.Lock()
	ctx, t, err := a.startJob("check", 1, "Only reading: nothing in your archive is changed.")
	cfg, ix, me := a.cfg, a.ix, a.Computer.ID
	a.mu.Unlock()
	if err != nil {
		return err
	}
	go func() {
		t.Step(1, "checking", "Checking every archive file", "files", 0)
		// The index's list of chunks is one more clue to what should be
		// there; without it the check still works.
		indexed, _ := ix.ChunkPaths()
		started := false
		rep, err := health.Check(ctx, cfg.DataDir, me, indexed, func(p health.Progress) {
			if !started {
				started = true
				t.Step(1, "checking", "Checking every archive file", "files", int64(p.FilesTotal))
			}
			share := 1.0
			if p.BytesTotal > 0 {
				share = float64(p.Bytes) / float64(p.BytesTotal)
			}
			t.Set(int64(p.Files), share)
		})
		res := JobResult{Job: "check", OK: err == nil && !rep.Stopped, Cancelled: rep.Stopped, Check: &rep}
		if err != nil {
			res.Error = err.Error()
			log.Print("archive health check could not run: ", err)
		} else {
			// Counts only: never a chat or a file name.
			log.Printf("archive health check: %d files, %d intact, %d damaged, %d missing, %d other files, %d checked by gzip only, %d friend pictures fine, %d picture notes, %.1f s%s",
				rep.Files, rep.Intact, rep.Damaged, rep.Missing, len(rep.Others), rep.Basic, rep.Pictures, len(rep.Notes), rep.Seconds, stoppedWord(rep.Stopped))
		}
		a.endJob(res)
	}()
	return nil
}

func stoppedWord(stopped bool) string {
	if stopped {
		return ", stopped"
	}
	return ""
}

// StartBackup backs the archive up into the chosen backup folder in the
// background (see package backup). auto marks one started by the timer.
func (a *App) StartBackup(auto bool) error {
	a.mu.Lock()
	cfg := a.cfg
	if a.running || a.closing || a.waits() {
		err := a.busy()
		if a.waits() {
			err = ErrAsk
		}
		if a.closing {
			err = ErrClosing
		}
		a.mu.Unlock()
		return err
	}
	if cfg.Settings.BackupDir == "" {
		a.mu.Unlock()
		return errors.New("choose a backup folder first")
	}
	dst, err := backup.Target(cfg.Settings.BackupDir, cfg.DataDir, cfg.LogRoots)
	if err != nil {
		a.mu.Unlock()
		return err
	}
	note := "Your archive is only read. Stop is safe: files already copied and checked are kept, and the next backup carries on."
	if auto {
		note = "Automatic backup, as chosen in Settings. " + note
	}
	ctx, t, err := a.startJob("backup", 2, note)
	if err == nil {
		a.quiet = auto // nobody asked for an automatic one just now (v0.99.5)
	}
	a.mu.Unlock()
	if err != nil {
		return err
	}
	go func() {
		var phase string
		total := -1
		res, err := backup.Run(ctx, cfg.DataDir, dst, func(p backup.Progress) {
			if p.Phase != phase || p.FilesTotal != total {
				phase, total = p.Phase, p.FilesTotal
				if phase == "copying" {
					t.Step(2, "copying", "Copying and checking new files", "files", int64(total))
				} else {
					t.Step(1, "finding", "Finding what is new since the last backup", "files", int64(total))
				}
			}
			share := -1.0
			switch {
			case p.Phase == "copying" && p.BytesTotal > 0:
				share = float64(p.Bytes) / float64(p.BytesTotal)
			case p.Phase == "copying":
				share = 1
			case p.FilesTotal > 0:
				share = float64(p.Files) / float64(p.FilesTotal)
			}
			t.Set(int64(p.Files), share)
		})
		out := JobResult{Job: "backup", OK: err == nil && res.Complete(), Cancelled: res.Stopped, Backup: &res}
		if err != nil {
			out.Error = err.Error()
		}
		if out.OK {
			at := res.At.UTC()
			if serr := a.switchTo(func(c *Config) { c.Settings.LastBackup, c.Settings.LastBackupDir = &at, dst }); serr != nil {
				log.Print("backup finished, but its date could not be saved in the settings: ", serr)
			}
		}
		// Counts only: never a chat, a file name or a path.
		log.Printf("backup%s: %d files in the backup, %d copied and checked (%d KB), %d already there, %d problems, %.1f s%s%s",
			map[bool]string{true: " (automatic)", false: ""}[auto], res.Files, res.Copied, res.Bytes>>10, res.Unchanged,
			len(res.Problems), res.Seconds, stoppedWord(res.Stopped), map[bool]string{true: ", did not finish", false: ""}[err != nil])
		a.endJob(out)
	}()
	return nil
}

// SetBackupFolder chooses the folder backups go to. It refuses a folder
// that could not keep a backup safe (see backup.Target). A folder inside a
// cloud-synced folder is allowed only once the user has seen the warning
// (allowCloud); until then it answers with a *CloudError.
func (a *App) SetBackupFolder(path string, allowCloud bool) (string, error) {
	cfg := a.Config()
	dst, err := backup.Target(path, cfg.DataDir, cfg.LogRoots)
	if err != nil {
		return "", err
	}
	if svc, cloud := places.Cloud(dst); cloud && !allowCloud {
		return "", &CloudError{svc}
	}
	return dst, a.switchTo(func(c *Config) { c.Settings.BackupDir = dst })
}

// SetBackupEvery chooses how often to back up by itself while Keepsake is
// open: one of settings.BackupEveries.
func (a *App) SetBackupEvery(choice string) error {
	if !slices.Contains(settings.BackupEveries, choice) {
		return errors.New("unknown choice for backing up by itself")
	}
	return a.switchTo(func(c *Config) { c.Settings.BackupEvery = choice })
}

// backupDue reports whether an automatic backup should start now: they are
// on, a folder is chosen, nothing is running, and the last backup to that
// folder is as old as the chosen interval (or there is none).
func (a *App) backupDue(now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.cfg.Settings
	every := s.BackupInterval()
	if every == 0 || s.BackupDir == "" || a.running || a.closing || a.hold > 0 || a.waits() {
		return false
	}
	if !a.backupTried.IsZero() && now.Sub(a.backupTried) < retryAutoBackup {
		return false
	}
	last := s.LastBackupHere()
	return last == nil || now.Sub(*last) >= every
}

// startAutoBackup starts an automatic backup if one is due. It runs only
// while Keepsake is open; there is no background service.
func (a *App) startAutoBackup(now time.Time) bool {
	if !a.backupDue(now) {
		return false
	}
	a.mu.Lock()
	a.backupTried = now
	a.mu.Unlock()
	if err := a.StartBackup(true); err != nil {
		log.Print("automatic backup did not start: ", err)
		return false
	}
	return true
}

// recordChecksums gives this computer's older chunks their checksums for
// the health check, once (see archive.Notebook.RecordOld). It is part of
// an update, so it never runs beside another job. A chunk that cannot be
// read is not tried again this run.
func (a *App) recordChecksums(ctx context.Context, t *progress.Tracker, step *int, nb *archive.Notebook) {
	left, err := nb.Unrecorded()
	if err != nil {
		return
	}
	a.mu.Lock()
	var todo []string
	for _, name := range left {
		if !a.noSum[name] {
			todo = append(todo, name)
		}
	}
	a.mu.Unlock()
	if len(todo) == 0 {
		return
	}
	*step++
	t.Step(*step, stepChecksums, "Noting checksums for Check Archive Health (only once)", "files", int64(len(todo)))
	n, bad, err := nb.RecordOld(ctx, todo, func(done int) { t.Set(int64(done), float64(done)/float64(len(todo))) })
	a.mu.Lock()
	if a.noSum == nil {
		a.noSum = map[string]bool{}
	}
	for _, name := range bad {
		a.noSum[name] = true
	}
	a.mu.Unlock()
	log.Printf("checksums noted for %d older archive files; %d could not be read", n, len(bad))
	if err != nil {
		log.Print("could not save the checksum list: ", err)
	}
}
