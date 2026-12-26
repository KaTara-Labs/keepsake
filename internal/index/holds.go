package index

import (
	"database/sql"
	"errors"
	"strings"

	"keepsake/internal/sorting"
	"keepsake/internal/textnorm"
)

// What a private chat holds, for the System tab (v0.99.7): whether all of
// it is notices from Second Life or the viewer, and whether anybody ever
// talked with it. It is worked out from the lines, never from the log
// file's name, and kept nowhere but in memory: a person's message arriving
// changes the answer by itself.

// noticeSpeakers are the names notices are written under, folded. The
// parser marks the lines of the first two as notices; the others are how
// some viewers write the same thing.
var noticeSpeakers = []string{"second life", "firestorm", "message from second life", "message from firestorm"}

// A notice line: one written under a notice name, or a viewer's notice
// that names nobody. "Marlow Finch is Online" is about a person, so a chat
// holding only such lines stays with the people. So does "Name (user.name):
// text", a message whose name was too long for the parser (v0.99.8).
var noticeLine = `(s.fold IN ('` + strings.Join(noticeSpeakers, "','") + `') OR
	(l.kind = 'system' AND TRIM(s.fold) = '' AND l.text NOT LIKE '% is online%' AND l.text NOT LIKE '% is offline%'
		AND l.text NOT LIKE '%(%): %'))`

// fillHolds works out what each private chat holds. Looking for one line
// that is not a notice ends at the first one found, which in a chat with a
// person is nearly always the first line, so only the few chats made of
// notices are read to the end.
func (ix *Index) fillHolds(chats []chatTotal, convOf map[int64]int64) error {
	other := `SELECT 1 FROM lines l JOIN speakers s ON s.id = l.speaker JOIN chats c ON c.id = l.chat
		WHERE l.conv = ? AND c.type = 'im' AND NOT ` + noticeLine
	person, err := ix.db.Prepare(other + ` LIMIT 1`)
	if err != nil {
		return err
	}
	defer person.Close()
	answered, err := ix.db.Prepare(other + ` AND s.fold <> ? LIMIT 1`)
	if err != nil {
		return err
	}
	defer answered.Close()
	none := func(st *sql.Stmt, args ...any) (bool, error) {
		var one int
		err := st.QueryRow(args...).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			return true, nil
		}
		return false, err
	}
	for i := range chats {
		c := &chats[i]
		if c.typ != "im" || c.lines == 0 {
			continue
		}
		var err error
		if c.holds.Notices, err = none(person, convOf[c.id]); err != nil {
			return err
		}
		c.holds.OneSided = c.holds.Notices
		// Only names in a notice's shape are asked the second question.
		if !c.holds.Notices && sorting.NoticeShaped(c.name) {
			if c.holds.OneSided, err = none(answered, convOf[c.id], textnorm.Fold(c.name)); err != nil {
				return err
			}
		}
	}
	return nil
}

// holdsOf puts the avatars' chats together: a chat holds only notices when
// it does for every avatar that has it. Avatars turned off do not count. A
// chat with no lines left is not in the map.
func holdsOf(totals []chatTotal, hidden map[string]bool) map[Who]sorting.Holds {
	out := map[Who]sorting.Holds{}
	for _, c := range totals {
		if c.lines == 0 || hidden[c.avatarKey] {
			continue
		}
		w := Who{Type: c.typ, Key: c.key}
		h, ok := out[w]
		if !ok {
			out[w] = c.holds
			continue
		}
		out[w] = sorting.Holds{Notices: h.Notices && c.holds.Notices, OneSided: h.OneSided && c.holds.OneSided}
	}
	return out
}
