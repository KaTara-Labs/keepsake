package index

import (
	"database/sql"
	"errors"

	"keepsake/internal/textnorm"
)

// key is the exact-match form of a file, chat or avatar name.
func key(s string) string { return textnorm.Key(s) }

// lookups remembers the ids of names already in the chats, speakers and
// files tables, so indexing a line costs no extra queries for names seen
// before. These tables stay small (one row per chat, speaker or file, not
// per line), so holding them in memory is cheap.
//
// While a chunk is being indexed, new names go into a child made by begin.
// commit adds them to the parent once the chunk's transaction is saved; a
// chunk that fails just drops its child.
type lookups struct {
	parent *lookups

	chats    map[[3]string]int64 // avatar, chat, type as written -> id
	convs    map[[2]string]int64 // avatar key, chat key -> conversation id
	speakers map[string]int64    // name as written -> id
	files    map[[2]string]int64 // avatar, file as written -> id
	canons   map[[2]string]int64 // avatar key, file key -> canon id
	canonOf  map[int64]int64     // file id -> canon id

	nextChat, nextSpeaker, nextFile int64
}

func newLookups() *lookups {
	return &lookups{
		chats: map[[3]string]int64{}, convs: map[[2]string]int64{}, speakers: map[string]int64{},
		files: map[[2]string]int64{}, canons: map[[2]string]int64{}, canonOf: map[int64]int64{},
		nextChat: 1, nextSpeaker: 1, nextFile: 1,
	}
}

// loadLookups reads every name already in the index.
func loadLookups(db *sql.DB) (*lookups, error) {
	l := newLookups()
	rows, err := db.Query(`SELECT id, avatar, name, type, conv, avatar_key, chat_key FROM chats ORDER BY id`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, conv int64
		var avatar, name, typ, ak, ck string
		if err := rows.Scan(&id, &avatar, &name, &typ, &conv, &ak, &ck); err != nil {
			rows.Close()
			return nil, err
		}
		l.chats[[3]string{avatar, name, typ}] = id
		l.convs[[2]string{ak, ck}] = conv
		l.nextChat = id + 1
	}
	rows.Close()
	if rows, err = db.Query(`SELECT id, name FROM speakers ORDER BY id`); err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			return nil, err
		}
		l.speakers[name] = id
		l.nextSpeaker = id + 1
	}
	rows.Close()
	if rows, err = db.Query(`SELECT id, avatar, name, canon, avatar_key, file_key FROM files ORDER BY id`); err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, canon int64
		var avatar, name, ak, fk string
		if err := rows.Scan(&id, &avatar, &name, &canon, &ak, &fk); err != nil {
			return nil, err
		}
		l.files[[2]string{avatar, name}] = id
		l.canons[[2]string{ak, fk}] = canon
		l.canonOf[id] = canon
		l.nextFile = id + 1
	}
	return l, rows.Err()
}

// begin starts a child for one chunk's new names.
func (l *lookups) begin() *lookups {
	c := newLookups()
	c.parent = l
	c.nextChat, c.nextSpeaker, c.nextFile = l.nextChat, l.nextSpeaker, l.nextFile
	return c
}

// commit adds a child's names to l, after the child's chunk was saved.
func (l *lookups) commit(c *lookups) {
	for k, v := range c.chats {
		l.chats[k] = v
	}
	for k, v := range c.convs {
		l.convs[k] = v
	}
	for k, v := range c.speakers {
		l.speakers[k] = v
	}
	for k, v := range c.files {
		l.files[k] = v
	}
	for k, v := range c.canons {
		l.canons[k] = v
	}
	for k, v := range c.canonOf {
		l.canonOf[k] = v
	}
	l.nextChat, l.nextSpeaker, l.nextFile = c.nextChat, c.nextSpeaker, c.nextFile
}

// find looks a key up in a child, then its parent.
func find[K comparable](c *lookups, pick func(*lookups) map[K]int64, k K) (int64, bool) {
	for ; c != nil; c = c.parent {
		if v, ok := pick(c)[k]; ok {
			return v, true
		}
	}
	return 0, false
}

// chat returns the ids of a chat as written and of its conversation,
// adding them if they are new.
func (c *lookups) chat(s *inserts, avatar, name, typ string) (id, conv int64, err error) {
	k := [3]string{avatar, name, typ}
	keys := [2]string{key(avatar), key(name)}
	if id, ok := find(c, func(l *lookups) map[[3]string]int64 { return l.chats }, k); ok {
		conv, _ := find(c, func(l *lookups) map[[2]string]int64 { return l.convs }, keys)
		return id, conv, nil
	}
	id = c.nextChat
	conv, ok := find(c, func(l *lookups) map[[2]string]int64 { return l.convs }, keys)
	if !ok {
		conv = id // the first spelling of a conversation names it
	}
	if _, err := s.chat.Exec(id, avatar, name, typ, conv, keys[0], keys[1], textnorm.Fold(avatar), textnorm.Fold(name)); err != nil {
		return 0, 0, err
	}
	c.nextChat++
	c.chats[k], c.convs[keys] = id, conv
	return id, conv, nil
}

// speaker returns the id of a speaker name, adding it if it is new.
func (c *lookups) speaker(s *inserts, name string) (int64, error) {
	if id, ok := find(c, func(l *lookups) map[string]int64 { return l.speakers }, name); ok {
		return id, nil
	}
	id := c.nextSpeaker
	if _, err := s.speaker.Exec(id, name, textnorm.Fold(name)); err != nil {
		return 0, err
	}
	c.nextSpeaker++
	c.speakers[name] = id
	return id, nil
}

// file returns the id of a file as written and its canon id, adding them if
// they are new.
func (c *lookups) file(s *inserts, avatar, name string) (id, canon int64, err error) {
	k := [2]string{avatar, name}
	if id, ok := find(c, func(l *lookups) map[[2]string]int64 { return l.files }, k); ok {
		canon, _ := find(c, func(l *lookups) map[int64]int64 { return l.canonOf }, id)
		return id, canon, nil
	}
	keys := [2]string{key(avatar), key(name)}
	id = c.nextFile
	canon, ok := find(c, func(l *lookups) map[[2]string]int64 { return l.canons }, keys)
	if !ok {
		canon = id // the first spelling of a file names it
	}
	if _, err := s.file.Exec(id, avatar, name, canon, keys[0], keys[1]); err != nil {
		return 0, 0, err
	}
	c.nextFile++
	c.files[k], c.canons[keys], c.canonOf[id] = id, canon, canon
	return id, canon, nil
}

// HasAvatar reports whether the index holds any chat of an avatar (by its
// folder name, case and accents aside): Import chats (v0.20.0) shows an
// avatar it does not know.
func (ix *Index) HasAvatar(avatar string) (bool, error) {
	var n int
	err := ix.db.QueryRow(`SELECT 1 FROM chats WHERE avatar_key = ? LIMIT 1`, key(avatar)).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// AvatarNames lists every avatar the index holds chats of, by folder name
// (one spelling each), turned off or not (v0.24.1, for the user's own
// lines). It reads only the small chats table.
func (ix *Index) AvatarNames() ([]string, error) {
	rows, err := ix.db.Query(`SELECT MIN(avatar) FROM chats GROUP BY avatar_key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
