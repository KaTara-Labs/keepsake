package textnorm

import (
	"strings"
	"unicode"
)

// Lookalike letters (v1.2.9), for finding a name by typing it plainly.
//
// Plain is only for finding. Fold is also how rows of the lists and the
// user's saved decisions are keyed, so a letter added there could join two
// different people or lose a decision; Plain never keys, joins or renames
// anything. Two names with the same Plain form are both found, no more.

// Plain is Fold, with the letters that only look different spelled as the
// letter everybody reads in them: "ʟᴀʀᴀ" and "🅻🅰🆁🅰" both give "lara". Fold
// already does so for every letter Unicode itself calls a form of a plain
// one (script, bold, full-width, circled, superscript and so on).
func Plain(s string) string {
	s = Fold(s)
	if isASCII(s) {
		return s
	}
	return lookalikes.Replace(s)
}

// lookalikes is the whole table. It holds only letters that stand for one
// Latin letter and no other. Left out on purpose:
//
//   - letters of other alphabets that look Latin, such as Cyrillic "а" or
//     Greek "ο": in a Russian or Greek name they are not lookalikes, and
//     swapping some letters of it gives nonsense;
//   - "ǫ", used by some for a small capital Q, but a real letter O with a
//     hook, which Fold gives as "o";
//   - turned, reversed and barred small capitals ("ʁ", "ᴙ", "ᴎ", "ᴃ") and
//     letters read in two ways ("ʋ", "ə", "ʌ");
//   - digits and signs used as letters ("3", "$", "€"), symbols, and letters
//     of scripts that only resemble Latin ones;
//   - flags made of regional indicators, which are countries.
var lookalikes = func() *strings.Replacer {
	var pairs []string
	add := func(from, to string) {
		f, t := []rune(from), []rune(to)
		if len(f) != len(t) {
			panic("textnorm: lookalikes do not line up")
		}
		for i := range f {
			pairs = append(pairs, string(f[i]), string(t[i]))
		}
	}
	// Small capitals. Unicode has none for X.
	add("ᴀʙᴄᴅᴇꜰɢʜɪᴊᴋʟᴍɴᴏᴘꞯʀꜱᴛᴜᴠᴡʏᴢ", "abcdefghijklmnopqrstuvwyz")
	pairs = append(pairs, "ᴁ", "ae", "ɶ", "oe")
	// White letters on a black circle or square.
	for i := range rune(26) {
		pairs = append(pairs, string('🅐'+i), string('a'+i), string('🅰'+i), string('a'+i))
	}
	// The one-storey a and g of handwriting.
	add("ɑɡ", "ag")
	// A letter with a stroke through it.
	add("ƀȼɇǥħɨɉƚɍŧʉɏƶⱥ", "bceghijlrtuyza")
	// A letter with a hook on it.
	add("ɓƈɗƒɠɦƙƥƭƴ", "bcdfghkpty")
	return strings.NewReplacer(pairs...)
}()

// Spelling is how a name can be typed on a plain keyboard, for the line
// "searchable: lara" under a name in other letters. It is "" when the name
// has nothing to spell: it is plain already, whatever decoration is around
// it. It is also "" when a part of the name has no plain spelling, so it
// never shows only a piece of a name (v1.2.10).
func Spelling(name string) string {
	plain, whole := plainWords(Plain(name))
	if !whole {
		return ""
	}
	if same, _ := plainWords(strings.ToLower(Compose(name))); same == plain {
		return ""
	}
	return plain
}

// PlainWords are the words of a name that can be typed plainly, without the
// rest. It is for finding a name only, never to be shown.
func PlainWords(name string) string {
	plain, _ := plainWords(Plain(name))
	return plain
}

// Typable reports whether a name can be found by typing all of it on a plain
// keyboard: it has letters or digits, and each of them is plain or has a
// plain spelling.
func Typable(name string) bool {
	plain, whole := plainWords(Plain(name))
	return whole && plain != ""
}

// plainWords keeps the words of s that are all plain letters and digits,
// with the signs inside them ("o'neil") but not those around them. whole is
// false when a word was left out.
func plainWords(s string) (words string, whole bool) {
	var out []string
	whole = true
	for _, w := range strings.FieldsFunc(s, func(r rune) bool {
		return r <= ' ' || r > unicode.MaxASCII && !unicode.IsLetter(r) && !unicode.IsNumber(r)
	}) {
		w = strings.TrimFunc(w, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
		switch {
		case w == "":
		case isASCII(w):
			out = append(out, w)
		default:
			whole = false
		}
	}
	return strings.Join(out, " "), whole
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] > unicode.MaxASCII {
			return false
		}
	}
	return true
}
