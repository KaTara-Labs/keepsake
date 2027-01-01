package index

import (
	"database/sql"
	"log"
	"regexp"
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
		if err := talkChat(tx, c); err != nil {
			return err
		}
	}
	return tx.Commit()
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

// talkChat works out the talk rows of one chat. Chats that are not IMs get
// none.
func talkChat(tx *sql.Tx, chat int64) error {
	var avatar, name, typ string
	var conv int64
	err := tx.QueryRow(`SELECT avatar, name, type, conv FROM chats WHERE id = ?`, chat).Scan(&avatar, &name, &typ, &conv)
	if err == sql.ErrNoRows || (err == nil && typ != "im") {
		return nil
	}
	if err != nil {
		return err
	}
	state, err := readSelf(tx)
	if err != nil {
		return err
	}
	self := state.self(avatar)
	// The person the chat is with, without a computer's or a sync tail.
	friend := sorting.NewEngine(nil, nil).Apply(typ, name).Clean
	// speaker name -> how it is the user, selfOther for somebody else than
	// the friend, or "" for the friend; worked out once per name
	bySpeaker := map[string]string{}

	rows, err := tx.Query(`SELECT l.day, l.time, l.kind, l.file, s.name, l.text FROM lines l JOIN speakers s ON s.id = l.speaker
		WHERE l.conv = ? AND l.chat = ?`, conv, chat)
	if err != nil {
		return err
	}
	days := map[string]*talkDay{}
	hours := map[[2]any]int{}
	cover := map[string]int{}
	stamped := map[int64]bool{} // files with at least one stamped line
	raw := map[int64]int{}      // raw lines per file
	for rows.Next() {
		var day, clock, kind, speaker, text string
		var file int64
		if err := rows.Scan(&day, &clock, &kind, &file, &speaker, &text); err != nil {
			rows.Close()
			return err
		}
		if kind == "raw" {
			raw[file]++
			continue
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
				continue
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
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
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
		if _, err := tx.Exec(`INSERT INTO talkdays VALUES (?,?,?,?,?,?,?,?,?,?,?)`, chat, day,
			d.you, d.them, d.youEmote, d.themEmote, d.youFirst, d.themFirst, d.untimed, d.system, d.online); err != nil {
			return err
		}
	}
	for k, n := range hours {
		if _, err := tx.Exec(`INSERT INTO talkhours VALUES (?,?,?,?)`, chat, k[0], k[1], n); err != nil {
			return err
		}
	}
	for reason, n := range cover {
		if _, err := tx.Exec(`INSERT INTO talkcover VALUES (?,?,?)`, chat, reason, n); err != nil {
			return err
		}
	}
	return nil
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

// talkData is every IM chat's talk rows, loaded once per change of the
// index (like chatTotals).
type talkData struct {
	days  map[int64][]dayRow // chat -> its days, oldest first
	hours map[int64]map[string][24]int
	cover map[int64]map[string]int
}

// dayRow is one talkdays row.
type dayRow struct {
	day string
	talkDay
}

// talk loads the talk rows of every chat, or returns the copy loaded since
// the index last changed.
func (ix *Index) talk() (*talkData, error) {
	ix.statsMu.Lock()
	if ix.talkData != nil && ix.talkGen == ix.gen {
		t := ix.talkData
		ix.statsMu.Unlock()
		return t, nil
	}
	gen := ix.gen
	ix.statsMu.Unlock()

	t := &talkData{days: map[int64][]dayRow{}, hours: map[int64]map[string][24]int{}, cover: map[int64]map[string]int{}}
	rows, err := ix.db.Query(`SELECT chat, day, you, them, you_emote, them_emote, you_first, them_first, untimed, system, online
		FROM talkdays ORDER BY chat, day`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var c int64
		var d dayRow
		if err := rows.Scan(&c, &d.day, &d.you, &d.them, &d.youEmote, &d.themEmote, &d.youFirst, &d.themFirst,
			&d.untimed, &d.system, &d.online); err != nil {
			rows.Close()
			return nil, err
		}
		t.days[c] = append(t.days[c], d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if rows, err = ix.db.Query(`SELECT chat, what, hour, n FROM talkhours`); err != nil {
		return nil, err
	}
	for rows.Next() {
		var c int64
		var what string
		var h, n int
		if err := rows.Scan(&c, &what, &h, &n); err != nil {
			rows.Close()
			return nil, err
		}
		if t.hours[c] == nil {
			t.hours[c] = map[string][24]int{}
		}
		if h >= 0 && h < 24 {
			a := t.hours[c][what]
			a[h] += n
			t.hours[c][what] = a
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if rows, err = ix.db.Query(`SELECT chat, reason, n FROM talkcover`); err != nil {
		return nil, err
	}
	for rows.Next() {
		var c int64
		var reason string
		var n int
		if err := rows.Scan(&c, &reason, &n); err != nil {
			rows.Close()
			return nil, err
		}
		if t.cover[c] == nil {
			t.cover[c] = map[string]int{}
		}
		t.cover[c][reason] += n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	ix.statsMu.Lock()
	ix.talkData, ix.talkGen = t, gen
	ix.statsMu.Unlock()
	return t, nil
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
