package query

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// WildcardRegex turns a wildcard word into a case-insensitive regular
// expression. "*" and "?" stay inside one word, so light*house finds
// "lighthouse" but not "light in the house".
func WildcardRegex(w string) string {
	var b strings.Builder
	b.WriteString("(?i)")
	for _, r := range w {
		switch r {
		case '*':
			b.WriteString(`\S*`)
		case '?':
			b.WriteString(`\S`)
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	return b.String()
}

// WildcardLike turns a wildcard word into a SQL LIKE pattern that finds a
// superset of its matches, for the index to narrow the search quickly.
func WildcardLike(w string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`, `*`, `%`, `?`, `_`)
	return "%" + r.Replace(w) + "%"
}

// PatternFor returns the pattern that finds a text term, for Compile.
func PatternFor(t Text) string {
	if t.Phrase {
		return phraseMark + t.Value
	}
	if t.Wildcard {
		return WildcardRegex(t.Value)
	}
	return "(?i)" + regexp.QuoteMeta(t.Value)
}

// UserRegex makes a typed /regex/ case-insensitive unless it sets its own
// flags.
func UserRegex(p string) string {
	if strings.HasPrefix(p, "(?") {
		return p
	}
	return "(?i)" + p
}

// NearMatch reports whether a and b both occur in text with at most within
// words between the start of one and the start of the other.
func NearMatch(text string, a, b Matcher, within int) bool {
	starts := wordStarts(text)
	wordAt := func(byteOffset int) int {
		return sort.SearchInts(starts, byteOffset+1) - 1
	}
	as := a.FindAllStringIndex(text, -1)
	bs := b.FindAllStringIndex(text, -1)
	for _, x := range as {
		for _, y := range bs {
			d := wordAt(x[0]) - wordAt(y[0])
			if d < 0 {
				d = -d
			}
			if d <= within {
				return true
			}
		}
	}
	return false
}

// wordStarts lists the byte offsets where words begin.
func wordStarts(s string) []int {
	var out []int
	inWord := false
	for i, r := range s {
		space := unicode.IsSpace(r)
		if !space && !inWord {
			out = append(out, i)
		}
		inWord = !space
	}
	return out
}

// Part is a piece of text, marked when it matched the search.
type Part struct {
	Text string `json:"t"`
	Hit  bool   `json:"h,omitempty"`
}

// Highlighter marks what a query matched in a piece of text.
type Highlighter struct{ res []Matcher }

// NewHighlighter collects the patterns to mark: every word, phrase,
// wildcard and regex in the query, except those under NOT.
func NewHighlighter(n Node) *Highlighter {
	h := &Highlighter{}
	var walk func(Node)
	walk = func(n Node) {
		switch v := n.(type) {
		case And:
			for _, i := range v.Items {
				walk(i)
			}
		case Or:
			for _, i := range v.Items {
				walk(i)
			}
		case Text:
			h.add(PatternFor(v))
		case Near:
			h.add(PatternFor(v.A))
			h.add(PatternFor(v.B))
		case Regex:
			h.add(UserRegex(v.Pattern))
		}
	}
	walk(n)
	return h
}

// AddRegex marks matches of an extra pattern, such as the Advanced box.
func (h *Highlighter) AddRegex(p string) { h.add(UserRegex(p)) }

func (h *Highlighter) add(p string) {
	if re, err := Compile(p); err == nil {
		h.res = append(h.res, re)
	}
}

// Parts splits text into marked and unmarked pieces. Overlapping matches
// are merged.
func (h *Highlighter) Parts(text string) []Part {
	var spans [][2]int
	for _, re := range h.res {
		for _, m := range re.FindAllStringIndex(text, -1) {
			if m[1] > m[0] {
				spans = append(spans, [2]int{m[0], m[1]})
			}
		}
	}
	if len(spans) == 0 {
		return []Part{{Text: text}}
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i][0] < spans[j][0] })
	var out []Part
	pos := 0
	for i := 0; i < len(spans); {
		start, end := spans[i][0], spans[i][1]
		for i++; i < len(spans) && spans[i][0] <= end; i++ {
			end = max(end, spans[i][1])
		}
		if start > pos {
			out = append(out, Part{Text: text[pos:start]})
		}
		out = append(out, Part{Text: text[start:end], Hit: true})
		pos = end
	}
	if pos < len(text) {
		out = append(out, Part{Text: text[pos:]})
	}
	return out
}
