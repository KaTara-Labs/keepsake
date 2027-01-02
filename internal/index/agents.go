package index

import (
	"context"
	"database/sql"
	"maps"
	"strings"
	"sync"
	"time"

	"keepsake/internal/agentlink"
	"keepsake/internal/archive"
	"keepsake/internal/parser"
	"keepsake/internal/sorting"
)

// Names instead of links to people (v0.99.14). Second Life writes
// secondlife:///app/agent/<id>/about where the viewer showed a name, in
// relayed nearby chat and in objects' messages (see package agentlink).
//
// lines.text and the word index hold such a line as it is shown, with the
// name in it, so everything that reads, finds, marks or exports lines works
// on the name without knowing about links. linked keeps the line's text as
// it was archived, to write it again when a name is learnt, given or
// undone. The archive is never changed: the original log view reads it.
//
// A name comes from one of two places:
//
//   - Second Life's own teleport offer lines in a person's IM log, sent or
//     received: the link in them is that person, whose name is the log's.
//     The newest offer counts, should a person have changed names. No other
//     line teaches a name: anyone can type a link, and an object can say
//     anything.
//   - The user, by "Who is this?" (SetAgentNames). Their answer always wins.
const agentSchema = `
-- Lines with a link to a person: the text as archived, the ids shown as
-- "name not saved" (with spaces between), and for a teleport offer in an IM
-- log the id of the person whose log it is.
CREATE TABLE linked(
  line INTEGER PRIMARY KEY, raw TEXT NOT NULL, noname TEXT NOT NULL, offer TEXT NOT NULL
);
CREATE INDEX linked_offer ON linked(offer) WHERE offer <> '';
CREATE TABLE agent_lines(agent TEXT NOT NULL, line INTEGER NOT NULL, PRIMARY KEY(agent, line)) WITHOUT ROWID;
CREATE INDEX agent_lines_line ON agent_lines(line);
-- The names lines.text shows now.
CREATE TABLE agents(id TEXT PRIMARY KEY, name TEXT NOT NULL) WITHOUT ROWID;
`

type agentNames struct {
	// write is held by whoever changes the lines: a Sync, or NameAgents.
	// It guards shown, stale and offers.
	write sync.Mutex
	shown map[string]string // the agents table; nil until read
	stale bool              // lines with links came in since the names were worked out
	// offers counts the teleport offers read for names, for SyncTook.
	offers int

	mu    sync.Mutex // guards given and ask
	given map[string]string
	ask   bool // given changed since the names were worked out
}

func (a *agentNames) forget() {
	a.write.Lock()
	a.shown, a.stale = nil, true
	a.write.Unlock()
}

// SetAgentNames tells the index the names the user gave, by agent id. The
// lines follow with the next NameAgents or Sync.
func (ix *Index) SetAgentNames(given map[string]string) {
	a := &ix.agents
	a.mu.Lock()
	defer a.mu.Unlock()
	if !maps.Equal(a.given, given) {
		a.given, a.ask = maps.Clone(given), true
	}
}

// nameWait is how long NameAgents waits for a running Sync before leaving
// the work to it.
const nameWait = 2 * time.Second

// NameAgents brings the lines up to date with the names given, now. done
// is false when a Sync is running: it does it when it ends.
func (ix *Index) NameAgents() (done bool, err error) {
	a := &ix.agents
	for end := time.Now().Add(nameWait); !a.write.TryLock(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			return false, nil
		}
	}
	defer a.write.Unlock()
	n, err := ix.nameAgents()
	if n > 0 {
		ix.settled()
	}
	return err == nil, err
}

// NamesWaiting reports whether names were given that the lines do not show
// yet, because a Sync is running.
func (ix *Index) NamesWaiting() bool {
	ix.agents.mu.Lock()
	defer ix.agents.mu.Unlock()
	return ix.agents.ask
}

// LinkedLines returns those of the lines with these ids that link to a
// person, in no order.
func (ix *Index) LinkedLines(ctx context.Context, ids []int64) ([]Line, error) {
	out := []Line{}
	for len(ids) > 0 {
		n := min(len(ids), 500)
		args := make([]any, n)
		for i, id := range ids[:n] {
			args[i] = id
		}
		ids = ids[n:]
		rows, err := ix.db.QueryContext(ctx, `SELECT `+lineCols+` FROM `+lineFrom+` WHERE l.id IN (SELECT line FROM linked WHERE line IN (`+marks(n)+`))`, args...)
		if err != nil {
			return nil, err
		}
		lines, err := scanLines(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, lines...)
	}
	return out, nil
}

// loadAgents reads the names the lines show now. write must be held.
func (ix *Index) loadAgents() error {
	a := &ix.agents
	if a.shown != nil {
		return nil
	}
	shown := map[string]string{}
	err := eachRow(ix.db, func(id, name string) { shown[id] = name }, `SELECT id, name FROM agents`)
	if err != nil {
		return err
	}
	// Worked out once after opening, in case the last run was cut short.
	a.shown, a.stale = shown, true
	return nil
}

// eachRow calls f with the two texts of every row of a query.
func eachRow(q interface {
	Query(string, ...any) (*sql.Rows, error)
}, f func(a, b string), query string, args ...any) error {
	rows, err := q.Query(query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var a, b string
		if err := rows.Scan(&a, &b); err != nil {
			return err
		}
		f(a, b)
	}
	return rows.Err()
}

// linkedLine is what linked and agent_lines keep for one line.
type linkedLine struct {
	raw, noName, offer string
}

func (l *linkedLine) save(s *inserts, line int64) error {
	if _, err := s.linked.Exec(line, l.raw, l.noName, l.offer); err != nil {
		return err
	}
	for _, id := range agentlink.IDs(l.raw) {
		if _, err := s.link.Exec(line, id); err != nil {
			return err
		}
	}
	return nil
}

// shownText is a record's text as it is shown and searched, and what to
// keep for it if it links to a person (else nil).
func (ix *Index) shownText(r archive.Record) (string, *linkedLine) {
	if !agentlink.Has(r.Text) {
		return r.Text, nil
	}
	text, unknown := agentlink.Show(r.Text, ix.agents.shown)
	l := &linkedLine{raw: r.Text, noName: strings.Join(unknown, " ")}
	// Second Life's own notices may land in a log of its own name too; that
	// is nobody's IM log.
	if r.ChatType == string(parser.TypeIM) && r.Kind == string(parser.KindSystem) && r.Speaker == secondLife && r.Chat != secondLife {
		l.offer, _ = agentlink.Offer(r.Text)
	}
	return text, l
}

// secondLife is who the viewer says writes its own notices.
const secondLife = "Second Life"

// nameAgents works out every name again and rewrites the lines whose names
// changed. It reports how many. write must be held.
func (ix *Index) nameAgents() (int, error) {
	a := &ix.agents
	if err := ix.loadAgents(); err != nil {
		return 0, err
	}
	a.mu.Lock()
	given, ask := a.given, a.ask
	a.ask = false
	a.mu.Unlock()
	if !ask && !a.stale {
		return 0, nil
	}
	n, err := ix.rewriteNames(given)
	if err != nil {
		a.mu.Lock()
		a.ask = true // try again next time
		a.mu.Unlock()
		return 0, err
	}
	a.stale = false
	return n, nil
}

// offersQuery gives every teleport offer, oldest first. CROSS JOIN makes
// SQLite start at the offers and look up their lines. Left to choose, it
// went through every line of the index in time order and looked each one up
// among the links, to save sorting a few offers: with millions of lines that
// took many seconds at the first check after opening, and again at every
// check that found a line with a link (v1.2.8).
const offersQuery = `SELECT k.offer, c.name FROM linked k CROSS JOIN lines l ON l.id = k.line CROSS JOIN chats c ON c.id = l.conv
	WHERE k.offer <> '' ORDER BY l.sortkey, l.id`

func (ix *Index) rewriteNames(given map[string]string) (int, error) {
	want := map[string]string{}
	plain := sorting.NewEngine(nil, nil)
	err := eachRow(ix.db, func(id, chat string) {
		ix.agents.offers++
		// Without the endings sync programs add to a copy of a log.
		if name := plain.Apply(string(parser.TypeIM), chat).Clean; name != "" {
			want[id] = name // oldest first, so the newest stays
		}
	}, offersQuery)
	if err != nil {
		return 0, err
	}
	for id, name := range given {
		if id, name = agentlink.ID(id), strings.Join(strings.Fields(name), " "); id != "" && name != "" {
			want[id] = name
		}
	}
	shown := ix.agents.shown
	var changed []string
	for id, name := range want {
		if shown[id] != name {
			changed = append(changed, id)
		}
	}
	for id := range shown {
		if want[id] == "" {
			changed = append(changed, id)
		}
	}
	if len(changed) == 0 {
		return 0, nil
	}

	tx, err := ix.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	type line struct {
		id        int64
		raw, text string
	}
	lines := map[int64]line{}
	for _, id := range changed {
		if want[id] == "" {
			_, err = tx.Exec(`DELETE FROM agents WHERE id = ?`, id)
		} else {
			_, err = tx.Exec(`INSERT OR REPLACE INTO agents (id, name) VALUES (?, ?)`, id, want[id])
		}
		if err != nil {
			return 0, err
		}
		rows, err := tx.Query(`SELECT l.id, k.raw, l.text FROM agent_lines a JOIN linked k ON k.line = a.line JOIN lines l ON l.id = a.line
			WHERE a.agent = ?`, id)
		if err != nil {
			return 0, err
		}
		for rows.Next() {
			var l line
			if err := rows.Scan(&l.id, &l.raw, &l.text); err != nil {
				rows.Close()
				return 0, err
			}
			lines[l.id] = l
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return 0, err
		}
	}
	var ftsDelete, ftsInsert, setText, setNoName *sql.Stmt
	for _, p := range []struct {
		stmt **sql.Stmt
		sql  string
	}{
		{&ftsDelete, `INSERT INTO lines_fts(lines_fts, rowid, text) VALUES ('delete', ?, ?)`},
		{&ftsInsert, `INSERT INTO lines_fts(rowid, text) VALUES (?, ?)`},
		{&setText, `UPDATE lines SET text = ? WHERE id = ?`},
		{&setNoName, `UPDATE linked SET noname = ? WHERE line = ?`},
	} {
		if *p.stmt, err = tx.Prepare(p.sql); err != nil {
			return 0, err
		}
	}
	var reworded []int64
	for _, l := range lines {
		text, unknown := agentlink.Show(l.raw, want)
		if text != l.text {
			// The word index must be told exactly what it holds now.
			if _, err := ftsDelete.Exec(l.id, l.text); err != nil {
				return 0, err
			}
			if _, err := setText.Exec(text, l.id); err != nil {
				return 0, err
			}
			if _, err := ftsInsert.Exec(l.id, text); err != nil {
				return 0, err
			}
			reworded = append(reworded, l.id)
		}
		if _, err := setNoName.Exec(strings.Join(unknown, " "), l.id); err != nil {
			return 0, err
		}
	}
	// What a private chat holds goes by the text too (see noticeLine). Noted
	// after the last write to the word index (see countSchema).
	for _, id := range reworded {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO countdirty(conv) SELECT conv FROM lines WHERE id = ?`, id); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	ix.agents.shown = want
	return len(lines), nil
}
