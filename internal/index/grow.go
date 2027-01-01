package index

import (
	"database/sql"
	"maps"
	"slices"
)

// Adding a few lines to a very long chat (v1.2.7).
//
// The talk rows (talk.go) and the counts (counts.go) of a chat are worked
// out from all of its lines. Somebody's closest friend may have hundreds of
// thousands, and every check finds a few more. So where a chunk only adds
// lines to a chat whose numbers are right, the numbers of those lines are
// added to it, in the transaction that adds the lines: both are in, or
// neither is.
//
// Every other change has the chat worked out from its lines, as before: a
// line replaced by a longer version of itself, a chat new or still to be
// worked out, lines without a time (see talkChat), and a chat that holds
// notices only, where a person's line changes what it is.
type growth struct {
	tx     *sql.Tx
	chunk  int64
	checks bool // counts was asked for
	counts bool // the counts can be added to
	chats  map[int64]*grown
}

// grown is what one chat gained.
type grown struct {
	conv         int64
	talk, counts bool // which of the two can be added to
	ids          []int64
}

func newGrowth(tx *sql.Tx, chunk int64) *growth {
	return &growth{tx: tx, chunk: chunk, chats: map[int64]*grown{}}
}

// line notes a line that was just added to a chat. What can't be added to
// goes in touched (chats) and counted (conversations), to be worked out
// again. Nothing was written to the chat's numbers yet, so they still say
// how it was before this chunk.
func (g *growth) line(id, chat, conv int64, im bool, touched, counted map[int64]bool) error {
	c := g.chats[chat]
	if c == nil {
		if !g.checks {
			hold, err := countsHold(g.tx, g.chunk)
			if err != nil {
				return err
			}
			g.checks, g.counts = true, hold
		}
		c = &grown{conv: conv}
		g.chats[chat] = c
		if im {
			if err := g.tx.QueryRow(`SELECT NOT EXISTS (SELECT 1 FROM talkdirty WHERE chat = ?1)
				AND (EXISTS (SELECT 1 FROM talkdays WHERE chat = ?1) OR EXISTS (SELECT 1 FROM talkcover WHERE chat = ?1))
				AND NOT EXISTS (SELECT 1 FROM talkcover WHERE chat = ?1 AND reason = ?2)`, chat, CoverNoStamp).Scan(&c.talk); err != nil {
				return err
			}
			if !c.talk {
				touched[chat] = true
			}
		}
		if g.counts {
			if err := g.tx.QueryRow(`SELECT NOT EXISTS (SELECT 1 FROM countdirty WHERE conv = ?1)
				AND EXISTS (SELECT 1 FROM chatcounts WHERE chat = ?2 AND lines > 0)
				AND NOT EXISTS (SELECT 1 FROM chatcounts WHERE conv = ?1 AND (notices OR onesided))`, conv, chat).Scan(&c.counts); err != nil {
				return err
			}
		}
		if !c.counts {
			counted[conv] = true
		}
	}
	if c.talk || c.counts {
		c.ids = append(c.ids, id)
	}
	return nil
}

// save adds the lines to the numbers of every chat that is not to be worked
// out again, and returns the chats whose talk rows it wrote. It comes after
// the chunk's last write to the word index (see countSchema).
func (g *growth) save(touched, counted map[int64]bool) (talked []int64, err error) {
	for _, chat := range slices.Sorted(maps.Keys(g.chats)) {
		c := g.chats[chat]
		if c.talk && !touched[chat] {
			done, err := talkChat(g.tx, chat, c.ids)
			if err != nil {
				return nil, err
			}
			if done {
				talked = append(talked, chat)
			} else {
				touched[chat] = true
			}
		}
		if c.counts && !counted[c.conv] {
			if err := g.count(chat, c.ids); err != nil {
				return nil, err
			}
		}
	}
	return talked, nil
}

// count adds lines to a chat's count, and to its speakers' in a conference.
func (g *growth) count(chat int64, ids []int64) error {
	var r chatRow
	if err := g.tx.QueryRow(`SELECT type, name FROM chats WHERE id = ?`, chat).Scan(&r.typ, &r.name); err != nil {
		return err
	}
	conf := isConference(r)
	one, err := g.tx.Prepare(`SELECT sortkey, speaker FROM lines WHERE id = ?`)
	if err != nil {
		return err
	}
	defer one.Close()
	first, last := "", ""
	by := map[int64]int{}
	for _, id := range ids {
		var at string
		var speaker int64
		if err := one.QueryRow(id).Scan(&at, &speaker); err != nil {
			return err
		}
		if at >= "0001" && (first == "" || at < first) { // as firstLast
			first = at
		}
		last = max(last, at)
		by[speaker]++
	}
	if _, err := g.tx.Exec(`UPDATE chatcounts SET lines = lines + ?2, last = MAX(last, ?4),
		first = CASE WHEN first = '' OR (?3 <> '' AND ?3 < first) THEN ?3 ELSE first END WHERE chat = ?1`, chat, len(ids), first, last); err != nil {
		return err
	}
	if !conf {
		return nil
	}
	for s, n := range by {
		if _, err := g.tx.Exec(`INSERT INTO confcounts VALUES (?,?,?) ON CONFLICT DO UPDATE SET lines = lines + excluded.lines`, chat, s, n); err != nil {
			return err
		}
	}
	return nil
}
