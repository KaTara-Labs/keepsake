package index

import (
	"database/sql"
	"maps"
	"slices"
	"strings"
	"sync"
	"unicode"

	"keepsake/internal/parser"
	"keepsake/internal/sorting"
	"keepsake/internal/textnorm"
)

// The names people showed (v1.2.9): every "Display Name (user.name)" a chat
// has, with its oldest and newest line, kept in the index so a friend's
// names over time are known without reading the chats again.
//
// A name belongs to the user name in its brackets, which is the account and
// never changes, and to nothing else: two people with the same display name
// stay two people, and a name without brackets is nobody's. Only the log's
// own words are kept, so all of it can be made again at any time.
//
// applyChunk adds the names of its lines; a chat whose lines changed in
// another way is in namedirty and is read again at the end of the Sync. So an
// index made by this reader always has them all, and the reader's number on
// it (see made.go) is the only thing that says so.
//
// v1.2.9 kept a number of its own for this table (meta's "names", with the
// table namestrange). It only matters in an older index that Not now kept:
// see keptNames.
const namesSchema = `
CREATE TABLE IF NOT EXISTS shownnames(conv INTEGER NOT NULL, name TEXT NOT NULL,
  first TEXT NOT NULL, last TEXT NOT NULL, line INTEGER NOT NULL, PRIMARY KEY(conv, name)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS namedirty(conv INTEGER PRIMARY KEY);
CREATE TRIGGER IF NOT EXISTS lines_names AFTER UPDATE OF conv, speaker, day, time, kind ON lines BEGIN
  INSERT OR IGNORE INTO namedirty(conv) VALUES (old.conv);
  INSERT OR IGNORE INTO namedirty(conv) VALUES (new.conv);
END;
`

// keptNames is the state of these names in an index an older reader made.
type keptNames int

const (
	namesWhole   keptNames = iota // made by this reader, or not looked at yet
	namesFrom129                  // made by v1.2.9: whole, with the long names still in its lines' text
	namesMissing                  // from before v1.2.9: friends are found by their names, without dates
)

// lookAtNames says which, for an older index.
func lookAtNames(db querier) (keptNames, error) {
	n, err := metaNumber(db, "names")
	if err != nil || n != 1 {
		return namesMissing, err
	}
	// Chunks that a version before v1.2.9 added meanwhile.
	rows, err := db.Query(`SELECT 1 FROM namestrange LIMIT 1`)
	if err != nil {
		return namesMissing, err
	}
	defer rows.Close()
	if rows.Next() {
		return namesMissing, nil
	}
	return namesFrom129, rows.Err()
}

// longNameLine is true for the lines of an index v1.2.9 made that may start
// with a name its reader took for part of the text. That index has a small
// index of its own on them, lines_longname.
const longNameLine = `kind = 'system' AND text GLOB '*):*'`

// bracketed is a speaker's name as it is kept, "Display Name (user.name)",
// or "" when it does not show both.
func bracketed(speaker string) string {
	display, user := SplitSpeaker(speaker)
	if user == "" || !visible(display) {
		return ""
	}
	return display + " (" + user + ")"
}

// longName is the name such a line starts with, by the one rule there is
// (parser.Read). Only an index that Not now kept is asked; in any other the
// line has its speaker.
func longName(text string) string {
	who, kind, _ := parser.Read("", parser.TypeIM, "", parser.KindSystem, text)
	if kind != parser.KindMessage {
		return ""
	}
	return bracketed(who)
}

// span is when one name was seen in one chat.
type span struct {
	first, last string // the oldest dated sortkey ("" for none) and the newest sortkey
	line        int64  // the newest line id, which decides between two names of the same minute
}

func (s *span) add(first, last string, line int64) {
	if first != "" && (s.first == "" || first < s.first) {
		s.first = first
	}
	s.last, s.line = max(s.last, last), max(s.line, line)
}

// datedKey is a sortkey if it has a date, else "" (as firstLast).
func datedKey(k string) string {
	if k < "0001" {
		return ""
	}
	return k
}

// nameSeen is a name in a chat.
type nameSeen struct {
	conv int64
	name string
}

// chunkNames gathers the names of one chunk's new lines.
type chunkNames struct {
	speakers map[string]string // bracketed of each speaker met
	seen     map[nameSeen]*span
}

// lineName is the name a line shows, as it is kept; "" for none.
func lineName(speaker, kind string) string {
	if kind == "system" {
		return ""
	}
	return bracketed(speaker)
}

func (c *chunkNames) line(id, conv int64, speaker, kind, day, clock string) {
	if kind == "system" {
		return
	}
	name, ok := c.speakers[speaker]
	if !ok {
		if c.speakers == nil {
			c.speakers = map[string]string{}
		}
		name = bracketed(speaker)
		c.speakers[speaker] = name
	}
	if name == "" {
		return
	}
	k := nameSeen{conv, name}
	s := c.seen[k]
	if s == nil {
		s = &span{}
		if c.seen == nil {
			c.seen = map[nameSeen]*span{}
		}
		c.seen[k] = s
	}
	at := sortKey(day, clock)
	s.add(datedKey(at), at, id)
}

// save adds them to the table, in the chunk's transaction. An index v1.2.9
// made is told that the chunk's names are in, in the way it knows.
func (c *chunkNames) save(tx *sql.Tx, chunk int64, kept keptNames) error {
	if err := putNames(tx, c.seen); err != nil || kept != namesFrom129 {
		return err
	}
	_, err := tx.Exec(`DELETE FROM namestrange WHERE chunk = ?`, chunk)
	return err
}

func putNames(tx *sql.Tx, seen map[nameSeen]*span) error {
	if len(seen) == 0 {
		return nil
	}
	put, err := tx.Prepare(`INSERT INTO shownnames(conv, name, first, last, line) VALUES (?,?,?,?,?)
		ON CONFLICT DO UPDATE SET last = MAX(last, excluded.last), line = MAX(line, excluded.line),
		first = CASE WHEN first = '' OR (excluded.first <> '' AND excluded.first < first) THEN excluded.first ELSE first END`)
	if err != nil {
		return err
	}
	defer put.Close()
	for k, s := range seen {
		if _, err := put.Exec(k.conv, k.name, s.first, s.last, s.line); err != nil {
			return err
		}
	}
	return nil
}

// refreshNames reads the names of the chats in namedirty again. Whoever
// calls it holds agents.write. It reports whether it wrote any.
func (ix *Index) refreshNames() (bool, error) {
	tx, err := ix.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT conv FROM namedirty ORDER BY conv`)
	if err != nil {
		return false, err
	}
	var dirty []int64
	for rows.Next() {
		var c int64
		if err := rows.Scan(&c); err != nil {
			rows.Close()
			return false, err
		}
		dirty = append(dirty, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(dirty) == 0 {
		return false, err
	}
	speakers, err := bracketSpeakers(tx)
	if err != nil {
		return false, err
	}
	seen := map[nameSeen]*span{}
	for _, conv := range dirty {
		if _, err := tx.Exec(`DELETE FROM shownnames WHERE conv = ?`, conv); err != nil {
			return false, err
		}
		if err := readNames(tx, ix.keptNames, speakers, seen, conv); err != nil {
			return false, err
		}
	}
	if err := putNames(tx, seen); err != nil {
		return false, err
	}
	if _, err := tx.Exec(`DELETE FROM namedirty`); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// bracketSpeakers are the speakers whose name shows a display name and a
// user name, by id.
func bracketSpeakers(q querier) (map[int64]string, error) {
	rows, err := q.Query(`SELECT id, name FROM speakers WHERE name LIKE '%(%)%'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		if name = bracketed(name); name != "" {
			out[id] = name
		}
	}
	return out, rows.Err()
}

// readNames gathers the names of a conversation's lines.
func readNames(tx *sql.Tx, kept keptNames, speakers map[int64]string, seen map[nameSeen]*span, conv int64) error {
	add := func(k nameSeen, first, last string, line int64) {
		if seen[k] == nil {
			seen[k] = &span{}
		}
		seen[k].add(first, last, line)
	}
	if len(speakers) > 0 { // most old archives have none, and need no look at the lines
		rows, err := tx.Query(`SELECT conv, speaker, `+firstLast[len("COUNT(*), "):]+`, MAX(id) FROM lines
			WHERE conv = ? AND kind <> 'system' GROUP BY conv, speaker`, conv)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var conv, speaker, line int64
			var first, last string
			if err := rows.Scan(&conv, &speaker, &first, &last, &line); err != nil {
				return err
			}
			if name := speakers[speaker]; name != "" {
				add(nameSeen{conv, name}, first, last, line)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	if kept != namesFrom129 {
		return nil
	}
	rows, err := tx.Query(`SELECT id, conv, sortkey, text FROM lines WHERE conv = ? AND `+longNameLine+`
		AND speaker = (SELECT id FROM speakers WHERE name = '')`, conv)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, conv int64
		var at, text string
		if err := rows.Scan(&id, &conv, &at, &text); err != nil {
			return err
		}
		if name := longName(text); name != "" {
			add(nameSeen{conv, name}, datedKey(at), at, id)
		}
	}
	return rows.Err()
}

// shownNames holds the table in memory, by the FriendKey of the account,
// until the index changes.
type shownNames struct {
	mu    sync.Mutex
	gen   int64
	ready bool // from the table: the names have dates
	by    map[string][]seenName

	// What the names read so far are made of; names are few and come back
	// after every change.
	parts map[string]nameParts
}

type nameParts struct{ display, user, account string }

// seenName is one name of an account as one avatar's chats show it.
type seenName struct {
	nameParts
	avatar string // the avatar's key; "" when it is not known
	span
}

// readShown brings the names up to date and returns them. ix.shown.mu must
// be held.
func (ix *Index) readShown() (*shownNames, error) {
	s, gen := &ix.shown, ix.Gen()
	if s.by != nil && s.gen == gen {
		return s, nil
	}
	// In an index from before v1.2.9 friends are found by their names, but
	// it is not known when those were seen or whose chat it was.
	ready := ix.keptNames != namesMissing
	query := `SELECT c.avatar_key, n.name, MIN(IIF(n.first = '', NULL, n.first)), MAX(n.last), MAX(n.line)
		FROM shownnames n JOIN chats c ON c.id = n.conv GROUP BY c.avatar_key, n.name`
	if !ready {
		query = `SELECT '', name, NULL, '', id FROM speakers WHERE name LIKE '%(%)%'`
	}
	rows, err := ix.db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	by, parts := map[string][]seenName{}, map[string]nameParts{}
	for rows.Next() {
		var avatar, name string
		var first sql.NullString
		var n seenName
		if err := rows.Scan(&avatar, &name, &first, &n.last, &n.line); err != nil {
			return nil, err
		}
		p, ok := parts[name]
		if !ok {
			if p, ok = s.parts[name]; !ok && bracketed(name) != "" {
				p.display, p.user = SplitSpeaker(name)
				p.account = FriendKey(p.user)
			}
			parts[name] = p
		}
		if p.account == "" {
			continue
		}
		n.nameParts, n.avatar, n.first = p, avatar, first.String
		by[p.account] = append(by[p.account], n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	s.gen, s.ready, s.by, s.parts = gen, ready, by, parts
	return s, nil
}

// KnownName is one display name of an account, with when it was seen.
type KnownName struct {
	Name  string `json:"name"`  // the display name, which anyone can choose
	User  string `json:"user"`  // the user name in the brackets, as written
	First string `json:"first"` // the oldest day with it ("" when no line has a date)
	Last  string `json:"last"`  // the newest

	at span
}

// accountKeys are the FriendKeys of the accounts behind a private chat: the
// log's name, and that name without the tail a copy of a file gets.
func accountKeys(w Who) []string {
	if w.Type != "im" {
		return nil
	}
	a, b := FriendKey(w.Key), FriendKey(plainEngine().Apply(w.Type, w.Key).Clean)
	switch {
	case a == "" || a == b:
		a, b = b, ""
	}
	out := make([]string, 0, 2)
	for _, k := range []string{a, b} {
		if k != "" {
			out = append(out, k)
		}
	}
	return out
}

// Accounts are the FriendKeys of the accounts behind the private chats in
// w, each once.
func Accounts(w Pick) []string {
	var out []string
	for _, x := range w {
		for _, k := range accountKeys(x) {
			if !slices.Contains(out, k) {
				out = append(out, k)
			}
		}
	}
	return out
}

// plainEngine is the built-in rules alone.
var plainEngine = sync.OnceValue(func() sorting.Engine { return sorting.NewEngine(nil, nil) })

// KnownNames are the display names the accounts behind the private chats w
// have shown, the newest first, in the chats of avatar ("" for every one)
// and of none of the hidden avatars. A name counts only if the user name in
// its brackets is the name of one of the logs, so it is never a guess, and
// never if it is the name of the avatar whose chat it is, so it is never
// the user's own.
func (ix *Index) KnownNames(w Pick, avatar string, hidden []string) ([]KnownName, error) {
	s := &ix.shown
	s.mu.Lock()
	defer s.mu.Unlock()
	s, err := ix.readShown()
	if err != nil || !s.ready {
		return nil, err
	}
	return s.known(Accounts(w), key(avatar), keySet(hidden)), nil
}

func (s *shownNames) known(accounts []string, avatar string, hidden map[string]bool) []KnownName {
	var out []KnownName
	for _, account := range accounts {
		from := len(out)
		for _, n := range s.by[account] {
			if avatar != "" && n.avatar != avatar || hidden[n.avatar] || n.avatar != "" && FriendKey(n.avatar) == account {
				continue
			}
			i := slices.IndexFunc(out[from:], func(k KnownName) bool { return k.Name == n.display })
			if i < 0 {
				out = append(out, KnownName{Name: n.display, User: n.user, at: n.span})
				continue
			}
			k := &out[from+i]
			if newer(n.span, k.at) {
				k.User = n.user
			}
			k.at.add(n.first, n.last, n.line)
		}
	}
	slices.SortFunc(out, func(a, b KnownName) int {
		switch {
		case newer(a.at, b.at):
			return -1
		case newer(b.at, a.at):
			return 1
		}
		return strings.Compare(a.Name+"\x00"+a.User, b.Name+"\x00"+b.User)
	})
	for i := range out {
		out[i].First, out[i].Last = dayOf(out[i].at.first), dayOf(datedKey(out[i].at.last))
	}
	return out
}

// latestNames gives, for the log names of one friend (as NameKey), the
// newest display name that KnownNames has for them.
func (ix *Index) latestNames(avatar string, hidden map[string]bool) (func(nameKeys ...string) KnownName, error) {
	s := &ix.shown
	s.mu.Lock()
	defer s.mu.Unlock()
	s, err := ix.readShown()
	if err != nil {
		return nil, err
	}
	// The map is never changed once it is made (see readShown).
	now := shownNames{by: s.by}
	if !s.ready {
		now.by = nil
	}
	avatar = key(avatar)
	return func(nameKeys ...string) KnownName {
		var accounts []string
		for _, n := range nameKeys {
			if k := friendKeyOf(n); now.by[k] != nil && !slices.Contains(accounts, k) {
				accounts = append(accounts, k)
			}
		}
		if known := now.known(accounts, avatar, hidden); len(known) > 0 {
			return known[0]
		}
		return KnownName{}
	}, nil
}

// titleFold is the form a display name is sorted on: typed plainly, without
// the decoration in front of it, so "~ Zoë ~" is under Z.
func titleFold(name string) string {
	plain := textnorm.Plain(name)
	if t := strings.TrimLeftFunc(plain, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }); t != "" {
		return t
	}
	return plain
}

func newer(a, b span) bool {
	if a.last != b.last {
		return a.last > b.last
	}
	return a.line > b.line
}

// ShownNames returns the same names, of every avatar, for finding a friend
// by any of them: as written, "Display Name (user.name)", newest first. It
// has them before the first Sync too.
func (ix *Index) ShownNames(w Pick) ([]string, error) {
	s := &ix.shown
	s.mu.Lock()
	defer s.mu.Unlock()
	s, err := ix.readShown()
	if err != nil {
		return nil, err
	}
	var found []seenName
	for _, k := range Accounts(w) {
		found = append(found, s.by[k]...)
	}
	slices.SortStableFunc(found, func(a, b seenName) int {
		switch {
		case newer(a.span, b.span):
			return -1
		case newer(b.span, a.span):
			return 1
		}
		return 0
	})
	var out []string
	for _, n := range found {
		if t := n.display + " (" + n.user + ")"; !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out, nil
}

// SharedName reports whether a name without brackets is also the display
// name of an account other than the one it would be the name of, so a line
// that shows only that name may be by either.
func (ix *Index) SharedName(name string) (bool, error) {
	s := &ix.shown
	s.mu.Lock()
	defer s.mu.Unlock()
	s, err := ix.readShown()
	if err != nil {
		return false, err
	}
	account, form := FriendKey(name), textnorm.Key(strings.TrimSpace(name))
	for _, k := range slices.Sorted(maps.Keys(s.by)) {
		for _, n := range s.by[k] {
			if k != account && textnorm.Key(n.display) == form {
				return true, nil
			}
		}
	}
	return false, nil
}
