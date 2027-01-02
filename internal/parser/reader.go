package parser

import (
	"regexp"
	"strings"
	"unicode"
)

// The reader (v1.2.10): who said a line, and what.
//
// There are two answers to "whose line is this?", on purpose:
//
//   - Parse gives the one that is part of every archived line's fingerprint
//     (archive.Fingerprint). It is frozen for good: see splitSpeaker.
//   - Read gives the one people see. The search index asks it for every line
//     it takes from the archive, and names, menus, counts and "Hide system
//     lines" all come from there. It goes by what the archive holds, changes
//     nothing in it, and can be made better at any time.
//
// Whoever changes what Read answers raises ReaderVersion. Nothing else is
// needed: Keepsake sees that an index was made by an older reader and offers
// to build it again.

// ReaderVersion is the number of the reader, kept in every search index.
// Version 1 showed the frozen answer as it was, and its indexes carry no
// number. Version 2 (v1.2.10) reads names in fancy letters and names with
// square brackets.
const ReaderVersion = 2

const (
	// mostDisplay is the most letters of a display name that Second Life
	// allows; accents and other marks on a letter are not counted.
	mostDisplay = 31
	// mostName is the most letters of a whole "Display Name (user.name)":
	// 31, a user name of at most 63, a space and two brackets, and a few to
	// spare. Letters, not bytes: a fancy letter is up to four bytes, so 64
	// bytes can be as few as 13 letters with their account.
	mostName = 100
	// mostNameBytes only keeps a name with endless marks on it short.
	mostNameBytes = 1024
)

var (
	// endsInAccount is a name that ends with something in brackets, as
	// viewers write the account after a display name.
	endsInAccount = regexp.MustCompile(`(?s)^(.*?)\s*\(\s*[^()]+?\s*\)\s*$`)
	// account is a user name: "lara.moon", "lara", "Lara Moon".
	account = regexp.MustCompile(`^[A-Za-z0-9]+(?:[._ ][A-Za-z0-9]+)?$`)
	// holdsStamp is a time of day, or a date or a time in square brackets,
	// anywhere in what would be a name: then it is a line somebody pasted.
	holdsStamp = regexp.MustCompile(`\d{1,2}:\d{2}|` +
		`\[\s*\d{1,2}\.\d{2}(?:\.\d{2})? ?(?:[AaPp]\.? ?[Mm]\.?)?\s*\]|` +
		`\[\s*\d{1,4}[/.\- ]\d{1,2}[/.\- ]\d{1,4}`)
)

// Read says who wrote an archived line, what kind of line it is and what was
// said, given what the archive holds for it: the chat, and the frozen
// speaker, kind and text. Most lines come back as they are. Only a line the
// frozen rule found no name on is looked at again:
//
//   - "Name: text" is a message when the name fits (see fits);
//   - "Display Name (user.name) waves" is an emote, and "... is Online" a
//     notice about that person, when the frozen rule could not have known
//     that name.
//
// It looks at the one line only, never at the lines around it, so the answer
// does not depend on the order in which lines reach the index.
func Read(chat string, typ ChatType, speaker string, kind Kind, text string) (string, Kind, string) {
	if kind != KindSystem || speaker != "" || typ == TypeConversations {
		return speaker, kind, text
	}
	name, rest, ok := cutName(text)
	if ok && endsInAccount.MatchString(name) && fits(name) {
		return name, KindMessage, rest
	}
	if who := actionBy(chat, text); who != "" {
		if isNotice(text[len(who):]) {
			return who, KindSystem, text
		}
		return who, KindEmote, text
	}
	if ok && fits(name) {
		return name, KindMessage, rest
	}
	return speaker, kind, text
}

// cutName cuts "Name: text" at the first ": " of the first line, as the
// frozen rule does, without judging the name.
func cutName(s string) (name, rest string, ok bool) {
	first, _, _ := strings.Cut(s, "\n")
	i := strings.Index(first, ": ")
	if i < 0 && strings.HasSuffix(first, ":") {
		i = len(first) - 1
	}
	if i <= 0 {
		return "", "", false
	}
	return first[:i], strings.TrimPrefix(s[i+1:], " "), true
}

// fits says whether the text before a colon can be a name.
//
// Up to longestName bytes it can, as it always could, now also with square
// brackets in it. A longer one has to be short in letters: a sentence with a
// colon in it is longer than a display name can be, whatever it is written
// in, and that holds for one that ends with an account in brackets too.
func fits(name string) bool {
	if len(name) > mostNameBytes || !hasLetter(name) || holdsStamp.MatchString(name) {
		return false
	}
	if len(name) <= longestName {
		return true
	}
	display := name
	if m := endsInAccount.FindStringSubmatch(name); m != nil {
		display = m[1]
	}
	return letters(display) <= mostDisplay && letters(name) <= mostName
}

// isNotice says whether what follows a name on its line is the viewer's, such
// as " is Online".
func isNotice(rest string) bool { return noticeTail.MatchString(strings.TrimSpace(rest)) }

// actionBy is the "Display Name (user.name)" that an action line starts with,
// or "". It is asked only for the names the frozen rule refuses; any other
// name it knew if that person ever spoke in the same log.
func actionBy(chat, text string) string {
	first, _, _ := strings.Cut(text, "\n")
	found := ""
	for from := 0; from < min(len(first), mostNameBytes); {
		i := strings.IndexByte(first[from:], ')')
		if i < 0 {
			break
		}
		from += i + 1
		name, rest := first[:from], first[from:]
		if len(name) <= longestName && !strings.ContainsAny(name, "[]") {
			continue
		}
		if rest == "" || rest[0] != ' ' && rest[0] != '\'' {
			continue
		}
		user := name[strings.LastIndexByte(name, '(')+1 : len(name)-1]
		if !account.MatchString(user) || !endsInAccount.MatchString(name) || !fits(name) {
			continue
		}
		// "(lara.moon)" is an account, and so is the one the chat is with.
		// Another single word may be anything, such as the "(away)" in a
		// display name: it counts only if nothing better comes after it, and
		// only in a name too long to be an object's.
		if strings.Contains(user, ".") || strings.EqualFold(user, chat) {
			return name
		}
		if found == "" && len(name) > longestName {
			found = name
		}
	}
	return found
}

// hasLetter is true for anything that shows as a character of its own, a
// heart or a star too: some names are made of those.
func hasLetter(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsGraphic(r) && !unicode.IsSpace(r) && !unicode.IsPunct(r) && !unicode.IsMark(r)
	})
}

// letters counts the letters of a name, without the marks on them.
func letters(s string) int {
	n := 0
	for _, r := range s {
		if !unicode.IsMark(r) {
			n++
		}
	}
	return n
}
