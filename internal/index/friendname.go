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
func FriendKey(name string) string { return friendKeyOf(sorting.NameKey(name)) }

// friendKeyOf is FriendKey of a name whose NameKey is known.
func friendKeyOf(nameKey string) string {
	k := PersonKey(nameKey)
	if base, ok := strings.CutSuffix(k, " resident"); ok && base != "" {
		k = base
	}
	return k
}

// FriendName is the newest of the friend's display names in the row w (see
// KnownNames), for the chat's title.
func (ix *Index) FriendName(w Pick, avatar string, hidden []string) (FriendName, error) {
	known, err := ix.KnownNames(w, avatar, hidden)
	if err != nil || len(known) == 0 {
		return FriendName{}, err
	}
	return FriendName{Name: known[0].Name, User: known[0].User}, nil
}

// visible says whether a name has anything to see in it: some display
// names are only spaces, marks and invisible characters.
func visible(name string) bool {
	return strings.ContainsFunc(name, func(r rune) bool {
		return unicode.IsGraphic(r) && !unicode.IsSpace(r) && !unicode.IsMark(r) && r != '\u2800' && r != '\u3164' && r != '\uFFA0' && r != '\u115F' && r != '\u1160'
	})
}
