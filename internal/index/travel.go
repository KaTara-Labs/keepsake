package index

import (
	"time"
)

// The Travel tab (v0.19.0) asks the index two small things: the nearby
// chat lines that say where a teleport started, and the line nearest to a
// trip's time, for "Chats around then". Both only read.

// Gen is the number of the last change, so a caller can keep an answer
// until the index changes. No two indexes ever share one.
func (ix *Index) Gen() int64 {
	ix.statsMu.Lock()
	defer ix.statsMu.Unlock()
	return ix.gen
}

// TeleportLine is one system line of nearby chat, with its day and time
// as the log wrote them.
type TeleportLine struct {
	Day, Time, Text string
}

// TeleportLines lists an avatar's nearby-chat lines from speaker that
// start with prefix ("Second Life", "Teleport completed from "), oldest
// first. Lines without a time are left out: they cannot be tied to a
// trip.
func (ix *Index) TeleportLines(avatar, speaker, prefix string) ([]TeleportLine, error) {
	rows, err := ix.db.Query(`SELECT l.day, l.time, l.text FROM lines l
		WHERE l.conv IN (SELECT DISTINCT conv FROM chats WHERE avatar_key = ? AND type = 'nearby')
		AND l.speaker IN (SELECT id FROM speakers WHERE name = ?)
		AND l.time != '' AND l.day LIKE '____-__-__'
		AND substr(l.text, 1, ?) = ?
		ORDER BY l.sortkey`, key(avatar), speaker, len(prefix), prefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TeleportLine
	for rows.Next() {
		var t TeleportLine
		if err := rows.Scan(&t.Day, &t.Time, &t.Text); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// NearestLine finds the avatar's chat line (any chat) nearest in time to
// at, read in loc (the logs' times are the computer's local time), if one
// is no further than within. ok is false when there is none: the page
// then says so rather than show a chat from another time.
func (ix *Index) NearestLine(avatar string, at time.Time, loc *time.Location, within time.Duration) (Line, bool, error) {
	if loc == nil {
		loc = time.Local
	}
	k := at.In(loc).Format("2006-01-02 15:04:05")
	const where = ` WHERE l.chat IN (SELECT id FROM chats WHERE avatar_key = ?) AND l.time != '' AND l.day LIKE '____-__-__'`
	var best Line
	var bestGap time.Duration = -1
	for _, q := range []string{
		`SELECT ` + lineCols + ` FROM ` + lineFrom + where + ` AND l.sortkey <= ? ORDER BY l.sortkey DESC, l.id DESC LIMIT 1`,
		`SELECT ` + lineCols + ` FROM ` + lineFrom + where + ` AND l.sortkey >= ? ORDER BY l.sortkey, l.id LIMIT 1`,
	} {
		rows, err := ix.db.Query(q, key(avatar), k)
		if err != nil {
			return Line{}, false, err
		}
		ls, err := scanLines(rows)
		if err != nil {
			return Line{}, false, err
		}
		if len(ls) == 0 {
			continue
		}
		t, ok := lineTime(ls[0], loc)
		if !ok {
			continue
		}
		gap := t.Sub(at)
		if gap < 0 {
			gap = -gap
		}
		if bestGap < 0 || gap < bestGap {
			best, bestGap = ls[0], gap
		}
	}
	if bestGap < 0 || bestGap > within {
		return Line{}, false, nil
	}
	return best, true, nil
}

// lineTime is a line's moment, from its day and time in loc.
func lineTime(l Line, loc *time.Location) (time.Time, bool) {
	layout := "2006-01-02 15:04"
	if len(l.Time) == 8 {
		layout = "2006-01-02 15:04:05"
	}
	t, err := time.ParseInLocation(layout, l.Day+" "+l.Time, loc)
	return t, err == nil
}

// OfferLine is one "Second Life" line of an IM log that mentions a
// teleport (v0.19.1), with its chat's name (the IM file's name: the
// friend) and its day and time as the log wrote them. The caller reads
// what kind of offer it is and keeps nothing of its text.
type OfferLine struct {
	Chat, Day, Time, Text string
}

// OfferLines lists an avatar's IM lines from speaker that hold word,
// oldest first, through the trigram word index so only those lines are
// read. Lines without a full date and a time are left out: they cannot
// be tied to a trip. The chat's name is the conversation's first
// spelling, so one friend is one name.
func (ix *Index) OfferLines(avatar, speaker, word string) ([]OfferLine, error) {
	rows, err := ix.db.Query(`SELECT c.name, l.day, l.time, COALESCE((SELECT raw FROM linked WHERE linked.line = l.id), l.text)
		FROM lines l JOIN chats c ON c.id = l.conv
		WHERE `+ftsMatch+`
		AND c.avatar_key = ? AND c.type = 'im'
		AND l.speaker IN (SELECT id FROM speakers WHERE name = ?)
		AND l.time != '' AND l.day LIKE '____-__-__'
		ORDER BY l.sortkey`, `"`+word+`"`, key(avatar), speaker)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OfferLine
	for rows.Next() {
		var o OfferLine
		if err := rows.Scan(&o.Chat, &o.Day, &o.Time, &o.Text); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// NearbySpeakers counts who spoke (messages and emotes) in an avatar's
// nearby chat from one local time to another ("YYYY-MM-DD HH:MM:SS",
// both included), by speaker name as written. Only names and counts are
// read, never the text.
func (ix *Index) NearbySpeakers(avatar, from, to string) (map[string]int, error) {
	rows, err := ix.db.Query(`SELECT s.name, count(*) FROM lines l JOIN speakers s ON s.id = l.speaker
		WHERE l.conv IN (SELECT DISTINCT conv FROM chats WHERE avatar_key = ? AND type = 'nearby')
		AND l.sortkey >= ? AND l.sortkey <= ? AND l.time != ''
		AND l.kind IN ('message', 'emote')
		GROUP BY s.name`, key(avatar), from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var name string
		var n int
		if err := rows.Scan(&name, &n); err != nil {
			return nil, err
		}
		out[name] += n
	}
	return out, rows.Err()
}

// ReplyTime is when someone other than the avatar first wrote in an IM
// chat (by its name, as OfferLines gives it) after one local time and up
// to another ("YYYY-MM-DD HH:MM[:SS]"; after is left out, to is
// included): its day and time as logged (v0.19.1 amendments 2). Lines
// from "Second Life" (system) and those isSelf says are the avatar's own
// are passed over. Only names and times are read, never the text.
func (ix *Index) ReplyTime(avatar, chat, system, after, to string, isSelf func(string) bool) (day, clock string, ok bool, err error) {
	rows, err := ix.db.Query(`SELECT s.name, l.day, l.time FROM lines l JOIN speakers s ON s.id = l.speaker
		WHERE l.conv IN (SELECT DISTINCT conv FROM chats WHERE avatar_key = ? AND type = 'im' AND name = ?)
		AND l.sortkey > ? AND l.sortkey <= ? AND l.time != ''
		AND l.kind IN ('message', 'emote')
		ORDER BY l.sortkey LIMIT 500`, key(avatar), chat, after, to)
	if err != nil {
		return "", "", false, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name, &day, &clock); err != nil {
			return "", "", false, err
		}
		if name == system || isSelf(name) {
			continue
		}
		return day, clock, true, nil
	}
	return "", "", false, rows.Err()
}
