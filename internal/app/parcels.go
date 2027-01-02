package app

import (
	"context"
	"errors"
	"log"
	"path/filepath"
	"sync"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/fsretry"
	"keepsake/internal/index"
	"keepsake/internal/parcel"
	"keepsake/internal/places"
	"keepsake/internal/progress"
	"keepsake/internal/travel"
	"keepsake/internal/version"
)

// The parcel drop (v1.2.0, see package parcel): other computers' parcels
// are picked up when Keepsake opens, this computer's is dropped off when it
// closes, and Sync now does both. Each runs inside an update, so nothing
// else touches the archive meanwhile. It is off until the user picks a
// drop-off folder.

// parcelWork is what an update also does about the parcels.
type parcelWork struct {
	pick, drop bool
	asked      bool // by Sync now: the page shows how it went
}

// parcels is what this run knows about the parcel drop.
type parcels struct {
	rec *parcel.Record

	mu      sync.Mutex
	found   []parcel.Found // the last look into the drop-off folder
	waiting int            // files not here yet at the last pick-up
	online  int            // of those, not downloaded by the sync service
	arrived *Arrived       // what the last pick-up that brought something brought
	now     Arrived        // what the one under way has brought so far
	problem string         // why the last drop-off or pick-up did not work
	damaged int            // files the last drop-off left out

	close closing
}

// Arrived is what a pick-up brought: counts only.
type Arrived struct {
	At    time.Time `json:"at"`
	Lines int       `json:"lines"`
	Chats int       `json:"chats"` // chats those lines are in
	Trips int       `json:"trips"`
	// Yours says notes, pictures, sorting or trip changes came too.
	Yours bool `json:"yours,omitempty"`
}

func (r Arrived) empty() bool { return r.Lines == 0 && r.Trips == 0 && !r.Yours }

// ParcelComputer is another computer with a parcel in the drop-off folder.
type ParcelComputer struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Status     string     `json:"status"` // one of package parcel's
	At         *time.Time `json:"at,omitempty"`
	Bytes      int64      `json:"bytes,omitempty"`
	App        string     `json:"app,omitempty"`
	OnlineOnly bool       `json:"onlineOnly,omitempty"`
}

// ParcelStatus is the parcel drop as the page shows it.
type ParcelStatus struct {
	Folder    string           `json:"folder"`
	Cloud     string           `json:"cloud,omitempty"`
	LastDrop  *time.Time       `json:"lastDrop,omitempty"`
	LastPick  *time.Time       `json:"lastPick,omitempty"`
	Computers []ParcelComputer `json:"computers"`
	Waiting   int              `json:"waiting,omitempty"`
	// OnlineOnly counts files the sync service shows but has not put on
	// this computer: they are not opened, and wait.
	OnlineOnly int      `json:"onlineOnly,omitempty"`
	Damaged    int      `json:"damaged,omitempty"`
	Arrived    *Arrived `json:"arrived,omitempty"`
	Problem    string   `json:"problem,omitempty"`
}

// ParcelDone is how Sync now went.
type ParcelDone struct {
	Arrived Arrived `json:"arrived"`
	Problem string  `json:"problem,omitempty"`
}

// parcelStatus is nil while the parcel drop is off.
func (a *App) parcelStatus() *ParcelStatus {
	box := a.Config().Settings.ParcelDir
	if box == "" {
		return nil
	}
	st := a.parcels.rec.Get()
	v := &ParcelStatus{Folder: box, LastDrop: st.LastDrop, LastPick: st.LastPick, Computers: []ParcelComputer{}}
	if st.Box != box {
		v.LastDrop = nil
	}
	v.Cloud, _ = places.Cloud(box)
	p := &a.parcels
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, f := range p.found {
		c := ParcelComputer{ID: f.List.Computer, Name: f.List.Name, Status: f.Status, App: f.List.App, Bytes: f.List.Bytes(), OnlineOnly: f.OnlineOnly}
		if at := f.List.At; !at.IsZero() {
			c.At = &at
		}
		v.Computers = append(v.Computers, c)
	}
	v.Waiting, v.OnlineOnly, v.Damaged, v.Arrived, v.Problem = p.waiting, p.online, p.damaged, p.arrived, p.problem
	return v
}

// parcelAvoid are the folders the drop-off folder must be kept apart from.
func (c Config) parcelAvoid() []parcel.Avoid {
	out := []parcel.Avoid{{Path: c.DataDir, What: "your archive folder"}, {Path: c.StateDir, What: "Keepsake's settings folder"},
		{Path: c.indexDir(), What: "the search index folder"}, {Path: c.identityDir(), What: "the computer ID folder"},
		{Path: c.Settings.BackupDir, What: "your backup folder"}, {Path: c.Settings.FirestormDir, What: "Firestorm's own folder"}}
	for _, root := range c.LogRoots {
		out = append(out, parcel.Avoid{Path: root, What: "one of your chat log folders"})
	}
	return out
}

// parcelTarget checks a folder picked as the drop-off folder, with c's
// folders to keep it apart from. One in a cloud-synced folder is a
// *CloudError unless the user has seen the warning (allowCloud).
func parcelTarget(c Config, path string, allowCloud bool) (string, error) {
	box, err := parcel.Target(path, c.parcelAvoid())
	if err != nil {
		return "", err
	}
	if svc, cloud := places.Cloud(box); cloud && !allowCloud {
		return "", &CloudError{svc}
	}
	return box, nil
}

// SetParcelFolder picks the drop-off folder. A folder in a cloud-synced
// folder is saved only once the user has seen the warning (allowCloud);
// until then it answers with a *CloudError.
func (a *App) SetParcelFolder(path string, allowCloud bool) (string, error) {
	box, err := parcelTarget(a.Config(), path, allowCloud)
	if err != nil {
		return "", err
	}
	if err := a.switchTo(func(c *Config) { c.Settings.ParcelDir, c.Settings.ParcelAsked = box, true }); err != nil {
		return "", err
	}
	a.parcels.clear()
	return box, nil
}

// parcelQuestion says whether the user is still to be asked if they want
// the parcel drop (v1.2.1): once only, and never someone who has used it.
func (a *App) parcelQuestion() bool {
	s := a.Config().Settings
	if s.ParcelAsked || s.ParcelDir != "" {
		return false
	}
	st := a.parcels.rec.Get()
	return st.LastDrop == nil && st.LastPick == nil
}

// ParcelsAsked notes that the question was answered, either way.
func (a *App) ParcelsAsked() error {
	return a.switchTo(func(c *Config) { c.Settings.ParcelAsked = true })
}

// StopParcels turns the parcel drop off. What is in the drop-off folder and
// what was picked up stay.
func (a *App) StopParcels() error {
	if err := a.switchTo(func(c *Config) { c.Settings.ParcelDir = "" }); err != nil {
		return err
	}
	a.parcels.clear()
	return nil
}

func (p *parcels) clear() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.found, p.waiting, p.online, p.arrived, p.problem, p.damaged = nil, 0, 0, nil, "", 0
}

// AnswerParcel keeps the user's answer about another computer's parcel:
// pick up from it, or not. It is asked for by the ID the last look found.
func (a *App) AnswerParcel(id string, yes bool) error {
	p := &a.parcels
	p.mu.Lock()
	defer p.mu.Unlock()
	for i, f := range p.found {
		if f.List.Computer != id {
			continue
		}
		switch f.Status {
		case parcel.Ask, parcel.Changed, parcel.Ready, parcel.Refused:
		default:
			return errors.New("that computer's parcel has not arrived yet. Press Sync now, then answer again")
		}
		if err := parcel.Answer(p.rec, f.List, yes); err != nil {
			return err
		}
		p.found[i].Status, p.found[i].Done = map[bool]string{true: parcel.Ready, false: parcel.Refused}[yes], false
		log.Printf("parcels: another computer answered for (%v)", yes)
		return nil
	}
	return errors.New("that computer has no parcel in the drop-off folder any more")
}

// OpenCheck is the check when Keepsake opens: CheckNew, with the other
// computers' parcels picked up first.
func (a *App) OpenCheck(readLogs bool) bool {
	a.mu.Lock()
	a.parcelNext = parcelWork{pick: true}
	a.mu.Unlock()
	return a.CheckNew(readLogs)
}

// SyncNow picks up the other computers' parcels, reads new chat, and drops
// off this computer's.
func (a *App) SyncNow() error {
	if a.Config().Settings.ParcelDir == "" {
		return errors.New("choose a drop-off folder first")
	}
	a.mu.Lock()
	if a.closing {
		a.mu.Unlock()
		return ErrClosing
	}
	if a.running {
		defer a.mu.Unlock()
		return a.busy()
	}
	if a.waits() {
		a.mu.Unlock()
		return ErrAsk
	}
	a.parcelNext = parcelWork{pick: true, drop: true, asked: true}
	a.quiet, a.result = false, nil
	readLogs := !a.cfg.NoAutoUpdate && !a.welcome && !a.fresh
	a.start(readLogs, false) // unlocks
	return nil
}

// syncDone notes how Sync now went, for the page.
func (a *App) syncDone(sum Summary) {
	p := &a.parcels
	p.mu.Lock()
	done := &ParcelDone{Arrived: p.now, Problem: p.problem}
	p.mu.Unlock()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.result = &JobResult{Job: "parcel", OK: sum.Error == "" && done.Problem == "" && !sum.Stopped, Cancelled: sum.Stopped, Error: sum.Error, Parcels: done}
}

// checkedBox is the drop-off folder, checked again each time: a chat log
// folder or the archive may have moved into it since.
func (c Config) checkedBox() (string, error) {
	return parcel.Target(c.Settings.ParcelDir, c.parcelAvoid())
}

func parcelProgress(t *progress.Tracker, step int, label string) func(parcel.Progress) {
	total := -1
	return func(p parcel.Progress) {
		if p.FilesTotal != total {
			total = p.FilesTotal
			t.Step(step, "parcel", label, "files", int64(total))
		}
		t.Set(int64(p.Files), p.Share())
	}
}

// parcelWords says why a drop-off or a pick-up did not work.
func parcelWords(cfg Config, err error) string {
	if errors.Is(err, parcel.ErrSameID) {
		return err.Error() + "."
	}
	if places.Exists(cfg.Settings.ParcelDir) {
		var pe interface{ Timeout() bool }
		if errors.As(err, &pe) || fsretry.Held(err) || fsretry.Full(err) || fsretry.ReadOnly(err) {
			return "The drop-off folder could not be used: " + fsretry.Why(err) + "."
		}
		return "The drop-off folder could not be used: " + err.Error() + "."
	}
	return parcel.ErrNoFolder.Error() + "."
}

func (p *parcels) fail(words string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.problem = words
}

// pickUp puts what the other computers dropped off into the archive, and
// reports whether there is anything new for the search index to read. A
// computer not seen before is only noted, for the page to ask about.
func (a *App) pickUp(ctx context.Context, cfg Config, ix *index.Index, t *progress.Tracker, step int) (news bool) {
	p := &a.parcels
	p.mu.Lock()
	p.now, p.problem, p.waiting, p.online = Arrived{At: time.Now()}, "", 0, 0
	p.mu.Unlock()
	t.Step(step, "parcel", "Looking for parcels from your other computers", "", 0)
	box, err := cfg.checkedBox()
	var found []parcel.Found
	if err == nil {
		found, err = parcel.Look(box, a.Computer.ID, p.rec.Get())
	}
	if err != nil {
		p.fail(parcelWords(cfg, err))
		log.Print("parcels: the drop-off folder could not be looked into")
		return false
	}
	p.mu.Lock()
	p.found = found
	p.mu.Unlock()
	trips := a.tripsKept()
	files, asked, damaged := 0, 0, 0
	for i, f := range found {
		if f.Status == parcel.Ask || f.Status == parcel.Changed {
			asked++
		}
		if f.Status != parcel.Ready || f.Done || ctx.Err() != nil {
			continue
		}
		chats := map[string]bool{}
		res, err := parcel.PickUp(ctx, box, cfg.DataDir, a.Computer.ID, f.List, p.rec,
			parcelProgress(t, step, "Picking up a parcel"), func(recs []archive.Record) { newChatsIn(ix, recs, chats) })
		files += res.Files
		news = news || res.Files > 0
		p.mu.Lock()
		p.now.Chats += len(chats)
		p.now.Yours = p.now.Yours || res.Yours
		p.waiting += res.Waiting
		p.online += res.OnlineOnly
		p.mu.Unlock()
		damaged += res.Differs
		if err != nil {
			p.fail("What arrived could not be put into your archive: " + fsretry.Why(err) + ". It is tried again next time.")
			break
		}
		if res.Differs > 0 {
			p.fail("Some chats from “" + f.List.Name + "” were left out: your archive has files with the same names and other contents. Run Check Archive Health here and on that computer.")
		}
		whole := res.Waiting == 0 && res.Differs == 0 && !res.Stopped
		if err := parcel.Finish(p.rec, f.List, whole); err != nil {
			p.fail("Keepsake could not write in its settings folder: " + fsretry.Why(err) + ".")
			break
		}
		p.mu.Lock()
		p.found[i].Done = whole
		p.mu.Unlock()
	}
	trips = max(0, a.tripsKept()-trips)
	p.mu.Lock()
	p.now.Trips = trips
	waiting := p.waiting
	p.mu.Unlock()
	a.arrivedLines(0)
	// Counts only: never a chat, a computer or a path.
	log.Printf("parcels: %d in the drop-off folder, %d to ask about, %d files picked up, %d waiting, %d that differ", len(found), asked, files, waiting, damaged)
	return news
}

// newChatsIn adds the chats among recs that have a line the archive does
// not have yet.
func newChatsIn(ix *index.Index, recs []archive.Record, chats map[string]bool) {
	for _, r := range recs {
		k := r.Avatar + "\x00" + r.Chat
		if r.T != archive.TypeLine || chats[k] {
			continue
		}
		if had, err := ix.HasLine(r.FP); err == nil && !had {
			chats[k] = true
		}
	}
}

// arrivedLines adds the lines the search index found in what arrived.
func (a *App) arrivedLines(n int) {
	p := &a.parcels
	p.mu.Lock()
	defer p.mu.Unlock()
	p.now.Lines += n
	if !p.now.empty() {
		now := p.now
		p.arrived = &now
	}
}

// tripsKept is how many trips every computer's travel.json keeps.
func (a *App) tripsKept() int {
	f, _, err := a.travelStore().Read()
	if err != nil {
		f = travel.File{Seen: map[string][]travel.Visit{}}
	}
	n := 0
	for _, v := range a.allSeen(&f) {
		n += len(v)
	}
	return n
}

func (a *App) parcelSource(cfg Config) parcel.Source {
	return parcel.Source{DataDir: cfg.DataDir, Computer: a.Computer.ID, Name: a.Computer.Name, App: version.Version}
}

// dropOff brings this computer's parcel up to date.
func (a *App) dropOff(ctx context.Context, cfg Config, t *progress.Tracker, step int) {
	t.Step(step, "parcel", "Dropping off your parcel", "", 0)
	a.dropWith(ctx, cfg, parcelProgress(t, step, "Dropping off your parcel"))
}

func (a *App) dropWith(ctx context.Context, cfg Config, progress func(parcel.Progress)) (parcel.DropResult, string) {
	var res parcel.DropResult
	box, err := cfg.checkedBox()
	if err == nil {
		res, err = parcel.Drop(ctx, box, a.parcelSource(cfg), a.parcels.rec, progress)
	}
	words := ""
	p := &a.parcels
	p.mu.Lock()
	p.damaged = res.Damaged
	if err != nil {
		words = parcelWords(cfg, err)
		p.problem = words
	}
	p.mu.Unlock()
	log.Printf("parcels: dropped off %d of %d files (%d KB), %d left out%s%s", res.Files, res.All, res.Bytes>>10, res.Damaged,
		stoppedWord(res.Stopped), map[bool]string{true: ", did not finish", false: ""}[err != nil])
	return res, words
}

// ---------- closing ----------

// closing is the drop-off when Keepsake closes, and its splash.
type closing struct {
	mu     sync.Mutex
	on     bool
	at     time.Time
	state  ClosingState
	tell   chan struct{} // closed at each change of state, for the page
	stop   context.CancelFunc
	finish func()        // lets Keepsake close
	ended  chan struct{} // closed when the drop-off is over
}

// ClosingState is what the closing splash shows.
type ClosingState struct {
	// Phase: "" (not closing), "checking", "dropping", "landed" or
	// "failed".
	Phase   string `json:"phase"`
	Percent int    `json:"percent"`
	Words   string `json:"words,omitempty"` // why it failed
	N       int    `json:"n"`               // goes up with every change
}

// How long the splash says it landed, or why it did not, before Keepsake
// closes; and how soon a second try at closing counts as Skip for now.
// Tests make them short.
var (
	landedFor   = 900 * time.Millisecond
	failedFor   = 8 * time.Second
	secondClose = 1500 * time.Millisecond
	dropGrace   = 2 * time.Second
)

// BeginClose is asked when the user closes Keepsake. False: close now.
// True: there may be a parcel to drop off first; finish is called, once,
// when Keepsake can close, and shown when the splash has something to show.
// Asking again a moment later is Skip for now, so nobody is ever held up.
// It never waits, and is not asked when the computer shuts down.
func (a *App) BeginClose(finish, shown func()) bool {
	cfg := a.Config()
	if cfg.Settings.ParcelDir == "" {
		return false
	}
	c := &a.parcels.close
	c.mu.Lock()
	if c.on {
		again := time.Since(c.at) > secondClose
		c.mu.Unlock()
		if again {
			a.SkipParcel()
		}
		return !again
	}
	ctx, stop := context.WithCancel(context.Background())
	var once sync.Once
	c.on, c.at, c.stop, c.ended = true, time.Now(), stop, make(chan struct{})
	c.finish = func() { once.Do(finish) }
	c.mu.Unlock()
	a.setClosing("checking", 0, "")
	go func() {
		defer c.finish()
		defer close(c.ended)
		a.closeDrop(ctx, cfg, shown)
	}()
	return true
}

func (a *App) setClosing(phase string, percent int, words string) {
	c := &a.parcels.close
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.Phase == phase && c.state.Percent == percent {
		return
	}
	c.state = ClosingState{Phase: phase, Percent: percent, Words: words, N: c.state.N + 1}
	if c.tell != nil {
		close(c.tell)
		c.tell = nil
	}
}

// Closing answers with the closing splash's state once it is not n any
// more, or when ctx ends.
func (a *App) Closing(ctx context.Context, n int) ClosingState {
	c := &a.parcels.close
	for {
		c.mu.Lock()
		st := c.state
		if c.tell == nil {
			c.tell = make(chan struct{})
		}
		tell := c.tell
		c.mu.Unlock()
		if st.N != n {
			return st
		}
		select {
		case <-tell:
		case <-ctx.Done():
			return st
		}
	}
}

// SkipParcel is Skip for now: Keepsake closes at once, and the parcel is
// dropped off next time.
func (a *App) SkipParcel() {
	c := &a.parcels.close
	c.mu.Lock()
	on, stop, finish := c.on, c.stop, c.finish
	c.mu.Unlock()
	if !on {
		return
	}
	log.Print("parcels: the drop-off was skipped")
	stop()
	finish()
}

// endClosing stops the drop-off when Keepsake really closes, and gives it a
// moment to tidy up after itself.
func (a *App) endClosing() {
	c := &a.parcels.close
	c.mu.Lock()
	on, stop, ended := c.on, c.stop, c.ended
	c.mu.Unlock()
	if !on {
		return
	}
	stop()
	select {
	case <-ended:
	case <-time.After(dropGrace):
	}
}

// closeDrop stops the running job as Shutdown does, reads what was written
// since the last check, so the end of a chat just finished goes along, and
// drops off the parcel if there is anything new.
func (a *App) closeDrop(ctx context.Context, cfg Config, shown func()) {
	a.mu.Lock()
	a.closing = true
	// Not after a Stop, nor while the first copy or a longer job was under
	// way: that would hold the user up.
	look := !a.cfg.NoAutoUpdate && !a.welcome && !a.fresh && !a.paused && !a.building && (!a.running || a.auto || a.quiet)
	if a.running && a.stop != nil {
		a.stop()
		a.tracker.Stopping()
	}
	a.mu.Unlock()
	for {
		a.mu.Lock()
		running := a.running
		a.mu.Unlock()
		if !running {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(20 * time.Millisecond):
		}
	}
	if err := a.writePending(ctx, look); err != nil && ctx.Err() == nil {
		log.Print("parcels: the newest lines could not be read before the drop-off: ", err)
	}
	if ctx.Err() != nil || !parcel.News(cfg.Settings.ParcelDir, a.parcelSource(cfg), a.parcels.rec.Get()) {
		return
	}
	a.setClosing("dropping", 0, "")
	if shown != nil {
		shown()
	}
	_, words := a.dropWith(ctx, cfg, func(p parcel.Progress) { a.setClosing("dropping", int(100*p.Share()), "") })
	if ctx.Err() != nil {
		return
	}
	wait := landedFor
	if words != "" {
		wait = failedFor
		a.setClosing("failed", 0, words)
	} else {
		a.setClosing("landed", 100, "")
	}
	select {
	case <-ctx.Done():
	case <-time.After(wait):
	}
}

// parcelFile is this computer's record of its parcels.
func (c Config) parcelFile() string { return filepath.Join(c.StateDir, parcel.StateName) }
