package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/health"
	"keepsake/internal/index"
	"keepsake/internal/progress"
	"keepsake/internal/tidy"
)

// Tidy archive (v0.9.0): merges this computer's many small chunks into a
// few larger ones (see package tidy). It runs as a job of its own, so
// nothing else writes to the archive meanwhile, and only when the user
// asks: there is no automatic tidy.

// backupFresh is how recent the last backup should be before a tidy; an
// older one is allowed only after the user has seen a warning.
const backupFresh = 7 * 24 * time.Hour

// tidyCache is how long the reminder's view of the notebook is reused.
// Working it out reads the notebook's folder listing and two small files;
// the status is asked for every few seconds.
const tidyCache = 10 * time.Minute

// tidyFrom is the first version whose search index understands a tidy.
// A computer that last ran an older one would read the merged chunks as
// well as remember the old small ones, and its own Check Archive Health
// would call the moved files missing.
const tidyFrom = "0.9.0"

// TidyState is what the status area knows about tidying, for its reminder.
type TidyState struct {
	Last *time.Time `json:"last,omitempty"` // when a tidy last merged something on this computer
	Due  bool       `json:"due"`            // worth tidying, and no tidy for 30 days
}

// tidyNow returns the tidy reminder state, worked out again at most every
// tidyCache. Holds no lock while it reads the disk.
func (a *App) tidyNow(now time.Time) TidyState {
	a.mu.Lock()
	if !a.tidyAt.IsZero() && now.Sub(a.tidyAt) < tidyCache {
		st := a.tidyState
		a.mu.Unlock()
		return st
	}
	nb := a.nb
	a.mu.Unlock()
	var st TidyState
	if p, err := tidy.Make(nb, now); err == nil {
		if !p.LastTidy.IsZero() {
			last := p.LastTidy
			st.Last = &last
		}
		st.Due = p.Worth() && (p.LastTidy.IsZero() || now.Sub(p.LastTidy) > tidy.RemindAfter)
	}
	a.mu.Lock()
	a.tidyAt, a.tidyState = now, st
	a.mu.Unlock()
	return st
}

// TidyPreview is what Tidy archive would do now, and what stands in its
// way, for the page to show before anything happens.
type TidyPreview struct {
	Small      int        `json:"small"`                // small files that would be merged
	Into       int        `json:"into"`                 // the larger files they would become
	Unfinished int        `json:"unfinished,omitempty"` // steps an earlier tidy left undone
	Work       bool       `json:"work"`                 // false: nothing to tidy yet
	Last       *time.Time `json:"last,omitempty"`       // the last tidy that merged something
	Next       *time.Time `json:"next,omitempty"`       // set when the last tidy was less than a day ago: the earliest next one
	Backup     *time.Time `json:"backup,omitempty"`     // the last complete backup to the chosen folder
	NoBackup   bool       `json:"noBackup,omitempty"`   // there is none: a tidy is refused
	BackupOld  bool       `json:"backupOld,omitempty"`  // over 7 days old: a tidy needs a yes
	Older      []string   `json:"older,omitempty"`      // other computers that may run an older Keepsake: a tidy needs a yes
	Error      string     `json:"error,omitempty"`      // why no plan could be made
}

// TidyAsk is the user's answers to the preview's warnings.
type TidyAsk struct {
	BackupOld bool `json:"backupOld"` // go ahead with a backup over 7 days old
	Older     bool `json:"older"`     // go ahead although other computers may run an older Keepsake
}

// PreviewTidy works out what a tidy would do now. It only reads.
func (a *App) PreviewTidy() TidyPreview {
	now := time.Now()
	cfg := a.Config()
	a.mu.Lock()
	nb, last := a.nb, cfg.Settings.LastBackupHere()
	a.mu.Unlock()
	var v TidyPreview
	p, err := tidy.Make(nb, now)
	if err != nil {
		v.Error = err.Error()
		return v
	}
	v.Small, v.Into, v.Unfinished, v.Work = p.Small, p.Into, p.Unfinished, p.Work()
	if !p.LastTidy.IsZero() {
		l := p.LastTidy
		v.Last = &l
		if next := l.Add(tidy.Every); now.Before(next) && p.Unfinished == 0 {
			v.Next = &next
		}
	}
	v.Backup = last
	v.NoBackup = last == nil
	v.BackupOld = last != nil && now.Sub(*last) > backupFresh
	for _, o := range archive.OtherVersions(cfg.DataDir, a.Computer.ID) {
		if !atLeast(o.App, tidyFrom) {
			v.Older = append(v.Older, o.Name)
		}
	}
	return v
}

// atLeast reports whether version v (like "0.9.0") is want or later. An
// empty or unreadable version counts as older.
func atLeast(v, want string) bool {
	parse := func(s string) ([3]int, bool) {
		var out [3]int
		parts := strings.SplitN(s, ".", 3)
		if len(parts) != 3 {
			return out, false
		}
		for i, p := range parts {
			n, err := strconv.Atoi(strings.SplitN(p, "-", 2)[0])
			if err != nil {
				return out, false
			}
			out[i] = n
		}
		return out, true
	}
	a, ok := parse(v)
	b, _ := parse(want)
	if !ok {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return true
}

// StartTidy tidies the archive in the background, if the preview allows
// it and the user has said yes to its warnings.
func (a *App) StartTidy(ask TidyAsk) error {
	v := a.PreviewTidy()
	switch {
	case v.Error != "":
		return errors.New(v.Error)
	case !v.Work:
		return errors.New("nothing to tidy yet: there are only a few small archive files")
	case v.Next != nil:
		return fmt.Errorf("the archive was tidied less than a day ago. Tidying at most once a day is plenty; you can tidy again from %s", v.Next.Local().Format(clockLayout("Monday 2 January at 15:04", "Monday 2 January at 3:04 PM")))
	case v.NoBackup:
		return errors.New("make a backup first (Storage and backup, Back up now). Keepsake tidies only when a backup exists")
	case v.BackupOld && !ask.BackupOld:
		return errors.New("your last backup is more than 7 days old. Back up now first, or say you want to tidy anyway")
	case len(v.Older) > 0 && !ask.Older:
		return errors.New("another computer that shares this archive may still use an older Keepsake. Update Keepsake there first, or say you want to tidy anyway")
	}
	a.mu.Lock()
	ctx, t, err := a.startJob("tidy", 5, "Your chats are not changed. Stop is safe: what is done stays done, and your archive stays complete.")
	cfg, ix, nb := a.cfg, a.ix, a.nb
	a.mu.Unlock()
	if err != nil {
		return err
	}
	go func() {
		res := a.runTidy(ctx, t, cfg, ix, nb)
		// Counts only: never a chat, a file name or a path.
		if res.Tidy != nil {
			log.Printf("tidy archive: %d small files merged into %d, %d moved to merged-originals, %d left in place, %d earlier steps finished, %d forgotten, %.1f s%s%s",
				res.Tidy.Merged, res.Tidy.Into, res.Tidy.Moved, res.Tidy.Kept, res.Tidy.Finished, res.Tidy.Forgotten, res.Tidy.Seconds,
				stoppedWord(res.Cancelled), map[bool]string{true: ", did not finish", false: ""}[res.Error != ""])
		} else {
			log.Printf("tidy archive: nothing merged%s%s", stoppedWord(res.Cancelled), map[bool]string{true: ", did not start", false: ""}[res.Error != ""])
		}
		a.mu.Lock()
		a.tidyAt = time.Time{} // work the reminder out again
		a.mu.Unlock()
		a.endJob(res)
	}()
	return nil
}

// runTidy is the tidy job: save waiting lines, check the archive, merge,
// bring the index up to date and check the archive again.
func (a *App) runTidy(ctx context.Context, t *progress.Tracker, cfg Config, ix *index.Index, nb *archive.Notebook) JobResult {
	out := JobResult{Job: "tidy"}
	next := func() int { return t.Snapshot().StepNo + 1 }

	// 1. Save any lines automatic updates left waiting, and index them,
	// with an ordinary update. With the -no-update option the chat logs
	// are not read (nothing can be waiting, since no automatic update
	// runs); the index still catches up with the archive.
	readLogs := !cfg.NoAutoUpdate
	sum := a.update(ctx, cfg, ix, nb, readLogs, false, parcelWork{})
	a.mu.Lock()
	a.last = &sum
	if sum.Error == "" && !sum.Stopped {
		a.building = false
		if readLogs {
			// Only a read of the logs counts as an update for the status
			// line's "Updated ... ago".
			a.lastAt = time.Now()
		}
	}
	a.mu.Unlock()
	if sum.Stopped || ctx.Err() != nil {
		out.Cancelled = true
		return out
	}
	if sum.Error != "" {
		out.Error = "new chat lines could not be saved first, so nothing was tidied: " + sum.Error
		return out
	}

	// 2. The archive must be intact before anything is merged.
	before, err := a.checkFor(ctx, t, next(), "Checking archive health before tidying", ix, cfg)
	if err != nil || before.Stopped {
		out.Cancelled, out.Check = before.Stopped, &before
		if err != nil {
			out.Error = "Check archive health could not run, so nothing was tidied: " + err.Error()
		}
		return out
	}
	if n := before.Damaged + before.Missing; n > 0 {
		out.Check = &before
		out.Error = fmt.Sprintf("Check archive health found %s, so nothing was tidied. See the result under Troubleshooting, Check archive health", plural(n, "problem"))
		return out
	}

	// 3. Merge.
	step := next()
	t.Step(step, "merging", "Merging small archive files", "files", 0)
	started := false
	res, err := tidy.Run(ctx, nb, time.Now(), func(p tidy.Progress) {
		if !started {
			started = true
			t.Step(step, "merging", "Merging small archive files", "files", int64(p.FilesTotal))
		}
		share := 1.0
		if p.BytesTotal > 0 {
			share = float64(p.Bytes) / float64(p.BytesTotal)
		}
		t.Set(int64(p.Files), share)
	})
	out.Tidy = &res
	if err != nil {
		out.Error = err.Error()
		return out
	}

	// 4. The index reads the merged files once and forgets the small ones.
	t.Step(next(), "indexing", "Updating the search index", "", 0)
	a.tellDates(ix)
	a.tellAgents(ix)
	a.tellNames(ix)
	if r, err := ix.Sync(context.Background(), cfg.DataDir, nil); err != nil {
		out.Error = "the tidy finished, but the search index could not be updated: " + err.Error() + ". The next check for new chats tries again"
		return out
	} else if len(r.Problems) > 0 {
		log.Printf("search index after tidy: %d archive files could not be read yet", len(r.Problems))
	}
	if res.Stopped || ctx.Err() != nil {
		out.Cancelled = true
		return out
	}

	// 5. And intact afterwards.
	after, err := a.checkFor(ctx, t, next(), "Checking archive health after tidying", ix, cfg)
	out.Check = &after
	switch {
	case err != nil:
		out.Error = "the tidy finished, but Check archive health could not run: " + err.Error()
	case after.Stopped:
		out.Cancelled = true
	case after.Damaged+after.Missing > 0:
		out.Error = fmt.Sprintf("the tidy finished, but Check archive health found %s. See the result under Troubleshooting, Check archive health", plural(after.Damaged+after.Missing, "problem"))
	default:
		out.OK = true
	}
	return out
}

// checkFor runs Check Archive Health as one step of another job.
func (a *App) checkFor(ctx context.Context, t *progress.Tracker, step int, label string, ix *index.Index, cfg Config) (health.Report, error) {
	t.Step(step, "checking", label, "files", 0)
	indexed, _ := ix.ChunkPaths()
	started := false
	rep, err := health.Check(ctx, cfg.DataDir, a.Computer.ID, indexed, func(p health.Progress) {
		if !started {
			started = true
			t.Step(step, "checking", label, "files", int64(p.FilesTotal))
		}
		share := 1.0
		if p.BytesTotal > 0 {
			share = float64(p.Bytes) / float64(p.BytesTotal)
		}
		t.Set(int64(p.Files), share)
	})
	if err == nil {
		// Counts only, as for the check the user starts.
		log.Printf("archive health check (%s): %d files, %d intact, %d damaged, %d missing, %d other files, %d set aside, %.1f s%s",
			strings.ToLower(label), rep.Files, rep.Intact, rep.Damaged, rep.Missing, len(rep.Others), rep.SetAside, rep.Seconds, stoppedWord(rep.Stopped))
	}
	return rep, err
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}
