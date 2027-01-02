package index

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"keepsake/internal/sorting"
	"keepsake/internal/textnorm"
)

// This file is the "maybe" half of Everywhere (v0.11.4). The sure half
// (everywhereScope) finds a friend's own chat, lines they said elsewhere
// and lines that name them in full. People mostly use first names and
// nicknames, so Everywhere also offers, in groups of their own below the
// sure results:
//
//   - lines naming one of the friend's "Also called…" names (nicknames,
//     the user's own decisions in sorting.json), one group per nickname;
//   - lines naming the friend's first name, unless the user switched that
//     off for this friend ("Don't match first name").
//
// Both are matched as a whole word with case and accents folded: "Mira"
// finds "mira's" and "MÌRA!", never "Miracle". Only Friends rows get
// these groups: a group's or conference's name is not a person's.

// MinMentionLetters is the shortest first name or nickname looked for:
// shorter ones are mostly noise ("Al", "Jo" are inside too much chat).
const MinMentionLetters = 3

// Kinds of mention group.
const (
	MentionNickname = "nickname"
	MentionFirst    = "first"
)

// MentionGroup is one "maybe" group of an Everywhere search.
type MentionGroup struct {
	Kind string `json:"kind"` // MentionNickname or MentionFirst
	Word string `json:"word"` // as the user knows it ("Marlow", "Lowie")
	// Fold is Word folded, as it is matched.
	Fold string `json:"fold"`
	// Skip are the folded words of the groups before this one: a line
	// is only ever in the first group it fits.
	Skip []string `json:"-"`
}

// Mention is the filter for one mention group: lines whose text names Fold
// as a whole word, that are not sure Everywhere results of the row and do
// not name any Skip word.
type Mention struct {
	Fold string
	Skip []string
}

// FirstName is the first name of a friend row's main name, as written:
// for a user name ("marlow.finch") the part before the dot, for a legacy
// name ("Marlow Finch") the first word, with decoration such as "__"
// trimmed off its ends. It is "" when there is no such word, or it is
// shorter than MinMentionLetters.
func FirstName(name string) string {
	name = strings.TrimSpace(name)
	if f := strings.Fields(name); len(f) > 1 {
		name = f[0]
	} else if before, _, ok := strings.Cut(name, "."); ok {
		name = before
	}
	name = strings.TrimFunc(name, func(r rune) bool { return !isWordRune(r) })
	if letters(name) < MinMentionLetters {
		return ""
	}
	return name
}

// letters counts the letters and digits in s.
func letters(s string) int {
	n := 0
	for _, r := range textnorm.Fold(s) {
		if isWordRune(r) {
			n++
		}
	}
	return n
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r)
}

// CleanNickname tidies a nickname the user typed: spaces collapsed, ends
// trimmed. ok is false when it has no letter or digit. One shorter than
// MinMentionLetters finds the friend, but is not looked for in what people
// said (v1.2.10).
func CleanNickname(s string) (string, bool) {
	s = strings.Join(strings.Fields(s), " ")
	return s, letters(s) > 0
}

// MentionGroups works out the maybe groups of a friend row: its nicknames
// in the order they were added, then its first name, unless noFirst. A
// word that is one of the row's full name forms is left out (the sure
// results already hold it), and so is a word met before.
func MentionGroups(p Person, nicknames []string, noFirst bool) []MentionGroup {
	if p.Place != sorting.Friends {
		return nil
	}
	sure := pickForms(p.Members)
	var out []MentionGroup
	var seen []string
	addGroup := func(kind, word string) {
		f := strings.Join(strings.Fields(textnorm.Fold(word)), " ")
		if letters(f) < MinMentionLetters || containsString(seen, f) || containsString(sure, f) {
			return
		}
		out = append(out, MentionGroup{Kind: kind, Word: word, Fold: f, Skip: append([]string(nil), seen...)})
		seen = append(seen, f)
	}
	for _, n := range nicknames {
		addGroup(MentionNickname, n)
	}
	if !noFirst {
		if f := FirstName(p.Name); f != "" {
			addGroup(MentionFirst, f)
		}
	}
	return out
}

// HasWord reports whether text names word (already folded) as a whole
// word: the letters around it are not letters or digits. Text is folded
// the same way first, so case, accents and look-alike letters are
// ignored.
func HasWord(text, word string) bool {
	if word == "" {
		return false
	}
	return hasFoldedWord(textnorm.Fold(text), word)
}

// hasFoldedWord is HasWord on text that is already folded.
func hasFoldedWord(t, word string) bool {
	if word == "" {
		return false
	}
	for from := 0; ; {
		i := strings.Index(t[from:], word)
		if i < 0 {
			return false
		}
		i += from
		end := i + len(word)
		before, _ := utf8.DecodeLastRuneInString(t[:i])
		after, _ := utf8.DecodeRuneInString(t[end:])
		if (i == 0 || !isWordRune(before)) && (end == len(t) || !isWordRune(after)) {
			return true
		}
		_, size := utf8.DecodeRuneInString(t[i:])
		from = i + size
	}
}

// mentionScope is the SQL for one mention group of row p: the trigram
// index finds the lines holding the word, kc_word checks it is a whole
// word, and the row's sure Everywhere results and earlier groups are left
// out. The avatar picker is applied by the filters as usual.
func mentionScope(p Pick, m Mention) (string, []any) {
	sure, args := everywhereScope(p, "")
	parts := []string{"kc_word(?, l.text)", "NOT " + sure}
	all := append([]any{m.Fold}, args...)
	for _, s := range m.Skip {
		parts = append(parts, "NOT kc_word(?, l.text)")
		all = append(all, s)
	}
	cond := strings.Join(parts, " AND ")
	if utf8.RuneCountInString(m.Fold) >= 3 {
		return "(" + ftsMatch + " AND " + cond + ")", append([]any{ftsString(m.Fold)}, all...)
	}
	return "(" + cond + ")", all
}

// RowKeys are the keys a row's decisions can be saved under: its own, the
// rows merged into it and its log names. A nickname given before two rows
// were merged stays with the merged row.
func RowKeys(p Person) []string {
	keys := []string{p.Key}
	for _, j := range p.Merged {
		if !containsString(keys, j.Key) {
			keys = append(keys, j.Key)
		}
	}
	for _, n := range p.Names {
		if !containsString(keys, n.Key) {
			keys = append(keys, n.Key)
		}
	}
	return keys
}

// RowNicknames are the nicknames of a row and its "Don't match first
// name" switch. Nicknames are gathered over RowKeys; the switch is the
// row's own.
func RowNicknames(p Person, st sorting.State) ([]string, bool) {
	var nicks, seen []string
	for _, k := range RowKeys(p) {
		for _, n := range st.Nicknames[k] {
			if l := sorting.Loose(n); !containsString(seen, l) {
				seen = append(seen, l)
				nicks = append(nicks, n)
			}
		}
	}
	return nicks, st.NoFirst[p.Key]
}

// RezScope is where one friend row's lines are, for the Calendar's
// "Guess from chat" (v0.16.0): the same rules as the Rezday button's
// searches (everywhereScope for the sure results, mentionScope for each
// "maybe" group), worked out in memory over lines already found, so the
// Calendar needs one search for every friend instead of several each. The
// index's trigram search is matched with the folded text, which ignores
// case and accents as it does.
type RezScope struct {
	pick   Pick
	forms  []string // name forms, folded
	text   []bool   // whether each form is looked for in the text (three letters or more)
	groups []MentionGroup
}

// NewRezScope is row p's scope with its mention groups.
func NewRezScope(p Person, groups []MentionGroup) RezScope {
	s := RezScope{pick: p.Members, forms: pickForms(p.Members), groups: groups}
	for _, f := range s.forms {
		s.text = append(s.text, utf8.RuneCountInString(f) >= 3)
	}
	return s
}

// FoldedLine is a line with its text and speaker folded once.
type FoldedLine struct {
	Line
	text, speaker string
}

// Fold folds a line for RezScope.Where.
func Fold(l Line) FoldedLine {
	return FoldedLine{Line: l, text: textnorm.Fold(l.Text), speaker: textnorm.Fold(l.Speaker)}
}

// Where says which of the row's searches would find a line: 0 for the
// sure results, i+1 for mention group i, -1 for none.
func (s RezScope) Where(l FoldedLine) int {
	if s.pick.has(l.Line) {
		return 0
	}
	for i, f := range s.forms {
		if strings.Contains(l.speaker, f) || (s.text[i] && strings.Contains(l.text, f)) {
			return 0
		}
	}
	for i, g := range s.groups {
		if !hasFoldedWord(l.text, g.Fold) {
			continue
		}
		skip := false
		for _, w := range g.Skip {
			if hasFoldedWord(l.text, w) {
				skip = true
				break
			}
		}
		if !skip {
			return i + 1
		}
	}
	return -1
}
