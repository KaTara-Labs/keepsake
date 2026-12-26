// Package query parses the search language typed into the search box.
//
// The language, from loosest to tightest binding:
//
//	a OR b             either
//	a AND b, a b       both (AND is implied between terms)
//	NOT a              not
//	a NEAR b           both words within 10 words of each other in one line
//	a NEAR/5 b         ... within 5 words
//	( ... )            grouping
//	"exact phrase"     these exact words, not parts of longer ones
//	light*  b?ots      * is any letters within a word, ? is one letter
//	/regex/            a regular expression (case-insensitive)
//	from:name  in:chat  avatar:name  type:im|group|conference|nearby
//	before:2026-11-14  after:2026-11  (a day, a month or a year)
//
// Operators must be written in capitals, so the everyday words "and", "or"
// and "not" are searched for like any other word. Plain words match
// anywhere inside a word ("boot" finds "boots"), ignoring case and accents.
package query

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Node is one part of a parsed query.
type Node interface{ node() }

// And matches when every item matches.
type And struct{ Items []Node }

// Or matches when any item matches.
type Or struct{ Items []Node }

// Not matches when its item does not.
type Not struct{ Item Node }

// Text is a word, a phrase or a wildcard pattern.
type Text struct {
	Value    string
	Phrase   bool // was in quotes
	Wildcard bool // contains * or ?
}

// Near matches two texts within Within words in the same line.
type Near struct {
	A, B   Text
	Within int
}

// Filter limits results by a field: from, in, avatar, type, before, after.
type Filter struct{ Field, Value string }

// Regex is a regular expression matched against the message text.
type Regex struct{ Pattern string }

func (And) node()    {}
func (Or) node()     {}
func (Not) node()    {}
func (Text) node()   {}
func (Near) node()   {}
func (Filter) node() {}
func (Regex) node()  {}

// DefaultNear is how many words apart NEAR allows when no number is given.
const DefaultNear = 10

// Fields lists the filters the language understands.
var Fields = []string{"from", "in", "avatar", "type", "before", "after"}

// ChatTypes maps what users may type after type: to stored chat types.
var ChatTypes = map[string]string{
	"im": "im", "ims": "im", "private": "im",
	"group": "group", "groups": "group",
	"conference": "conference", "conferences": "conference",
	"nearby": "nearby", "local": "nearby",
	"conversations": "conversations", "log": "conversations",
}

// Error is a problem with the query, worded for the person who typed it.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

func errorf(format string, a ...any) error { return &Error{fmt.Sprintf(format, a...)} }

// Parse reads a query. An empty query returns nil, which matches everything.
func Parse(s string) (Node, error) {
	toks, err := lex(s)
	if err != nil {
		return nil, err
	}
	p := &parser{toks: toks}
	if len(toks) == 0 {
		return nil, nil
	}
	n, err := p.or()
	if err != nil {
		return nil, err
	}
	if p.pos < len(p.toks) {
		t := p.toks[p.pos]
		if t.kind == tokClose {
			return nil, errorf("There is a “)” without a matching “(”.")
		}
		return nil, errorf("Did not understand “%s” here.", t.text)
	}
	return n, nil
}

type tokKind int

const (
	tokWord tokKind = iota
	tokPhrase
	tokRegex
	tokFilter
	tokOpen
	tokClose
	tokAnd
	tokOr
	tokNot
	tokNear
)

type token struct {
	kind  tokKind
	text  string // word, phrase, regex pattern, or filter value
	field string // for filters
	near  int    // for NEAR/n
}

// lex splits the query into tokens.
func lex(s string) ([]token, error) {
	var out []token
	r := []rune(s)
	for i := 0; i < len(r); {
		c := r[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c == '(':
			out = append(out, token{kind: tokOpen})
			i++
		case c == ')':
			out = append(out, token{kind: tokClose})
			i++
		case c == '"' || c == '“' || c == '”':
			text, next, ok := readQuoted(r, i)
			if !ok {
				return nil, errorf("A quote is not closed. Add a closing \" after the phrase.")
			}
			out = append(out, token{kind: tokPhrase, text: text})
			i = next
		case c == '/' && closingSlash(r, i) > 0:
			end := closingSlash(r, i)
			pattern := strings.ReplaceAll(string(r[i+1:end]), `\/`, "/") // "\/" is a literal slash
			out = append(out, token{kind: tokRegex, text: pattern})
			i = end + 1
		default:
			j := i
			for j < len(r) && !strings.ContainsRune(" \t\n\r()\"“”", r[j]) {
				j++
			}
			word := string(r[i:j])
			i = j
			tok, err := wordToken(word)
			if err != nil {
				return nil, err
			}
			// A filter written as from:"Maple Fairweather" takes the phrase.
			if tok.kind == tokFilter && tok.text == "" && i < len(r) && strings.ContainsRune("\"“", r[i]) {
				text, next, ok := readQuoted(r, i)
				if !ok {
					return nil, errorf("A quote is not closed. Add a closing \" after the phrase.")
				}
				tok.text, i = text, next
			}
			if tok.kind == tokFilter && tok.text == "" {
				return nil, errorf("“%s:” needs something after it, for example %s:%s.", tok.field, tok.field, example(tok.field))
			}
			out = append(out, tok)
		}
	}
	return out, nil
}

// closingSlash finds the "/" that ends a /regex/ starting at r[i]. It
// returns 0 when there is none, so a lone "/me" is searched as a word.
func closingSlash(r []rune, i int) int {
	for j := i + 1; j < len(r); j++ {
		if r[j] == '\\' {
			j++
			continue
		}
		if r[j] == '/' {
			if j == i+1 {
				return 0 // "//" is not an empty regex
			}
			return j
		}
	}
	return 0
}

// readQuoted reads a "..." phrase starting at r[i] and returns its text and
// the position after the closing quote.
func readQuoted(r []rune, i int) (string, int, bool) {
	j := i + 1
	for j < len(r) && r[j] != '"' && r[j] != '”' && r[j] != '“' {
		j++
	}
	if j >= len(r) {
		return "", 0, false
	}
	return string(r[i+1 : j]), j + 1, true
}

// wordToken turns a bare word into an operator, a filter or a search word.
func wordToken(w string) (token, error) {
	switch w {
	case "AND", "&&":
		return token{kind: tokAnd}, nil
	case "OR", "||":
		return token{kind: tokOr}, nil
	case "NOT":
		return token{kind: tokNot}, nil
	case "NEAR":
		return token{kind: tokNear, near: DefaultNear}, nil
	}
	if n, ok := strings.CutPrefix(w, "NEAR/"); ok {
		v, err := strconv.Atoi(n)
		if err != nil || v < 1 || v > 100 {
			return token{}, errorf("NEAR/ needs a number from 1 to 100, like NEAR/5.")
		}
		return token{kind: tokNear, near: v}, nil
	}
	if field, value, ok := strings.Cut(w, ":"); ok && field != "" {
		f := strings.ToLower(field)
		for _, known := range Fields {
			if f == known {
				return token{kind: tokFilter, field: f, text: value}, nil
			}
		}
		// Not a filter we know: search for the word as typed, so "re:" or
		// "10:30" still work as text.
	}
	return token{kind: tokWord, text: w}, nil
}

func example(field string) string {
	switch field {
	case "before", "after":
		return "2026-11-14"
	case "type":
		return "group"
	default:
		return "Maple"
	}
}

type parser struct {
	toks []token
	pos  int
}

func (p *parser) peek() (token, bool) {
	if p.pos < len(p.toks) {
		return p.toks[p.pos], true
	}
	return token{}, false
}

func (p *parser) or() (Node, error) {
	first, err := p.and()
	if err != nil {
		return nil, err
	}
	items := []Node{first}
	for {
		t, ok := p.peek()
		if !ok || t.kind != tokOr {
			break
		}
		p.pos++
		n, err := p.and()
		if err != nil {
			return nil, err
		}
		items = append(items, n)
	}
	if len(items) == 1 {
		return first, nil
	}
	return Or{items}, nil
}

func (p *parser) and() (Node, error) {
	first, err := p.not()
	if err != nil {
		return nil, err
	}
	items := []Node{first}
	for {
		t, ok := p.peek()
		if !ok || t.kind == tokOr || t.kind == tokClose {
			break
		}
		if t.kind == tokAnd {
			p.pos++
		}
		n, err := p.not()
		if err != nil {
			return nil, err
		}
		items = append(items, n)
	}
	if len(items) == 1 {
		return first, nil
	}
	return And{items}, nil
}

func (p *parser) not() (Node, error) {
	if t, ok := p.peek(); ok && t.kind == tokNot {
		p.pos++
		n, err := p.not()
		if err != nil {
			return nil, err
		}
		return Not{n}, nil
	}
	return p.near()
}

func (p *parser) near() (Node, error) {
	left, err := p.primary()
	if err != nil {
		return nil, err
	}
	t, ok := p.peek()
	if !ok || t.kind != tokNear {
		return left, nil
	}
	p.pos++
	right, err := p.primary()
	if err != nil {
		return nil, err
	}
	a, okA := left.(Text)
	b, okB := right.(Text)
	if !okA || !okB {
		return nil, errorf("NEAR goes between two words or phrases, like boots NEAR lighthouse.")
	}
	return Near{A: a, B: b, Within: t.near}, nil
}

func (p *parser) primary() (Node, error) {
	t, ok := p.peek()
	if !ok {
		return nil, errorf("The search ends too early. Add a word after the last AND, OR, NOT or NEAR.")
	}
	p.pos++
	switch t.kind {
	case tokOpen:
		n, err := p.or()
		if err != nil {
			return nil, err
		}
		if c, ok := p.peek(); !ok || c.kind != tokClose {
			return nil, errorf("A “(” is not closed. Add a “)”.")
		}
		p.pos++
		return n, nil
	case tokWord:
		return Text{Value: t.text, Wildcard: strings.ContainsAny(t.text, "*?")}, nil
	case tokPhrase:
		text := strings.TrimSpace(t.text)
		if text == "" {
			return nil, errorf("A pair of quotes is empty. Put the phrase between them.")
		}
		return Text{Value: text, Phrase: true}, nil
	case tokRegex:
		return Regex{Pattern: t.text}, nil
	case tokFilter:
		return checkFilter(t.field, t.text)
	case tokClose:
		return nil, errorf("There is a “)” without a matching “(”, or an empty pair of brackets.")
	default:
		return nil, errorf("%s needs a word before and after it.", opName(t.kind))
	}
}

func opName(k tokKind) string {
	switch k {
	case tokAnd:
		return "AND"
	case tokOr:
		return "OR"
	case tokNear:
		return "NEAR"
	}
	return "This operator"
}

// checkFilter validates filter values so mistakes are reported, not
// silently matched against nothing.
func checkFilter(field, value string) (Node, error) {
	switch field {
	case "type":
		t, ok := ChatTypes[strings.ToLower(value)]
		if !ok {
			return nil, errorf("type: can be im, group, conference or nearby.")
		}
		return Filter{field, t}, nil
	case "before", "after":
		if _, err := ParsePeriod(value); err != nil {
			return nil, errorf("%s: needs a date like 2026-11-14, 2026-11 or 2026.", field)
		}
	}
	return Filter{field, value}, nil
}

// Period is a day, month or year typed as a date.
type Period struct {
	Start string // first day, "YYYY-MM-DD"
	Next  string // first day after the period, "YYYY-MM-DD"
}

// ParsePeriod reads "2026-11-14", "2026-11" or "2026" (slashes allowed).
func ParsePeriod(s string) (Period, error) {
	s = strings.ReplaceAll(s, "/", "-")
	for _, f := range []struct {
		layout string
		y, m   int
		d      int
	}{{"2006-01-02", 0, 0, 1}, {"2006-1-2", 0, 0, 1}, {"2006-01", 0, 1, 0}, {"2006-1", 0, 1, 0}, {"2006", 1, 0, 0}} {
		if t, err := time.Parse(f.layout, s); err == nil {
			return Period{Start: t.Format("2006-01-02"), Next: t.AddDate(f.y, f.m, f.d).Format("2006-01-02")}, nil
		}
	}
	return Period{}, fmt.Errorf("not a date: %q", s)
}
