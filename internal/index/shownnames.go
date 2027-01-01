package index

import (
	"strings"
	"sync"

	"keepsake/internal/sorting"
	"keepsake/internal/textnorm"
)

// ShownName is a friend's name as some message shows it, "Display Name
// (user.name)", for finding a friend by it (v0.99.9).
type ShownName struct {
	Text string // as written
	Fold string // textnorm.Fold of it
}

// shownNames remembers every such name in the index, by the friend's
// FriendKey. Names are only ever added, so each look reads just the
// speakers and lines that came since the last one.
type shownNames struct {
	mu      sync.Mutex
	speaker int64 // the newest speaker id read
	line    int64 // the newest line id read
	m       map[string][]ShownName
	have    map[string]bool // Text of each, so none is kept twice
}

func (s *shownNames) add(name string) {
	display, user := SplitSpeaker(name)
	if user == "" || !visible(display) {
		return
	}
	n := ShownName{Text: display + " (" + user + ")"}
	if s.have[n.Text] {
		return
	}
	s.have[n.Text] = true
	n.Fold = textnorm.Fold(n.Text)
	k := FriendKey(user)
	s.m[k] = append(s.m[k], n)
}

// ShownNames returns the names the messages show for the friends in the
// chats w: the display names of whoever has the user name one of the logs
// is named after. FriendName picks the newest for a chat's title; this is
// all of them, so a friend is found by an earlier one too.
func (ix *Index) ShownNames(w Pick) ([]ShownName, error) {
	s := &ix.shown
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ix.readShown(); err != nil {
		return nil, err
	}
	plain := sorting.NewEngine(nil, nil)
	seen := map[string]bool{"": true}
	var out []ShownName
	for _, x := range w {
		if x.Type != "im" {
			continue
		}
		for _, n := range []string{x.Key, plain.Apply(x.Type, x.Key).Clean} {
			if k := FriendKey(n); !seen[k] {
				seen[k] = true
				out = append(out, s.m[k]...)
			}
		}
	}
	return out, nil
}

// readShown brings the names up to date. ix.shown.mu must be held.
func (ix *Index) readShown() error {
	s := &ix.shown
	if s.m == nil {
		s.m, s.have = map[string][]ShownName{}, map[string]bool{}
	}
	rows, err := ix.db.Query(`SELECT id, name FROM speakers WHERE id > ? ORDER BY id`, s.speaker)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return err
		}
		s.speaker = id
		s.add(name)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	// A very long name is part of the text (see FriendName): such lines
	// have no speaker, and only a few chats have any.
	var newest int64
	if err := ix.db.QueryRow(`SELECT COALESCE(MAX(id), 0) FROM lines`).Scan(&newest); err != nil {
		return err
	}
	if newest <= s.line {
		return nil
	}
	lines, err := ix.db.Query(`SELECT text FROM lines WHERE id > ? AND id <= ? AND `+longNameLine+`
		AND speaker = (SELECT id FROM speakers WHERE name = '')`, s.line, newest)
	if err != nil {
		return err
	}
	defer lines.Close()
	for lines.Next() {
		var text string
		if err := lines.Scan(&text); err != nil {
			return err
		}
		if i := strings.Index(text, "):"); i > 0 && i < longestShown {
			s.add(text[:i+1])
		}
	}
	if err := lines.Err(); err != nil {
		return err
	}
	s.line = newest
	return nil
}

// longNameLine is true for the lines that may hold such a name. The
// lines_longname index has the same condition.
const longNameLine = `kind = 'system' AND text GLOB '*):*'`

// longestShown is the most bytes of a line's start taken for a name: a
// display name has at most 31 letters, a user name 63, and one fancy
// letter with its marks can take many bytes.
const longestShown = 1024
