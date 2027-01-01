package index

import (
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"keepsake/internal/archive"
)

// ErrNotFound means the line asked for is not in the index.
var ErrNotFound = errors.New("line not found")

// Get returns one line by its index ID.
func (ix *Index) Get(id int64) (Line, error) {
	rows, err := ix.db.Query(`SELECT `+lineCols+` FROM `+lineFrom+` WHERE l.id = ?`, id)
	if err != nil {
		return Line{}, err
	}
	ls, err := scanLines(rows)
	if err != nil {
		return Line{}, err
	}
	if len(ls) == 0 {
		return Line{}, ErrNotFound
	}
	return ls[0], nil
}

// Lines in a conversation (one avatar, one chat) are ordered by time, then
// file name and line number, then ID so the order is total. This is the
// order of the original log, and it interleaves lines that only survive in a
// sync copy with the lines around them.
const convOrder = "l.sortkey, f.name, l.line, l.id"
const convOrderDesc = "l.sortkey DESC, f.name DESC, l.line DESC, l.id DESC"

// Neighbors returns up to n lines of the same conversation before (or after)
// the line with this ID, in reading order. more says whether there are
// further lines beyond them.
func (ix *Index) Neighbors(id int64, before bool, n int) (lines []Line, more bool, err error) {
	a, err := ix.Get(id)
	if err != nil {
		return nil, false, err
	}
	// The sortkey bound repeats part of the row comparison so SQLite can
	// read just that stretch of the conversation index.
	cmp, bound, order := ">", ">=", convOrder
	if before {
		cmp, bound, order = "<", "<=", convOrderDesc
	}
	rows, err := ix.db.Query(`SELECT `+lineCols+` FROM `+lineFrom+`
		WHERE l.conv = ? AND l.sortkey `+bound+` ? AND (l.sortkey, f.name, l.line, l.id) `+cmp+` (?, ?, ?, ?)
		ORDER BY `+order+` LIMIT ?`,
		a.conv, a.sortkey, a.sortkey, a.File, a.Line, a.ID, n+1)
	if err != nil {
		return nil, false, err
	}
	if lines, err = scanLines(rows); err != nil {
		return nil, false, err
	}
	if len(lines) > n {
		lines, more = lines[:n], true
	}
	if before {
		for i, j := 0, len(lines)-1; i < j; i, j = i+1, j-1 {
			lines[i], lines[j] = lines[j], lines[i]
		}
	}
	return lines, more, nil
}

// maxDay caps "whole day" so a day of nonstop group chat cannot freeze the
// page; the pane can still load more lines past it.
const maxDay = 5000

// Day returns the whole day of the conversation the line belongs to.
func (ix *Index) Day(id int64) ([]Line, error) {
	a, err := ix.Get(id)
	if err != nil {
		return nil, err
	}
	if a.Day == "" {
		return []Line{a}, nil // no known date: the day is just this line
	}
	// Every line of the day has a sortkey starting with the day, so the
	// range narrows the search; the day test decides. (A month-only day
	// such as "2026-11" also starts the sortkeys of that month's dated
	// lines, which the day test leaves out.)
	rows, err := ix.db.Query(`SELECT `+lineCols+` FROM `+lineFrom+`
		WHERE l.conv = ? AND l.sortkey >= ? AND l.sortkey < ? AND l.day = ? ORDER BY `+convOrder+` LIMIT ?`,
		a.conv, a.Day, a.Day+"\x7f", a.Day, maxDay)
	if err != nil {
		return nil, err
	}
	return scanLines(rows)
}

// Source is one place a line was seen.
type Source struct {
	Avatar string `json:"avatar"`
	File   string `json:"file"`
	Line   int    `json:"line"`
}

// Sources lists every file and line where a line was seen: its own file
// first, then any duplicate copies.
func (ix *Index) Sources(l Line) ([]Source, error) {
	rows, err := ix.db.Query(`SELECT f.avatar, f.name, s.line FROM sources s JOIN files f ON f.id = s.file
		WHERE s.fp = ? ORDER BY f.avatar_key, f.file_key, s.line`, fpBytes(l.FP))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Source{{Avatar: l.Avatar, File: l.File, Line: l.Line}}
	for rows.Next() {
		var s Source
		if err := rows.Scan(&s.Avatar, &s.File, &s.Line); err != nil {
			return nil, err
		}
		if key(s.Avatar) == key(l.Avatar) && key(s.File) == key(l.File) && s.Line == l.Line {
			continue // already listed first
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// RawFile rebuilds a source log file from the archive, in line order. For a
// log that only ever grew, as Firestorm's do, this is the original file byte
// for byte, even after the original is gone. If the file was ever rewritten,
// lines from every version are kept and appear at their line numbers.
//
// The raw bytes are read from the notebooks in dataDir: the index only knows
// which chunk and record hold each line, and each chunk needed is read once.
func (ix *Index) RawFile(dataDir, avatar, file string) (string, error) {
	rows, err := ix.db.Query(`SELECT c.path, l.rec FROM sources s JOIN lines l ON l.fp = s.fp JOIN chunks c ON c.id = l.chunk
		WHERE s.canon = (`+canonOf+`) ORDER BY s.line, l.id`, key(avatar), key(file))
	if err != nil {
		return "", err
	}
	type place struct {
		chunk string
		rec   int
	}
	var order []place
	want := map[string]map[int]string{} // chunk -> record number -> raw
	for rows.Next() {
		var p place
		if err := rows.Scan(&p.chunk, &p.rec); err != nil {
			rows.Close()
			return "", err
		}
		order = append(order, p)
		if want[p.chunk] == nil {
			want[p.chunk] = map[int]string{}
		}
		want[p.chunk][p.rec] = ""
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return "", err
	}
	if len(order) == 0 {
		return "", ErrNotFound
	}
	for path, recs := range want {
		n := -1
		err := archive.ReadChunk(dataDir, archive.Chunk{Path: path}, func(r archive.Record) error {
			n++
			if _, ok := recs[n]; ok {
				recs[n] = r.Raw
			}
			return nil
		})
		if err != nil {
			return "", fmt.Errorf("the archive could not be read: %w", err)
		}
	}
	var b strings.Builder
	for _, p := range order {
		b.WriteString(want[p.chunk][p.rec])
	}
	return b.String(), nil
}

// Avatar is one avatar in the archive with its line count.
type Avatar struct {
	Name  string `json:"name"`
	Lines int    `json:"lines"`
}

// Stats describes what the index holds.
type Stats struct {
	Lines   int      `json:"lines"`
	Chats   int      `json:"chats"`
	Avatars []Avatar `json:"avatars"`
}

// statsEvery limits how often Stats counts again while lines are being
// added; the status line asks several times a second.
const statsEvery = time.Second

// Stats counts lines, chats and avatars. The counts are remembered until the
// index changes, and recounted at most once a second while it does.
func (ix *Index) Stats() (Stats, error) {
	ix.statsMu.Lock()
	defer ix.statsMu.Unlock()
	if ix.stats != nil && (!ix.dirty || time.Since(ix.statsAt) < statsEvery) {
		return *ix.stats, nil
	}
	c, ok, err := ix.loadCounts()
	if err != nil {
		return Stats{}, err
	}
	s := c.stats()
	if !ok {
		if s, err = ix.countStats(); err != nil {
			return s, err
		}
	}
	ix.stats, ix.statsAt, ix.dirty = &s, time.Now(), false
	return s, nil
}

// countStats is Stats counted from every line, for an index whose counts
// were never written down (see counts.go).
func (ix *Index) countStats() (Stats, error) {
	var s Stats
	if err := ix.db.QueryRow(`SELECT COUNT(*), COUNT(DISTINCT conv) FROM lines`).Scan(&s.Lines, &s.Chats); err != nil {
		return s, err
	}
	// Count per chat first (the lines table is large, chats is small), then
	// add the chats up per avatar.
	rows, err := ix.db.Query(`SELECT MIN(c.avatar), SUM(n.lines) FROM (SELECT chat, COUNT(*) AS lines FROM lines GROUP BY chat) n
		JOIN chats c ON c.id = n.chat GROUP BY c.avatar_key ORDER BY c.avatar_key`)
	if err != nil {
		return s, err
	}
	defer rows.Close()
	for rows.Next() {
		var a Avatar
		if err := rows.Scan(&a.Name, &a.Lines); err != nil {
			return s, err
		}
		s.Avatars = append(s.Avatars, a)
	}
	return s, rows.Err()
}

// gens numbers the changes of every index this program opens. No two share
// a number, so an answer kept for one index is never taken for another's,
// such as the new one after Delete search index.
var gens atomic.Int64

// The counts kept in memory (Stats, chatTotals, confSpeakers, talk and what
// the app keeps by Gen) hold until one of these three is called. Whatever
// writes to the lines or the talk rows must call one; a check for new chats
// that wrote nothing calls none (v1.2.5).

// changed notes that lines were added, so Stats counts again (at most once
// a second while lines keep arriving). settled must follow.
func (ix *Index) changed() {
	ix.statsMu.Lock()
	ix.dirty = true
	ix.gen = gens.Add(1)
	ix.statsMu.Unlock()
}

// settled notes that a change has finished, so the next Stats recounts at
// once. This keeps a finished update's status exact.
func (ix *Index) settled() {
	ix.statsMu.Lock()
	ix.dirty, ix.statsAt = true, time.Time{}
	ix.gen = gens.Add(1)
	ix.settledGen = ix.gen
	ix.statsMu.Unlock()
}

// Forget drops what was counted per chat, for a change the user made that
// writes nothing here: a row moved, merged or renamed, an avatar turned on
// or off or named. Stats stays: it counts the lines and chats there are,
// whoever's they are and wherever they are listed.
func (ix *Index) Forget() {
	ix.statsMu.Lock()
	ix.gen = gens.Add(1)
	ix.settledGen = ix.gen
	ix.statsMu.Unlock()
}
