// Package textnorm makes names comparable however they were typed or stored.
//
// Two problems are handled here:
//
//   - The same letter can be stored two ways. macOS (and some sync services)
//     may store "é" as "e" plus a combining accent (NFD), while Windows stores
//     one precomposed letter (NFC). The same chat log synced between the two
//     would otherwise look like two different chats. Compose and Key fix this.
//   - People type names without accents. Someone searching for "Zoe" expects
//     to find "Zoë", and the reverse. Fold gives the form used for that.
//
// Normalisation uses golang.org/x/text, which implements the Unicode rules in
// full rather than a hand-made table.
package textnorm

import (
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Compose returns s in Unicode NFC form, so decomposed and precomposed
// spellings of the same text become identical. Text is never removed: a
// letter with no precomposed form keeps its separate accent.
func Compose(s string) string {
	return norm.NFC.String(s)
}

// Key returns the form used to match file, chat and avatar names exactly:
// composed and lower-cased, so "Zoë.txt" and "ZOE\u0308.TXT" match the way
// Windows treats them. Accents still count: "Zoe" and "Zoë" have different
// keys, because they can be two different people.
func Key(s string) string {
	return strings.ToLower(Compose(s))
}

// Fold returns the form used when a person types a name to search for, so
// the typed name and the stored name meet in the middle:
//
//   - Compatibility forms become plain letters (Unicode NFKC). Second Life
//     display names often use lookalike letters, such as script or
//     full-width ones: "𝓩𝓸𝓮" and "Ｚｏｅ" both fold to "zoe".
//   - Accents are removed: "Zoë", "zoe" and "ZOE\u0308" all give "zoe".
//   - A few letters that are not a base letter plus an accent, so Unicode
//     does not strip them, are spelled the way people type them without the
//     key: "ø" as "o", "ß" as "ss", "æ" as "ae" (see plainLetters).
//   - Everything is lower-cased.
//
// It matches how message text is searched, which also ignores case and
// accents.
func Fold(s string) string {
	s = strings.ToLower(norm.NFKC.String(s))
	// A transform.Chain keeps state, so each call builds its own; this keeps
	// Fold safe to use from several goroutines at once.
	strip := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	out, _, err := transform.String(strip, s)
	if err != nil {
		// Only possible with invalid input; the lower-cased form still works.
		out = s
	}
	return plainLetters.Replace(out)
}

// plainLetters spells out the letters that have no accent to strip but that
// people commonly type as plain Latin letters. The list is deliberately
// small and only holds letters whose plain spelling is not in doubt.
var plainLetters = strings.NewReplacer(
	"ø", "o", "ß", "ss", "æ", "ae", "œ", "oe",
	"đ", "d", "ð", "d", "ł", "l", "ı", "i", "þ", "th",
)
