package index

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"keepsake/internal/parser"
	"keepsake/internal/sorting"
	"keepsake/internal/textnorm"
)

// Which speaker is the user (v1.2.3), in one place. A log folder is named
// after its avatar, and that name is how the avatar's own lines are found.
// Two kinds of folder need more than that:
//
//   - A folder named with a key (Aurora's). It is always one of the user's
//     own accounts, so the name the user gives it in Keepsake says who
//     "you" is in it. So does the name of another of the user's avatars,
//     which Keepsake knows from that avatar's own folder.
//   - "name_resident", whose lines may say just "name".
//
// An avatar that was renamed also has the names it went by before, which
// the user lists under "Also known as…": lines by them are the user's too.
// A log folder of the user's with such an old name is the same avatar's, so
// each of the two folders knows the other's names. Nothing else is joined:
// the folders stay two avatars, and no friends' rows change.
//
// "You" as a speaker is the user in any folder. Nothing is guessed from who
// talks the most: when none of this finds the user in a folder named with a
// key, Keepsake says it can't tell (see SelfInfo).

// How a line was found to be the user's. Kept per chat in talkcover, beside
// the Cover reasons, so the index's shape stays as it was.
const (
	selfGiven  = "you:given"  // the name the user gave the account
	selfFolder = "you:folder" // the log folder's name, or another own avatar's
	selfAlso   = "you:also"   // a name the avatar had before (Also known as…)
	selfWord   = "you:word"   // the log says "You"
	selfOther  = "you:other"  // nobody Keepsake can place: not the user, not the person the chat is with
)

// Self tells one avatar's own speaker names from other people's.
type Self struct {
	account bool // the folder is named with a key
	folder  string
	base    string   // the folder's name without its "resident" last name, "" for none
	given   []string // the user's name for an account, as it can stand in a line
	also    []string // the names the avatar had before, the same way
	others  []string // the user's other avatars, by folder name
}

// NewSelf is the test for the avatar whose log folder is avatar. given is
// the name the user gave it: it counts for a folder named with a key only,
// as any other avatar's name is just what the page shows for it. also are
// the names it had before (Names.Self works them out).
func NewSelf(avatar, given string, also ...string) Self {
	s := Self{account: parser.IsAccountKey(avatar), folder: sorting.Loose(avatar)}
	if b := person(avatar); b != s.folder {
		s.base = b
	}
	if s.account {
		s.given = nameForms(given)
	}
	for _, n := range also {
		s.also = append(s.also, nameForms(n)...)
	}
	return s
}

// nameForms are a typed name's forms in a chat: the whole of it, and both
// parts of a name copied from a line as "Display Name (user.name)".
func nameForms(name string) []string {
	whole, shown, user := speakerNames(name)
	var out []string
	for i, n := range []string{whole, shown, user} {
		if n != "" && (i == 0 || utf8.RuneCountInString(n) >= MinOwnName) && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// MinOwnName is the fewest letters and digits a name under Also known as…
// has.
const MinOwnName = 3

// OwnNameKey is a name as the user's own names are compared: its letters
// and digits, without case, accents or a "Resident" last name.
func OwnNameKey(name string) string { return person(name) }

// Names are the names the user gave their own avatars, by textnorm.Key of
// the log folder's name.
type Names struct {
	Given map[string]string   // the name shown for it
	Also  map[string][]string // the names it had before
}

// Self is the test for one avatar.
func (n Names) Self(avatar string) Self {
	return NewSelf(avatar, n.Given[key(avatar)], n.also(avatar)...)
}

// also are the other names of an avatar: the ones listed for it, and, where
// one of its folders carries the old name of another, that other's names.
func (n Names) also(avatar string) []string {
	k := key(avatar)
	out := slices.Clone(n.Also[k])
	mine := nameForms(avatar)
	if parser.IsAccountKey(avatar) {
		mine = nameForms(n.Given[k])
	}
	for o, names := range n.Also {
		if o == k || !slices.ContainsFunc(names, func(old string) bool {
			return slices.ContainsFunc(nameForms(old), func(f string) bool { return slices.Contains(mine, f) })
		}) {
			continue
		}
		out = append(out, names...)
		if !parser.IsAccountKey(o) {
			out = append(out, o)
		} else if g := n.Given[o]; g != "" {
			out = append(out, g)
		}
	}
	sort.Strings(out)
	return slices.Compact(out)
}

func (n Names) clone() Names {
	out := Names{Given: maps.Clone(n.Given), Also: map[string][]string{}}
	for k, v := range n.Also {
		out.Also[k] = slices.Clone(v)
	}
	return out
}

// person is a name's letters and digits, without a "Resident" last name.
func person(name string) string {
	words := strings.FieldsFunc(textnorm.Fold(name), func(r rune) bool { return r == '_' || r == '.' || r == ' ' })
	if n := len(words); n > 1 && words[n-1] == "resident" {
		words = words[:n-1]
	}
	return sorting.Loose(strings.Join(words, " "))
}

// speakerNames are the names a speaker goes by: the whole of it, and for
// "Display Name (user.name)" both parts.
func speakerNames(speaker string) (whole, shown, user string) {
	whole = person(speaker)
	if head, tail, ok := strings.Cut(speaker, " ("); ok && strings.HasSuffix(tail, ")") {
		return whole, person(head), person(strings.TrimSuffix(tail, ")"))
	}
	return whole, whole, whole
}

// Is says whether a speaker is the avatar, in any chat. A display name
// before a user name does not count: anyone can choose one.
func (s Self) Is(speaker string) bool {
	whole, _, user := speakerNames(speaker)
	if whole == "" {
		return false
	}
	if s.byFolder(speaker) || whole == "you" {
		return true
	}
	return s.knows(s.given, whole, user) || s.knows(s.also, whole, user)
}

func (s Self) knows(names []string, forms ...string) bool {
	return slices.ContainsFunc(names, func(n string) bool { return slices.Contains(forms, n) })
}

// byFolder is the folder name's own test.
func (s Self) byFolder(speaker string) bool {
	l := sorting.Loose(speaker)
	if l == "" {
		return false
	}
	if l == s.folder || isSelf(l, map[string]bool{s.folder: true}) {
		return true
	}
	whole, _, user := speakerNames(speaker)
	return s.base != "" && (whole == s.base || user == s.base)
}

// InIM says whether a speaker is the avatar in its private chat with
// partner, and by what (selfGiven, ...; "" for not the avatar). Only two
// people write in such a chat, so a display name counts too, but the person
// the chat is with stays that person, whatever name the user typed.
func (s Self) InIM(speaker, partner string) string {
	if sorting.Loose(speaker) == "" {
		return ""
	}
	// As it always was: the folder's name wins, also in a chat with itself.
	if l := sorting.Loose(speaker); l == s.folder || isSelf(l, map[string]bool{s.folder: true}) {
		return selfFolder
	}
	if isPartner(speaker, partner) {
		return ""
	}
	whole, shown, user := speakerNames(speaker)
	switch {
	case s.knows(s.given, whole, shown, user):
		return selfGiven
	case s.byFolder(speaker):
		return selfFolder
	case s.knows(s.also, whole, shown, user):
		return selfAlso
	case whole == "you":
		return selfWord
	case s.account && (slices.Contains(s.others, whole) || slices.Contains(s.others, user)):
		return selfFolder
	}
	return ""
}

// OwnLine says whether a line is by the log's own avatar where the folder's
// name alone does not show it: in an account named with a key, by a name
// without its "resident", by a name it had before, or by "You".
func (s Self) OwnLine(l Line) bool {
	if l.Kind == string(parser.KindSystem) || l.Speaker == "" {
		return false
	}
	if w := sorting.Loose(l.Speaker); w == s.folder || isSelf(w, map[string]bool{s.folder: true}) {
		return false // the folder's name shows it
	}
	if l.ChatType == string(parser.TypeIM) {
		return s.InIM(l.Speaker, sorting.NewEngine(nil, nil).Apply(l.ChatType, l.Chat).Clean) != ""
	}
	return s.Is(l.Speaker)
}

// isPartner says whether a speaker is the person a private chat is with.
func isPartner(speaker, partner string) bool {
	p := person(partner)
	whole, shown, user := speakerNames(speaker)
	return p != "" && (whole == p || shown == p || user == p)
}

// selfNames are the names the user gave their avatars, as the index was
// last told (under mu), as agentNames is for links.
type selfNames struct {
	mu    sync.Mutex
	told  bool
	names Names
}

// SetOwnNames tells the index the names the user gave their avatars. The
// talk numbers follow with the next ApplyOwnNames or Sync. What the app
// keeps by Gen may rest on the names too, so other names count as a change
// even where no talk number follows.
func (ix *Index) SetOwnNames(n Names) {
	ix.own.mu.Lock()
	defer ix.own.mu.Unlock()
	if was := ix.own.names; !maps.Equal(was.Given, n.Given) || !maps.EqualFunc(was.Also, n.Also, slices.Equal) {
		ix.Forget()
	}
	ix.own.told, ix.own.names = true, n.clone()
}

// Self is the test for one avatar, with the names the user gave it.
func (ix *Index) Self(avatar string) Self {
	ix.own.mu.Lock()
	defer ix.own.mu.Unlock()
	return ix.own.names.Self(avatar)
}

// selfState is what the talk rows were worked out with, kept in meta.
type selfState struct {
	Rule  int                 `json:"rule"`
	Given map[string]string   `json:"given,omitempty"` // accounts only
	Also  map[string][]string `json:"also,omitempty"`  // each avatar's names from before, as Names.also gives them
	Named []string            `json:"named,omitempty"` // the avatars with a named folder, as person gives them
}

// selfRule goes up when the rules above change, so the rows are redone.
const selfRule = 1

func readSelf(q interface {
	QueryRow(string, ...any) *sql.Row
}) (s selfState, err error) {
	var v string
	err = q.QueryRow(`SELECT value FROM meta WHERE key='self'`).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return selfState{}, nil
	}
	if err == nil && json.Unmarshal([]byte(v), &s) != nil {
		return selfState{}, nil // unreadable: the rows are worked out again
	}
	return s, err
}

// self is the avatar's test with what the talk rows are worked out with.
func (s selfState) self(avatar string) Self {
	t := NewSelf(avatar, s.Given[key(avatar)], s.Also[key(avatar)]...)
	t.others = s.Named
	return t
}

// ApplyOwnNames brings the talk numbers up to date with the names given,
// now. done is false when a Sync is still running after wait: it does it
// when it ends.
func (ix *Index) ApplyOwnNames(wait time.Duration) (done bool, err error) {
	a := &ix.agents
	for end := time.Now().Add(wait); !a.write.TryLock(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			return false, nil
		}
	}
	defer a.write.Unlock()
	n, err := ix.markOwn()
	if err != nil || n == 0 {
		return err == nil, err
	}
	_, err = ix.refreshTalk(nil)
	ix.settled() // also after an error: some may be done
	return err == nil, err
}

// markOwn marks the private chats whose own lines may be told differently
// now than when their talk rows were made, and returns how many avatars'.
// The marks and the names go in together, so a crash loses neither. Whoever
// calls it holds agents.write and calls refreshTalk after it.
func (ix *Index) markOwn() (int, error) {
	ix.own.mu.Lock()
	told, names := ix.own.told, ix.own.names.clone()
	ix.own.mu.Unlock()
	was, err := readSelf(ix.db)
	if err != nil {
		return 0, err
	}
	avatars, err := ix.AvatarNames()
	if err != nil {
		return 0, err
	}
	now := selfState{Rule: selfRule, Given: map[string]string{}, Also: map[string][]string{}}
	if !told {
		now.Given, now.Also = was.Given, was.Also // nobody said yet: as they were
	}
	for _, a := range avatars {
		if l := names.also(a); told && len(l) > 0 {
			now.Also[key(a)] = l
		}
		if !parser.IsAccountKey(a) {
			// Very short names are in too many others' (see isSelf).
			if p := person(a); len(p) >= 3 {
				now.Named = append(now.Named, p)
			}
		} else if g := names.Given[key(a)]; told && g != "" {
			now.Given[key(a)] = g
		}
	}
	sort.Strings(now.Named)
	now.Named = slices.Compact(now.Named)
	if was.Rule == now.Rule && maps.Equal(was.Given, now.Given) && maps.EqualFunc(was.Also, now.Also, slices.Equal) && slices.Equal(was.Named, now.Named) {
		return 0, nil
	}
	b, err := json.Marshal(now)
	if err != nil {
		return 0, err
	}
	tx, err := ix.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	n := 0
	for _, a := range avatars {
		k := key(a)
		if was.Rule == now.Rule && slices.Equal(was.Also[k], now.Also[k]) && (!parser.IsAccountKey(a) || was.Given[k] == now.Given[k] && slices.Equal(was.Named, now.Named)) {
			continue
		}
		n++
		if _, err := tx.Exec(`INSERT OR IGNORE INTO talkdirty(chat) SELECT id FROM chats WHERE type = 'im' AND avatar_key = ?`, k); err != nil {
			return 0, err
		}
	}
	if _, err := tx.Exec(`INSERT OR REPLACE INTO meta VALUES('self', ?)`, string(b)); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	if n > 0 {
		// Counts only.
		log.Printf("own lines: %d avatars' private chats are counted again (%d accounts named, %d avatars with other names)", n, len(now.Given), len(now.Also))
	}
	return n, nil
}

// SelfInfo says how the user's own lines were found in a friend's private
// chats, in counts, and where they could not be.
type SelfInfo struct {
	Given  int `json:"given"`  // the user's dated lines found by the name they gave the account
	Typed  int `json:"typed"`  // of those, by a name typed while adding the account (filled in by the app)
	Folder int `json:"folder"` // by the log folder's name, or another own avatar's
	Also   int `json:"also"`   // by a name the avatar had before
	Word   int `json:"word"`   // by the word "You"
	// Other are dated lines of an account's chats by somebody who is
	// neither the user nor the friend, as far as Keepsake can tell. They
	// count as the friend's.
	Other int `json:"other"`
	// Unsure is how many chats Keepsake can't tell the user's lines in;
	// Accounts are the log folders to name.
	Unsure   int      `json:"unsure"`
	Accounts []string `json:"accounts,omitempty"`
	// GivenIn is Given per account (by key), for Typed.
	GivenIn map[string]int `json:"-"`
}

// selfInfo works it out for a row's chats. known are the accounts with at
// least one line of the user's in any private chat.
//
// A chat of an account's with none of the user's lines in it is unsure when
// no chat of that account has one, or when somebody in it can't be placed:
// that is most likely the user under a name Keepsake does not know. Else
// the user really did not write in it.
func (t *talkData) selfInfo(refs []chatRef, known map[string]bool) SelfInfo {
	out := SelfInfo{GivenIn: map[string]int{}}
	seen := map[int64]bool{}
	for _, r := range refs {
		if seen[r.id] {
			continue
		}
		seen[r.id] = true
		c := t.cover[r.id]
		out.Given += c[selfGiven]
		out.GivenIn[r.avatar] += c[selfGiven]
		out.Folder += c[selfFolder]
		out.Also += c[selfAlso]
		out.Word += c[selfWord]
		if !parser.IsAccountKey(r.avatar) {
			continue
		}
		out.Other += c[selfOther]
		them := 0
		for _, d := range t.days[r.id] {
			them += d.them
		}
		if them == 0 || ownLines(c) > 0 || (known[r.avatar] && c[selfOther] == 0) {
			continue
		}
		out.Unsure++
		if !slices.Contains(out.Accounts, r.avatar) {
			out.Accounts = append(out.Accounts, r.avatar)
		}
	}
	return out
}

// ownLines is how many of a chat's dated lines are the user's.
func ownLines(cover map[string]int) int {
	return cover[selfGiven] + cover[selfFolder] + cover[selfAlso] + cover[selfWord]
}

// knownSelf are the avatars (by key) with at least one of the user's lines
// in a private chat.
func (t *talkData) knownSelf(totals []chatTotal) map[string]bool {
	out := map[string]bool{}
	for _, c := range totals {
		if ownLines(t.cover[c.id]) > 0 {
			out[c.avatarKey] = true
		}
	}
	return out
}
