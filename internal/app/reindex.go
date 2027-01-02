package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/debugreport"
	"keepsake/internal/fsretry"
	"keepsake/internal/index"
	"keepsake/internal/places"
	"keepsake/internal/progress"
	"keepsake/internal/version"
)

// The search index was made by another version of Keepsake (v1.2.10).
//
// When this version reads chats better than the one that made the index, all
// of it has to be read from the archive again once. That can take a while,
// so the user is asked first, before Keepsake does anything else. The new
// index is built beside the old one and takes its place only when it is
// complete, so the old one works until then, and after "Not now", a Cancel
// or a power cut. The archive and the chat logs are only read.

// Why the page asks.
const (
	AskOlder       = "older"       // an older Keepsake made the index
	AskInterrupted = "interrupted" // the same, and a rebuild was cut short
	AskNewer       = "newer"       // a newer Keepsake made it
)

// ErrAsk means the question about the search index is not answered yet.
var ErrAsk = errors.New("Keepsake is waiting for your answer about the search index")

// indexAsk is the question, and the rebuild that follows it. App.mu guards
// it.
type indexAsk struct {
	why     string
	canWait bool // the old index works, so "Not now" is an answer
	asking  bool // no job may start until the user has answered
	asked   bool // the rebuild was started in Settings: afterwards there is no question
	lines   int64
	note    string // how the last try ended
	failed  bool

	// What measure found out.
	time    string
	noSpace string
	gone    int
	stop    context.CancelFunc
	done    chan struct{}

	standIn string // the folder of the empty index used instead of one that cannot be opened
}

// IndexAsk is what the page shows about it.
type IndexAsk struct {
	State   string `json:"state"` // "ask" or "running"
	Why     string `json:"why"`
	CanWait bool   `json:"canWait"`
	Lines   int64  `json:"lines"`             // about how many lines there are
	Time    string `json:"time,omitempty"`    // "about 10 to 20 minutes"; empty until it is measured
	NoSpace string `json:"noSpace,omitempty"` // the disk is too full, in plain words
	Gone    int    `json:"gone,omitempty"`    // archive files the old index read that are not there now
	Note    string `json:"note,omitempty"`    // how the last try ended
	Failed  bool   `json:"failed,omitempty"`  // and it was not a Cancel

	LastBackup *time.Time         `json:"lastBackup,omitempty"`
	Progress   *progress.Snapshot `json:"progress,omitempty"`
}

// openIndex opens this computer's index, or says what to ask the user.
func openIndex(cfg Config) (*index.Index, *indexAsk, error) {
	path := filepath.Join(cfg.indexDir(), index.FileName)
	interrupted, err := index.Recover(path)
	if err != nil {
		log.Print("search index: what a rebuild left could not be cleared away: ", err)
	}
	made, err := index.LookAt(path)
	if err != nil {
		return nil, nil, err
	}
	chunks, _ := archive.ListChunks(cfg.DataDir)
	old := made.Age == index.AgeOlder || made.Age == index.AgeNewer
	if old && made.Lines == 0 && (len(chunks) == 0 || made.Age == index.AgeOlder) {
		// There is nothing in it: no reason to ask anybody.
		if err := index.Remove(path); err != nil {
			return nil, nil, err
		}
		old = false
	}
	if !old || made.Usable && len(chunks) == 0 {
		// The same version, or nothing to build a new index from: the
		// archive is empty, or its drive is not connected just now.
		if err := index.Unmark(path); err != nil {
			log.Print("search index: ", err)
		}
		ix, err := index.Open(path)
		return ix, nil, err
	}
	ask := &indexAsk{why: AskOlder, canWait: made.Usable, asking: true, lines: made.Lines}
	switch {
	case made.Age == index.AgeNewer:
		ask.why = AskNewer
	case interrupted:
		ask.why = AskInterrupted
	}
	log.Printf("search index: made by reader %d, this is reader %d (%s): asking before anything else", made.Reader, index.Reader, ask.why)
	if made.Usable {
		ix, err := index.Open(path)
		return ix, ask, err
	}
	// The app needs an index to stand on. This one is empty, and is gone
	// when the question is answered.
	if ask.standIn, err = os.MkdirTemp("", "keepsake-index-"); err != nil {
		return nil, nil, err
	}
	ix, err := index.Open(filepath.Join(ask.standIn, index.FileName))
	if err != nil {
		os.RemoveAll(ask.standIn)
	}
	return ix, ask, err
}

// waits reports whether the question is open, so nothing may start. a.mu
// must be held.
func (a *App) waits() bool { return a.ask != nil && a.ask.asking }

// indexPath is where this computer's index belongs, also while a stand-in
// is used. a.mu must be held.
func (a *App) indexPath() string { return filepath.Join(a.cfg.indexDir(), index.FileName) }

// AskIndex is what the page shows about the index, nil when there is
// nothing to say. It never waits for the index itself.
func (a *App) AskIndex() *IndexAsk {
	a.mu.Lock()
	defer a.mu.Unlock()
	q := a.ask
	if q == nil {
		return nil
	}
	v := &IndexAsk{State: "ask", Why: q.why, CanWait: q.canWait, Lines: q.lines, Time: q.time, NoSpace: q.noSpace,
		Gone: q.gone, Note: q.note, Failed: q.failed, LastBackup: a.cfg.Settings.LastBackupHere()}
	if !q.asking {
		v.State = "running"
		if a.tracker != nil {
			s := a.tracker.Snapshot()
			v.Progress = &s
		}
	}
	return v
}

// The room a rebuild needs (see measure), from rebuilds of made-up archives
// of 200,000 and of 7.7 million lines: the index came to 7.8 and 7.3 times
// the archive's files, and took at most a quarter more than that while it
// was made. The rest is to be on the safe side.
const (
	indexPerArchive = 10
	roomToTidy      = 1.5
	spareRoom       = 200 << 20
)

// measure works out how long a rebuild takes, whether there is room for it
// and whether the archive is all there. It works in the background and is
// stopped when the rebuild starts. a.mu must be held.
func (a *App) measure() {
	q, cfg, path := a.ask, a.cfg, a.indexPath()
	ctx, stop := context.WithCancel(context.Background())
	q.stop, q.done = stop, make(chan struct{})
	ix := a.ix
	if q.standIn != "" {
		ix = nil
	}
	go func() {
		defer close(q.done)
		gone := 0
		if ix != nil {
			if g, _, err := ix.Gaps(cfg.DataDir); err == nil {
				gone = len(g)
			}
		}
		s, err := index.TimeSample(ctx, cfg.DataDir, path)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			log.Print("search index: the time could not be measured: ", err)
		}
		need := roomFor(s.Total, index.SizeOf(path))
		short := ""
		if free, err := places.Free(cfg.indexDir()); err == nil && free < need {
			short = fmt.Sprintf("There is not enough room on the drive that holds the search index: a new one needs about %s, and %s is free. Make some room first. Nothing has been changed.",
				gigabytes(need), gigabytes(free))
		}
		takes := estimate(s)
		log.Printf("search index: a rebuild of %d archive files should take about %d s (%d lines tried in %d ms), %d files are missing, room: %v",
			s.Files, int(takes.Seconds()), s.Lines, s.Took.Milliseconds(), gone, short == "")
		a.mu.Lock()
		defer a.mu.Unlock()
		q.gone, q.noSpace = gone, short
		if q.time = "a while"; s.Bytes > 0 {
			q.time = aboutHowLong(takes)
		}
		if q.lines == 0 && s.Bytes > 0 {
			q.lines = int64(float64(s.Lines) * float64(s.Total) / float64(s.Bytes))
		}
	}()
}

func roomFor(archive, old int64) int64 {
	n := old
	if n == 0 {
		n = archive * indexPerArchive
	}
	return int64(float64(n)*roomToTidy) + spareRoom
}

func gigabytes(n int64) string {
	if n < 1<<30 {
		return fmt.Sprintf("%d MB", (n+(1<<20)-1)>>20)
	}
	return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
}

// estimate makes a whole rebuild out of the timed piece. Adding to a big
// index takes longer than to an empty one, and the counts, the tidying and
// the check come on top (see growsBy).
func estimate(s index.Sample) time.Duration {
	if s.Bytes == 0 {
		return 0
	}
	whole := float64(s.Took) * float64(s.Total) / float64(s.Bytes)
	return time.Duration(whole * growsBy(s.Total))
}

// growsBy is how much longer a whole rebuild takes than its timed piece
// says. That grows with the archive: the bigger the index, the more of it
// each new line touches. Measured on one Mac: 1.9 for 18 MB of archive files
// (226,706 lines, 11 s), 2.4 for 107 MB (1,333,996 lines, 85 s) and 4.6 for
// 638 MB (7.7 million lines, 14.6 minutes). In between it says rather too
// long than too short.
func growsBy(total int64) float64 {
	return 2 + 0.5*max(0, math.Log2(float64(total)/(18<<20)))
}

// aboutHowLong says a time as a range a person would: "about 10 to 20
// minutes". The ends are rounded outwards.
func aboutHowLong(d time.Duration) string {
	if d < 40*time.Second {
		return "under a minute"
	}
	low, high := 0.75*d.Minutes(), 1.5*d.Minutes()
	if high <= 2 {
		return "about 1 to 2 minutes"
	}
	nice := []float64{1, 2, 3, 4, 5, 6, 8, 10, 12, 15, 20, 25, 30, 40, 50, 60, 75, 90}
	if low <= 90 {
		from, to := 1.0, 0.0
		for _, n := range nice {
			if n <= low {
				from = n
			}
			if to == 0 && n >= high {
				to = n
			}
		}
		if to != 0 {
			return fmt.Sprintf("about %g to %g minutes", from, to)
		}
	}
	from, to := max(int(low/60), 1), int(high/60)+1
	return fmt.Sprintf("about %d to %d hours", from, to)
}

// KeepOldIndex is "Not now": the old index stays in use, and the question
// comes back at the next start. What a start does next begins now.
func (a *App) KeepOldIndex() error {
	a.mu.Lock()
	if !a.waits() {
		a.mu.Unlock()
		return nil
	}
	if !a.ask.canWait {
		a.mu.Unlock()
		return errors.New("this version of Keepsake cannot use the old search index")
	}
	q := a.ask
	a.ask = nil
	if err := index.Unmark(a.indexPath()); err != nil {
		log.Print("search index: ", err)
	}
	readLogs := !a.cfg.NoAutoUpdate
	a.mu.Unlock()
	q.stopMeasuring()
	log.Print("search index: not built again for now")
	a.carryOn(readLogs)
	return nil
}

// carryOn does what opening Keepsake does after the question.
func (a *App) carryOn(readLogs bool) {
	if w := a.Welcome(); !w.Show || !w.Fresh {
		a.OpenCheck(readLogs)
	}
}

func (q *indexAsk) stopMeasuring() {
	if q.stop != nil {
		q.stop()
		<-q.done
	}
}

// StartReindex builds a new index beside the one in use: after the question,
// or from Settings while the index is an older one.
func (a *App) StartReindex() error {
	a.mu.Lock()
	q := a.ask
	a.mu.Unlock()
	if q != nil {
		q.stopMeasuring()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if q == nil && !a.ix.Older {
		return errors.New("the search index is up to date")
	}
	if a.ask != q || q != nil && !q.asking {
		return ErrBusy // pressed twice
	}
	path := a.indexPath()
	// Once more, now that it matters: there may be less room than before.
	chunks, err := archive.ListChunks(a.cfg.DataDir)
	if err != nil || len(chunks) == 0 {
		return errors.New("Keepsake can't find anything in your archive folder just now, so there is nothing to build a search index from. If it is on a drive that is not connected, connect it, then start Keepsake again. Nothing has been changed")
	}
	var total int64
	for _, c := range chunks {
		total += c.Size
	}
	need := roomFor(total, index.SizeOf(path))
	if free, err := places.Free(a.cfg.indexDir()); err == nil && free < need {
		return fmt.Errorf("there is not enough room on the drive that holds the search index: a new one needs about %s, and %s is free. Make some room first. Nothing has been changed", gigabytes(need), gigabytes(free))
	}
	if q == nil {
		q = &indexAsk{why: AskOlder, canWait: true, asked: true}
	}
	was := q.asking
	q.asking = false
	ctx, t, err := a.startJob("reindex", 4, "A new search index is being built from your archive. The old one is kept until the new one is ready. Your archive and chat logs are not touched.")
	if err != nil {
		q.asking = was
		return err
	}
	a.ask, q.note, q.failed = q, "", false
	if q.why == AskInterrupted {
		q.why = AskOlder // from here on it says how this try ended
	}
	cfg := a.cfg
	var old *index.Index
	if q.standIn == "" {
		old = a.ix
	}
	go a.reindex(ctx, t, cfg, old, path)
	return nil
}

// rebuildAsked is Rebuild while the question is open (the -rebuild option):
// that is an answer too, and the index another version made goes. a.mu must
// be held.
func (a *App) rebuildAsked(q *indexAsk) error {
	a.mu.Unlock()
	q.stopMeasuring()
	a.mu.Lock()
	path := a.indexPath()
	a.ix.Close()
	if q.standIn != "" {
		os.RemoveAll(q.standIn)
	}
	err := errors.Join(index.Remove(path), index.Unmark(path))
	ix, oerr := index.Open(path)
	if oerr != nil {
		return errors.Join(err, oerr)
	}
	a.ix, a.ask = ix, nil
	if err == nil {
		a.building, a.needTidy, a.asked = true, true, true
	}
	return err
}

// errKept is a new index that is not as good as the old one.
type errKept struct{ why string }

func (e errKept) Error() string { return e.why }

// reindex is the job.
func (a *App) reindex(ctx context.Context, t *progress.Tracker, cfg Config, old *index.Index, path string) {
	start := time.Now()
	lines, err := a.buildBeside(ctx, t, cfg, old, path)
	a.mu.Lock()
	closing, q := a.closing, a.ask
	if err == nil {
		a.ask, a.building, a.needTidy = nil, false, false
	}
	a.mu.Unlock()
	if err == nil {
		log.Printf("search index: built again, %d lines in %.1f s", lines, time.Since(start).Seconds())
		archive.StampApp(cfg.DataDir, a.Computer.ID, version.Version)
		a.endJob(JobResult{Job: "reindex", OK: true})
		a.carryOn(!cfg.NoAutoUpdate)
		return
	}
	if aerr := index.Abandon(path, closing); aerr != nil {
		log.Print("search index: the unfinished one could not be deleted: ", aerr)
	}
	res := JobResult{Job: "reindex", Cancelled: ctx.Err() != nil}
	note := "You stopped it. Nothing has been changed."
	if !res.Cancelled {
		log.Printf("search index: not built again after %.1f s: %v", time.Since(start).Seconds(), err)
		note = reindexWords(err)
		res.Error = note
	}
	a.mu.Lock()
	q.note, q.failed, q.asking = note, !res.Cancelled, true
	if q.asked {
		a.ask = nil // the old index is in use, as before
	}
	a.mu.Unlock()
	a.endJob(res)
}

// reindexWords says what went wrong, and always what it means for the user.
func reindexWords(err error) string {
	var kept errKept
	why := ""
	switch {
	case errors.As(err, &kept):
		why = kept.why
	case fsretry.Full(err), index.Full(err):
		why = "The drive that holds the search index is full."
	default:
		why = "The new search index could not be finished (" + err.Error() + ")."
	}
	return why + " Your old search index is as it was, and your archive and chat logs were not touched."
}

// atStep is told when a rebuild begins each of its steps, for tests: small
// made-up archives are done too quickly to stop one in the middle.
var atStep = func(ctx context.Context, no int) {}

// buildBeside builds the new index, checks it and switches to it.
func (a *App) buildBeside(ctx context.Context, t *progress.Tracker, cfg Config, old *index.Index, path string) (lines int, err error) {
	t.Step(1, stepIndexing, "Reading your archive", "lines", 0)
	fresh, err := index.OpenBeside(path)
	if err != nil {
		return 0, err
	}
	open := true
	defer func() {
		if open {
			fresh.Close()
		}
	}()
	atStep(ctx, 1)
	a.tellDates(fresh)
	a.tellAgents(fresh)
	a.tellNames(fresh)
	res, err := fresh.Sync(ctx, cfg.DataDir, func(p index.SyncProgress) {
		switch {
		case p.Saving:
			t.Label("Saving the search index")
		case p.Counting:
			t.Label("Counting talking days for Show profile")
		default:
			t.Label(fmt.Sprintf("Reading your archive: file %s of %s", debugreport.Num(min(p.Chunks+1, p.ChunksTotal)), debugreport.Num(p.ChunksTotal)))
			share := -1.0
			if p.BytesTotal > 0 {
				share = float64(p.Bytes) / float64(p.BytesTotal)
			}
			t.Set(int64(p.Lines), share)
		}
	})
	if err != nil {
		return 0, err
	}
	if res.Stopped || ctx.Err() != nil {
		return 0, context.Canceled
	}
	if err := fresh.MarkBuilt(); err != nil {
		return 0, err
	}
	t.Step(2, stepTidying, "Tidying up the new search index", "", 0)
	if err := fresh.TidyUntil(ctx, func(_ int, label string) { t.Label("Tidying up the new search index: " + label) }); err != nil {
		return 0, err
	}
	t.Step(3, "checking", "Checking the new search index", "", 0)
	atStep(ctx, 3)
	if err := fresh.Check(ctx); err != nil {
		return 0, err
	}
	if old != nil {
		if err := compare(cfg, old, fresh); err != nil {
			return 0, err
		}
	}
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}

	t.Step(4, "switching", "Switching to the new search index", "", 0)
	atStep(ctx, 4)
	open = false
	if err := fresh.Close(); err != nil {
		return 0, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	// Searches still using the old index finish first.
	was := a.ix
	was.Close()
	err = index.Switch(path)
	var ix *index.Index
	if err == nil {
		if ix, err = index.Open(path); err != nil {
			err = errors.Join(err, index.SwitchBack(path))
		}
	}
	if err != nil {
		back, oerr := index.Open(was.Path())
		if oerr != nil {
			return 0, errors.Join(err, oerr)
		}
		a.ix = back
		return 0, err
	}
	a.ix = ix
	if err := index.RemoveOld(path); err != nil {
		log.Print("search index: the old one could not be deleted, the next start tries again: ", err)
	}
	if a.ask != nil && a.ask.standIn != "" {
		os.RemoveAll(a.ask.standIn)
		a.ask.standIn = ""
	}
	return res.Lines, nil
}

// compare makes sure nothing that can be found now would be lost.
func compare(cfg Config, old, fresh *index.Index) error {
	gone, _, err := old.Gaps(cfg.DataDir)
	if err != nil {
		return err
	}
	_, unread, err := fresh.Gaps(cfg.DataDir)
	if err != nil {
		return err
	}
	if len(unread) > 0 {
		had, err := old.ChunkPaths()
		if err != nil {
			return err
		}
		read := map[string]bool{}
		for _, p := range had {
			read[p] = true
		}
		n := 0
		for _, p := range unread {
			if read[p] {
				n++
			}
		}
		if n > 0 {
			return errKept{fmt.Sprintf("%d of your archive's files could not be read just now, so chats in them could not have been found any more.", n)}
		}
	}
	if len(gone) > 0 {
		return nil // fewer lines are to be expected, and the page said so
	}
	before, err := old.Entries()
	if err != nil {
		return err
	}
	after, err := fresh.Entries()
	if err != nil {
		return err
	}
	if after < before {
		return errKept{fmt.Sprintf("The new search index has %d lines fewer than the old one, which should not happen.", before-after)}
	}
	return nil
}
