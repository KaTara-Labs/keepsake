package travel

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"
)

// Firestorm writes each line of teleport_history.txt as one value in the
// viewer's own text notation ("LLSD notation"): a map in braces, keys in
// quotes, and values marked by a letter: r for a real number, i for a
// whole number, d"..." for a date, '...' or "..." for text, [...] for a
// list. readValue reads one such value. It is strict: anything it does not
// know makes the whole line unreadable, and that line is counted, never
// guessed at.

// maxDepth stops a line of nested lists from using up the stack.
const maxDepth = 32

var errNotation = errors.New("not notation")

type reader struct {
	s     string
	i     int
	depth int
}

func (r *reader) space() {
	for r.i < len(r.s) && strings.ContainsRune(" \t\r\n", rune(r.s[r.i])) {
		r.i++
	}
}

func (r *reader) peek() byte {
	if r.i < len(r.s) {
		return r.s[r.i]
	}
	return 0
}

// parseNotation reads a whole line as one value; nothing but spaces may
// follow it.
func parseNotation(s string) (any, error) {
	r := &reader{s: s}
	v, err := r.value()
	if err != nil {
		return nil, err
	}
	r.space()
	if r.i != len(r.s) {
		return nil, errNotation
	}
	return v, nil
}

func (r *reader) value() (any, error) {
	r.space()
	if r.i >= len(r.s) {
		return nil, errNotation
	}
	c := r.s[r.i]
	switch c {
	case '{':
		return r.mapValue()
	case '[':
		return r.listValue()
	case '\'', '"':
		return r.quoted()
	case '!':
		r.i++
		return nil, nil
	case 'r':
		r.i++
		return r.number(true)
	case 'i':
		r.i++
		n, err := r.number(false)
		return n, err
	case 'd':
		r.i++
		t, err := r.quoted()
		if err != nil {
			return nil, err
		}
		return parseDate(t)
	case 'l':
		r.i++
		return r.quoted()
	case 's':
		return r.sized()
	case 'b':
		return r.binary()
	case 'u':
		r.i++
		if r.i+36 > len(r.s) {
			return nil, errNotation
		}
		id := r.s[r.i : r.i+36]
		r.i += 36
		return id, nil
	case '1', 't', 'T':
		return r.word(true)
	case '0', 'f', 'F':
		return r.word(false)
	}
	return nil, errNotation
}

func (r *reader) mapValue() (any, error) {
	if r.depth++; r.depth > maxDepth {
		return nil, errNotation
	}
	defer func() { r.depth-- }()
	r.i++ // {
	m := map[string]any{}
	r.space()
	if r.peek() == '}' {
		r.i++
		return m, nil
	}
	for {
		r.space()
		var key string
		var err error
		switch r.peek() {
		case '\'', '"':
			key, err = r.quoted()
		case 's':
			var v any
			v, err = r.sized()
			key, _ = v.(string)
		default:
			return nil, errNotation
		}
		if err != nil {
			return nil, err
		}
		r.space()
		if r.peek() != ':' {
			return nil, errNotation
		}
		r.i++
		v, err := r.value()
		if err != nil {
			return nil, err
		}
		m[key] = v
		r.space()
		switch r.peek() {
		case ',':
			r.i++
		case '}':
			r.i++
			return m, nil
		default:
			return nil, errNotation
		}
	}
}

func (r *reader) listValue() (any, error) {
	if r.depth++; r.depth > maxDepth {
		return nil, errNotation
	}
	defer func() { r.depth-- }()
	r.i++ // [
	var out []any
	r.space()
	if r.peek() == ']' {
		r.i++
		return out, nil
	}
	for {
		v, err := r.value()
		if err != nil {
			return nil, err
		}
		out = append(out, v)
		r.space()
		switch r.peek() {
		case ',':
			r.i++
		case ']':
			r.i++
			return out, nil
		default:
			return nil, errNotation
		}
	}
}

// quoted reads text in single or double quotes, with the viewer's
// backslash escapes.
func (r *reader) quoted() (string, error) {
	if r.i >= len(r.s) || (r.s[r.i] != '\'' && r.s[r.i] != '"') {
		return "", errNotation
	}
	q := r.s[r.i]
	r.i++
	var b strings.Builder
	for r.i < len(r.s) {
		c := r.s[r.i]
		switch {
		case c == q:
			r.i++
			return b.String(), nil
		case c == '\\':
			if r.i+1 >= len(r.s) {
				return "", errNotation
			}
			e := r.s[r.i+1]
			r.i += 2
			switch e {
			case 'a':
				b.WriteByte('\a')
			case 'b':
				b.WriteByte('\b')
			case 'f':
				b.WriteByte('\f')
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case 'v':
				b.WriteByte('\v')
			case 'x':
				if r.i+2 > len(r.s) {
					return "", errNotation
				}
				v, err := strconv.ParseUint(r.s[r.i:r.i+2], 16, 8)
				if err != nil {
					return "", errNotation
				}
				b.WriteByte(byte(v))
				r.i += 2
			default:
				b.WriteByte(e)
			}
		default:
			b.WriteByte(c)
			r.i++
		}
	}
	return "", errNotation
}

// sized reads s(N)"text": text of a stated length in bytes.
func (r *reader) sized() (any, error) {
	if !strings.HasPrefix(r.s[r.i:], "s(") {
		return nil, errNotation
	}
	r.i += 2
	end := strings.IndexByte(r.s[r.i:], ')')
	if end < 0 {
		return nil, errNotation
	}
	n, err := strconv.Atoi(r.s[r.i : r.i+end])
	r.i += end + 1
	if err != nil || n < 0 || r.i+n+2 > len(r.s) || (r.s[r.i] != '"' && r.s[r.i] != '\'') {
		return nil, errNotation
	}
	q := r.s[r.i]
	text := r.s[r.i+1 : r.i+1+n]
	r.i += 1 + n
	if r.s[r.i] != q {
		return nil, errNotation
	}
	r.i++
	return text, nil
}

// binary reads b64"..." or b16"..."; the bytes are not needed, only
// stepped over. Raw b(N) bytes are refused.
func (r *reader) binary() (any, error) {
	rest := r.s[r.i:]
	switch {
	case strings.HasPrefix(rest, "b64"):
		r.i += 3
		t, err := r.quoted()
		if err != nil {
			return nil, err
		}
		if _, err := base64.StdEncoding.DecodeString(t); err != nil {
			return nil, errNotation
		}
		return nil, nil
	case strings.HasPrefix(rest, "b16"):
		r.i += 3
		t, err := r.quoted()
		if err != nil {
			return nil, err
		}
		if _, err := hex.DecodeString(t); err != nil {
			return nil, errNotation
		}
		return nil, nil
	}
	return nil, errNotation
}

// number reads a real (or, real false, a whole number). Firestorm writes
// "r123456" and "r45.67"; "nan" and "inf" are refused, since no place
// has them.
func (r *reader) number(real bool) (any, error) {
	start := r.i
	for r.i < len(r.s) && strings.ContainsRune("+-0123456789.eE", rune(r.s[r.i])) {
		r.i++
	}
	t := r.s[start:r.i]
	if t == "" {
		return nil, errNotation
	}
	if real {
		f, err := strconv.ParseFloat(t, 64)
		if err != nil {
			return nil, errNotation
		}
		return f, nil
	}
	n, err := strconv.ParseInt(t, 10, 64)
	if err != nil {
		return nil, errNotation
	}
	return float64(n), nil
}

// word reads a true or false written as 1, 0, t, f, true, false, T, F,
// TRUE or FALSE.
func (r *reader) word(v bool) (any, error) {
	for _, w := range []string{"true", "TRUE", "false", "FALSE", "1", "0", "t", "f", "T", "F"} {
		if strings.HasPrefix(r.s[r.i:], w) {
			if (w[0] == 't' || w[0] == 'T' || w == "1") != v {
				continue
			}
			r.i += len(w)
			return v, nil
		}
	}
	return nil, errNotation
}

// parseDate reads the viewer's date: UTC, with or without hundredths of
// a second, ending in Z.
func parseDate(s string) (any, error) {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return nil, errNotation
	}
	return t.UTC(), nil
}
