package index

import (
	"strings"

	"keepsake/internal/sorting"
)

// What a private chat holds, for the System tab (v0.99.7): whether all of
// it is notices from Second Life or the viewer, and whether anybody ever
// talked with it. It is worked out from the lines, never from the log
// file's name: a person's message arriving changes the answer by itself
// (see counts.go).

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

// notNotice looks for one line of a private chat that is not a notice. That
// ends at the first one found, which in a chat with a person is nearly
// always the first line, so only the few chats made of notices are read to
// the end.
var notNotice = `SELECT 1 FROM lines l JOIN speakers s ON s.id = l.speaker JOIN chats c ON c.id = l.chat
	WHERE l.conv = ? AND c.type = 'im' AND NOT ` + noticeLine

// fillHolds works out what each private chat holds.
func (ix *Index) fillHolds(chats []chatTotal, convOf map[int64]int64) error {
	person, err := ix.db.Prepare(notNotice + ` LIMIT 1`)
	if err != nil {
		return err
	}
	defer person.Close()
	answered, err := ix.db.Prepare(notNotice + ` AND s.fold <> ? LIMIT 1`)
	if err != nil {
		return err
	}
	defer answered.Close()
	for i := range chats {
		c := &chats[i]
		if c.typ != "im" || c.lines == 0 {
			continue
		}
		if c.holds, err = holdsIn(person, answered, convOf[c.id], c.name); err != nil {
			return err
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
