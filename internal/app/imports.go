package app

import (
	"context"
	"log"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/importer"
	"keepsake/internal/index"
	"keepsake/internal/progress"
	"keepsake/internal/version"
)

// Import chats (v0.20.0, see package importer): chats from another
// computer, an old backup or a USB stick are copied into the archive only
// when the user imports them. The preview only reads; the import runs as
// a job of its own ("import"), so nothing else writes to the archive
// meanwhile. Log lines give counts only, never names or paths.

// ImportPreview is what an import of a folder would add, for the page to
// show before anything is written.
type ImportPreview struct {
	importer.Counts
	About    bool   `json:"about"`              // the counts are not exact (see importer)
	Building bool   `json:"building,omitempty"` // the search index is still being built: "already there" may be too low
	Path     string `json:"path"`               // the folder, as checked
}

// PreviewImport reads a folder and says what importing it would add. It
// writes nothing. While an import runs it waits for nothing: a preview
// only reads the folder and the search index. report, when given, hears how
// many files are read (WatchLook).
func (a *App) PreviewImport(ctx context.Context, path string, report func(importer.Progress)) (ImportPreview, error) {
	cfg := a.Config()
	path, err := importer.CheckPath(path, cfg.DataDir)
	if err != nil {
		return ImportPreview{}, err
	}
	a.mu.Lock()
	building := a.building
	a.mu.Unlock()
	start := time.Now()
	c, err := importer.Preview(ctx, path, false, a.Index(), report)
	if err != nil {
		return ImportPreview{}, err
	}
	unknown := 0
	st := deriveAvatars(a.loadAvatars().file)
	for i, av := range c.Avatars {
		if !av.Known {
			unknown++
		}
		c.Avatars[i].Off = st.isOff(av.Name)
	}
	// Counts only: never a chat, a name or a path.
	log.Printf("import preview: %d chat files, %d lines, %d new, %d already in the archive, %d twice in the folder, %d unreadable, %d not chat, %d dated by guess, %d avatars (%d not known yet), %d ms",
		c.Files, c.Lines, c.New, c.Have, c.Twice, c.Unreadable, c.NotChat, c.Guessed, len(c.Avatars), unknown, time.Since(start).Milliseconds())
	return ImportPreview{Counts: c, About: c.About() || building, Building: building, Path: path}, nil
}

// StartImport imports a folder's new lines in the background.
func (a *App) StartImport(path string) error {
	cfg := a.Config()
	path, err := importer.CheckPath(path, cfg.DataDir)
	if err != nil {
		return err
	}
	if _, err := importer.Find(path, false); err != nil {
		return err
	}
	a.mu.Lock()
	ctx, t, err := a.startJob("import", 6, "The folder you chose is only read. Stop is safe: nothing is added until the import is complete.")
	ix, nb := a.ix, a.nb
	a.mu.Unlock()
	if err != nil {
		return err
	}
	go func() {
		res := a.runImport(ctx, t, cfg, ix, nb, path)
		if r := res.Import; r != nil {
			// Counts only: never a chat, a name or a path.
			log.Printf("import: %d new lines added from %d chat files (%d already in the archive, %d twice in the folder, %d unreadable, %d not chat), %d leftovers removed, %.1f s%s",
				r.Added, r.Files, r.Have, r.Twice, r.Unreadable, r.NotChat, r.Cleaned, r.Seconds, stoppedWord(r.Stopped))
		} else {
			log.Printf("import: nothing added%s%s", stoppedWord(res.Cancelled), map[bool]string{true: ", did not start", false: ""}[res.Error != ""])
		}
		a.endJob(res)
	}()
	return nil
}

// runImport is the import job: save any waiting lines and bring the index
// up to date (so "already in the archive" is right), import, then index
// the new notebook.
func (a *App) runImport(ctx context.Context, t *progress.Tracker, cfg Config, ix *index.Index, nb *archive.Notebook, path string) JobResult {
	out := JobResult{Job: "import"}
	next := func() int { return t.Snapshot().StepNo + 1 }

	// 1. An ordinary update first, as Tidy archive does.
	readLogs := !cfg.NoAutoUpdate
	sum := a.update(ctx, cfg, ix, nb, readLogs, false, parcelWork{})
	a.mu.Lock()
	a.last = &sum
	if sum.Error == "" && !sum.Stopped {
		a.building = false
		if readLogs {
			a.lastAt = time.Now()
		}
	}
	a.mu.Unlock()
	if sum.Stopped || ctx.Err() != nil {
		out.Cancelled = true
		return out
	}
	if sum.Error != "" {
		out.Error = "new chat lines could not be saved first, so nothing was imported: " + sum.Error
		return out
	}

	// 2. Import.
	step := next()
	t.Step(step, "importing", "Reading the chosen folder and adding the new lines", "files", 0)
	started := false
	res, err := importer.Run(ctx, path, cfg.DataDir, a.Computer.ID, version.Version, ix, time.Now(), func(p importer.Progress) {
		if !started {
			started = true
			t.Step(step, "importing", "Reading the chosen folder and adding the new lines", "files", int64(p.FilesTotal))
		}
		share := 1.0
		if p.BytesTotal > 0 {
			share = float64(p.Bytes) / float64(p.BytesTotal)
		}
		t.Set(int64(p.Files), share)
	})
	out.Import = &res
	if err != nil {
		out.Error = err.Error()
		return out
	}
	if res.Stopped {
		out.Cancelled = true
		return out
	}

	// 3. The search index reads the new notebook, as after any update.
	if res.Added > 0 {
		t.Step(next(), stepIndexing, "Adding the imported lines to the search index", "", 0)
		a.tellDates(ix)
		a.tellAgents(ix)
		a.tellNames(ix)
		r, err := ix.Sync(context.Background(), cfg.DataDir, nil)
		if err != nil {
			out.Error = "the lines were imported, but the search index could not be updated: " + err.Error() + ". The next check for new chats tries again"
			return out
		}
		if len(r.Problems) > 0 {
			log.Printf("search index after import: %d archive files could not be read yet", len(r.Problems))
		}
	}
	out.OK = true
	return out
}

// Imports lists the imports in the archive, for Settings.
func (a *App) Imports() []archive.Import { return archive.Imports(a.Config().DataDir) }
