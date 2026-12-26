package index

// Two small questions for Travel's "Also nearby" (v0.24.0), both read
// only, both a range on the lines' time (lines_time, or a conversation's
// own lines_conversation range), never a pass over every line. Nothing
// in the index's tables or files changes for them.

// IMNear is what one private chat (IM) of an avatar holds around a stay:
// its chat key (textnorm.Key of the log's name, as Who.Key) and, of its
// messages and emotes from one time to another, the newest before the
// arrival, the first during the stay and the first after it ("" for
// none), as "YYYY-MM-DD HH:MM[:SS]" in the logs' own clock.
type IMNear struct {
	Key                   string
	Before, During, After string
}

// IMsNear lists the avatar's IM chats with a message or emote from one
// local time to another ("YYYY-MM-DD HH:MM[:SS]", both included), with
// where in it those lines fall against the stay from arrive to leave (a
// line in the arrival's own minute counts as during). Only chat keys and
// times are read, never names of speakers or the text.
func (ix *Index) IMsNear(avatar, from, arrive, leave, to string) ([]IMNear, error) {
	rows, err := ix.db.Query(`SELECT c.chat_key,
		max(CASE WHEN l.sortkey < ? THEN l.sortkey END),
		min(CASE WHEN l.sortkey >= ? AND l.sortkey <= ? THEN l.sortkey END),
		min(CASE WHEN l.sortkey > ? THEN l.sortkey END)
		FROM lines l JOIN chats c ON c.id = l.conv
		WHERE l.conv IN (SELECT DISTINCT conv FROM chats WHERE avatar_key = ? AND type = 'im')
		AND l.sortkey >= ? AND l.sortkey <= ? AND l.time != ''
		AND l.kind IN ('message', 'emote')
		GROUP BY l.conv`, arrive, arrive, leave, leave, key(avatar), from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []IMNear
	for rows.Next() {
		var n IMNear
		var b, d, a *string
		if err := rows.Scan(&n.Key, &b, &d, &a); err != nil {
			return nil, err
		}
		for _, p := range []struct {
			to   *string
			from *string
		}{{&n.Before, b}, {&n.During, d}, {&n.After, a}} {
			if p.from != nil {
				*p.to = *p.from
			}
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// NearbyLines are an avatar's nearby-chat lines from one local time to
// another ("YYYY-MM-DD HH:MM[:SS]", both included), oldest first, at most
// n, and how many there are in all, for Travel's "Show nearby chat"
// (v0.24.0). Lines with no time are left out: they cannot be placed in
// the stay.
func (ix *Index) NearbyLines(avatar, from, to string, n int) ([]Line, int, error) {
	const where = ` WHERE l.conv IN (SELECT DISTINCT conv FROM chats WHERE avatar_key = ? AND type = 'nearby')
		AND l.sortkey >= ? AND l.sortkey <= ? AND l.time != ''`
	var total int
	if err := ix.db.QueryRow(`SELECT count(*) FROM lines l`+where, key(avatar), from, to).Scan(&total); err != nil {
		return nil, 0, err
	}
	if total == 0 || n <= 0 {
		return []Line{}, total, nil
	}
	rows, err := ix.db.Query(`SELECT `+lineCols+` FROM `+lineFrom+where+` ORDER BY `+convOrder+` LIMIT ?`, key(avatar), from, to, n)
	if err != nil {
		return nil, 0, err
	}
	lines, err := scanLines(rows)
	if lines == nil {
		lines = []Line{}
	}
	return lines, total, err
}
