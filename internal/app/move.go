package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/fsretry"
	"keepsake/internal/index"
	"keepsake/internal/parcel"
	"keepsake/internal/places"
	"keepsake/internal/progress"
	"keepsake/internal/relocate"
)

// What can be moved, by the names the page uses.
const (
	MoveData     = "data"
	MoveIndex    = "index"
	MoveIdentity = "identity"
)

const identityFile = "computer.json"

// CloudError means the chosen folder is inside a cloud-synced folder. The
// search index and the identity must not go there, and since v0.99.14 the
// archive and backups should not either: a sync service can hold their
// files while Keepsake writes. The page shows the warning and asks the user
// to confirm before trying again.
type CloudError struct{ Service string }

func (e *CloudError) Error() string {
	return "That folder is inside " + e.Service + ", which copies it to the internet and to your other computers."
}

// StartMove checks the new folder and, if it is fine, moves one of
// Keepsake's folders there in the background: copy, check, then switch.
// The archive's old folder is left untouched; the index's old files are
// removed once the switch is saved, because the index is only a cache.
//
// allowCloud says the user has seen the cloud warning and wants to go ahead.
func (a *App) StartMove(what, to string, allowCloud bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closing {
		return ErrClosing
	}
	if a.running {
		return a.busy()
	}
	if a.waits() {
		return ErrAsk
	}
	if a.debug.running {
		return errDebugBusy
	}
	cfg := a.cfg
	var from string
	var err error
	switch what {
	case MoveData:
		if flag := cfg.Locked["data"]; flag != "" {
			return fmt.Errorf("the archive folder was set with the %s option for this run. Start Keepsake without it to change the folder here", flag)
		}
		from = cfg.DataDir
		// Most people never move the search index or the computer ID, so
		// both sit in the settings folder; then the refusal names only that
		// folder, which is the one Settings shows them. A folder moved
		// elsewhere is named on its own.
		avoid := map[string]string{"settings folder": cfg.StateDir}
		if !same(cfg.indexDir(), cfg.StateDir) {
			avoid["search index folder"] = cfg.indexDir()
		}
		if !same(cfg.identityDir(), cfg.StateDir) {
			avoid["computer ID folder"] = cfg.identityDir()
		}
		if box := cfg.Settings.ParcelDir; box != "" {
			avoid["drop-off folder"] = filepath.Join(box, parcel.FolderName)
		}
		to, err = relocate.Target(from, to, avoid)
	case MoveIndex:
		from = cfg.indexDir()
		to, err = relocate.TargetFiles(from, to, index.Files(index.FileName), map[string]string{"archive folder": cfg.DataDir})
	case MoveIdentity:
		from = cfg.identityDir()
		to, err = relocate.TargetFiles(from, to, []string{identityFile}, map[string]string{"archive folder": cfg.DataDir})
	default:
		return errors.New("unknown folder")
	}
	if err != nil {
		return err
	}
	if svc, cloud := places.Cloud(to); cloud && !allowCloud {
		return &CloudError{svc}
	}

	ctx, stop := context.WithCancel(context.Background())
	a.running, a.stop, a.job, a.result = true, stop, "move", nil
	a.tracker = progress.New("move", 2, "Nothing changes until the copy has been checked. Cancel is safe at any point.")
	t := a.tracker
	go func() {
		defer stop()
		res := JobResult{Job: "move", What: what, From: from, To: to}
		var err error
		switch what {
		case MoveData:
			err = a.moveData(ctx, t, from, to)
			res.OldKept = err == nil
			if err == nil {
				// v0.23.6: noted, with a marker, for Clean up in Settings.
				a.recordOldCopy(from)
			}
		case MoveIndex:
			err = a.moveIndex(ctx, t, from, to)
		case MoveIdentity:
			err = a.moveIdentity(from, to)
			res.OldKept = err == nil
		}
		res.OK = err == nil
		if err != nil {
			res.Cancelled = errors.Is(err, relocate.ErrCancelled) || errors.Is(err, context.Canceled)
			if res.Cancelled {
				err = relocate.ErrCancelled
			}
			res.Error = err.Error()
			if !res.Cancelled && fsretry.Held(err) {
				// Tried again already (v0.99.14).
				res.Error = "Keepsake was not allowed to write or open a file there: " + fsretry.HeldWords + ". The old folder stays in use"
			}
		}
		a.mu.Lock()
		cfg := a.cfg
		a.mu.Unlock()
		watch := a.checkSize(cfg)
		a.mu.Lock()
		a.running, a.stop, a.result, a.watch, a.endedAt = false, nil, &res, watch, time.Now()
		t.End(res.Cancelled, !res.OK && !res.Cancelled)
		a.mu.Unlock()
	}()
	return nil
}

// moveData copies the whole archive folder, checks the copy, then switches
// to it. Nothing writes to the archive meanwhile, because jobs run one at a
// time.
func (a *App) moveData(ctx context.Context, t *progress.Tracker, from, to string) error {
	step := 0
	err := relocate.Copy(ctx, from, to, nil, func(p relocate.Progress) { report(t, &step, p, "Copying the archive", "Checking the copy") })
	if err != nil {
		return err
	}
	nb, err := archive.OpenNotebook(to, a.Computer.ID)
	if err != nil {
		relocate.Abandon(to)
		return err
	}
	if err := a.switchTo(func(s *Config) { s.DataDir = to; s.Settings.DataDir = to }); err != nil {
		relocate.Abandon(to)
		return err
	}
	a.mu.Lock()
	a.nb = nb
	a.mu.Unlock()
	return relocate.Finish(to)
}

// moveIndex copies the search index with SQLite's own copy, checks it
// against the original, switches to it, and then deletes the old index
// files, which are only a cache.
func (a *App) moveIndex(ctx context.Context, t *progress.Tracker, from, to string) (err error) {
	created := false
	if _, statErr := os.Stat(to); errors.Is(statErr, os.ErrNotExist) {
		if err := os.Mkdir(to, 0o755); err != nil {
			return err
		}
		created = true
	}
	dst := filepath.Join(to, index.FileName)
	var fresh *index.Index
	defer func() {
		if err == nil {
			return
		}
		if fresh != nil {
			fresh.Close()
		}
		index.Remove(dst)
		if created {
			os.Remove(to)
		}
		if ctx.Err() != nil {
			err = relocate.ErrCancelled
		}
	}()

	old := a.Index()
	total := places.FileSizes(index.Files(old.Path())...)
	t.Step(1, "copying", "Copying the search index", "MB", total>>20)
	done := make(chan struct{})
	go func() {
		// SQLite's copy reports nothing, so watch the new file grow.
		tick := time.NewTicker(200 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				n := places.FileSizes(dst)
				share := 0.0
				if total > 0 {
					share = float64(n) / float64(total)
				}
				t.Set(n>>20, min(share, 0.99))
			}
		}
	}()
	err = old.CopyTo(ctx, dst)
	close(done)
	if err != nil {
		return err
	}
	t.Step(2, "checking", "Checking the copy", "", 0)
	if fresh, err = index.Open(dst); err != nil {
		return err
	}
	if err = old.SameAs(fresh); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err = a.switchTo(func(s *Config) { s.IndexDir = to; s.Settings.IndexDir = to }); err != nil {
		return err
	}
	a.mu.Lock()
	a.ix = fresh
	a.mu.Unlock()
	// Searches still using the old index finish first; then its files go.
	old.Close()
	index.Remove(old.Path())
	return nil
}

// moveIdentity copies this computer's identity file and checks it. It is
// tiny, so there is nothing to cancel. The old file stays, which is
// harmless: it names the same computer.
func (a *App) moveIdentity(from, to string) error {
	b, err := os.ReadFile(filepath.Join(from, identityFile))
	if err != nil {
		return err
	}
	created := false
	if _, err := os.Stat(to); errors.Is(err, os.ErrNotExist) {
		if err := os.Mkdir(to, 0o755); err != nil {
			return err
		}
		created = true
	}
	dst := filepath.Join(to, identityFile)
	undo := func() {
		os.Remove(dst)
		if created {
			os.Remove(to)
		}
	}
	if err := os.WriteFile(dst, b, 0o644); err != nil {
		undo()
		return err
	}
	if got, err := os.ReadFile(dst); err != nil || !bytes.Equal(got, b) {
		undo()
		return errors.New("the copy of the identity file does not match the original, so nothing was changed")
	}
	if err := a.switchTo(func(s *Config) { s.IdentityDir = to; s.Settings.IdentityDir = to }); err != nil {
		undo()
		return err
	}
	return nil
}

// switchTo saves a changed folder in the settings file and, only once that
// worked, uses it. Saving is the switch: if it fails, the app goes on with
// the old folder as if nothing happened.
func (a *App) switchTo(change func(*Config)) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	next := a.cfg
	change(&next)
	if err := next.Settings.Save(next.StateDir); err != nil {
		return fmt.Errorf("could not save the settings, so nothing was changed: %w", err)
	}
	a.cfg = next
	return nil
}

// report shows a relocate copy on the progress bar.
func report(t *progress.Tracker, step *int, p relocate.Progress, copying, checking string) {
	no, label := 1, copying
	if p.Phase == "checking" {
		no, label = 2, checking
	}
	if *step != no {
		*step = no
		t.Step(no, p.Phase, label, "files", int64(p.FilesTotal))
	}
	share := 1.0
	if p.BytesTotal > 0 {
		share = float64(p.Bytes) / float64(p.BytesTotal)
	}
	t.Set(int64(p.Files), share)
}
