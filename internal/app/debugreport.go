package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"keepsake/internal/archive"
	"keepsake/internal/debugreport"
	"keepsake/internal/health"
	"keepsake/internal/index"
	"keepsake/internal/parser"
	"keepsake/internal/places"
	"keepsake/internal/settings"
	"keepsake/internal/sorting"
	"keepsake/internal/textnorm"
	"keepsake/internal/update"
	"keepsake/internal/version"
	"keepsake/internal/viewers"
)

// The debug report (v1.2.4): one text file of counts, times and masked
// shapes that the user may choose to send when something is slow or read
// wrongly. It is made once per press of its button, or by -speedcheck, and
// sent nowhere.
//
// It only looks. The index is opened a second time, for reading only, and
// the lists are worked out on a stand-in App that saves nothing (lookOnly).
// Nothing is written but the report's own file, and no log line either.
//
// What may go into the text: fixed words, numbers, versions, and shapes
// from debugreport.Line and Words. Never an error's own words, which can
// hold a path: a problem is given by its kind.

// Searches are timed with these words, which are nobody's: they are never
// taken from the chats.
var debugWords = []struct{ what, query string }{
	{"a very common word", "the"},
	{"a rare word", "lighthouse"},
	{"a phrase in quotes", `"see you"`},
	{"a word of two letters", "ok"},
}

// debugName is what is typed for "find a name fast", and debugNameNext the
// next letter.
const (
	debugName     = "ma"
	debugNameNext = "r"
)

const (
	debugRuns     = 3               // how often each thing is timed
	debugEnough   = 6 * time.Second // and not again once it took this long in all
	debugShapes   = 30              // the most shapes listed for one folder
	debugNames    = 8               // the most shapes of names listed for each side
	debugFiles    = 400             // the most files looked at in one folder
	debugBytes    = 64 << 10        // how much of a file's start, and of its end
	debugAvatars  = 30              // the most avatars listed
	keepCheckRuns = 5               // how many of the last checks for new chats are remembered, see keepChecks
)

// checkRun is one check for new chats, in counts and times.
type checkRun struct {
	at                                 time.Time
	auto, logs                         bool
	took, list, parse, archive, index  time.Duration
	files, changed, read, added, lines int // read: messages in the changed files; lines: indexed
	waiting                            int
	stopped, failed                    bool
	problems                           map[string]int // by kind
	rewritten, unknown                 int

	first           bool           // the first since Keepsake was opened
	sync            index.SyncTook // where index went (v1.2.8)
	ioRead, ioWrote int64          // what Keepsake read and wrote in files meanwhile, for anything
	ioKnown         bool
}

// noteCheck remembers how a check for new chats went.
func (a *App) noteCheck(r checkRun, sum Summary) {
	r.took = time.Since(r.at)
	r.files, r.changed, r.added, r.lines = sum.Files, sum.Changed, sum.LinesAdded, sum.Indexed
	r.waiting, r.stopped, r.failed = sum.Pending, sum.Stopped, sum.Error != ""
	r.rewritten, r.unknown = len(sum.Rewritten), sum.UnknownLines
	r.problems = map[string]int{}
	for _, p := range sum.Unread {
		r.problems[p.Kind]++
	}
	switch {
	case sum.NoSave != "":
		r.problems[ProblemNoSave]++
	case sum.Error != "":
		r.problems[problemKind(sum.Error)]++
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	r.first = len(a.checks) == 0
	a.checks = keepChecks(append([]checkRun{r}, a.checks...))
}

// keepChecks leaves the last few of the checks, newest first, and of those
// before them the first one and the one that indexed longest (v1.2.8): with
// a check every 30 seconds, a slow one was forgotten before anybody could
// press the button.
func keepChecks(all []checkRun) []checkRun {
	slow := 0
	for i, c := range all {
		if c.index > all[slow].index {
			slow = i
		}
	}
	out := make([]checkRun, 0, keepCheckRuns+2)
	for i, c := range all {
		if i < keepCheckRuns || i == slow || c.first {
			out = append(out, c)
		}
	}
	return out
}

// debugFacts is what only a running Keepsake knows.
type debugFacts struct {
	open      bool // Keepsake is open: the button, not -speedcheck
	running   bool // a check or another job was running
	firstRead bool
	checks    []checkRun
	health    *health.Report
}

// debugMaker makes one report.
type debugMaker struct {
	ctx   context.Context
	cfg   Config
	comp  archive.Computer
	live  bool
	facts debugFacts
	say   func(done, total int, label string)

	step    string // what it is doing now, and how far it is
	at, of  int
	a       *App // the stand-in
	timings []debugreport.Timing
	out     strings.Builder
}

// fresh opens the index again, so nothing is remembered: as the page finds
// it right after a check for new chats.
func (m *debugMaker) fresh() error {
	m.close()
	ix, err := index.OpenReadOnly(filepath.Join(m.cfg.indexDir(), index.FileName), m.live)
	if err != nil {
		return err
	}
	m.a = &App{cfg: m.cfg, Computer: m.comp, ix: ix, lookOnly: true}
	m.a.tellNames(ix)
	return nil
}

func (m *debugMaker) close() {
	if m.a != nil {
		m.a.ix.CloseReadOnly()
		m.a = nil
	}
}

func (m *debugMaker) line(format string, args ...any) { fmt.Fprintf(&m.out, format+"\n", args...) }

func (m *debugMaker) head(title string) { m.line("\n----- %s -----", title) }

// time times f a few times. f says what it found, in counts. With cold
// each run starts with nothing remembered.
func (m *debugMaker) time(name string, cold bool, f func() (string, error)) {
	t := debugreport.Timing{Name: name}
	m.say(m.at, m.of, fmt.Sprintf("%s (%d timed)", m.step, len(m.timings)))
	var all time.Duration
	for len(t.Runs) < debugRuns && (len(t.Runs) == 0 || all < debugEnough) && m.ctx.Err() == nil {
		if cold {
			if err := m.fresh(); err != nil {
				t.Failed = debugKind(err)
				break
			}
		}
		start := time.Now()
		note, err := f()
		took := time.Since(start)
		if err != nil {
			t.Failed = debugKind(err)
			break
		}
		t.Runs, t.Note, all = append(t.Runs, took), note, all+took
	}
	m.timings = append(m.timings, t)
	m.line("%s", t)
}

// debugKind is an error as a kind of problem, in words of ours.
func debugKind(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "stopped"
	case errors.Is(err, index.ErrNoIndex):
		return "no search index"
	}
	return debugKinds[problemKind(err.Error())]
}

var debugKinds = map[string]string{
	ProblemDenied:  "not allowed to open",
	ProblemInUse:   "in use by another program",
	ProblemGone:    "not there",
	ProblemSyncing: "not downloaded by the sync service",
	ProblemOther:   "another problem",
	ProblemNoSave:  "could not save to the archive",
}

// make works the report out. Cancelling ctx gives ctx's error.
func (m *debugMaker) make() (string, error) {
	defer m.close()
	if err := m.fresh(); err != nil {
		return "", err
	}
	steps := []struct {
		label string
		do    func() error
	}{
		{"Counting", m.about},
		{"Timing the start", m.timeStart},
		{"Timing searches", m.timeSearches},
		{"Timing the lists", m.timeLists},
		{"Timing chats and profiles", m.timeFriends},
		{"Timing the Calendar and Travel", m.timeOthers},
		{"Timing a check for new chats", m.timeCheck},
		{"Counting your own lines", m.own},
		{"Comparing your avatars", m.twins},
		{"Counting checks and problems", m.history},
		{"Looking at the shape of your chat logs", m.shapes},
	}
	for i, s := range steps {
		if err := m.ctx.Err(); err != nil {
			return "", err
		}
		m.step, m.at, m.of = s.label, i, len(steps)
		m.say(m.at, m.of, m.step)
		if err := s.do(); err != nil {
			if m.ctx.Err() != nil {
				return "", m.ctx.Err()
			}
			m.line("This part could not be finished (%s).", debugKind(err))
			if m.a == nil {
				if err := m.fresh(); err != nil {
					return "", err
				}
			}
		}
	}
	if err := m.ctx.Err(); err != nil {
		return "", err
	}
	m.say(len(steps), len(steps), "Finishing")
	return debugreport.Seal(debugreport.Top + m.out.String()), nil
}

func yes(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// about is section 1.
func (m *debugMaker) about() error {
	m.head("1. About")
	m.line("Made: %s", time.Now().Format("2006-01-02 15:04"))
	m.line("Keepsake version: %s", version.Version)
	m.line("Made with: %s", strings.Fields(runtime.Version())[0])
	m.line("System: %s", debugreport.System())
	m.line("Processor cores: %d", runtime.NumCPU())
	if n := debugreport.Memory(); n > 0 {
		m.line("Memory: %s", debugreport.MB(n))
	} else {
		m.line("Memory: not known")
	}
	size, err := places.Size(filepath.Join(m.cfg.DataDir, archive.NotebooksDir))
	if err != nil {
		m.line("Archive size: not known (%s)", debugKind(err))
	} else {
		m.line("Archive size: %s", debugreport.MB(size))
	}
	p := filepath.Join(m.cfg.indexDir(), index.FileName)
	m.line("Search index size: %s", debugreport.MB(places.FileSizes(p, p+"-wal")))
	if made, err := m.a.ix.Made(); err != nil {
		m.line("Reader version of the search index: not known (%s)", debugKind(err))
	} else {
		m.line("Reader version of the search index: %d (this version's is %d)", made.Reader, index.Reader)
	}
	m.line("Computers in the archive: %d", archive.Count(m.cfg.DataDir))
	stats, err := m.a.ix.Stats()
	if err != nil {
		return err
	}
	m.line("Chat lines: %s", debugreport.Num(stats.Lines))
	m.line("Chats: %s", debugreport.Num(stats.Chats))
	m.line("Avatars: %d", len(stats.Avatars))
	m.line("Chat log folders in use: %d", len(m.cfg.LogRoots))
	m.line("Viewer folders found: %d", len(viewers.Detect(m.cfg.ViewerBases)))
	if v := sorting.FileVersion(sorting.Path(m.cfg.DataDir, m.comp.ID)); v > 0 {
		m.line("Format of the sorting file: %d (this version writes up to %d)", v, sorting.Version)
	} else {
		m.line("Format of the sorting file: no file yet")
	}
	if m.facts.open {
		m.line("First read of the chats still running: %s", yes(m.facts.firstRead))
		m.line("Another job running while this was made: %s", yes(m.facts.running))
	} else {
		m.line("First read of the chats finished: %s", yes(m.a.ix.Built()))
	}
	return nil
}

// timeStart begins section 2.
func (m *debugMaker) timeStart() error {
	m.head("2. Speed check")
	m.line(`Each thing is timed up to %d times. "First time" is right after Keepsake starts or has checked for new chats, when nothing is remembered yet; "again" is after that.`, debugRuns)
	m.time("Start: open the index and read the settings", false, func() (string, error) {
		if _, err := settings.Load(m.cfg.StateDir); err != nil {
			return "", err
		}
		if err := m.fresh(); err != nil {
			return "", err
		}
		_, _, err := m.a.Rules()
		return "", err
	})
	if m.a == nil {
		return m.fresh()
	}
	m.time("Start: count the lines and chats for the status line", true, func() (string, error) {
		_, err := m.a.ix.Stats()
		return "", err
	})
	return nil
}

// timeSearches times the first results and the whole count apart: the page
// shows "Counting matches..." until the count is there.
func (m *debugMaker) timeSearches() error {
	stats, err := m.a.ix.Stats()
	if err != nil {
		return err
	}
	hidden := m.a.HiddenAvatars()
	type search struct {
		what, query string
		f           index.Filters
	}
	var all []search
	for _, w := range debugWords {
		all = append(all, search{w.what, w.query, index.Filters{Hidden: hidden}})
	}
	if len(stats.Avatars) > 0 {
		big := slices.MaxFunc(stats.Avatars, func(a, b index.Avatar) int { return a.Lines - b.Lines })
		all = append(all, search{debugWords[0].what + ", one avatar only", debugWords[0].query, index.Filters{Avatar: big.Name, Hidden: hidden}})
	}
	for _, s := range all {
		m.time("Search for "+s.what+": first results", false, func() (string, error) {
			_, _, err := m.a.ix.Search(m.ctx, s.query, s.f, 0, 50)
			return "", err
		})
		m.time("Search for "+s.what+": the whole count", false, func() (string, error) {
			c, err := m.a.ix.Count(m.ctx, s.query, s.f)
			return debugreport.Count(c.Total, "line", "lines") + " in " + debugreport.Count(c.Chats, "chat", "chats"), err
		})
	}
	return nil
}

func (m *debugMaker) timeLists() error {
	lists := func() (string, error) {
		l, err := m.a.Lists("")
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%s friends, %s conferences, %s groups", debugreport.Num(l.Counts[sorting.Friends]),
			debugreport.Num(l.Counts[sorting.Conferences]), debugreport.Num(l.Counts[sorting.Groups])), nil
	}
	m.time("Friends, Conferences and Groups lists, first time", true, lists)
	m.time("Friends, Conferences and Groups lists, again", false, lists)
	m.time("Find a name fast", false, func() (string, error) {
		l, _, err := m.a.FindNames("", debugName)
		return debugreport.Count(len(l.Rows), "name", "names"), err
	})
	m.time("Find a name fast, the next letter", false, func() (string, error) {
		l, _, err := m.a.FindNames("", debugName+debugNameNext)
		return debugreport.Count(len(l.Rows), "name", "names"), err
	})
	return nil
}

// timeFriends opens the chat and the profile of the friends with the most,
// a middling number of and the fewest lines.
func (m *debugMaker) timeFriends() error {
	l, err := m.a.Lists("")
	if err != nil {
		return err
	}
	var friends []index.Person
	for _, p := range l.Rows {
		if p.Place == sorting.Friends && p.Lines > 0 {
			friends = append(friends, p)
		}
	}
	if len(friends) == 0 {
		m.line("No friends' chats to time.")
		return nil
	}
	sort.SliceStable(friends, func(i, j int) bool { return friends[i].Lines > friends[j].Lines })
	sizes := []struct {
		what string
		p    index.Person
	}{{"biggest", friends[0]}, {"middle", friends[len(friends)/2]}, {"smallest", friends[len(friends)-1]}}
	hidden := m.a.HiddenAvatars()
	for _, s := range sizes {
		n := debugreport.Count(s.p.Lines, "line", "lines")
		m.time("Open the "+s.what+" friend's chat", false, func() (string, error) {
			if _, err := m.a.ix.Conversation(s.p.Members, "", "", 0, false, 300, hidden); err != nil {
				return "", err
			}
			if _, err := m.a.ix.Months(s.p.Members, "", hidden); err != nil {
				return "", err
			}
			_, err := m.a.ix.FriendName(s.p.Members, "", hidden)
			return n, err
		})
	}
	// As App.Profile does it, less bringing the names up to date, which
	// could write to the index.
	var took index.ProfileTook
	var list time.Duration
	profile := func(p index.Person) func() (string, error) {
		return func() (string, error) {
			start := time.Now()
			l, err := m.a.Lists("")
			if err != nil {
				return "", err
			}
			list = time.Since(start)
			v, err := m.a.ix.Profile(l.Rows, p.Key, "", time.Now().Format("2006-01-02"))
			if err != nil {
				return "", err
			}
			took = v.Took
			_, err = m.a.mine(p)
			return debugreport.Count(p.Lines, "line", "lines"), err
		}
	}
	parts := func() {
		ms := debugreport.Ms
		m.line("    of the last run: counting every chat and making the lists %s, loading the talking days %s, this friend %s, all other friends (for the rank) %s",
			ms(list+took.Totals), ms(took.Talk), ms(took.Own), ms(took.Others))
	}
	for i, s := range sizes {
		if i == 0 {
			m.time("Profile of the "+s.what+" friend, first time", true, profile(s.p))
			parts()
		}
		m.time("Profile of the "+s.what+" friend, again", false, profile(s.p))
		parts()
	}
	return nil
}

func (m *debugMaker) timeOthers() error {
	now := time.Now()
	month := func() (string, error) {
		_, err := m.a.Calendar("", 0, 0, now)
		return "", err
	}
	m.time("Calendar month, first time", true, month)
	m.time("Calendar month, again", false, month)
	m.time("Travel list (without reading the viewer's file)", false, func() (string, error) {
		v, err := m.a.Travel(TravelQuery{Now: now})
		return debugreport.Count(v.All, "trip", "trips"), err
	})
	return nil
}

// timeCheck times what a check for new chats does when there is nothing
// new. It reads folder listings and the archive's own lists only, so
// nothing new is taken in if there is something.
func (m *debugMaker) timeCheck() error {
	hidden := nameSet(m.a.HiddenAvatars())
	m.time("Check for new chats with nothing new (looking only)", false, func() (string, error) {
		ms, err := archive.LoadManifests(m.cfg.DataDir, m.comp.ID, m.comp.Name)
		if err != nil {
			return "", err
		}
		res, err := update.Look(m.cfg.LogRoots, ms, update.Options{Deep: m.cfg.deep,
			Read: func(avatar string) bool { return !hidden[textnorm.Key(avatar)] }})
		if err != nil {
			return "", err
		}
		// A check looks through the archive's files before and after.
		all := 0
		for range 2 {
			if all, _, err = m.a.ix.NewChunks(m.cfg.DataDir); err != nil {
				return "", err
			}
		}
		return fmt.Sprintf("%s, %s changed since, %s", debugreport.Count(res.Files, "log file", "log files"), debugreport.Num(res.Changed),
			debugreport.Count(all, "archive file", "archive files")), nil
	})
	if n := debugreport.PeakMemory(); n > 0 {
		m.line("Most memory used by Keepsake so far: %s", debugreport.MB(n))
	}
	m.line("\nThe slowest 5:")
	slow := 0
	for i, t := range debugreport.Slowest(m.timings, 5) {
		m.line("  %d. %s: %s", i+1, t.Name, debugreport.Ms(t.Median()))
	}
	for _, t := range m.timings {
		if t.Median() >= debugreport.Slow {
			slow++
		}
	}
	m.line("Over 1 second: %d of %d", slow, len(m.timings))
	return nil
}

func nameSet(names []string) map[string]bool {
	out := map[string]bool{}
	for _, n := range names {
		out[textnorm.Key(n)] = true
	}
	return out
}

// own is section 3.
func (m *debugMaker) own() error {
	m.head(`3. How "you" was found`)
	st := deriveAvatars(m.a.loadAvatars().file)
	on, off := 0, 0
	for _, is := range st.on {
		if is {
			on++
		} else {
			off++
		}
	}
	m.line("Avatars on: %d, off: %d, given a name: %d", on, off, len(m.a.loadLabels()))
	all, err := m.a.ix.SelfTotals(m.a.HiddenAvatars())
	if err != nil {
		return err
	}
	m.line("Your dated lines in private chats, by what showed they are yours:")
	num := debugreport.Num
	for i, s := range all {
		if i == debugAvatars {
			m.line("  and %d more", len(all)-i)
			break
		}
		kind := "folder with a name"
		if s.Account {
			kind = "folder with a key"
		}
		if s.Hidden {
			kind += ", turned off"
		}
		m.line("  Avatar %d (%s): %s lines in all, %s. The name given %s, the folder's name %s, also known as %s, the word You %s. By somebody not placed %s. Chats where you were not found %s",
			i+1, kind, num(s.Lines), debugreport.Count(s.Private, "private chat", "private chats"),
			num(s.Given), num(s.Folder), num(s.Also), num(s.Word), num(s.Other), num(s.Unsure))
	}
	return nil
}

// history is sections 4 and 5.
func (m *debugMaker) history() error {
	num, ms := debugreport.Num, debugreport.Ms
	m.head("4. The last checks for new chats")
	if !m.facts.open {
		m.line("Times are known only for checks made while Keepsake is open.")
	} else if len(m.facts.checks) == 0 {
		m.line("None finished since Keepsake was opened.")
	}
	for i, c := range m.facts.checks {
		how := "asked for"
		if c.auto {
			how = "by itself"
		}
		if c.first {
			how += ", the first since it was opened"
		}
		if !c.logs {
			how += ", archive only"
		}
		if c.stopped {
			how += ", stopped"
		}
		if c.failed {
			how += ", failed"
		}
		m.line("  %d. %s ago (%s): %s in all. Listing %s files %s. Reading %s changed files with %s lines %s. Archiving %s new lines %s. Indexing %s lines %s",
			i+1, debugreport.Count(int(time.Since(c.at).Minutes()), "minute", "minutes"), how, ms(c.took), num(c.files), ms(c.list), num(c.changed), num(c.read), ms(c.parse),
			num(c.added), ms(c.archive), num(c.lines), ms(c.index))
		m.line("     %s", indexingParts(c))
		if c.waiting > 0 {
			m.line("     %s new lines were left for the next check", num(c.waiting))
		}
	}
	var found newChats
	found.load(m.cfg.StateDir)
	for i, c := range found.list() {
		m.line("  Found before, %d: %s in %s, %s ago", i+1, debugreport.Count(c.Lines, "line", "lines"),
			debugreport.Count(c.Chats, "chat", "chats"), debugreport.Count(int(time.Since(c.At).Hours()/24), "day", "days"))
	}
	switch h := m.facts.health; {
	case !m.facts.open:
		m.line("Archive health: known only while Keepsake is open")
	case h == nil:
		m.line("Archive health: not checked since Keepsake was opened")
	case h.Damaged+h.Missing == 0:
		m.line("Archive health: ok, %s files checked in %s seconds", num(h.Files), num(int(h.Seconds)))
	default:
		m.line("Archive health: %s damaged and %s missing of %s files", num(h.Damaged), num(h.Missing), num(h.Files))
	}

	m.head("5. Problems")
	kinds, rewritten, unknown := map[string]int{}, 0, 0
	for _, c := range m.facts.checks {
		for k, n := range c.problems {
			kinds[k] += n
		}
		rewritten += c.rewritten
		unknown += c.unknown
	}
	any := false
	for _, k := range []string{ProblemDenied, ProblemInUse, ProblemGone, ProblemSyncing, ProblemNoSave, ProblemOther} {
		if kinds[k] > 0 {
			any = true
			m.line("  %s: %s", debugKinds[k], num(kinds[k]))
		}
	}
	if rewritten > 0 {
		any = true
		m.line("  a log whose old part keeps changing: %s", num(rewritten))
	}
	if unknown > 0 {
		any = true
		m.line("  lines with a date or time style not known: %s", num(unknown))
	}
	gone := 0
	for _, r := range m.cfg.LogRoots {
		if _, err := os.Stat(r); errors.Is(err, os.ErrNotExist) {
			gone++
		}
	}
	if gone > 0 {
		any = true
		m.line("  chat log folders that are not there now: %d", gone)
	}
	switch {
	case any:
	case m.facts.open:
		m.line("None in these checks.")
	default:
		m.line("None found now. Problems in checks are known only while Keepsake is open.")
	}
	return nil
}

// indexingParts says where the time of a check's indexing went, and how
// much there was to do where that could grow with the archive.
func indexingParts(c checkRun) string {
	num, ms := debugreport.Num, debugreport.Ms
	var parts []string
	rest := c.index
	for i, d := range c.sync.Parts {
		if d >= time.Millisecond {
			parts = append(parts, index.SyncPart(i).String()+" "+ms(d))
			rest -= d
		}
	}
	parts = append(parts, "the rest "+ms(max(rest, 0)))
	s := "Indexing in parts: " + strings.Join(parts, ", ") + "."
	t := c.sync
	s += fmt.Sprintf(" Archive files looked through %s, chats counted again %s, talking days worked out again for %s, dates looked at again %s, links read again %s, side file %s",
		num(t.Files), num(t.Counted), debugreport.Count(t.Talked, "chat", "chats"), num(t.Dates), num(t.Links), debugreport.MB(t.Side))
	if t.Kept {
		s += " (not emptied: something was reading)"
	}
	if c.ioKnown {
		s += fmt.Sprintf(". Read from files meanwhile %s, written %s", debugreport.MB(c.ioRead), debugreport.MB(c.ioWrote))
	}
	return s
}

// twins ends section 3: how much of the history is there once per avatar
// (v1.2.8). Turned off avatars count too.
func (m *debugMaker) twins() error {
	num := debugreport.Num
	start := time.Now()
	t, err := m.a.ix.Twins(m.ctx)
	if err != nil {
		return err
	}
	if t.Avatars < 2 {
		m.line("The same history under several avatars: there is only one avatar")
		return nil
	}
	m.line("The same lines under more than one avatar (same time, speaker and text; notices left out, avatars turned off too): %s in %s, or %s with each counted once",
		debugreport.Count(t.Lines, "line", "lines"), debugreport.Count(t.Chats, "chat", "chats"), num(t.Once))
	m.line("  Of those in private chats: %s in %s", debugreport.Count(t.Private, "line", "lines"), debugreport.Count(t.PrivateChats, "chat", "chats"))
	m.line("  Chats with a chat of the same name under another avatar: %s of %s", num(t.Named), num(t.AllChats))
	m.line("  Comparing them took %s", debugreport.Ms(time.Since(start)))
	return nil
}

// debugFolder is a folder of chat logs section 6 looks at.
type debugFolder struct {
	dir  string
	what string
	deep bool
}

// debugFolders are the chat log folders in use, and the viewers' folders
// found that the user was not asked about yet or has not answered for. One
// the user chose not to read is left alone.
func (m *debugMaker) debugFolders() []debugFolder {
	kind := func(k string) string {
		if k == viewers.KindAurora {
			return "laid out like Aurora's"
		}
		return "laid out like Firestorm's"
	}
	var out []debugFolder
	rows := m.a.viewerRows(m.cfg, viewers.Detect(m.cfg.ViewerBases))
	for _, root := range m.cfg.LogRoots {
		what := "in use, chosen by you"
		for _, r := range rows {
			if same(r.Folder, root) {
				what = "in use, a viewer's, " + kind(r.Kind)
			}
		}
		out = append(out, debugFolder{root, what, m.cfg.deep(root)})
	}
	for _, r := range rows {
		if r.New {
			out = append(out, debugFolder{r.Folder, "found, not in use, a viewer's, " + kind(r.Kind), r.Kind == viewers.KindAurora})
		}
	}
	return out
}

// shapes is section 6.
func (m *debugMaker) shapes() error {
	m.head("6. What your chat logs look like")
	m.line("Only the shape of a line is kept. Every letter shows as x or X and every digit as #; in a name each word shows as Xxxx, however long it is, and what was said as xxxx.")
	folders := m.debugFolders()
	if len(folders) == 0 {
		m.line("No chat log folder to look at.")
	}
	hidden := nameSet(m.a.HiddenAvatars())
	off := folderSet(m.cfg.Settings.LogFoldersOff)
	for i, f := range folders {
		m.line("\nFolder %d (%s)", i+1, f.what)
		avs, err := update.FindAvatarsIn(f.dir, f.deep)
		if err != nil {
			m.line("  could not be listed (%s)", debugKind(err))
			continue
		}
		var files []update.LogFile
		skipped := 0
		for _, av := range avs {
			if hidden[textnorm.Key(av.Name)] {
				skipped++
				continue
			}
			list, err := update.ListLogs(av)
			if err != nil {
				m.line("  an avatar's folder could not be listed (%s)", debugKind(err))
				continue
			}
			for _, l := range list {
				if !off[folderKey(filepath.Dir(l.Path))] {
					files = append(files, l)
				}
			}
		}
		var s debugreport.Shapes
		var n struct{ bom, utf16, bad, crlf, list, failed int }
		step := max((len(files)+debugFiles-1)/debugFiles, 1) // spread over the whole folder
		for j := 0; j < len(files); j += step {
			if err := m.ctx.Err(); err != nil {
				return err
			}
			l := files[j]
			data, err := readEnds(l.Path)
			if err != nil {
				n.failed++
				continue
			}
			switch {
			case bytes.HasPrefix(data, []byte{0xff, 0xfe}), bytes.HasPrefix(data, []byte{0xfe, 0xff}):
				n.utf16++
				continue
			case bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf}):
				n.bom++
			}
			if !parser.LooksLikeChat(data) {
				n.list++
				continue
			}
			if !utf8.Valid(data) {
				n.bad++
			}
			if bytes.Contains(data, []byte("\r\n")) {
				n.crlf++
			}
			info := l.Info()
			private := info.Type == parser.TypeIM
			self := m.a.ix.Self(l.Avatar.Name)
			partner := ""
			if private {
				partner = sorting.NewEngine(nil, nil).Apply(string(info.Type), info.Chat).Clean
			}
			s.File()
			for _, line := range strings.Split(strings.TrimRight(string(data), "\r\n"), "\n") {
				shape, speaker := debugreport.Line(line)
				s.Add(shape)
				if !private || speaker == "" {
					continue
				}
				whose := debugreport.Neither
				if you, them := self.Whose(speaker, partner); you {
					whose = debugreport.Yours
				} else if them {
					whose = debugreport.Theirs
				}
				s.Name(whose, speaker)
			}
		}
		num := debugreport.Num
		m.line("  %d avatar folders (%d turned off, not looked at), %s chat logs", len(avs), skipped, num(len(files)))
		m.line("  Looked at %s files, the start and end of each: %s lines", num(s.Files), num(s.Lines))
		m.line("  Files with Windows line ends %s, with a byte order mark %s, with bytes that are not UTF-8 %s, in UTF-16 %s, not a chat %s, not readable %s",
			num(n.crlf), num(n.bom), num(n.bad), num(n.utf16), num(n.list), num(n.failed))
		put := func(list []debugreport.Shape, more int) {
			for _, c := range list {
				m.line("    %9s lines in %5s files  %s", num(c.Lines), num(c.Files), c.Text)
			}
			if more > 0 {
				m.line("    and %s rarer shapes", num(more))
			}
		}
		if s.Lines == 0 {
			continue
		}
		m.line("  Lines:")
		put(s.Top(debugShapes))
		for _, w := range []struct{ whose, title string }{
			{debugreport.Yours, "Your name on your own lines in private chats:"},
			{debugreport.Theirs, "The other person's name in private chats:"},
			{debugreport.Neither, "Names in private chats that are neither:"},
		} {
			top, more := s.TopNames(w.whose, debugNames)
			if len(top) == 0 {
				continue
			}
			m.line("  %s", w.title)
			put(top, more)
		}
	}
	return nil
}

// readEnds reads the start and the end of a log, whole lines only. The
// file is opened for reading only.
func readEnds(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	head := make([]byte, 2*debugBytes)
	n, err := io.ReadFull(f, head)
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return head[:n], nil // all of it
	}
	if err != nil {
		return nil, err
	}
	head = head[:debugBytes]
	head = head[:bytes.LastIndexByte(head, '\n')+1]
	if _, err := f.Seek(-debugBytes, io.SeekEnd); err != nil {
		return nil, err
	}
	tail, err := io.ReadAll(io.LimitReader(f, debugBytes))
	if err != nil {
		return nil, err
	}
	return append(head, tail[bytes.IndexByte(tail, '\n')+1:]...), nil
}

// SpeedCheck makes the report for -speedcheck, with Keepsake not running on
// these folders. It makes no folder and no file, and starts nothing.
func SpeedCheck(ctx context.Context, cfg Config, say func(done, total int, label string)) (string, error) {
	// LoadComputer would make an ID for a folder that has none.
	if _, err := os.Stat(filepath.Join(cfg.identityDir(), "computer.json")); err != nil {
		return "", index.ErrNoIndex
	}
	comp, err := archive.LoadComputer(cfg.identityDir())
	if err != nil {
		return "", err
	}
	m := debugMaker{ctx: ctx, cfg: cfg, comp: comp, say: say}
	return m.make()
}
