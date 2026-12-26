// Package profile holds the plain-text parts of Show profile (v0.14.0):
// which Ask button a typed question means, and the dates that rezday and
// birthday lines mention. No AI and no network: a few fixed phrasings and
// date shapes, and anything else is left alone.
package profile

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"keepsake/internal/textnorm"
)

// The four Ask buttons.
const (
	AskFirst   = "first"   // First time we talked
	AskMention = "mention" // First time anyone mentioned them
	AskLast    = "last"    // Last time we talked
	AskRezday  = "rezday"  // Rezday / birthday mentions
)

// phrasings are the questions the Ask line understands, tried in order.
// The person is always the one whose profile it is, so any name typed is
// ignored.
var phrasings = []struct {
	button string
	re     *regexp.Regexp
}{
	{AskRezday, regexp.MustCompile(`\b(rez ?day|res ?day|birthday|bday|b-day|born|joined)\b`)},
	{AskMention, regexp.MustCompile(`\b(first|earliest|oldest)\b.*\b(mention|mentioned|named|said|talked about|brought up)\b|\b(anyone|someone|somebody)\b.*\b(mention|mentioned|named|talk(ed)? about)\b`)},
	{AskLast, regexp.MustCompile(`\b(last|latest|most recent|recently)\b.*\b(talk|talked|spoke|speak|chat|chatted|message|messaged|im|ims|saw|see|seen)\b|\bwhen did (i|we) last\b`)},
	{AskFirst, regexp.MustCompile(`\b(first|earliest)\b.*\b(talk|talked|spoke|speak|chat|chatted|met|meet|message|messaged|im)\b|\bwhen did (i|we) (meet|first)\b|\bhow (did )?we met\b`)},
}

// Pick says which button a typed question means, or "" when it is none of
// the phrasings Keepsake knows.
func Pick(question string) string {
	q := " " + strings.Join(strings.Fields(textnorm.Fold(question)), " ") + " "
	for _, p := range phrasings {
		if p.re.MatchString(q) {
			return p.button
		}
	}
	return ""
}

// Words are what the Rezday button looks for, each as a whole word (or
// two words), with case and accents ignored.
var Words = []string{"rezday", "rez day", "res day", "birthday", "bday", "born", "joined"}

// Query is Words in the search box's language.
func Query() string {
	parts := make([]string, len(Words))
	for i, w := range Words {
		if strings.Contains(w, " ") {
			w = `"` + w + `"`
		}
		parts[i] = w
	}
	return strings.Join(parts, " OR ")
}

// Kind says whether a line's word is about a rezday or a birthday.
func Kind(text string) string {
	t := textnorm.Fold(text)
	for _, w := range []string{"rezday", "rez day", "res day", "joined"} {
		if hasWord(t, w) {
			return "rezday"
		}
	}
	for _, w := range []string{"birthday", "bday", "born"} {
		if hasWord(t, w) {
			return "birthday"
		}
	}
	return ""
}

// wordRe caches a whole-word pattern per word.
var wordRe = map[string]*regexp.Regexp{}

func init() {
	for _, w := range Words {
		wordRe[w] = regexp.MustCompile(`(^|[^\pL\pN])` + regexp.QuoteMeta(w) + `($|[^\pL\pN])`)
	}
}

func hasWord(folded, w string) bool {
	re := wordRe[w]
	return re != nil && re.MatchString(folded)
}

// Guess is one date a line mentions.
type Guess struct {
	Month int `json:"month"`
	Day   int `json:"day"`
	Year  int `json:"year,omitempty"` // 0 when not said
	// Or is the other reading of a number date such as "3/5", which is
	// March 5 written month first and 3 May written day first. Nil when
	// there is only one reading.
	Or    *Guess `json:"or,omitempty"`
	Words string `json:"words"` // the date as written in the line
}

// Label is the guess in words: "Mar 5", "Mar 5, 2009", with the other
// reading after "or".
func (g Guess) Label() string {
	s := short(g)
	if g.Or != nil {
		s += " or " + short(*g.Or)
	}
	return s
}

func short(g Guess) string {
	s := time.Month(g.Month).String()[:3] + " " + strconv.Itoa(g.Day)
	if g.Year > 0 {
		s += ", " + strconv.Itoa(g.Year)
	}
	return s
}

const monthNames = `(jan(?:uary)?|feb(?:ruary)?|mar(?:ch)?|apr(?:il)?|may|june?|july?|aug(?:ust)?|sep(?:t(?:ember)?)?|oct(?:ober)?|nov(?:ember)?|dec(?:ember)?)`

// The date shapes Dates understands. Text is folded first (lower case, no
// accents).
var (
	// "March 5", "Mar 5th", "march 5, 2009", "Mar. 5 2009"
	monthDay = regexp.MustCompile(`\b` + monthNames + `\.? (\d{1,2})(?:st|nd|rd|th)?\b(?:,? (\d{4})\b)?`)
	// "5 March", "5th of March", "5 Mar 2009", "5th march, 2009"
	dayMonth = regexp.MustCompile(`\b(\d{1,2})(?:st|nd|rd|th)?(?: of)? ` + monthNames + `\b\.?(?:,? (\d{4})\b)?`)
	// "3/5", "3/5/2009", "03/05/09"
	slashed = regexp.MustCompile(`\b(\d{1,2})/(\d{1,2})(?:/(\d{4}|\d{2}))?\b`)
	// "2009-03-05"
	iso = regexp.MustCompile(`\b(\d{4})-(\d{2})-(\d{2})\b`)
)

// Dates finds the dates a line mentions, in the order they are written.
// Only these shapes are read: a month name with a day ("March 5", "Mar
// 5th", "5 Mar", "5th of March", each perhaps with a year), a number date
// ("3/5", "3/5/2009", read month first as in Second Life, with the day-first
// reading given as Or when both could be right) and "2009-03-05". A day
// that the month cannot have is not a date.
func Dates(text string) []Guess {
	t := textnorm.Fold(text)
	type found struct {
		at int
		g  Guess
	}
	var all []found
	taken := make([]bool, len(t)+1)
	use := func(loc []int) bool {
		for i := loc[0]; i < loc[1]; i++ {
			if taken[i] {
				return false
			}
		}
		for i := loc[0]; i < loc[1]; i++ {
			taken[i] = true
		}
		return true
	}
	for _, m := range iso.FindAllStringSubmatchIndex(t, -1) {
		y, mo, d := atoi(t[m[2]:m[3]]), atoi(t[m[4]:m[5]]), atoi(t[m[6]:m[7]])
		if valid(mo, d) && use(m[:2]) {
			all = append(all, found{m[0], Guess{Month: mo, Day: d, Year: y, Words: t[m[0]:m[1]]}})
		}
	}
	for _, m := range monthDay.FindAllStringSubmatchIndex(t, -1) {
		mo, d := monthOf(t[m[2]:m[3]]), atoi(t[m[4]:m[5]])
		y := 0
		if m[6] >= 0 {
			y = atoi(t[m[6]:m[7]])
		}
		if valid(mo, d) && use(m[:2]) {
			all = append(all, found{m[0], Guess{Month: mo, Day: d, Year: y, Words: t[m[0]:m[1]]}})
		}
	}
	for _, m := range dayMonth.FindAllStringSubmatchIndex(t, -1) {
		d, mo := atoi(t[m[2]:m[3]]), monthOf(t[m[4]:m[5]])
		y := 0
		if m[6] >= 0 {
			y = atoi(t[m[6]:m[7]])
		}
		if valid(mo, d) && use(m[:2]) {
			all = append(all, found{m[0], Guess{Month: mo, Day: d, Year: y, Words: t[m[0]:m[1]]}})
		}
	}
	for _, m := range slashed.FindAllStringSubmatchIndex(t, -1) {
		a, b := atoi(t[m[2]:m[3]]), atoi(t[m[4]:m[5]])
		y := 0
		if m[6] >= 0 {
			y = atoi(t[m[6]:m[7]])
			if y < 100 {
				y += 2000
				if y > time.Now().Year() {
					y -= 100
				}
			}
		}
		var g Guess
		switch {
		case valid(a, b) && valid(b, a) && a != b:
			g = Guess{Month: a, Day: b, Year: y, Or: &Guess{Month: b, Day: a, Year: y}}
		case valid(a, b):
			g = Guess{Month: a, Day: b, Year: y}
		case valid(b, a):
			g = Guess{Month: b, Day: a, Year: y}
		default:
			continue
		}
		if use(m[:2]) {
			g.Words = t[m[0]:m[1]]
			all = append(all, found{m[0], g})
		}
	}
	// In the order written.
	for i := 1; i < len(all); i++ {
		for j := i; j > 0 && all[j].at < all[j-1].at; j-- {
			all[j], all[j-1] = all[j-1], all[j]
		}
	}
	out := make([]Guess, len(all))
	for i, f := range all {
		out[i] = f.g
	}
	return out
}

// daysIn is the most days each month can have (February 29 is allowed:
// the year is often not said).
var daysIn = [13]int{0, 31, 29, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}

func valid(month, day int) bool {
	return month >= 1 && month <= 12 && day >= 1 && day <= daysIn[month]
}

func monthOf(name string) int {
	for m := 1; m <= 12; m++ {
		if strings.HasPrefix(name, strings.ToLower(time.Month(m).String()[:3])) {
			return m
		}
	}
	return 0
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// String is for tests.
func (g Guess) String() string { return fmt.Sprintf("%02d-%02d/%d", g.Month, g.Day, g.Year) }
