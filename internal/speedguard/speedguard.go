// Package speedguard runs what somebody with a very long history waits for,
// and measures it against a limit (v1.2.8), so that none of it gets slow
// again without anybody noticing: checks for new chats, and the pages opened
// after one.
//
// It measures work rather than time wherever it can: the pages of the index
// looked at, and for what is done in memory the pieces of memory asked for.
// Both hardly change from one computer to another, however busy it is, and
// both show at once when something begins to grow with the whole history
// instead of with what is new.
//
// go test runs it on a small made-up history. scripts/checkspeed runs the
// same on a history as large as a real one, where the times count too.
package speedguard

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/archive"
	"keepsake/internal/index"
	"keepsake/internal/madeup"
	"keepsake/internal/sorting"
	"keepsake/internal/update"
)

// Small is the history go test uses: small enough to be read in seconds,
// and large enough that reading all of it stands out from reading a little.
var Small = madeup.Shape{Avatars: 3, Lines: 24_000, Friends: 300, Conferences: 30, Groups: 30, NearbyDays: 20, Offers: 120, DayFirst: 60}

// today is the day everything is measured on, so that what is measured does
// not hang on the day the test runs: the day after the made-up logs end.
var today = time.Date(2026, 12, 1, 12, 0, 0, 0, time.Local)

// Limit is the most something may take. 0 is no limit.
type Limit struct {
	Pages  int // of the index, looked at
	Allocs int // pieces of memory asked for
	Took   time.Duration
}

// Result is what one thing took.
type Result struct {
	Name   string
	Pages  int
	Allocs int
	Took   time.Duration
	Note   string // counts only
	Limit  Limit
}

// String is the result as one line: counts and a time only.
func (r Result) String() string {
	return fmt.Sprintf("%-48s %9.1f ms %9d pages %9d allocations  %s", r.Name, float64(r.Took.Microseconds())/1000, r.Pages, r.Allocs, r.Note)
}

// Over says what is over its limit, "" when nothing is.
func (r Result) Over() string {
	switch l := r.Limit; {
	case l.Pages > 0 && r.Pages > l.Pages:
		return fmt.Sprintf("%d pages looked at, the limit is %d", r.Pages, l.Pages)
	case l.Allocs > 0 && r.Allocs > l.Allocs:
		return fmt.Sprintf("%d pieces of memory, the limit is %d", r.Allocs, l.Allocs)
	case l.Took > 0 && r.Took > l.Took:
		return fmt.Sprintf("%v, the limit is %v", r.Took.Round(time.Millisecond), l.Took)
	}
	return ""
}

// Guard is an archive of made-up logs being measured.
type Guard struct {
	logs, data, state string
	limits            map[string]Limit
	say               func(Result)
	a                 *app.App
	added             int
}

// New gets ready to measure the logs madeup.History wrote, with the archive
// and the index in the folder work. say is told each result.
func New(logs, work string, limits map[string]Limit, say func(Result)) (*Guard, error) {
	if _, err := os.Stat(filepath.Join(logs, madeup.Mark)); err != nil {
		return nil, errors.New("these are not logs from scripts/makestress -big, and this adds lines to them")
	}
	return &Guard{logs: logs, data: filepath.Join(work, "data"), state: filepath.Join(work, "state"), limits: limits, say: say}, nil
}

func (g *Guard) open() error {
	a, err := app.Open(app.Config{LogRoots: []string{g.logs}, DataDir: g.data, StateDir: g.state, NoAutoUpdate: true})
	if err != nil {
		return err
	}
	g.a = a
	a.Index().CountWork()
	return nil
}

// Fill reads every log into the archive and the index, once; later calls
// find it done.
func (g *Guard) Fill() error {
	if err := g.open(); err != nil {
		return err
	}
	defer g.a.Close()
	if g.a.Index().Built() {
		return nil
	}
	if _, err := g.check(); err != nil {
		return err
	}
	if err := g.a.Index().Tidy(nil); err != nil {
		return err
	}
	return g.a.Index().MarkBuilt()
}

// measure does one thing and tells what it took.
func (g *Guard) measure(name string, f func() (string, error)) error {
	ix := g.a.Index()
	if _, err := ix.Work(); err != nil {
		return err
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	note, err := f()
	took := time.Since(start)
	runtime.ReadMemStats(&after)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	pages, err := ix.Work()
	if err != nil {
		return err
	}
	l, ok := g.limits[name]
	if !ok {
		return fmt.Errorf("%s: no limit is set", name)
	}
	g.say(Result{Name: name, Pages: pages, Allocs: int(after.Mallocs - before.Mallocs), Took: took, Note: note, Limit: l})
	return nil
}

// Pages is how many pages the index has.
func (g *Guard) Pages() (int, error) {
	if err := g.open(); err != nil {
		return 0, err
	}
	defer g.a.Close()
	return g.a.Index().Pages()
}

// Run measures everything, in the order somebody would meet it: Keepsake
// opens, checks, and the pages are opened; then lines come, and they are
// opened again.
func (g *Guard) Run() error {
	if err := g.open(); err != nil {
		return err
	}
	defer g.a.Close()
	checks := []struct {
		name   string
		before func() error
		pages  string // measure the pages after it, with this at the end of their names
	}{
		{"Check when Keepsake opens", nil, "first time"},
		{"Check, nothing new", nil, ""},
		{"Check, two long logs changed for the first time", func() error { return g.add(0, 0) }, ""},
		{"Check, 7 new lines in the two longest logs", func() error { return g.add(4, 3) }, "after new lines"},
		{"Check, a new line with a link to a person", func() error {
			return g.write(madeup.OfferLog, "[2026/12/01 11:%02d]  Second Life: Teleport offer sent to secondlife:///app/agent/00000001-0000-4000-8000-000000000001/about\n")
		}, ""},
		{"Check, a new line dated day first", func() error {
			return g.write(madeup.DayFirstLog, "[03/04/2026 11:%02d]  Wren Holloway: day or month first, one more\n")
		}, ""},
	}
	for _, c := range checks {
		if c.before != nil {
			if err := c.before(); err != nil {
				return err
			}
		}
		if err := g.measure(c.name, g.check); err != nil {
			return err
		}
		if c.pages != "" {
			if err := g.pages(c.pages); err != nil {
				return err
			}
		}
	}
	return nil
}

// check is a check for new chats, as the app makes one: the index is
// brought up to date, the logs are read, and what is new is indexed.
func (g *Guard) check() (string, error) {
	ctx, ix := context.Background(), g.a.Index()
	nb, err := archive.OpenNotebook(g.data, g.a.Computer.ID)
	if err != nil {
		return "", err
	}
	ix.SetDateReading(index.DateReading{})
	before, err := ix.Sync(ctx, g.data, nil)
	if err != nil {
		return "", err
	}
	ms, err := archive.LoadManifests(g.data, g.a.Computer.ID, g.a.Computer.Name)
	if err != nil {
		return "", err
	}
	res, err := update.RunWith(ctx, []string{g.logs}, nb, ms, ix, nil, update.Options{})
	if err != nil {
		return "", err
	}
	s, err := ix.Sync(ctx, g.data, nil)
	if err != nil {
		return "", err
	}
	s.Took.Add(before.Took)
	ms1 := func(d time.Duration) string { return fmt.Sprintf("%.1f ms", float64(d.Microseconds())/1000) }
	var indexing time.Duration
	var parts string // of the indexing, those that took a while
	for i, d := range s.Took.Parts {
		indexing += d
		if d >= 10*time.Millisecond {
			parts += fmt.Sprintf("; %s %s", index.SyncPart(i), ms1(d))
		}
	}
	return fmt.Sprintf("%d files, %d changed, %d new lines, %d indexed; listing %s, reading %s, archiving %s, indexing %s%s", res.Files, res.Changed,
		res.LinesAdded, s.Lines+before.Lines, ms1(res.ListTook), ms1(res.ParseTook), ms1(res.ArchiveTook), ms1(indexing), parts), nil
}

// pages opens what the page asks for, in an order that shows the first
// time of each.
func (g *Guard) pages(when string) error {
	now := today
	var l app.Lists
	var big index.Person // the friend with the most lines
	lists := func() (string, error) {
		var err error
		if l, err = g.a.Lists(""); err != nil {
			return "", err
		}
		for _, p := range l.Rows {
			if p.Place == sorting.Friends && p.Lines > big.Lines {
				big = p
			}
		}
		return fmt.Sprintf("%d friends, %d conferences, %d groups", l.Counts[sorting.Friends], l.Counts[sorting.Conferences], l.Counts[sorting.Groups]), nil
	}
	month := func() (string, error) {
		v, err := g.a.Calendar("", 0, 0, now)
		return fmt.Sprintf("%d entries", len(v.Entries)), err
	}
	type step struct {
		name string
		f    func() (string, error)
	}
	steps := []step{
		{"Status line, " + when, func() (string, error) {
			s, err := g.a.Status()
			return fmt.Sprintf("%d lines, %d chats", s.Stats.Lines, s.Stats.Chats), err
		}},
		{"Lists, " + when, lists},
		{"Lists, again", lists},
		{"Profile, " + when, func() (string, error) {
			_, err := g.a.Profile(big.Key, "", now)
			return fmt.Sprintf("%d lines", big.Lines), err
		}},
		{"Calendar month, " + when, month},
		{"Calendar month, again", month},
	}
	for _, typed := range []string{"c", "co", "cob", "coba", "cobal"} {
		name := "Find a name, each next letter"
		if len(typed) == 1 {
			name = "Find a name, the first letter"
		}
		steps = append(steps, step{name, func() (string, error) {
			l, _, err := g.a.FindNames("", typed)
			return fmt.Sprintf("%d names", len(l.Rows)), err
		}})
	}
	// A name on a line clicked, for the menu under it, and everything that
	// person said, by the display name they have now (v1.2.9).
	steps = append(steps, step{"A name clicked, " + when, func() (string, error) {
		if big.Display == "" {
			return "", errors.New("the made-up friend with the most lines has no display name")
		}
		_, err := g.a.WhoIs(big.Display+" ("+big.User+")", "")
		return "", err
	}}, step{"A name clicked, again", func() (string, error) {
		_, err := g.a.WhoIs(big.Name, "") // a name without the account
		return "", err
	}}, step{"Search for what somebody said", func() (string, error) {
		p, _, err := g.a.Index().Search(context.Background(), `from:"`+big.Display+`"`, index.Filters{}, 0, 50)
		return fmt.Sprintf("%d lines", len(p.Lines)), err
	}})
	steps = append(steps, step{"Open the biggest chat", func() (string, error) {
		ix := g.a.Index()
		if _, err := ix.Conversation(big.Members, "", "", 0, false, 300, nil); err != nil {
			return "", err
		}
		if _, err := ix.Months(big.Members, "", nil); err != nil {
			return "", err
		}
		_, err := ix.FriendName(big.Members, "", nil)
		return fmt.Sprintf("%d lines", big.Lines), err
	}})
	for _, s := range steps {
		if err := g.measure(s.name, s.f); err != nil {
			return err
		}
	}
	// A name the user gave them in "Also called…" (v1.2.10), which nobody's
	// own name holds. It is taken away again, so the next round is the same.
	give := app.Decision{Action: "nickname", Key: big.Key, Name: big.Name, To: "Zuzzlewick"}
	if _, err := g.a.Decide(give, now); err != nil {
		return err
	}
	if _, err := g.a.Lists(""); err != nil {
		return err
	}
	if err := g.measure("Search by a name you gave a friend", func() (string, error) {
		p, _, err := g.a.Index().Search(context.Background(), `from:zuzzle`, index.Filters{Called: g.a.Called}, 0, 50)
		if err == nil && len(p.Lines) == 0 {
			err = errors.New("a name given to a friend finds nothing")
		}
		return fmt.Sprintf("%d lines", len(p.Lines)), err
	}); err != nil {
		return err
	}
	give.Action = "unnickname"
	_, err := g.a.Decide(give, now)
	return err
}

// avatar is the folder lines are added in.
func (g *Guard) avatar() (update.Avatar, error) {
	avs, err := update.FindAvatars(g.logs)
	if err != nil || len(avs) == 0 {
		return update.Avatar{}, errors.Join(errors.New("no avatar folder"), err)
	}
	return avs[0], nil
}

// add writes n lines to the end of each of the longest logs; with 0 the log
// only looks changed.
func (g *Guard) add(n ...int) error {
	av, err := g.avatar()
	if err != nil {
		return err
	}
	files, err := update.ListLogs(av)
	if err != nil {
		return err
	}
	// By size, and by name among equals: touching must not change which.
	sort.Slice(files, func(i, j int) bool {
		if files[i].Size != files[j].Size {
			return files[i].Size > files[j].Size
		}
		return files[i].Path < files[j].Path
	})
	for i, k := range n {
		var lines []string
		for j := range k {
			lines = append(lines, fmt.Sprintf("[2026/12/01 11:%02d]  Wren Holloway: one more line, number %d\n", g.minute(), j))
		}
		if err := g.append(files[i].Path, lines); err != nil {
			return err
		}
	}
	return nil
}

// minute is another one in each run, so a run on the same archive adds lines
// that are not there yet.
func (g *Guard) minute() int { return int(time.Now().Unix()/60) % 60 }

// write adds a line, with the minute filled in, to one of the avatar's logs.
func (g *Guard) write(name, line string) error {
	av, err := g.avatar()
	if err != nil {
		return err
	}
	return g.append(filepath.Join(av.Dir, name), []string{fmt.Sprintf(line, g.minute())})
}

func (g *Guard) append(path string, lines []string) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	for _, l := range lines {
		if _, err := f.WriteString(l); err != nil {
			f.Close()
			return err
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	// Long enough ago that the newest line need not wait, and another time
	// than before.
	g.added++
	at := time.Now().Add(-time.Duration(1000-g.added) * time.Second)
	return os.Chtimes(path, at, at)
}
