package query

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Quoted text (v0.99.16) means these exact words, not parts of longer ones:
// "light" finds Light, light! and light's, not lighthouse. The words must
// come in that order, whole at both ends. Capitals and accents are ignored.
//
// A letter, a digit or a mark belongs to a word; anything else, "_", "."
// and "'" among them, ends one. Japanese, Chinese, Thai and other writing
// without spaces between words has no ends to look for, so a phrase in it
// is found wherever it stands, and so are emoji and punctuation.

// Matcher finds a pattern in text: a regular expression or a phrase.
type Matcher interface {
	MatchString(s string) bool
	FindAllStringIndex(s string, n int) [][]int
}

// phraseMark starts the pattern of a phrase. No regular expression a user
// types can start with it, because UserRegex puts its flags in front. Not a
// zero byte: SQLite would end the pattern there.
const phraseMark = "\x01"

// Compile turns a pattern from PatternFor or UserRegex into its Matcher.
func Compile(pattern string) (Matcher, error) {
	if text, ok := strings.CutPrefix(pattern, phraseMark); ok {
		return newPhrase(text), nil
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	return re, nil
}

// PhraseLen is how many characters of a phrase are searched for, accents
// typed as separate marks not counted.
func PhraseLen(text string) int { return utf8.RuneCountInString(newPhrase(text).want) }

type phrase struct {
	want        string // folded
	first, last rune   // its first and last folded characters
}

func newPhrase(text string) phrase {
	var b strings.Builder
	for _, r := range text {
		foldRune(r, func(f rune) { b.WriteRune(f) })
	}
	p := phrase{want: b.String()}
	p.first, _ = utf8.DecodeRuneInString(p.want)
	p.last, _ = utf8.DecodeLastRuneInString(p.want)
	return p
}

func (p phrase) MatchString(s string) bool { return len(p.FindAllStringIndex(s, 1)) > 0 }

// FindAllStringIndex returns the byte ranges of s that match, at most n of
// them, or all when n is negative.
func (p phrase) FindAllStringIndex(s string, n int) [][]int {
	if p.want == "" {
		return nil
	}
	folded, at := foldText(s)
	var out [][]int
	for from := 0; n < 0 || len(out) < n; {
		i := strings.Index(folded[from:], p.want)
		if i < 0 {
			break
		}
		i += from
		end := i + len(p.want)
		before, _ := utf8.DecodeLastRuneInString(folded[:i])
		after, _ := utf8.DecodeRuneInString(folded[end:])
		if (i == 0 || wordEnds(before, p.first)) && (end == len(folded) || wordEnds(p.last, after)) {
			out = append(out, []int{at(i), at(end)})
			from = end
			continue
		}
		_, size := utf8.DecodeRuneInString(folded[i:])
		from = i + size
	}
	return out
}

// foldText folds s and returns a function giving the byte of s that a byte
// of the folded text came from. An accent that is a mark of its own goes
// with the letter before it.
func foldText(s string) (string, func(int) int) {
	b := make([]byte, 0, len(s))
	var from []int // nil while every byte is still in its own place
	for i, r := range s {
		start := len(b)
		if r < utf8.RuneSelf {
			if 'A' <= r && r <= 'Z' {
				r += 'a' - 'A'
			}
			b = append(b, byte(r))
		} else {
			if from == nil {
				from = make([]int, i, len(s)+1)
				for k := range from {
					from[k] = k
				}
			}
			foldRune(r, func(f rune) { b = utf8.AppendRune(b, f) })
		}
		if from != nil {
			for range len(b) - start {
				from = append(from, i)
			}
		}
	}
	return string(b), func(k int) int {
		if from == nil {
			return k
		}
		if k == len(from) {
			return len(s)
		}
		return from[k]
	}
}

// foldRune gives the characters r is compared as: without its accents, and
// one form for its capital and small letters.
func foldRune(r rune, emit func(rune)) {
	if r < utf8.RuneSelf {
		emit(unicode.ToLower(r))
		return
	}
	if d := norm.NFD.PropertiesString(string(r)).Decomposition(); d != nil && !unicode.Is(unicode.Hangul, r) {
		for _, x := range string(d) {
			if x != r {
				foldRune(x, emit)
			}
		}
		return
	}
	if 0x0300 <= r && r <= 0x036F {
		return // an accent
	}
	// The smallest letter of those that differ only in case, then small.
	low := r
	for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
		low = min(low, f)
	}
	emit(unicode.ToLower(low))
}

// wordEnds reports whether a word can end between two characters that
// stand side by side.
func wordEnds(a, b rune) bool {
	return !inWord(a) || !inWord(b) || unspaced(a) || unspaced(b)
}

func inWord(r rune) bool {
	if unicode.Is(unicode.Variation_Selector, r) || unicode.Is(unicode.Me, r) {
		return false // parts of emoji
	}
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r)
}

// unspaced reports whether r is from writing without spaces between words.
func unspaced(r rune) bool {
	return r >= 0x0E00 && (unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Bopomofo,
		unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar, unicode.Tibetan) ||
		r == 'ー' || r == 'ｰ' || r == 0x3099 || r == 0x309A)
}
