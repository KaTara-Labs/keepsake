package index

import (
	"database/sql"
	"errors"
	"log"
	"maps"
	"math"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"keepsake/internal/sorting"
)

// This file keeps the numbers behind Show profile (v0.14.0): for every IM
// chat, what each day of it holds, worked out from the lines once and kept
// in the index. Like everything in the index they can be thrown away and
// worked out again; nothing goes in the archive.
//
// Only what the log lines really show is counted:
//
//   - A line is "you" when its speaker is the avatar whose log it is (see
//     self.go), and "them" for any other speaker of a message or an emote in
//     the IM. Viewer notices are neither.
//   - Days are calendar days as the log writes them; no time zone is
//     applied.
//   - A line that cannot be put on a day is counted under the reason why,
//     so every line of a chat is in exactly one count (see talkcover).

// talkSchema is added to the index's schema.
//
//	talkdays  one row per IM chat and day with a dated message, emote or
//	          notice: lines from each side, emotes from each side, the
//	          earliest time each side spoke ("" when none had a time),
//	          messages with no time, notices, and "is Online" notices.
//	talkhours lines per hour of the day: "talk" for dated messages and
//	          emotes with a time, "online" for dated "is Online" notices.
//	talkcover lines that could not be put on a day, per reason (Cover*),
//	          and dated lines by how their side was told (see self.go).
//	talkdirty IM chats whose lines changed since their rows were made.
const talkSchema = `
CREATE TABLE talkdays(
  chat INTEGER NOT NULL, day TEXT NOT NULL,
  you INTEGER NOT NULL, them INTEGER NOT NULL, you_emote INTEGER NOT NULL, them_emote INTEGER NOT NULL,
  you_first TEXT NOT NULL, them_first TEXT NOT NULL, untimed INTEGER NOT NULL,
  system INTEGER NOT NULL, online INTEGER NOT NULL,
  PRIMARY KEY(chat, day)
) WITHOUT ROWID;
CREATE TABLE talkhours(chat INTEGER NOT NULL, what TEXT NOT NULL, hour INTEGER NOT NULL, n INTEGER NOT NULL,
  PRIMARY KEY(chat, what, hour)) WITHOUT ROWID;
CREATE TABLE talkcover(chat INTEGER NOT NULL, reason TEXT NOT NULL, n INTEGER NOT NULL,
  PRIMARY KEY(chat, reason)) WITHOUT ROWID;
CREATE TABLE talkdirty(chat INTEGER PRIMARY KEY);
`

// Reasons a line could not be put on a day (talkcover.reason). Dated
// notices are in talkdays.system; undated ones are CoverSystem here.
const (
	CoverNoStamp    = "nostamp"    // a log file with no timestamps at all
	CoverTimeOnly   = "timeonly"   // a time but no date (the viewer's date option was off)
	CoverMonthOnly  = "monthonly"  // only a month, from the file's name
	CoverUnreadable = "unreadable" // raw text at the top of a file, or a damaged line
	CoverSystem     = "system"     // a viewer notice with no date
)

// markTalkDirty records, inside a chunk's transaction, the chats whose
// lines it changed.
func markTalkDirty(tx *sql.Tx, chats map[int64]bool) error {
	for c := range chats {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO talkdirty(chat) VALUES (?)`, c); err != nil {
			return err
		}
	}
	return nil
}

// talkBatch is how many chats one transaction of refreshTalk works out.
const talkBatch = 200

// refreshTalk works out the talk rows of every chat marked dirty, and
// unmarks it in the same transaction, so a crash leaves it marked. started
// is called once if there is anything to do, for the progress bar. It
// reports how many chats there were to do.
func (ix *Index) refreshTalk(started func()) (int, error) {
	var dirty []int64
	rows, err := ix.db.Query(`SELECT chat FROM talkdirty ORDER BY chat`)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var c int64
		if err := rows.Scan(&c); err != nil {
			rows.Close()
			return 0, err
		}
		dirty = append(dirty, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(dirty) == 0 {
		return 0, nil
	}
	if started != nil {
		started()
	}
	start := time.Now()
	for i := 0; i < len(dirty); i += talkBatch {
		if err := ix.refreshChats(dirty[i:min(i+talkBatch, len(dirty))]); err != nil {
			return len(dirty), err
		}
	}
	ms := time.Since(start).Milliseconds()
	ix.statsMu.Lock()
	ix.talkMs = ms
	ix.statsMu.Unlock()
	// Counts and a time only, for test reports.
	log.Printf("show profile: talk numbers worked out for %d chats in %d ms", len(dirty), ms)
	return len(dirty), nil
}

func (ix *Index) refreshChats(chats []int64) error {
	tx, err := ix.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, c := range chats {
		for _, t := range []string{"talkdays", "talkhours", "talkcover", "talkdirty"} {
			if _, err := tx.Exec(`DELETE FROM `+t+` WHERE chat = ?`, c); err != nil {
				return err
			}
		}
		if _, err := talkChat(tx, c, nil); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	ix.staleTalk(chats)
	return nil
}

// onlineNotice is how Firestorm notes in an IM log that the other person
// came online ("Marlow Finch is Online").
var onlineNotice = regexp.MustCompile(`(?i)\bis online\s*$`)

// talkDay is one talkdays row while it is worked out.
type talkDay struct {
	you, them, youEmote, themEmote int
	youFirst, themFirst            string
	untimed, system, online        int
}

const talkLine = `SELECT l.day, l.time, l.kind, l.file, s.name, l.text FROM lines l JOIN speakers s ON s.id = l.speaker WHERE `

// talkChat works out the talk rows of one chat. Chats that are not IMs get
// none. Given lines that came to a chat whose rows are right without them,
// it reads only those and adds them to the rows (v1.2.7, see grow.go). done
// is false, and nothing is written, when that can't be done: what a line
// without a time counts as goes by the rest of its file.
func talkChat(tx *sql.Tx, chat int64, more []int64) (done bool, err error) {
	var avatar, name, typ string
	var conv int64
	err = tx.QueryRow(`SELECT avatar, name, type, conv FROM chats WHERE id = ?`, chat).Scan(&avatar, &name, &typ, &conv)
	if err == sql.ErrNoRows || (err == nil && typ != "im") {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	state, err := readSelf(tx)
	if err != nil {
		return false, err
	}
	self := state.self(avatar)
	// The person the chat is with, without a computer's or a sync tail.
	friend := sorting.NewEngine(nil, nil).Apply(typ, name).Clean
	// speaker name -> how it is the user, selfOther for somebody else than
	// the friend, or "" for the friend; worked out once per name
	bySpeaker := map[string]string{}

	days := map[string]*talkDay{}
	hours := map[[2]any]int{}
	cover := map[string]int{}
	stamped := map[int64]bool{} // files with at least one stamped line
	raw := map[int64]int{}      // raw lines per file
	add := func(row interface{ Scan(...any) error }) error {
		var day, clock, kind, speaker, text string
		var file int64
		if err := row.Scan(&day, &clock, &kind, &file, &speaker, &text); err != nil {
			return err
		}
		if kind == "raw" {
			raw[file]++
			return nil
		}
		stamped[file] = true
		full := len(day) == len("2006-01-02")
		d := days[day]
		if full && d == nil {
			d = &talkDay{}
			days[day] = d
		}
		by, ok := bySpeaker[speaker]
		if !ok {
			by = self.InIM(speaker, friend)
			if by == "" && !isPartner(speaker, friend) {
				by = selfOther
			}
			bySpeaker[speaker] = by
		}
		you := by != "" && by != selfOther
		switch {
		case kind == "system":
			if !full {
				cover[CoverSystem]++
				return nil
			}
			d.system++
			if !you && onlineNotice.MatchString(text) {
				d.online++
				if h := hourOf(clock); h >= 0 {
					hours[[2]any{"online", h}]++
				}
			}
		case full:
			emote := kind == "emote"
			if by != "" {
				cover[by]++
			}
			if you {
				d.you++
				if emote {
					d.youEmote++
				}
				d.youFirst = earlier(d.youFirst, clock)
			} else {
				d.them++
				if emote {
					d.themEmote++
				}
				d.themFirst = earlier(d.themFirst, clock)
			}
			if h := hourOf(clock); h >= 0 {
				hours[[2]any{"talk", h}]++
			} else {
				d.untimed++
			}
		case len(day) == len("2006-01"):
			cover[CoverMonthOnly]++
		case clock != "":
			cover[CoverTimeOnly]++
		default:
			cover[CoverUnreadable]++
		}
		return nil
	}
	if more == nil {
		rows, err := tx.Query(talkLine+`l.conv = ? AND l.chat = ?`, conv, chat)
		if err != nil {
			return false, err
		}
		defer rows.Close()
		for rows.Next() {
			if err := add(rows); err != nil {
				return false, err
			}
		}
		if err := rows.Err(); err != nil {
			return false, err
		}
	} else {
		one, err := tx.Prepare(talkLine + `l.id = ?`)
		if err != nil {
			return false, err
		}
		defer one.Close()
		for _, id := range more {
			if err := add(one.QueryRow(id)); err != nil {
				return false, err
			}
		}
		if len(raw) > 0 {
			return false, nil
		}
	}
	// Raw lines in a file that has stamped lines too are text Keepsake
	// could not read as a message; a file with no stamped line at all was
	// written with timestamps switched off.
	for file, n := range raw {
		if stamped[file] {
			cover[CoverUnreadable] += n
		} else {
			cover[CoverNoStamp] += n
		}
	}
	for day, d := range days {
		if _, err := tx.Exec(`INSERT INTO talkdays VALUES (?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT DO UPDATE SET
			you = you + excluded.you, them = them + excluded.them,
			you_emote = you_emote + excluded.you_emote, them_emote = them_emote + excluded.them_emote,
			you_first = CASE WHEN you_first = '' OR (excluded.you_first <> '' AND excluded.you_first < you_first) THEN excluded.you_first ELSE you_first END,
			them_first = CASE WHEN them_first = '' OR (excluded.them_first <> '' AND excluded.them_first < them_first) THEN excluded.them_first ELSE them_first END,
			untimed = untimed + excluded.untimed, system = system + excluded.system, online = online + excluded.online`, chat, day,
			d.you, d.them, d.youEmote, d.themEmote, d.youFirst, d.themFirst, d.untimed, d.system, d.online); err != nil {
			return false, err
		}
	}
	for k, n := range hours {
		if _, err := tx.Exec(`INSERT INTO talkhours VALUES (?,?,?,?) ON CONFLICT DO UPDATE SET n = n + excluded.n`, chat, k[0], k[1], n); err != nil {
			return false, err
		}
	}
	for reason, n := range cover {
		if _, err := tx.Exec(`INSERT INTO talkcover VALUES (?,?,?) ON CONFLICT DO UPDATE SET n = n + excluded.n`, chat, reason, n); err != nil {
			return false, err
		}
	}
	return true, nil
}

// earlier is the earlier of two clock times, "" counting as none. Times
// are "HH:MM" or "HH:MM:SS", which sort as text.
func earlier(a, b string) string {
	if a == "" || (b != "" && b < a) {
		return b
	}
	return a
}

// hourOf is the hour of an "HH:MM[:SS]" time, or -1 when there is none.
func hourOf(clock string) int {
	if len(clock) < 2 || clock[0] < '0' || clock[0] > '2' || clock[1] < '0' || clock[1] > '9' {
		return -1
	}
	h := int(clock[0]-'0')*10 + int(clock[1]-'0')
	if h > 23 {
		return -1
	}
	return h
}

// talkData is every IM chat's talk rows, loaded once for every chat and then
// again only for the chats a change worked out anew (v1.2.7). One that was
// handed out never changes, except for short, which has a lock of its own.
type talkData struct {
	days  map[int64][]dayRow // chat -> its days, oldest first
	hours map[int64]map[string][24]int
	cover map[int64]map[string]int
	short *shortTalks
}

func newTalkData() *talkData {
	return &talkData{days: map[int64][]dayRow{}, hours: map[int64]map[string][24]int{},
		cover: map[int64]map[string]int{}, short: &shortTalks{of: map[string]shortTalk{}}}
}

// dayRow is one talkdays row.
type dayRow struct {
	day string
	talkDay
}

// Loading every chat's rows is split over talkReaders connections, and
// done instead of chat by chat when more than talkFew changed.
const (
	talkReaders = 4
	talkFew     = 500
)

// staleTalk notes the chats whose rows were written again, so talk loads
// them anew. It is called once they are saved.
func (ix *Index) staleTalk(chats []int64) {
	ix.statsMu.Lock()
	defer ix.statsMu.Unlock()
	if ix.talkData == nil {
		return // everything is loaded at the next look
	}
	if ix.talkStale == nil {
		ix.talkStale = map[int64]bool{}
	}
	for _, c := range chats {
		ix.talkStale[c] = true
	}
}

// talk gives the talk rows of every chat as they were when the index last
// changed.
func (ix *Index) talk() (*talkData, error) {
	ix.talkMu.Lock() // one load at a time: each goes on from the one before
	defer ix.talkMu.Unlock()
	ix.statsMu.Lock()
	old, gen, stale := ix.talkData, ix.gen, ix.talkStale
	if old != nil && ix.talkGen == gen {
		ix.statsMu.Unlock()
		return old, nil
	}
	// Taken before reading: a chat written while this reads is noted anew,
	// for the next time.
	ix.talkStale = nil
	ix.statsMu.Unlock()

	var t *talkData
	var err error
	switch {
	case old == nil || len(stale) > talkFew:
		t, err = ix.loadTalk()
	case len(stale) == 0:
		t = old
	default:
		t, err = ix.renewTalk(old, stale)
	}
	ix.statsMu.Lock()
	defer ix.statsMu.Unlock()
	if err != nil {
		ix.talkData, ix.talkStale = nil, nil // all of it, next time
		return nil, err
	}
	ix.talkData, ix.talkGen = t, gen
	return t, nil
}

// loadTalk reads the rows of every chat.
func (ix *Index) loadTalk() (*talkData, error) {
	var last int64
	if err := ix.db.QueryRow(`SELECT COALESCE(MAX(id), 0) FROM chats`).Scan(&last); err != nil {
		return nil, err
	}
	parts, errs := make([]*talkData, talkReaders), make([]error, talkReaders)
	var wg sync.WaitGroup
	for i := range parts {
		from, to := last*int64(i)/talkReaders, last*int64(i+1)/talkReaders
		if i == talkReaders-1 {
			to = math.MaxInt64 // and a chat that came since
		}
		wg.Go(func() {
			parts[i] = newTalkData()
			errs[i] = ix.readTalk(parts[i], from, to)
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	t := parts[0]
	for _, p := range parts[1:] {
		maps.Copy(t.days, p.days)
		maps.Copy(t.hours, p.hours)
		maps.Copy(t.cover, p.cover)
	}
	return t, nil
}

// renewTalk is old with the rows of the stale chats read again.
func (ix *Index) renewTalk(old *talkData, stale map[int64]bool) (*talkData, error) {
	t := &talkData{days: maps.Clone(old.days), hours: maps.Clone(old.hours), cover: maps.Clone(old.cover), short: old.short.without(stale)}
	for c := range stale {
		delete(t.days, c)
		delete(t.hours, c)
		delete(t.cover, c)
		if err := ix.readTalk(t, c-1, c); err != nil {
			return nil, err
		}
	}
	return t, nil
}

// readTalk adds the rows of the chats after from, up to and including to.
func (ix *Index) readTalk(t *talkData, from, to int64) error {
	each := func(q string, row func(*sql.Rows) error) error {
		rows, err := ix.db.Query(q, from, to)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := row(rows); err != nil {
				return err
			}
		}
		return rows.Err()
	}
	err := each(`SELECT chat, day, you, them, you_emote, them_emote, you_first, them_first, untimed, system, online
		FROM talkdays WHERE chat > ? AND chat <= ? ORDER BY chat, day`, func(rows *sql.Rows) error {
		var c int64
		var d dayRow
		if err := rows.Scan(&c, &d.day, &d.you, &d.them, &d.youEmote, &d.themEmote, &d.youFirst, &d.themFirst,
			&d.untimed, &d.system, &d.online); err != nil {
			return err
		}
		t.days[c] = append(t.days[c], d)
		return nil
	})
	if err != nil {
		return err
	}
	err = each(`SELECT chat, what, hour, n FROM talkhours WHERE chat > ? AND chat <= ?`, func(rows *sql.Rows) error {
		var c int64
		var what string
		var h, n int
		if err := rows.Scan(&c, &what, &h, &n); err != nil {
			return err
		}
		if t.hours[c] == nil {
			t.hours[c] = map[string][24]int{}
		}
		if h >= 0 && h < 24 {
			a := t.hours[c][what]
			a[h] += n
			t.hours[c][what] = a
		}
		return nil
	})
	if err != nil {
		return err
	}
	return each(`SELECT chat, reason, n FROM talkcover WHERE chat > ? AND chat <= ?`, func(rows *sql.Rows) error {
		var c int64
		var reason string
		var n int
		if err := rows.Scan(&c, &reason, &n); err != nil {
			return err
		}
		if t.cover[c] == nil {
			t.cover[c] = map[string]int{}
		}
		t.cover[c][reason] += n
		return nil
	})
}

// shortTalk is what a profile and the Calendar need of every other friend:
// nothing in it depends on today.
type shortTalk struct {
	refs  []chatRef
	days  int    // talking days
	first string // the first of them
	cover Coverage
}

// shortTalks keeps them by the chats of the row, whichever row that is, and
// is kept across changes for the rows whose chats did not change.
type shortTalks struct {
	mu sync.Mutex
	of map[string]shortTalk
}

// shortMost is how many are kept: far more rows than there are friends, for
// every avatar. More than that are chats put together in ever new ways.
const shortMost = 100_000

func (s *shortTalks) without(stale map[int64]bool) *shortTalks {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := &shortTalks{of: make(map[string]shortTalk, len(s.of))}
	for k, v := range s.of {
		if !slices.ContainsFunc(v.refs, func(r chatRef) bool { return stale[r.id] }) {
			out.of[k] = v
		}
	}
	return out
}

// shorts works out the short numbers of many rows, each given by its chats.
// The ones not known yet are shared out over the processor's cores.
func (t *talkData) shorts(rows [][]chatRef) []shortTalk {
	out := make([]shortTalk, len(rows))
	keys := make([]string, len(rows))
	var need []int
	t.short.mu.Lock()
	for i, refs := range rows {
		var b []byte
		for _, r := range refs {
			b = append(strconv.AppendInt(b, r.id, 10), ' ')
			b = append(append(b, r.avatar...), 0)
		}
		keys[i] = string(b)
		if s, ok := t.short.of[keys[i]]; ok {
			out[i] = s
		} else {
			need = append(need, i)
		}
	}
	t.short.mu.Unlock()
	if len(need) == 0 {
		return out
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), 8, len(need)) {
		wg.Go(func() {
			for n := next.Add(1) - 1; n < int64(len(need)); n = next.Add(1) - 1 {
				i := need[n]
				ts, cv := rowTalk(t, rows[i], 0)
				cv.Gaps = nil // only the friend on screen shows them
				out[i] = shortTalk{refs: rows[i], days: ts.TalkingDays, first: ts.FirstTalk, cover: cv}
			}
		})
	}
	wg.Wait()
	t.short.mu.Lock()
	defer t.short.mu.Unlock()
	if len(t.short.of)+len(need) > shortMost {
		t.short.of = map[string]shortTalk{}
	}
	for _, i := range need {
		t.short.of[keys[i]] = out[i]
	}
	return out
}

// TalkMs is how long the last refresh of the talk rows took, in
// milliseconds, for test reports.
func (ix *Index) TalkMs() int64 {
	ix.statsMu.Lock()
	defer ix.statsMu.Unlock()
	return ix.talkMs
}

// RefreshTalk works out the talk rows of every IM chat again from its
// lines, for measuring (scripts/measure) and the self-test. The app never
// needs it: Sync keeps them up to date.
func (ix *Index) RefreshTalk() error {
	if _, err := ix.db.Exec(`INSERT OR IGNORE INTO talkdirty(chat) SELECT id FROM chats WHERE type = 'im'`); err != nil {
		return err
	}
	_, err := ix.refreshTalk(nil)
	ix.settled()
	return err
}

// dayNumber turns "YYYY-MM-DD" into a day count, so days can be
// subtracted. ok is false for anything else.
func dayNumber(day string) (int, bool) {
	t, err := time.Parse("2006-01-02", day)
	if err != nil {
		return 0, false
	}
	return int(t.Unix() / 86400), true
}

// dayFromNumber is dayNumber the other way round.
func dayFromNumber(n int) string {
	return time.Unix(int64(n)*86400, 0).UTC().Format("2006-01-02")
}
