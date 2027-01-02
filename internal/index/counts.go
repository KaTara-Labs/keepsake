package index

import (
	"database/sql"
	"log"
	"maps"
	"slices"
	"strings"
	"time"

	"keepsake/internal/sorting"
	"keepsake/internal/textnorm"
)

// The counts per chat, kept in the index (v1.2.7): how many lines each chat
// has, its oldest and newest, what a private chat holds (see holds.go) and
// who spoke in a conference. The status line, the lists, profiles and the
// Calendar all rest on them, and counting a very large archive takes many
// seconds, so they are counted once and after that only for the chats whose
// lines changed.
//
// Which chats those are is written down in countdirty, in the transaction
// that changes the lines: by applyChunk and retext for lines that come, go
// or read differently, and by the database itself when a line's date or
// place changes. A chat in countdirty is counted from its lines by whoever
// reads the counts, until refreshCounts writes the new count down; what is
// shown is exact at any moment.
//
// Lines that come and go are not noted by a trigger on the lines table: with
// one, SQLite makes a savepoint for every line, and at each savepoint the
// word index writes what it holds as a piece of its own, thousands of them
// in a big import. Instead every chunk is noted in countstrange as it comes,
// and applyChunk takes it out again once it has noted its chats. One left
// there was indexed by a version of Keepsake from before these tables, and
// everything is counted again.
//
// All of this is an addition to an index that has the same schemaVersion:
// Open adds it to an older one, and the first Sync fills it. Until then,
// and in a look at an index never opened by this version, everything is
// counted from the lines as before (see countLines).
const countSchema = `
CREATE TABLE IF NOT EXISTS chatcounts(
  chat INTEGER PRIMARY KEY, conv INTEGER NOT NULL, lines INTEGER NOT NULL,
  first TEXT NOT NULL, last TEXT NOT NULL, notices INTEGER NOT NULL, onesided INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS chatcounts_conv ON chatcounts(conv);
CREATE TABLE IF NOT EXISTS confcounts(chat INTEGER NOT NULL, speaker INTEGER NOT NULL, lines INTEGER NOT NULL,
  PRIMARY KEY(chat, speaker)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS countdirty(conv INTEGER PRIMARY KEY);
CREATE TABLE IF NOT EXISTS countstrange(chunk INTEGER PRIMARY KEY);
CREATE TRIGGER IF NOT EXISTS chunks_come AFTER INSERT ON chunks BEGIN
  INSERT OR IGNORE INTO countstrange(chunk) VALUES (new.id);
END;
CREATE TRIGGER IF NOT EXISTS lines_change AFTER UPDATE OF chat, conv, speaker, day, time, kind ON lines BEGIN
  INSERT OR IGNORE INTO countdirty(conv) VALUES (old.conv);
  INSERT OR IGNORE INTO countdirty(conv) VALUES (new.conv);
END;
`

// seekSchema is added with the first count, not by Open: making an index of
// a very large archive reads every line once. Both hold next to nothing
// and save reading every line to find that: dates whose day/month order is
// not settled (see dates.go) and names too long for the parser (see
// shownnames.go). SQLite uses one only for a query with the same words.
const seekSchema = `
CREATE INDEX IF NOT EXISTS lines_unsettled ON lines(id) WHERE ` + unsettledLine + `;
CREATE INDEX IF NOT EXISTS lines_longname ON lines(id) WHERE ` + longNameLine + `;
`

// countRule goes up when what is counted changes, so everything is counted
// again once: the tables above, noticeLine, sorting.NoticeShaped or which
// chats sorting.AutoPlace calls conferences. meta's "counts" holds the rule
// the tables were filled by.
const countRule = "1"

// markCounts notes, at the end of a chunk's transaction, the conversations
// whose lines it changed, and that the chunk was indexed by a version that
// does so.
//
// A chat that only gained lines need not be noted: applyChunk adds them to
// its count (see grow.go).
func markCounts(tx *sql.Tx, convs map[int64]bool, chunk int64) error {
	for c := range convs {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO countdirty(conv) VALUES (?)`, c); err != nil {
			return err
		}
	}
	_, err := tx.Exec(`DELETE FROM countstrange WHERE chunk = ?`, chunk)
	return err
}

// countsHold says whether the counts written down are this version's and
// can be gone on from. mine is the chunk being indexed, 0 for none.
func countsHold(tx *sql.Tx, mine int64) (bool, error) {
	var hold bool
	err := tx.QueryRow(`SELECT COALESCE((SELECT value FROM meta WHERE key = 'counts'), '') = ?
		AND NOT EXISTS (SELECT 1 FROM countstrange WHERE chunk <> ?)`, countRule, mine).Scan(&hold)
	return hold, err
}

// chatRow is one row of the chats table.
type chatRow struct {
	id, conv                          int64
	avatar, avatarKey, name, typ, key string
}

// chatCount is one chat's count. In the conversations that one chat row
// makes up, which is nearly all of them, it is the conversation's.
type chatCount struct {
	lines       int
	first, last string // oldest dated sortkey and newest sortkey
	holds       sorting.Holds
}

// counted is every chat's count at one moment.
type counted struct {
	chats []chatRow // in id order
	by    map[int64]chatCount
	conf  map[int64][]speakerCount // conferences only
}

func loadChats(q querier) ([]chatRow, error) {
	rows, err := q.Query(`SELECT id, conv, avatar, avatar_key, name, type, chat_key FROM chats ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []chatRow
	for rows.Next() {
		var c chatRow
		if err := rows.Scan(&c.id, &c.conv, &c.avatar, &c.avatarKey, &c.name, &c.typ, &c.key); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func byConv(chats []chatRow) map[int64][]chatRow {
	out := make(map[int64][]chatRow, len(chats))
	for _, c := range chats {
		out[c.conv] = append(out[c.conv], c)
	}
	return out
}

// loadCounts reads the counts as they are now, and counts the chats in
// countdirty from their lines. ok is false when the index has none yet.
func (ix *Index) loadCounts() (c counted, ok bool, err error) {
	if ix.scratch {
		return c, false, nil
	}
	// One transaction, so a chunk indexed meanwhile is either all in the
	// counts or not at all.
	tx, err := ix.db.Begin()
	if err != nil {
		return c, false, err
	}
	defer tx.Rollback()
	if hold, err := countsHold(tx, 0); !hold || err != nil {
		return c, false, err
	}
	if c.chats, err = loadChats(tx); err != nil {
		return c, false, err
	}
	c.by, c.conf = make(map[int64]chatCount, len(c.chats)), map[int64][]speakerCount{}
	rows, err := tx.Query(`SELECT chat, lines, first, last, notices, onesided FROM chatcounts`)
	if err != nil {
		return c, false, err
	}
	for rows.Next() {
		var id int64
		var n chatCount
		if err := rows.Scan(&id, &n.lines, &n.first, &n.last, &n.holds.Notices, &n.holds.OneSided); err != nil {
			rows.Close()
			return c, false, err
		}
		c.by[id] = n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return c, false, err
	}
	if rows, err = tx.Query(`SELECT k.chat, s.name, k.lines FROM confcounts k JOIN speakers s ON s.id = k.speaker ORDER BY k.chat, s.name`); err != nil {
		return c, false, err
	}
	for rows.Next() {
		var id int64
		var s speakerCount
		if err := rows.Scan(&id, &s.name, &s.lines); err != nil {
			rows.Close()
			return c, false, err
		}
		if strings.TrimSpace(s.name) != "" {
			c.conf[id] = append(c.conf[id], s)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return c, false, err
	}
	dirty, err := dirtyConvs(tx)
	if err != nil || len(dirty) == 0 {
		return c, err == nil, err
	}
	in := byConv(c.chats)
	n, err := newCounter(tx)
	if err != nil {
		return c, false, err
	}
	defer n.close()
	for _, conv := range dirty {
		got, err := n.conv(conv, in[conv])
		if err != nil {
			return c, false, err
		}
		for _, r := range in[conv] {
			delete(c.by, r.id)
			delete(c.conf, r.id)
			if k, ok := got[r.id]; ok {
				c.by[r.id] = k
			}
			if !isConference(r) {
				continue
			}
			spk, err := n.speakers(r)
			if err != nil {
				return c, false, err
			}
			for _, s := range spk {
				if strings.TrimSpace(s.name) != "" {
					c.conf[r.id] = append(c.conf[r.id], s.speakerCount)
				}
			}
		}
	}
	return c, true, nil
}

func dirtyConvs(q querier) ([]int64, error) {
	rows, err := q.Query(`SELECT conv FROM countdirty ORDER BY conv`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var c int64
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func isConference(c chatRow) bool {
	return sorting.AutoPlace(c.typ, c.name) == sorting.Conferences
}

// counter counts single conversations from their lines.
type counter struct {
	one, each, spk   *sql.Stmt
	person, answered *sql.Stmt
}

const firstLast = `COUNT(*), COALESCE(MIN(CASE WHEN sortkey >= '0001' THEN sortkey END), ''), COALESCE(MAX(sortkey), '')`

func newCounter(tx *sql.Tx) (*counter, error) {
	var c counter
	for _, p := range []struct {
		stmt **sql.Stmt
		sql  string
	}{
		// The conversation index holds all it needs: no line is read.
		{&c.one, `SELECT ` + firstLast + ` FROM lines INDEXED BY lines_conversation WHERE conv = ?`},
		{&c.each, `SELECT chat, ` + firstLast + ` FROM lines WHERE conv = ? GROUP BY chat`},
		{&c.spk, `SELECT l.speaker, s.name, COUNT(*) FROM lines l JOIN speakers s ON s.id = l.speaker
			WHERE l.conv = ? AND l.chat = ? GROUP BY l.speaker ORDER BY s.name`},
		{&c.person, notNotice + ` LIMIT 1`},
		{&c.answered, notNotice + ` AND s.fold <> ? LIMIT 1`},
	} {
		st, err := tx.Prepare(p.sql)
		if err != nil {
			c.close()
			return nil, err
		}
		*p.stmt = st
	}
	return &c, nil
}

func (c *counter) close() {
	for _, st := range []*sql.Stmt{c.one, c.each, c.spk, c.person, c.answered} {
		if st != nil {
			st.Close()
		}
	}
}

// conv counts one conversation's chats. Chats with no line are left out.
func (c *counter) conv(conv int64, chats []chatRow) (map[int64]chatCount, error) {
	out := map[int64]chatCount{}
	if len(chats) == 1 {
		var n chatCount
		if err := c.one.QueryRow(conv).Scan(&n.lines, &n.first, &n.last); err != nil {
			return nil, err
		}
		if n.lines > 0 {
			out[chats[0].id] = n
		}
	} else {
		rows, err := c.each.Query(conv)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var n chatCount
			if err := rows.Scan(&id, &n.lines, &n.first, &n.last); err != nil {
				rows.Close()
				return nil, err
			}
			out[id] = n
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, c.holds(conv, chats, out)
}

// holds fills in what the conversation's private chats hold. That goes by
// the conversation, so each of its spellings is told, lines or not.
func (c *counter) holds(conv int64, chats []chatRow, counts map[int64]chatCount) error {
	if len(counts) == 0 {
		return nil
	}
	for _, r := range chats {
		if r.typ != "im" {
			continue
		}
		h, err := holdsIn(c.person, c.answered, conv, r.name)
		if err != nil {
			return err
		}
		n := counts[r.id]
		n.holds = h
		counts[r.id] = n
	}
	return nil
}

// speakerLines is speakerCount with the speaker's id.
type speakerLines struct {
	id int64
	speakerCount
}

func (c *counter) speakers(r chatRow) ([]speakerLines, error) {
	rows, err := c.spk.Query(r.conv, r.id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []speakerLines
	for rows.Next() {
		var s speakerLines
		if err := rows.Scan(&s.id, &s.name, &s.lines); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// CountFromLines makes this index count everything from its lines, as every
// version before 1.2.7 did, for tests that check the kept counts.
func (ix *Index) CountFromLines() { ix.scratch = true }

// refreshCounts writes down the counts of the chats in countdirty, or of
// every chat when the index has none yet (started is then called first, for
// the progress bar). Whoever calls it holds agents.write, as for the lines.
// It returns how many chats it counted.
func (ix *Index) refreshCounts(started func()) (int, error) {
	tx, err := ix.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	dirty, err := dirtyConvs(tx)
	if err != nil {
		return 0, err
	}
	hold, err := countsHold(tx, 0)
	if err != nil {
		return 0, err
	}
	all := !hold
	if !all && len(dirty) == 0 {
		return 0, nil
	}
	start := time.Now()
	chats, err := loadChats(tx)
	if err != nil {
		return 0, err
	}
	in := byConv(chats)
	if all {
		if started != nil {
			started()
		}
		if _, err := tx.Exec(`DELETE FROM chatcounts; DELETE FROM confcounts;` + seekSchema); err != nil {
			return 0, err
		}
		dirty = dirty[:0]
		for _, c := range chats {
			if c.id == c.conv { // a conversation is named by its first chat
				dirty = append(dirty, c.conv)
			}
		}
	}
	n, err := newCounter(tx)
	if err != nil {
		return 0, err
	}
	defer n.close()
	put, err := tx.Prepare(`INSERT INTO chatcounts(chat, conv, lines, first, last, notices, onesided) VALUES (?,?,?,?,?,?,?)`)
	if err != nil {
		return 0, err
	}
	defer put.Close()
	for _, conv := range dirty {
		got, err := n.conv(conv, in[conv])
		if err != nil {
			return 0, err
		}
		if !all {
			if _, err := tx.Exec(`DELETE FROM chatcounts WHERE conv = ?`, conv); err != nil {
				return 0, err
			}
		}
		for _, r := range in[conv] {
			if k, ok := got[r.id]; ok {
				if _, err := put.Exec(r.id, conv, k.lines, k.first, k.last, k.holds.Notices, k.holds.OneSided); err != nil {
					return 0, err
				}
			}
			if !isConference(r) {
				continue
			}
			if _, err := tx.Exec(`DELETE FROM confcounts WHERE chat = ?`, r.id); err != nil {
				return 0, err
			}
			spk, err := n.speakers(r)
			if err != nil {
				return 0, err
			}
			for _, s := range spk {
				if _, err := tx.Exec(`INSERT INTO confcounts VALUES (?,?,?)`, r.id, s.id, s.lines); err != nil {
					return 0, err
				}
			}
		}
	}
	if _, err := tx.Exec(`DELETE FROM countdirty; DELETE FROM countstrange`); err != nil {
		return 0, err
	}
	if all {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO meta VALUES('counts', ?)`, countRule); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	if all && len(chats) > 0 {
		// Counts and a time only, for test reports.
		log.Printf("counts: every chat counted once, %d chats in %d ms", len(chats), time.Since(start).Milliseconds())
	}
	return len(dirty), nil
}

// stats makes the status line's numbers from the counts.
func (c counted) stats() Stats {
	var s Stats
	convs := map[int64]bool{}
	byKey := map[string]Avatar{}
	for _, r := range c.chats {
		n := c.by[r.id].lines
		if n == 0 {
			continue
		}
		s.Lines += n
		convs[r.conv] = true
		a, ok := byKey[r.avatarKey]
		if !ok || r.avatar < a.Name { // the first spelling by name
			a.Name = r.avatar
		}
		a.Lines += n
		byKey[r.avatarKey] = a
	}
	s.Chats = len(convs)
	for _, k := range slices.Sorted(maps.Keys(byKey)) {
		s.Avatars = append(s.Avatars, byKey[k])
	}
	return s
}

// totals makes the rows chatTotals gives. Spellings of one conversation
// share its count, so it goes to the first chat row of the conversation
// only; where one holds chats of two types, each has its own.
func (c counted) totals() []chatTotal {
	in := byConv(c.chats)
	out := make([]chatTotal, 0, len(c.chats))
	for _, r := range c.chats {
		t := chatTotal{avatar: r.avatar, avatarKey: r.avatarKey, name: r.name, typ: r.typ, key: r.key, id: r.id}
		own, all := c.by[r.id], in[r.conv]
		mixed := false
		for _, o := range all {
			mixed = mixed || o.typ != r.typ
		}
		switch {
		case mixed:
			t.lines, t.first, t.last = own.lines, own.first, own.last
		case all[0].id == r.id:
			for _, o := range all {
				n := c.by[o.id]
				if n.lines == 0 {
					continue
				}
				t.lines += n.lines
				t.last = max(t.last, n.last)
				if n.first != "" && (t.first == "" || n.first < t.first) {
					t.first = n.first
				}
			}
		}
		if t.lines > 0 {
			t.holds = own.holds
		}
		out = append(out, t)
	}
	return out
}

// holdsIn is what a private chat called name holds, from its conversation's
// lines (see notNotice).
func holdsIn(person, answered *sql.Stmt, conv int64, name string) (sorting.Holds, error) {
	none := func(st *sql.Stmt, args ...any) (bool, error) {
		var one int
		err := st.QueryRow(args...).Scan(&one)
		if err == sql.ErrNoRows {
			return true, nil
		}
		return false, err
	}
	var h sorting.Holds
	var err error
	if h.Notices, err = none(person, conv); err != nil {
		return h, err
	}
	h.OneSided = h.Notices
	// Only names in a notice's shape are asked the second question.
	if !h.Notices && sorting.NoticeShaped(name) {
		h.OneSided, err = none(answered, conv, textnorm.Fold(name))
	}
	return h, err
}
