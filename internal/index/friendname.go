package index

import (
	"regexp"
	"strings"
	"unicode"

	"keepsake/internal/sorting"
)

// FriendName is a friend as the names on the messages show them (v0.99.8):
// "Display Name (user.name)", in its two parts. The zero value means no
// message shows both.
type FriendName struct {
	Name string `json:"name"` // the display name, which anyone can choose
	User string `json:"user"` // the user name in the brackets, as written
}

// bracketName is "Display Name (user.name)", or "(user.name)" alone.
var bracketName = regexp.MustCompile(`(?s)^(.*)\(\s*([^()]+?)\s*\)\s*$`)

// SplitSpeaker takes a speaker's name as a viewer writes it apart. user is
// "" for a name without brackets.
func SplitSpeaker(name string) (display, user string) {
	if m := bracketName.FindStringSubmatch(name); m != nil {
		return strings.TrimSpace(m[1]), m[2]
	}
	return strings.TrimSpace(name), ""
}

// FriendKey is the form in which a user name, a legacy name and an IM log's
// name of one friend are the same: PersonKey without a "Resident" last
// name.
func FriendKey(name string) string {
	k := PersonKey(sorting.NameKey(name))
	if base, ok := strings.CutSuffix(k, " resident"); ok && base != "" {
		k = base
	}
	return k
}

// FriendName finds the friend's display name on their newest message in
// the row w, for the chat's title. A message counts only if the user name
// in its brackets is the name of the log itself, so it is never a guess,
// and never if it is the name of the avatar whose chat it is, so it is
// never the user's own. Nothing is saved.
//
// The parser takes a very long name (fancy letters count up to four times)
// for part of the text, and its answer is part of every archived line's
// fingerprint, so it stays; such a message is read here from its text.
func (ix *Index) FriendName(w Pick, avatar string, hidden []string) (FriendName, error) {
	var ims Pick
	keys := map[string]bool{}
	plain := sorting.NewEngine(nil, nil)
	for _, x := range w {
		if x.Type != "im" {
			continue
		}
		ims = append(ims, x)
		for _, n := range []string{x.Key, plain.Apply(x.Type, x.Key).Clean} {
			if k := FriendKey(n); k != "" {
				keys[k] = true
			}
		}
	}
	if len(keys) == 0 {
		return FriendName{}, nil
	}

	// The speakers with one of those names in brackets.
	var likes, texts []string
	var args []any
	for k := range keys {
		pat := "%("
		for _, word := range strings.Fields(k) {
			pat += likeContains(word)
		}
		likes, texts, args = append(likes, `fold LIKE ? ESCAPE '\'`), append(texts, `l.text LIKE ? ESCAPE '\'`), append(args, pat+")%")
	}
	rows, err := ix.db.Query(`SELECT id, name FROM speakers WHERE `+strings.Join(likes, " OR "), args...)
	if err != nil {
		return FriendName{}, err
	}
	defer rows.Close()
	names := map[int64]FriendName{}
	var marks []string
	var ids []any
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return FriendName{}, err
		}
		display, user := SplitSpeaker(name)
		if user == "" || !keys[FriendKey(user)] || !visible(display) {
			continue
		}
		names[id] = FriendName{Name: display, User: user}
		marks, ids = append(marks, "?"), append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return FriendName{}, err
	}

	cond, cargs := whoScope(ims, avatar)
	cond, cargs = withHidden(cond, cargs, hidden)
	lines, err := ix.db.Query(`SELECT l.speaker, c.avatar, IIF(l.kind = 'message', '', l.text) FROM `+lineFrom+` WHERE `+cond+` AND ((l.kind = 'message' AND l.speaker IN (`+
		strings.Join(marks, ",")+`)) OR (l.kind = 'system' AND s.name = '' AND (`+strings.Join(texts, " OR ")+`))) ORDER BY `+convOrderDesc,
		append(append(append([]any{}, cargs...), ids...), args...)...)
	if err != nil {
		return FriendName{}, err
	}
	defer lines.Close()
	for lines.Next() {
		var id int64
		var own, text string
		if err := lines.Scan(&id, &own, &text); err != nil {
			return FriendName{}, err
		}
		n := names[id]
		if text != "" {
			i := strings.Index(text, "):")
			if i < 0 {
				continue
			}
			n.Name, n.User = SplitSpeaker(text[:i+1])
			if n.User == "" || !keys[FriendKey(n.User)] || !visible(n.Name) {
				continue
			}
		}
		if FriendKey(n.User) != FriendKey(own) {
			return n, nil
		}
	}
	return FriendName{}, lines.Err()
}

// visible says whether a name has anything to see in it: some display
// names are only spaces, marks and invisible characters.
func visible(name string) bool {
	return strings.ContainsFunc(name, func(r rune) bool {
		return unicode.IsGraphic(r) && !unicode.IsSpace(r) && !unicode.IsMark(r) && r != '\u2800' && r != '\u3164' && r != '\uFFA0' && r != '\u115F' && r != '\u1160'
	})
}
