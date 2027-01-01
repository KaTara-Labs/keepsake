// Package debugreport holds the parts of the debug report (v1.2.4) that
// know nothing of Keepsake's archive: hiding what a chat log line says and
// keeping only its shape, the words at the top of the file, the
// fingerprint on its last line, and facts about the computer.
//
// The report is a text file the user may choose to send to us when
// something is slow or read wrongly. It holds numbers and masked shapes
// only. Everything in it is plain ASCII.
package debugreport

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// What a character that is neither a letter, a digit nor plain
// punctuation is shown as. Which one it is could say something, so only
// its kind is kept: an unusual space between a date and a name is worth
// knowing about, but an emoji is somebody's.
const (
	markSpace  = "<space>"  // a tab or a space other than the ordinary one
	markHidden = "<hidden>" // a character with no shape, such as a byte order mark
	markSymbol = "<symbol>" // anything else outside ASCII
	markBad    = "<bad>"    // a byte that is not UTF-8
)

// char masks one character by itself. A combining mark belongs to the
// letter before it and is left out.
func char(r rune, size int) string {
	switch {
	case r == utf8.RuneError && size <= 1:
		return markBad
	case unicode.IsUpper(r), unicode.IsTitle(r):
		return "X"
	case unicode.IsLetter(r):
		return "x"
	case unicode.IsNumber(r):
		return "#"
	case unicode.IsMark(r):
		return ""
	case r > ' ' && r < 0x7f, r == ' ':
		return string(r)
	case unicode.IsSpace(r):
		return markSpace
	case unicode.Is(unicode.Cf, r), unicode.IsControl(r):
		return markHidden
	}
	return markSymbol
}

// Exact masks s character by character, so its length still shows: for a
// date and time only.
func Exact(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		b.WriteString(char(r, n))
		i += n
	}
	return b.String()
}

// Words masks s and also hides how long each word and number is: a word is
// Xxxx, xxxx or (all capitals) XXXX, a number #.
func Words(s string) string {
	var b strings.Builder
	last := ""
	put := func(m string) {
		// A row of the same marks is one.
		if m == last && len(m) > 1 {
			return
		}
		b.WriteString(m)
		last = m
	}
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		if !unicode.IsLetter(r) {
			m := char(r, n)
			i += n
			if m == "#" && last == "#" || m == "" {
				continue
			}
			put(m)
			continue
		}
		upper, letters, lower := unicode.IsUpper(r) || unicode.IsTitle(r), 0, 0
		for i < len(s) {
			r, n := utf8.DecodeRuneInString(s[i:])
			if !unicode.IsLetter(r) && !unicode.IsMark(r) {
				break
			}
			if unicode.IsLetter(r) {
				letters++
				if !unicode.IsUpper(r) {
					lower++
				}
			}
			i += n
		}
		switch {
		case !upper:
			put("xxxx")
		case letters > 1 && lower == 0:
			put("XXXX")
		default:
			put("Xxxx")
		}
	}
	return b.String()
}

const (
	maxHead  = 40  // the longest [date and time] looked for, in bytes
	maxName  = 120 // the longest name before a colon, in bytes
	maxShape = 110 // the longest shape kept
)

// Line is the shape of one line of a chat log: its date and time character
// by character, the name before the first colon word by word, and nothing
// about what was said but that something was. speaker is that name as
// written, to tell whose line it is; it must never leave the program.
func Line(line string) (shape, speaker string) {
	line = strings.TrimRight(line, "\r\n")
	if strings.TrimSpace(line) == "" {
		return "(empty line)", ""
	}
	head, rest := splitHead(line)
	shape = Exact(head)
	// The gap between the time and the name, up to a few characters.
	gap := len(rest) - len(strings.TrimLeftFunc(rest, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.Is(unicode.Cf, r)
	}))
	g := Exact(rest[:gap])
	if gap > 8 {
		g = Words(rest[:gap][:1]) + "..."
	}
	shape += g
	rest = rest[gap:]
	name, said, ok := strings.Cut(rest, ":")
	switch {
	case rest == "":
	case !ok || len(name) > maxName || said != "" && !strings.HasPrefix(said, " ") && head == "":
		shape += "xxxx"
	default:
		speaker = strings.TrimSpace(name)
		shape += Words(name) + ":"
		if strings.HasPrefix(said, " ") {
			shape += " "
		}
		if strings.TrimSpace(said) != "" {
			shape += "xxxx"
		}
	}
	if len(shape) > maxShape {
		shape = shape[:maxShape] + "..."
	}
	return shape, speaker
}

// splitHead takes a line's date and time off: what is in square brackets
// at its start, or digits and separators with no brackets. A bracket with
// no digit in it is no time, and is left as part of the rest.
func splitHead(line string) (head, rest string) {
	s := line
	// A byte order mark or a space may come first.
	lead := len(s) - len(strings.TrimLeftFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) }))
	if lead > 8 {
		return "", line
	}
	s = s[lead:]
	if strings.HasPrefix(s, "[") {
		end := strings.IndexByte(s[:min(len(s), maxHead)], ']')
		if end > 0 && strings.IndexFunc(s[:end], unicode.IsNumber) >= 0 {
			return line[:lead+end+1], line[lead+end+1:]
		}
		return "", line
	}
	end, digits := 0, 0
	for i, r := range s {
		if i > maxHead || !unicode.IsNumber(r) && !strings.ContainsRune("/-.:, ", r) {
			break
		}
		if unicode.IsNumber(r) {
			digits++
			end = i + utf8.RuneLen(r)
		}
	}
	if digits < 4 {
		return "", line
	}
	return line[:lead+end], line[lead+end:]
}
